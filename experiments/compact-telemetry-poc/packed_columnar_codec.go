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

type PackedColumnarCodec struct {
	Delta bool
}

func (c PackedColumnarCodec) Name() string {
	if c.Delta {
		return "v2-columnar-delta"
	}
	return "v2-columnar-fixed"
}

func (c PackedColumnarCodec) EncodeRecord(record Record) ([]byte, error) {
	return c.EncodeBlock(metadataFor("record-device", record.Observation), []Record{record})
}

func (c PackedColumnarCodec) DecodeRecord(data []byte) (Record, error) {
	block, err := c.DecodeBlock(data)
	if err != nil {
		return Record{}, err
	}
	if len(block.Records) != 1 {
		return Record{}, fmt.Errorf("packed columnar record must contain exactly one observation")
	}
	return block.Records[0], nil
}

func (c PackedColumnarCodec) EncodeBlock(metadata Metadata, records []Record) ([]byte, error) {
	wire, err := makeColumnarBlock(metadata, records)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if c.Delta {
		buf.WriteString("CLD2")
	} else {
		buf.WriteString("CLF2")
	}
	_ = binary.Write(&buf, binary.LittleEndian, uint16(len(records)))
	for _, field := range []string{
		wire.SchemaID, metadata.DeviceID, metadata.ProviderID, metadata.SourceType,
		metadata.SpatialContext.SiteID, metadata.SpatialContext.Support, metadata.TemporalResolution,
	} {
		if err := writeString16(&buf, field); err != nil {
			return nil, err
		}
	}
	buf.WriteByte(byte(len(wire.Metrics)))
	for _, metric := range wire.Metrics {
		if err := writeString16(&buf, metric.Metric); err != nil {
			return nil, err
		}
		if err := writeString16(&buf, metric.Unit); err != nil {
			return nil, err
		}
	}
	for _, id := range wire.IDs {
		if err := writeString16(&buf, id); err != nil {
			return nil, err
		}
	}
	var previousSequence uint64
	for _, sequence := range wire.Sequences {
		if c.Delta {
			writeSequenceDelta(&buf, previousSequence, sequence)
		} else {
			_ = binary.Write(&buf, binary.LittleEndian, sequence)
		}
		previousSequence = sequence
	}
	buf.Write(wire.MetricIndexes)
	var previousSeconds int64
	for _, timestamp := range wire.Timestamps {
		if c.Delta {
			previousSeconds, err = writeTimestampDelta(&buf, previousSeconds, timestamp)
		} else {
			err = writeString16(&buf, timestamp)
		}
		if err != nil {
			return nil, err
		}
	}
	if c.Delta {
		for i := 0; i < len(wire.Qualities); i += 4 {
			var packed byte
			for j := 0; j < 4 && i+j < len(wire.Qualities); j++ {
				packed |= qualityToID[wire.Qualities[i+j]] << (2 * j)
			}
			buf.WriteByte(packed)
		}
	} else {
		for _, quality := range wire.Qualities {
			buf.WriteByte(qualityToID[quality])
		}
	}
	for _, value := range wire.Values {
		var bits uint64
		if value != nil {
			bits = math.Float64bits(*value)
		}
		_ = binary.Write(&buf, binary.LittleEndian, bits)
	}
	if buf.Len()+4 > MaxPayloadBytes {
		return nil, fmt.Errorf("packed columnar block exceeds maximum payload")
	}
	_ = binary.Write(&buf, binary.LittleEndian, crc32.ChecksumIEEE(buf.Bytes()))
	return buf.Bytes(), nil
}

func (c PackedColumnarCodec) DecodeBlock(data []byte) (Block, error) {
	if len(data) < 10 || len(data) > MaxPayloadBytes {
		return Block{}, fmt.Errorf("packed columnar length outside supported bounds")
	}
	magic := "CLF2"
	if c.Delta {
		magic = "CLD2"
	}
	if string(data[:4]) != magic {
		return Block{}, fmt.Errorf("unsupported packed columnar format")
	}
	if crc32.ChecksumIEEE(data[:len(data)-4]) != binary.LittleEndian.Uint32(data[len(data)-4:]) {
		return Block{}, fmt.Errorf("packed columnar checksum mismatch")
	}
	reader := bytes.NewReader(data[4 : len(data)-4])
	var count uint16
	if err := binary.Read(reader, binary.LittleEndian, &count); err != nil {
		return Block{}, fmt.Errorf("read packed columnar count: %w", err)
	}
	if count == 0 || count > MaxBlockRecords {
		return Block{}, fmt.Errorf("packed columnar count outside supported bounds")
	}
	fields := make([]string, 7)
	for i := range fields {
		value, err := readString16(reader)
		if err != nil {
			return Block{}, err
		}
		fields[i] = value
	}
	wire := columnarBlock{
		FormatVersion: columnarVersion, SchemaID: fields[0], SchemaVersion: 1,
		Metadata: Metadata{DeviceID: fields[1], ProviderID: fields[2], SourceType: fields[3],
			SpatialContext: SpatialContext{SiteID: fields[4], Support: fields[5]}, TemporalResolution: fields[6]},
	}
	metricCount, err := reader.ReadByte()
	if err != nil {
		return Block{}, fmt.Errorf("read packed columnar dictionary count: %w", err)
	}
	if int(metricCount) != len(columnarMetrics) {
		return Block{}, fmt.Errorf("packed columnar dictionary count mismatch")
	}
	for i := 0; i < int(metricCount); i++ {
		metric, err := readString16(reader)
		if err != nil {
			return Block{}, err
		}
		unit, err := readString16(reader)
		if err != nil {
			return Block{}, err
		}
		wire.Metrics = append(wire.Metrics, columnarMetric{Metric: metric, Unit: unit})
	}
	for i := 0; i < int(count); i++ {
		id, err := readString16(reader)
		if err != nil {
			return Block{}, err
		}
		wire.IDs = append(wire.IDs, id)
	}
	var previousSequence uint64
	for i := 0; i < int(count); i++ {
		var sequence uint64
		if c.Delta {
			sequence, err = readSequenceDelta(reader, previousSequence)
		} else {
			err = binary.Read(reader, binary.LittleEndian, &sequence)
		}
		if err != nil {
			return Block{}, fmt.Errorf("read packed sequence %d: %w", i, err)
		}
		wire.Sequences = append(wire.Sequences, sequence)
		previousSequence = sequence
	}
	wire.MetricIndexes = make([]uint8, int(count))
	if _, err := io.ReadFull(reader, wire.MetricIndexes); err != nil {
		return Block{}, fmt.Errorf("read packed metric indexes: %w", err)
	}
	var previousSeconds int64
	for i := 0; i < int(count); i++ {
		var timestamp string
		if c.Delta {
			timestamp, previousSeconds, err = readTimestampDelta(reader, previousSeconds)
		} else {
			timestamp, err = readString16(reader)
		}
		if err != nil {
			return Block{}, fmt.Errorf("read packed timestamp %d: %w", i, err)
		}
		wire.Timestamps = append(wire.Timestamps, timestamp)
	}
	for i := 0; i < int(count); {
		packed, err := reader.ReadByte()
		if err != nil {
			return Block{}, fmt.Errorf("read packed quality: %w", err)
		}
		qualityCount := 1
		if c.Delta {
			qualityCount = 4
		}
		for j := 0; j < qualityCount && i < int(count); j++ {
			id := packed
			if c.Delta {
				id = (packed >> (2 * j)) & 3
			}
			quality, ok := idToQuality[id]
			if !ok {
				return Block{}, fmt.Errorf("unknown packed quality %d", id)
			}
			wire.Qualities = append(wire.Qualities, quality)
			i++
		}
		if c.Delta && i == int(count) && count%4 != 0 && packed>>(2*(count%4)) != 0 {
			return Block{}, fmt.Errorf("nonzero unused packed quality bits")
		}
	}
	for i, quality := range wire.Qualities {
		var bits uint64
		if err := binary.Read(reader, binary.LittleEndian, &bits); err != nil {
			return Block{}, fmt.Errorf("read packed value %d: %w", i, err)
		}
		if quality == "valid" {
			value := math.Float64frombits(bits)
			wire.Values = append(wire.Values, &value)
		} else {
			if bits != 0 {
				return Block{}, fmt.Errorf("nonzero packed null value")
			}
			wire.Values = append(wire.Values, nil)
		}
	}
	if reader.Len() != 0 {
		return Block{}, fmt.Errorf("packed columnar block has trailing bytes")
	}
	return columnarToBlock(wire)
}

func writeSequenceDelta(buf *bytes.Buffer, previous, current uint64) {
	var delta int64
	if current >= previous && current-previous <= math.MaxInt64 {
		delta = int64(current - previous)
	} else if current < previous && previous-current <= math.MaxInt64 {
		delta = -int64(previous - current)
	} else {
		buf.WriteByte(1)
		_ = binary.Write(buf, binary.LittleEndian, current)
		return
	}
	buf.WriteByte(0)
	var raw [binary.MaxVarintLen64]byte
	n := binary.PutVarint(raw[:], delta)
	buf.Write(raw[:n])
}

func readSequenceDelta(reader *bytes.Reader, previous uint64) (uint64, error) {
	kind, err := reader.ReadByte()
	if err != nil {
		return 0, err
	}
	switch kind {
	case 0:
		delta, err := binary.ReadVarint(reader)
		if err != nil {
			return 0, err
		}
		if delta >= 0 {
			if uint64(delta) > math.MaxUint64-previous {
				return 0, fmt.Errorf("sequence delta overflows")
			}
			return previous + uint64(delta), nil
		}
		magnitude := uint64(-(delta + 1)) + 1
		if magnitude > previous {
			return 0, fmt.Errorf("sequence delta underflows")
		}
		return previous - magnitude, nil
	case 1:
		var sequence uint64
		err := binary.Read(reader, binary.LittleEndian, &sequence)
		return sequence, err
	default:
		return 0, fmt.Errorf("unknown sequence delta kind %d", kind)
	}
}

func writeTimestampDelta(buf *bytes.Buffer, previous int64, timestamp string) (int64, error) {
	parsed, err := time.Parse(time.RFC3339Nano, timestamp)
	if err != nil {
		return previous, err
	}
	_, offset := parsed.Zone()
	if parsed.Format(time.RFC3339Nano) != timestamp || offset%60 != 0 || offset < -840*60 || offset > 840*60 {
		buf.WriteByte(1)
		return parsed.Unix(), writeString16(buf, timestamp)
	}
	buf.WriteByte(0)
	var raw [binary.MaxVarintLen64]byte
	n := binary.PutVarint(raw[:], parsed.Unix()-previous)
	buf.Write(raw[:n])
	_ = binary.Write(buf, binary.LittleEndian, uint32(parsed.Nanosecond()))
	_ = binary.Write(buf, binary.LittleEndian, int16(offset/60))
	return parsed.Unix(), nil
}

func readTimestampDelta(reader *bytes.Reader, previous int64) (string, int64, error) {
	kind, err := reader.ReadByte()
	if err != nil {
		return "", previous, err
	}
	if kind == 1 {
		text, err := readString16(reader)
		if err != nil {
			return "", previous, err
		}
		parsed, err := time.Parse(time.RFC3339Nano, text)
		if err != nil {
			return "", previous, err
		}
		return text, parsed.Unix(), nil
	}
	if kind != 0 {
		return "", previous, fmt.Errorf("unknown timestamp delta kind %d", kind)
	}
	delta, err := binary.ReadVarint(reader)
	if err != nil {
		return "", previous, err
	}
	if (delta > 0 && previous > math.MaxInt64-delta) || (delta < 0 && previous < math.MinInt64-delta) {
		return "", previous, fmt.Errorf("timestamp delta overflows")
	}
	var nanos uint32
	var offset int16
	if err := binary.Read(reader, binary.LittleEndian, &nanos); err != nil {
		return "", previous, err
	}
	if err := binary.Read(reader, binary.LittleEndian, &offset); err != nil {
		return "", previous, err
	}
	if nanos >= 1e9 || offset < -840 || offset > 840 {
		return "", previous, fmt.Errorf("invalid timestamp nanoseconds or offset")
	}
	seconds := previous + delta
	parsed := time.Unix(seconds, int64(nanos)).In(time.FixedZone("", int(offset)*60))
	text := parsed.Format(time.RFC3339Nano)
	if _, err := time.Parse(time.RFC3339Nano, text); err != nil {
		return "", previous, fmt.Errorf("invalid decoded timestamp: %w", err)
	}
	return text, seconds, nil
}
