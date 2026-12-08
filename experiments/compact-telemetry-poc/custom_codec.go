package telemetry

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"io"
	"math"
	"time"
)

var metricToID = map[string]byte{
	"soil_water_content":             1,
	"irrigation_depth":               2,
	"evapotranspiration":             3,
	"transpiration_deficit_fraction": 4,
	"biomass":                        5,
}

var idToMetric = map[byte]string{
	1: "soil_water_content",
	2: "irrigation_depth",
	3: "evapotranspiration",
	4: "transpiration_deficit_fraction",
	5: "biomass",
}

var qualityToID = map[string]byte{"valid": 0, "missing": 1, "invalid": 2, "unsupported": 3}
var idToQuality = map[byte]string{0: "valid", 1: "missing", 2: "invalid", 3: "unsupported"}

type CustomCodec struct{}

func (CustomCodec) Name() string { return "custom-packed" }

func (c CustomCodec) EncodeRecord(record Record) ([]byte, error) {
	metadata := metadataFor("record-device", record.Observation)
	return c.EncodeBlock(metadata, []Record{record})
}

func (c CustomCodec) DecodeRecord(data []byte) (Record, error) {
	block, err := c.DecodeBlock(data)
	if err != nil {
		return Record{}, err
	}
	if len(block.Records) != 1 {
		return Record{}, fmt.Errorf("custom individual record must contain exactly one record")
	}
	return block.Records[0], nil
}

func (CustomCodec) EncodeBlock(metadata Metadata, records []Record) ([]byte, error) {
	if err := validateBlock(metadata, records); err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	buf.WriteString("CTB1")
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0))
	buf.WriteByte(byte(FormatVersion))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(SchemaVersion))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(len(records)))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1))
	for _, field := range []string{
		metadata.DeviceID, metadata.ProviderID, metadata.SourceType,
		metadata.SpatialContext.SiteID, metadata.SpatialContext.Support, metadata.TemporalResolution,
	} {
		if err := writeString16(&buf, field); err != nil {
			return nil, err
		}
	}
	buf.WriteByte(byte(len(metricDefinitions)))
	for _, definition := range metricDefinitions {
		if err := writeString8(&buf, definition.Metric); err != nil {
			return nil, err
		}
		if err := writeString8(&buf, definition.Unit); err != nil {
			return nil, err
		}
	}
	for _, record := range records {
		id, err := uuidBytes(record.ID)
		if err != nil {
			return nil, err
		}
		buf.Write(id[:])
		_ = binary.Write(&buf, binary.LittleEndian, record.Sequence)
		timestamp, err := time.Parse(time.RFC3339Nano, record.Observation.Timestamp)
		if err != nil {
			return nil, err
		}
		_, offsetSeconds := timestamp.Zone()
		if offsetSeconds%60 != 0 || offsetSeconds < -14*60*60 || offsetSeconds > 14*60*60 {
			return nil, fmt.Errorf("timestamp offset is outside supported minute range")
		}
		_ = binary.Write(&buf, binary.LittleEndian, timestamp.Unix())
		_ = binary.Write(&buf, binary.LittleEndian, uint32(timestamp.Nanosecond()))
		_ = binary.Write(&buf, binary.LittleEndian, int16(offsetSeconds/60))
		metricID, ok := metricToID[record.Observation.Metric]
		if !ok {
			return nil, fmt.Errorf("metric %q absent from custom dictionary", record.Observation.Metric)
		}
		buf.WriteByte(metricID)
		qualityID, ok := qualityToID[record.Observation.QualityStatus]
		if !ok {
			return nil, fmt.Errorf("unknown quality status %q", record.Observation.QualityStatus)
		}
		buf.WriteByte(qualityID)
		if record.Observation.Value == nil {
			buf.WriteByte(0)
		} else {
			buf.WriteByte(1)
			_ = binary.Write(&buf, binary.LittleEndian, math.Float64bits(*record.Observation.Value))
		}
	}
	body := buf.Bytes()
	totalLen := len(body) + 4
	if totalLen > MaxPayloadBytes {
		return nil, fmt.Errorf("custom block exceeds maximum payload")
	}
	binary.LittleEndian.PutUint32(body[4:8], uint32(totalLen))
	checksum := crc32.ChecksumIEEE(body)
	_ = binary.Write(&buf, binary.LittleEndian, checksum)
	return buf.Bytes(), nil
}

func (CustomCodec) DecodeBlock(data []byte) (Block, error) {
	if len(data) < 21 || len(data) > MaxPayloadBytes {
		return Block{}, fmt.Errorf("custom block length outside supported bounds")
	}
	if string(data[:4]) != "CTB1" {
		return Block{}, fmt.Errorf("invalid custom block magic")
	}
	if int(binary.LittleEndian.Uint32(data[4:8])) != len(data) {
		return Block{}, fmt.Errorf("custom block length frame mismatch")
	}
	if data[8] != FormatVersion {
		return Block{}, fmt.Errorf("unsupported custom format version %d", data[8])
	}
	if binary.LittleEndian.Uint16(data[9:11]) != SchemaVersion {
		return Block{}, fmt.Errorf("unsupported custom schema version %d", binary.LittleEndian.Uint16(data[9:11]))
	}
	wantCRC := binary.LittleEndian.Uint32(data[len(data)-4:])
	if gotCRC := crc32.ChecksumIEEE(data[:len(data)-4]); gotCRC != wantCRC {
		return Block{}, fmt.Errorf("custom block CRC mismatch")
	}
	recordCount := int(binary.LittleEndian.Uint16(data[11:13]))
	if recordCount < 1 || recordCount > MaxBlockRecords {
		return Block{}, fmt.Errorf("custom record count outside supported bounds")
	}
	dictionaryID := binary.LittleEndian.Uint16(data[13:15])
	if dictionaryID != 1 {
		return Block{}, fmt.Errorf("unsupported custom dictionary ID %d", dictionaryID)
	}
	reader := bytes.NewReader(data[15 : len(data)-4])
	fields := make([]string, 6)
	for i := range fields {
		field, err := readString16(reader)
		if err != nil {
			return Block{}, err
		}
		fields[i] = field
	}
	dictionaryCount, err := reader.ReadByte()
	if err != nil {
		return Block{}, fmt.Errorf("read custom dictionary: %w", err)
	}
	if int(dictionaryCount) != len(metricDefinitions) {
		return Block{}, fmt.Errorf("custom dictionary entry count mismatch")
	}
	for _, definition := range metricDefinitions {
		metric, err := readString8(reader)
		if err != nil {
			return Block{}, err
		}
		unit, err := readString8(reader)
		if err != nil {
			return Block{}, err
		}
		if metric != definition.Metric || unit != definition.Unit {
			return Block{}, fmt.Errorf("unsupported custom metric dictionary")
		}
	}
	block := Block{
		FormatVersion: int(data[8]),
		SchemaVersion: int(binary.LittleEndian.Uint16(data[9:11])),
		Metadata: Metadata{
			DeviceID: fields[0], ProviderID: fields[1], SourceType: fields[2],
			SpatialContext:     SpatialContext{SiteID: fields[3], Support: fields[4]},
			TemporalResolution: fields[5],
		},
		Records: make([]Record, 0, recordCount),
	}
	for i := 0; i < recordCount; i++ {
		var id [16]byte
		if _, err := io.ReadFull(reader, id[:]); err != nil {
			return Block{}, fmt.Errorf("read custom record identity: %w", err)
		}
		var sequence uint64
		var seconds int64
		var nanos uint32
		var offsetMinutes int16
		for _, value := range []any{&sequence, &seconds, &nanos, &offsetMinutes} {
			if err := binary.Read(reader, binary.LittleEndian, value); err != nil {
				return Block{}, fmt.Errorf("read custom record fields: %w", err)
			}
		}
		metricID, err := reader.ReadByte()
		if err != nil {
			return Block{}, fmt.Errorf("read custom metric: %w", err)
		}
		qualityID, err := reader.ReadByte()
		if err != nil {
			return Block{}, fmt.Errorf("read custom quality: %w", err)
		}
		valueFlag, err := reader.ReadByte()
		if err != nil {
			return Block{}, fmt.Errorf("read custom null flag: %w", err)
		}
		metric, metricOK := idToMetric[metricID]
		quality, qualityOK := idToQuality[qualityID]
		if !metricOK || !qualityOK || valueFlag > 1 {
			return Block{}, fmt.Errorf("custom record contains unsupported dictionary or quality flag")
		}
		var value *float64
		if valueFlag == 1 {
			var numeric float64
			if err := binary.Read(reader, binary.LittleEndian, &numeric); err != nil {
				return Block{}, fmt.Errorf("read custom float64: %w", err)
			}
			value = &numeric
		}
		if nanos >= 1e9 || offsetMinutes < -14*60 || offsetMinutes > 14*60 {
			return Block{}, fmt.Errorf("custom timestamp fields outside supported range")
		}
		location := time.FixedZone("", int(offsetMinutes)*60)
		timestamp := time.Unix(seconds, int64(nanos)).In(location).Format(time.RFC3339Nano)
		observation := Observation{
			Metric: metric, Value: value, Unit: metricUnits[metric], Timestamp: timestamp,
			ProviderID: block.Metadata.ProviderID, SourceType: block.Metadata.SourceType,
			QualityStatus: quality, SpatialContext: block.Metadata.SpatialContext,
			TemporalResolution: block.Metadata.TemporalResolution,
		}
		record := Record{ID: formatUUID(id), Sequence: sequence, Observation: observation}
		if err := record.Validate(); err != nil {
			return Block{}, fmt.Errorf("custom record %d: %w", i, err)
		}
		block.Records = append(block.Records, record)
	}
	if reader.Len() != 0 {
		return Block{}, fmt.Errorf("custom block has trailing bytes")
	}
	if err := validateBlock(block.Metadata, block.Records); err != nil {
		return Block{}, err
	}
	return block, nil
}

func writeString16(buf *bytes.Buffer, value string) error {
	if len(value) > math.MaxUint16 {
		return fmt.Errorf("metadata field exceeds uint16 length")
	}
	_ = binary.Write(buf, binary.LittleEndian, uint16(len(value)))
	_, _ = buf.WriteString(value)
	return nil
}

func writeString8(buf *bytes.Buffer, value string) error {
	if len(value) > math.MaxUint8 {
		return fmt.Errorf("dictionary entry exceeds uint8 length")
	}
	buf.WriteByte(byte(len(value)))
	_, _ = buf.WriteString(value)
	return nil
}

func readString16(reader *bytes.Reader) (string, error) {
	var size uint16
	if err := binary.Read(reader, binary.LittleEndian, &size); err != nil {
		return "", fmt.Errorf("read metadata length: %w", err)
	}
	if int(size) > reader.Len() {
		return "", fmt.Errorf("metadata length exceeds remaining block")
	}
	data := make([]byte, size)
	_, _ = io.ReadFull(reader, data)
	return string(data), nil
}

func readString8(reader *bytes.Reader) (string, error) {
	size, err := reader.ReadByte()
	if err != nil {
		return "", fmt.Errorf("read dictionary string length: %w", err)
	}
	if int(size) > reader.Len() {
		return "", fmt.Errorf("dictionary length exceeds remaining block")
	}
	data := make([]byte, size)
	_, _ = io.ReadFull(reader, data)
	return string(data), nil
}
