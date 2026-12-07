package telemetry

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"unicode/utf8"
)

type JSONCodec struct{}

func (JSONCodec) Name() string { return "jsonl" }

func (JSONCodec) EncodeRecord(record Record) ([]byte, error) {
	if err := record.Validate(); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(record)
	if err != nil {
		return nil, err
	}
	if len(raw) > MaxPayloadBytes {
		return nil, fmt.Errorf("JSON record exceeds maximum payload")
	}
	return raw, nil
}

func (JSONCodec) DecodeRecord(data []byte) (Record, error) {
	if !utf8.Valid(data) {
		return Record{}, fmt.Errorf("JSON record contains invalid UTF-8")
	}
	var record Record
	var top map[string]json.RawMessage
	if err := json.Unmarshal(data, &top); err != nil {
		return Record{}, fmt.Errorf("decode JSON record: %w", err)
	}
	if err := requireJSONFields(top, "record_id", "sequence", "observation"); err != nil {
		return Record{}, err
	}
	var observation map[string]json.RawMessage
	if err := json.Unmarshal(top["observation"], &observation); err != nil {
		return Record{}, fmt.Errorf("decode observation fields: %w", err)
	}
	if err := requireJSONFields(observation, "metric", "value", "unit", "timestamp", "provider_id", "source_type", "quality_status", "spatial_context", "temporal_resolution"); err != nil {
		return Record{}, err
	}
	var spatial map[string]json.RawMessage
	if err := json.Unmarshal(observation["spatial_context"], &spatial); err != nil {
		return Record{}, fmt.Errorf("decode spatial context: %w", err)
	}
	if err := requireJSONFields(spatial, "site_id", "support"); err != nil {
		return Record{}, err
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&record); err != nil {
		return Record{}, fmt.Errorf("decode JSON record: %w", err)
	}
	if err := ensureJSONEOF(decoder); err != nil {
		return Record{}, err
	}
	if err := record.Validate(); err != nil {
		return Record{}, err
	}
	return record, nil
}

func (JSONCodec) EncodeBlock(metadata Metadata, records []Record) ([]byte, error) {
	if err := validateBlock(metadata, records); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(toBlockWire(metadata, records))
	if err != nil {
		return nil, err
	}
	if len(raw) > MaxPayloadBytes {
		return nil, fmt.Errorf("grouped JSON block exceeds maximum payload")
	}
	return raw, nil
}

func (JSONCodec) DecodeBlock(data []byte) (Block, error) {
	if !utf8.Valid(data) {
		return Block{}, fmt.Errorf("JSON block contains invalid UTF-8")
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(data, &top); err != nil {
		return Block{}, fmt.Errorf("decode grouped JSON block: %w", err)
	}
	if err := requireJSONFields(top, "format_version", "schema_version", "metadata", "records"); err != nil {
		return Block{}, err
	}
	var metadata map[string]json.RawMessage
	if err := json.Unmarshal(top["metadata"], &metadata); err != nil {
		return Block{}, fmt.Errorf("decode grouped metadata: %w", err)
	}
	if err := requireJSONFields(metadata, "device_id", "provider_id", "source_type", "spatial_context", "temporal_resolution"); err != nil {
		return Block{}, err
	}
	var spatial map[string]json.RawMessage
	if err := json.Unmarshal(metadata["spatial_context"], &spatial); err != nil {
		return Block{}, fmt.Errorf("decode grouped spatial context: %w", err)
	}
	if err := requireJSONFields(spatial, "site_id", "support"); err != nil {
		return Block{}, err
	}
	var rawRecords []json.RawMessage
	if err := json.Unmarshal(top["records"], &rawRecords); err != nil {
		return Block{}, fmt.Errorf("decode grouped record list: %w", err)
	}
	for i, raw := range rawRecords {
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(raw, &fields); err != nil {
			return Block{}, fmt.Errorf("decode grouped record %d: %w", i, err)
		}
		if err := requireJSONFields(fields, "record_id", "sequence", "metric", "value", "unit", "timestamp", "quality_status"); err != nil {
			return Block{}, fmt.Errorf("grouped record %d: %w", i, err)
		}
	}
	var wire blockWire
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&wire); err != nil {
		return Block{}, fmt.Errorf("decode grouped JSON block: %w", err)
	}
	if err := ensureJSONEOF(decoder); err != nil {
		return Block{}, err
	}
	if wire.FormatVersion != FormatVersion || wire.SchemaVersion != SchemaVersion {
		return Block{}, fmt.Errorf("unsupported JSON format/schema version %d/%d", wire.FormatVersion, wire.SchemaVersion)
	}
	block, err := fromBlockWire(wire)
	if err != nil {
		return Block{}, err
	}
	return block, nil
}

func requireJSONFields(fields map[string]json.RawMessage, required ...string) error {
	for _, field := range required {
		if _, ok := fields[field]; !ok {
			return fmt.Errorf("required JSON field %q is missing", field)
		}
	}
	return nil
}

func ensureJSONEOF(decoder *json.Decoder) error {
	var extra any
	err := decoder.Decode(&extra)
	if err == nil {
		return fmt.Errorf("trailing JSON value")
	}
	if err != io.EOF {
		return fmt.Errorf("trailing JSON data: %w", err)
	}
	return nil
}
