package telemetry

import (
	"fmt"
	"math"

	"google.golang.org/protobuf/encoding/protowire"
)

type ProtoCodec struct{}

func (ProtoCodec) Name() string { return "protobuf" }

func (ProtoCodec) EncodeRecord(record Record) ([]byte, error) {
	if err := record.Validate(); err != nil {
		return nil, err
	}
	raw := marshalProtoRecord(record, true)
	if len(raw) > MaxPayloadBytes {
		return nil, fmt.Errorf("protobuf record exceeds maximum payload")
	}
	return raw, nil
}

func (ProtoCodec) DecodeRecord(data []byte) (Record, error) {
	record, formatVersion, schemaVersion, err := unmarshalProtoRecord(data)
	if err != nil {
		return Record{}, err
	}
	if formatVersion != FormatVersion || schemaVersion != SchemaVersion {
		return Record{}, fmt.Errorf("unsupported protobuf format/schema version %d/%d", formatVersion, schemaVersion)
	}
	if err := record.Validate(); err != nil {
		return Record{}, err
	}
	return record, nil
}

func (ProtoCodec) EncodeBlock(metadata Metadata, records []Record) ([]byte, error) {
	if err := validateBlock(metadata, records); err != nil {
		return nil, err
	}
	var out []byte
	out = appendVarintField(out, 1, FormatVersion)
	out = appendVarintField(out, 2, SchemaVersion)
	out = appendStringField(out, 3, metadata.DeviceID)
	out = appendStringField(out, 4, metadata.ProviderID)
	out = appendStringField(out, 5, metadata.SourceType)
	out = appendStringField(out, 6, metadata.SpatialContext.SiteID)
	out = appendStringField(out, 7, metadata.SpatialContext.Support)
	out = appendStringField(out, 8, metadata.TemporalResolution)
	for _, record := range records {
		out = protowire.AppendTag(out, 9, protowire.BytesType)
		raw := marshalProtoRecord(record, false)
		out = protowire.AppendBytes(out, raw)
	}
	if len(out) > MaxPayloadBytes {
		return nil, fmt.Errorf("protobuf block exceeds maximum payload")
	}
	return out, nil
}

func (ProtoCodec) DecodeBlock(data []byte) (Block, error) {
	if len(data) > MaxPayloadBytes {
		return Block{}, fmt.Errorf("protobuf block exceeds maximum payload")
	}
	var block Block
	var records [][]byte
	for len(data) > 0 {
		num, typ, n := protowire.ConsumeTag(data)
		if n < 0 {
			return Block{}, protowire.ParseError(n)
		}
		data = data[n:]
		if num == 9 && typ == protowire.BytesType {
			raw, m := protowire.ConsumeBytes(data)
			if m < 0 {
				return Block{}, protowire.ParseError(m)
			}
			records = append(records, append([]byte(nil), raw...))
			data = data[m:]
			continue
		}
		v, m := consumeProtoValue(num, typ, data)
		if m < 0 {
			return Block{}, protowire.ParseError(m)
		}
		switch num {
		case 1:
			block.FormatVersion = int(v.number)
		case 2:
			block.SchemaVersion = int(v.number)
		case 3:
			block.Metadata.DeviceID = string(v.bytes)
		case 4:
			block.Metadata.ProviderID = string(v.bytes)
		case 5:
			block.Metadata.SourceType = string(v.bytes)
		case 6:
			block.Metadata.SpatialContext.SiteID = string(v.bytes)
		case 7:
			block.Metadata.SpatialContext.Support = string(v.bytes)
		case 8:
			block.Metadata.TemporalResolution = string(v.bytes)
		}
		data = data[m:]
	}
	if block.FormatVersion != FormatVersion || block.SchemaVersion != SchemaVersion {
		return Block{}, fmt.Errorf("unsupported protobuf format/schema version %d/%d", block.FormatVersion, block.SchemaVersion)
	}
	if len(records) == 0 || len(records) > MaxBlockRecords {
		return Block{}, fmt.Errorf("protobuf record count must be between 1 and %d", MaxBlockRecords)
	}
	block.Records = make([]Record, 0, len(records))
	for _, raw := range records {
		record, _, _, err := unmarshalProtoRecord(raw)
		if err != nil {
			return Block{}, err
		}
		record.Observation.ProviderID = block.Metadata.ProviderID
		record.Observation.SourceType = block.Metadata.SourceType
		record.Observation.SpatialContext = block.Metadata.SpatialContext
		record.Observation.TemporalResolution = block.Metadata.TemporalResolution
		block.Records = append(block.Records, record)
	}
	if err := validateBlock(block.Metadata, block.Records); err != nil {
		return Block{}, err
	}
	return block, nil
}

type protoValue struct {
	number uint64
	bytes  []byte
}

func marshalProtoRecord(record Record, includeShared bool) []byte {
	id, _ := uuidBytes(record.ID)
	var out []byte
	out = appendVarintField(out, 1, FormatVersion)
	out = appendVarintField(out, 2, SchemaVersion)
	out = appendBytesField(out, 3, id[:])
	out = appendVarintField(out, 4, record.Sequence)
	out = appendStringField(out, 5, record.Observation.Metric)
	if record.Observation.Value != nil {
		out = protowire.AppendTag(out, 6, protowire.Fixed64Type)
		out = protowire.AppendFixed64(out, math.Float64bits(*record.Observation.Value))
	}
	out = appendStringField(out, 7, record.Observation.Unit)
	out = appendStringField(out, 8, record.Observation.Timestamp)
	out = appendStringField(out, 9, record.Observation.QualityStatus)
	if includeShared {
		out = appendStringField(out, 10, record.Observation.ProviderID)
		out = appendStringField(out, 11, record.Observation.SourceType)
		out = appendStringField(out, 12, record.Observation.SpatialContext.SiteID)
		out = appendStringField(out, 13, record.Observation.SpatialContext.Support)
		out = appendStringField(out, 14, record.Observation.TemporalResolution)
	}
	return out
}

func unmarshalProtoRecord(data []byte) (Record, int, int, error) {
	var record Record
	var formatVersion, schemaVersion int
	var id []byte
	var value *float64
	for len(data) > 0 {
		num, typ, n := protowire.ConsumeTag(data)
		if n < 0 {
			return record, 0, 0, protowire.ParseError(n)
		}
		data = data[n:]
		if num == 6 && typ == protowire.Fixed64Type {
			v, m := protowire.ConsumeFixed64(data)
			if m < 0 {
				return record, 0, 0, protowire.ParseError(m)
			}
			f := math.Float64frombits(v)
			value = &f
			data = data[m:]
			continue
		}
		v, m := consumeProtoValue(num, typ, data)
		if m < 0 {
			return record, 0, 0, protowire.ParseError(m)
		}
		switch num {
		case 1:
			formatVersion = int(v.number)
		case 2:
			schemaVersion = int(v.number)
		case 3:
			id = v.bytes
		case 4:
			record.Sequence = v.number
		case 5:
			record.Observation.Metric = string(v.bytes)
		case 7:
			record.Observation.Unit = string(v.bytes)
		case 8:
			record.Observation.Timestamp = string(v.bytes)
		case 9:
			record.Observation.QualityStatus = string(v.bytes)
		case 10:
			record.Observation.ProviderID = string(v.bytes)
		case 11:
			record.Observation.SourceType = string(v.bytes)
		case 12:
			record.Observation.SpatialContext.SiteID = string(v.bytes)
		case 13:
			record.Observation.SpatialContext.Support = string(v.bytes)
		case 14:
			record.Observation.TemporalResolution = string(v.bytes)
		}
		data = data[m:]
	}
	if len(id) != 16 {
		return record, 0, 0, fmt.Errorf("protobuf record has invalid identity length")
	}
	var uuid [16]byte
	copy(uuid[:], id)
	record.ID = formatUUID(uuid)
	record.Observation.Value = value
	return record, formatVersion, schemaVersion, nil
}

func consumeProtoValue(num protowire.Number, typ protowire.Type, data []byte) (protoValue, int) {
	var value protoValue
	switch typ {
	case protowire.VarintType:
		v, n := protowire.ConsumeVarint(data)
		value.number = v
		return value, n
	case protowire.BytesType:
		v, n := protowire.ConsumeBytes(data)
		value.bytes = append([]byte(nil), v...)
		return value, n
	default:
		n := protowire.ConsumeFieldValue(num, typ, data)
		if n < 0 {
			return value, n
		}
		return value, n
	}
}

func appendVarintField(out []byte, number protowire.Number, value uint64) []byte {
	out = protowire.AppendTag(out, number, protowire.VarintType)
	return protowire.AppendVarint(out, value)
}

func appendStringField(out []byte, number protowire.Number, value string) []byte {
	if value == "" {
		return out
	}
	return appendBytesField(out, number, []byte(value))
}

func appendBytesField(out []byte, number protowire.Number, value []byte) []byte {
	out = protowire.AppendTag(out, number, protowire.BytesType)
	return protowire.AppendBytes(out, value)
}
