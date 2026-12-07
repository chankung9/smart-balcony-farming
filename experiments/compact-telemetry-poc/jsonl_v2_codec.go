package telemetry

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"unicode/utf8"
)

type JSONLBlockCodec struct{}

type jsonlBlockHeader struct {
	FormatVersion int      `json:"format_version"`
	SchemaID      string   `json:"schema_id"`
	SchemaVersion int      `json:"schema_version"`
	Metadata      Metadata `json:"metadata"`
}

func (JSONLBlockCodec) Name() string { return "v2-jsonl" }

func (JSONLBlockCodec) EncodeRecord(record Record) ([]byte, error) {
	return (JSONCodec{}).EncodeRecord(record)
}

func (JSONLBlockCodec) DecodeRecord(data []byte) (Record, error) {
	return (JSONCodec{}).DecodeRecord(data)
}

func (JSONLBlockCodec) EncodeBlock(metadata Metadata, records []Record) ([]byte, error) {
	if err := validateBlock(metadata, records); err != nil {
		return nil, err
	}
	header := jsonlBlockHeader{FormatVersion: columnarVersion, SchemaID: columnarSchemaID, SchemaVersion: 1, Metadata: metadata}
	var output bytes.Buffer
	if err := json.NewEncoder(&output).Encode(header); err != nil {
		return nil, fmt.Errorf("encode JSONL block header: %w", err)
	}
	for _, record := range records {
		data, err := (JSONCodec{}).EncodeRecord(record)
		if err != nil {
			return nil, err
		}
		if output.Len()+len(data)+1 > MaxPayloadBytes {
			return nil, fmt.Errorf("JSONL block exceeds maximum payload")
		}
		output.Write(data)
		output.WriteByte('\n')
	}
	return output.Bytes(), nil
}

func (JSONLBlockCodec) DecodeBlock(data []byte) (Block, error) {
	if len(data) > MaxPayloadBytes {
		return Block{}, fmt.Errorf("JSONL block exceeds maximum payload")
	}
	if !utf8.Valid(data) {
		return Block{}, fmt.Errorf("JSONL block contains invalid UTF-8")
	}
	scanner := bufio.NewScanner(bytes.NewReader(data))
	scanner.Buffer(make([]byte, 4096), MaxPayloadBytes)
	if !scanner.Scan() {
		if err := scanner.Err(); err != nil {
			return Block{}, fmt.Errorf("read JSONL block header: %w", err)
		}
		return Block{}, fmt.Errorf("JSONL block has no header")
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(scanner.Bytes(), &fields); err != nil {
		return Block{}, fmt.Errorf("decode JSONL block header fields: %w", err)
	}
	if err := requireJSONFields(fields, "format_version", "schema_id", "schema_version", "metadata"); err != nil {
		return Block{}, err
	}
	var header jsonlBlockHeader
	decoder := json.NewDecoder(bytes.NewReader(scanner.Bytes()))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&header); err != nil {
		return Block{}, fmt.Errorf("decode JSONL block header: %w", err)
	}
	if err := ensureJSONEOF(decoder); err != nil {
		return Block{}, err
	}
	if header.FormatVersion != columnarVersion || header.SchemaID != columnarSchemaID || header.SchemaVersion != 1 {
		return Block{}, fmt.Errorf("unsupported JSONL block format/schema %d/%s/%d",
			header.FormatVersion, header.SchemaID, header.SchemaVersion)
	}
	var records []Record
	for scanner.Scan() {
		if len(records) >= MaxBlockRecords {
			return Block{}, fmt.Errorf("JSONL block exceeds maximum record count")
		}
		record, err := (JSONCodec{}).DecodeRecord(scanner.Bytes())
		if err != nil {
			return Block{}, fmt.Errorf("decode JSONL record %d: %w", len(records), err)
		}
		records = append(records, record)
	}
	if err := scanner.Err(); err != nil {
		return Block{}, fmt.Errorf("read JSONL block: %w", err)
	}
	if err := validateBlock(header.Metadata, records); err != nil {
		return Block{}, err
	}
	return Block{FormatVersion: header.FormatVersion, SchemaVersion: header.SchemaVersion,
		Metadata: header.Metadata, Records: records}, nil
}
