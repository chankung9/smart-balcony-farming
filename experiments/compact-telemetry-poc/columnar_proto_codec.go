package telemetry

import (
	"fmt"

	telemetrypb "compact-telemetry-poc/proto"
	"google.golang.org/protobuf/proto"
)

type ColumnarProtoCodec struct{}

func (ColumnarProtoCodec) Name() string { return "v2-columnar-protobuf" }

func (c ColumnarProtoCodec) EncodeRecord(record Record) ([]byte, error) {
	return c.EncodeBlock(metadataFor("record-device", record.Observation), []Record{record})
}

func (c ColumnarProtoCodec) DecodeRecord(data []byte) (Record, error) {
	block, err := c.DecodeBlock(data)
	if err != nil {
		return Record{}, err
	}
	if len(block.Records) != 1 {
		return Record{}, fmt.Errorf("columnar record must contain exactly one observation")
	}
	return block.Records[0], nil
}

func (ColumnarProtoCodec) EncodeBlock(metadata Metadata, records []Record) ([]byte, error) {
	wire, err := makeColumnarBlock(metadata, records)
	if err != nil {
		return nil, err
	}
	message := &telemetrypb.ColumnarBlock{
		FormatVersion: uint32(wire.FormatVersion), SchemaId: wire.SchemaID,
		SchemaVersion: uint32(wire.SchemaVersion),
		Metadata: &telemetrypb.ColumnarMetadata{
			DeviceId: metadata.DeviceID, ProviderId: metadata.ProviderID, SourceType: metadata.SourceType,
			SiteId: metadata.SpatialContext.SiteID, Support: metadata.SpatialContext.Support,
			TemporalResolution: metadata.TemporalResolution,
		},
		RecordIds: wire.IDs, Sequences: wire.Sequences, Timestamps: wire.Timestamps, Qualities: wire.Qualities,
	}
	for _, metric := range wire.Metrics {
		message.Metrics = append(message.Metrics, &telemetrypb.ColumnarMetric{Metric: metric.Metric, Unit: metric.Unit})
	}
	for _, index := range wire.MetricIndexes {
		message.MetricIndexes = append(message.MetricIndexes, uint32(index))
	}
	for _, value := range wire.Values {
		message.Values = append(message.Values, &telemetrypb.ColumnarValue{Value: value})
	}
	data, err := proto.MarshalOptions{Deterministic: true}.Marshal(message)
	if err != nil {
		return nil, fmt.Errorf("encode columnar protobuf: %w", err)
	}
	if len(data) > MaxPayloadBytes {
		return nil, fmt.Errorf("columnar protobuf block exceeds maximum payload")
	}
	return data, nil
}

func (ColumnarProtoCodec) DecodeBlock(data []byte) (Block, error) {
	if len(data) > MaxPayloadBytes {
		return Block{}, fmt.Errorf("columnar protobuf block exceeds maximum payload")
	}
	var message telemetrypb.ColumnarBlock
	if err := proto.Unmarshal(data, &message); err != nil {
		return Block{}, fmt.Errorf("decode columnar protobuf: %w", err)
	}
	if len(message.ProtoReflect().GetUnknown()) != 0 || message.Metadata == nil ||
		len(message.Metadata.ProtoReflect().GetUnknown()) != 0 {
		return Block{}, fmt.Errorf("columnar protobuf has unknown fields or missing metadata")
	}
	if message.FormatVersion != columnarVersion || message.SchemaVersion != 1 || message.SchemaId != columnarSchemaID {
		return Block{}, fmt.Errorf("unsupported columnar protobuf format/schema %d/%s/%d",
			message.FormatVersion, message.SchemaId, message.SchemaVersion)
	}
	wire := columnarBlock{
		FormatVersion: int(message.FormatVersion), SchemaID: message.SchemaId, SchemaVersion: int(message.SchemaVersion),
		Metadata: Metadata{
			DeviceID: message.Metadata.DeviceId, ProviderID: message.Metadata.ProviderId,
			SourceType: message.Metadata.SourceType,
			SpatialContext: SpatialContext{
				SiteID: message.Metadata.SiteId, Support: message.Metadata.Support,
			},
			TemporalResolution: message.Metadata.TemporalResolution,
		},
		IDs: message.RecordIds, Sequences: message.Sequences, Timestamps: message.Timestamps, Qualities: message.Qualities,
	}
	for _, metric := range message.Metrics {
		if metric == nil || len(metric.ProtoReflect().GetUnknown()) != 0 {
			return Block{}, fmt.Errorf("columnar protobuf has invalid metric definition")
		}
		wire.Metrics = append(wire.Metrics, columnarMetric{Metric: metric.Metric, Unit: metric.Unit})
	}
	for _, index := range message.MetricIndexes {
		if index > 255 {
			return Block{}, fmt.Errorf("columnar protobuf metric index outside supported range")
		}
		wire.MetricIndexes = append(wire.MetricIndexes, uint8(index))
	}
	for _, value := range message.Values {
		if value == nil || len(value.ProtoReflect().GetUnknown()) != 0 {
			return Block{}, fmt.Errorf("columnar protobuf has invalid value")
		}
		wire.Values = append(wire.Values, value.Value)
	}
	return columnarToBlock(wire)
}
