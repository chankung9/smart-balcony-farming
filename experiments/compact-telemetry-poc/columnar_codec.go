package telemetry

import (
	"bytes"
	"encoding/json"
	"fmt"
	"unicode/utf8"
)

const columnarVersion = 2
const columnarSchemaID = "telemetry-contract-v1"

type columnarMetric struct {
	Metric string `json:"metric" cbor:"metric"`
	Unit   string `json:"unit" cbor:"unit"`
}

var columnarMetrics = []columnarMetric{
	{Metric: "soil_water_content", Unit: "m3/m3"},
	{Metric: "irrigation_depth", Unit: "mm"},
	{Metric: "evapotranspiration", Unit: "mm"},
	{Metric: "transpiration_deficit_fraction", Unit: "1"},
	{Metric: "biomass", Unit: "t/ha"},
	{Metric: "dry_yield", Unit: "t/ha"},
}

type columnarBlock struct {
	FormatVersion int              `json:"format_version" cbor:"format_version"`
	SchemaID      string           `json:"schema_id" cbor:"schema_id"`
	SchemaVersion int              `json:"schema_version" cbor:"schema_version"`
	Metadata      Metadata         `json:"metadata" cbor:"metadata"`
	Metrics       []columnarMetric `json:"metrics" cbor:"metrics"`
	IDs           []string         `json:"ids" cbor:"ids"`
	Sequences     []uint64         `json:"sequences" cbor:"sequences"`
	MetricIndexes []uint8          `json:"metric_indexes" cbor:"metric_indexes"`
	Values        []*float64       `json:"values" cbor:"values"`
	Timestamps    []string         `json:"timestamps" cbor:"timestamps"`
	Qualities     []string         `json:"qualities" cbor:"qualities"`
}

// ColumnarCodec implements equivalent positional layouts with JSON or CBOR.
type ColumnarCodec struct {
	CBOR bool
}

func (c ColumnarCodec) Name() string {
	if c.CBOR {
		return "v2-columnar-cbor"
	}
	return "v2-columnar-json"
}

func (c ColumnarCodec) EncodeRecord(record Record) ([]byte, error) {
	return c.EncodeBlock(metadataFor("record-device", record.Observation), []Record{record})
}

func (c ColumnarCodec) DecodeRecord(data []byte) (Record, error) {
	block, err := c.DecodeBlock(data)
	if err != nil {
		return Record{}, err
	}
	if len(block.Records) != 1 {
		return Record{}, fmt.Errorf("columnar record must contain exactly one observation")
	}
	return block.Records[0], nil
}

func (c ColumnarCodec) EncodeBlock(metadata Metadata, records []Record) ([]byte, error) {
	wire, err := makeColumnarBlock(metadata, records)
	if err != nil {
		return nil, err
	}
	var data []byte
	if c.CBOR {
		if cborModeErr != nil {
			return nil, cborModeErr
		}
		data, err = canonicalCBOR.Marshal(wire)
	} else {
		data, err = json.Marshal(wire)
	}
	if err != nil {
		return nil, fmt.Errorf("encode %s block: %w", c.Name(), err)
	}
	if len(data) > MaxPayloadBytes {
		return nil, fmt.Errorf("%s block exceeds maximum payload", c.Name())
	}
	return data, nil
}

func makeColumnarBlock(metadata Metadata, records []Record) (columnarBlock, error) {
	if err := validateBlock(metadata, records); err != nil {
		return columnarBlock{}, err
	}
	wire := columnarBlock{
		FormatVersion: columnarVersion, SchemaID: columnarSchemaID, SchemaVersion: 1,
		Metadata: metadata,
		Metrics:  make([]columnarMetric, len(columnarMetrics)),
		IDs:      make([]string, len(records)), Sequences: make([]uint64, len(records)),
		MetricIndexes: make([]uint8, len(records)), Values: make([]*float64, len(records)),
		Timestamps: make([]string, len(records)), Qualities: make([]string, len(records)),
	}
	indexes := make(map[string]uint8, len(columnarMetrics))
	for i, metric := range columnarMetrics {
		wire.Metrics[i] = metric
		indexes[metric.Metric] = uint8(i)
	}
	for i, record := range records {
		index, ok := indexes[record.Observation.Metric]
		if !ok {
			return columnarBlock{}, fmt.Errorf("columnar schema does not support metric %q", record.Observation.Metric)
		}
		wire.IDs[i] = record.ID
		wire.Sequences[i] = record.Sequence
		wire.MetricIndexes[i] = index
		wire.Values[i] = record.Observation.Value
		wire.Timestamps[i] = record.Observation.Timestamp
		wire.Qualities[i] = record.Observation.QualityStatus
	}
	return wire, nil
}

func (c ColumnarCodec) DecodeBlock(data []byte) (Block, error) {
	if len(data) > MaxPayloadBytes {
		return Block{}, fmt.Errorf("%s block exceeds maximum payload", c.Name())
	}
	var wire columnarBlock
	if c.CBOR {
		if cborDecModeErr != nil {
			return Block{}, cborDecModeErr
		}
		if err := strictCBOR.Unmarshal(data, &wire); err != nil {
			return Block{}, fmt.Errorf("decode columnar CBOR: %w", err)
		}
	} else {
		if !utf8.Valid(data) {
			return Block{}, fmt.Errorf("columnar JSON contains invalid UTF-8")
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(data, &fields); err != nil {
			return Block{}, fmt.Errorf("decode columnar JSON fields: %w", err)
		}
		if err := requireJSONFields(fields, "format_version", "schema_id", "schema_version", "metadata",
			"metrics", "ids", "sequences", "metric_indexes", "values", "timestamps", "qualities"); err != nil {
			return Block{}, err
		}
		decoder := json.NewDecoder(bytes.NewReader(data))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&wire); err != nil {
			return Block{}, fmt.Errorf("decode columnar JSON: %w", err)
		}
		if err := ensureJSONEOF(decoder); err != nil {
			return Block{}, err
		}
	}
	return columnarToBlock(wire)
}

func columnarToBlock(wire columnarBlock) (Block, error) {
	if wire.FormatVersion != columnarVersion || wire.SchemaVersion != 1 || wire.SchemaID != columnarSchemaID {
		return Block{}, fmt.Errorf("unsupported columnar format/schema %d/%s/%d",
			wire.FormatVersion, wire.SchemaID, wire.SchemaVersion)
	}
	if len(wire.Metrics) != len(columnarMetrics) {
		return Block{}, fmt.Errorf("columnar schema dictionary length mismatch")
	}
	for i, metric := range wire.Metrics {
		if metric != columnarMetrics[i] {
			return Block{}, fmt.Errorf("columnar schema dictionary mismatch at index %d", i)
		}
	}
	count := len(wire.IDs)
	if count == 0 || count > MaxBlockRecords || len(wire.Sequences) != count ||
		len(wire.MetricIndexes) != count || len(wire.Values) != count ||
		len(wire.Timestamps) != count || len(wire.Qualities) != count {
		return Block{}, fmt.Errorf("columnar block has invalid or inconsistent column lengths")
	}
	records := make([]Record, count)
	for i := range records {
		index := int(wire.MetricIndexes[i])
		if index >= len(wire.Metrics) {
			return Block{}, fmt.Errorf("unknown columnar metric index %d", index)
		}
		metric := wire.Metrics[index]
		records[i] = Record{
			ID: wire.IDs[i], Sequence: wire.Sequences[i],
			Observation: Observation{
				Metric: metric.Metric, Unit: metric.Unit, Value: wire.Values[i],
				Timestamp: wire.Timestamps[i], QualityStatus: wire.Qualities[i],
				ProviderID: wire.Metadata.ProviderID, SourceType: wire.Metadata.SourceType,
				SpatialContext: wire.Metadata.SpatialContext, TemporalResolution: wire.Metadata.TemporalResolution,
			},
		}
	}
	if err := validateBlock(wire.Metadata, records); err != nil {
		return Block{}, fmt.Errorf("invalid columnar block: %w", err)
	}
	return Block{FormatVersion: wire.FormatVersion, SchemaVersion: wire.SchemaVersion,
		Metadata: wire.Metadata, Records: records}, nil
}
