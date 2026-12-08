package telemetry

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"hash/crc32"
	"math"
	"reflect"
	"strings"
	"testing"

	telemetrypb "compact-telemetry-poc/proto"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
)

func TestColumnarCodecRoundTrip(t *testing.T) {
	records, metadata := testDataset(t, 6)
	records[1].Sequence += 100
	records[2].Observation.Timestamp = "2026-01-01T00:00:00.123456789+07:00"
	records[3].Observation.Timestamp = "2026-01-01T00:00:00.000+00:00"
	records[4].Observation.Metric = "dry_yield"
	records[4].Observation.Unit = "t/ha"
	for _, codec := range []Codec{
		JSONLBlockCodec{}, ColumnarCodec{}, ColumnarCodec{CBOR: true}, ColumnarProtoCodec{},
		PackedColumnarCodec{}, PackedColumnarCodec{Delta: true},
	} {
		t.Run(codec.Name(), func(t *testing.T) {
			data, err := codec.EncodeBlock(metadata, records)
			if err != nil {
				t.Fatal(err)
			}
			block, err := codec.DecodeBlock(data)
			if err != nil {
				t.Fatal(err)
			}
			if block.Metadata != metadata || !reflect.DeepEqual(block.Records, records) {
				t.Fatal("columnar round trip changed observations, identity, or metadata")
			}
			data, err = codec.EncodeRecord(records[0])
			if err != nil {
				t.Fatal(err)
			}
			record, err := codec.DecodeRecord(data)
			if err != nil || !reflect.DeepEqual(record, records[0]) {
				t.Fatalf("single-record round trip changed observation: %v", err)
			}
		})
	}
}

func TestV2CodecsRejectInvalidUTF8(t *testing.T) {
	records, metadata := testDataset(t, 1)
	codecs := []Codec{
		JSONLBlockCodec{}, ColumnarCodec{}, ColumnarCodec{CBOR: true}, ColumnarProtoCodec{},
		PackedColumnarCodec{}, PackedColumnarCodec{Delta: true},
	}
	for _, codec := range codecs {
		t.Run(codec.Name(), func(t *testing.T) {
			invalidRecords := append([]Record(nil), records...)
			invalidRecords[0].Observation.ProviderID = "bad\xff"
			if _, err := codec.EncodeBlock(metadata, invalidRecords); err == nil {
				t.Fatal("invalid UTF-8 in observation was accepted")
			}
			invalidMetadata := metadata
			invalidMetadata.DeviceID = "bad\xff"
			if _, err := codec.EncodeBlock(invalidMetadata, records); err == nil {
				t.Fatal("invalid UTF-8 in metadata was accepted")
			}
		})
	}
	for _, codec := range []Codec{JSONLBlockCodec{}, ColumnarCodec{}} {
		data, err := codec.EncodeBlock(metadata, records)
		if err != nil {
			t.Fatal(err)
		}
		data = bytes.Replace(data, []byte("test-provider"), []byte("test-\xffrovider"), 1)
		if _, err := codec.DecodeBlock(data); err == nil {
			t.Fatalf("%s accepted invalid UTF-8", codec.Name())
		}
	}
}

func TestV2CodecsPreserveNegativeZeroBits(t *testing.T) {
	records, metadata := testDataset(t, 1)
	negativeZero := math.Copysign(0, -1)
	records[0].Observation.Value = &negativeZero
	codecs := []Codec{
		JSONLBlockCodec{}, ColumnarCodec{}, ColumnarCodec{CBOR: true}, ColumnarProtoCodec{},
		PackedColumnarCodec{}, PackedColumnarCodec{Delta: true},
	}
	for _, codec := range codecs {
		t.Run(codec.Name(), func(t *testing.T) {
			data, err := codec.EncodeBlock(metadata, records)
			if err != nil {
				t.Fatal(err)
			}
			block, err := codec.DecodeBlock(data)
			if err != nil {
				t.Fatal(err)
			}
			value := block.Records[0].Observation.Value
			if value == nil || math.Float64bits(*value) != math.Float64bits(negativeZero) {
				t.Fatal("negative-zero bit pattern was not preserved")
			}
		})
	}
}

func TestPackedColumnarExtremeSequencesAndSchemaRejection(t *testing.T) {
	records, metadata := testDataset(t, 2)
	records[0].Sequence = math.MaxUint64
	records[1].Sequence = 1
	records[2].Sequence = math.MaxUint64 - 2
	records[3].Observation.Timestamp = "2026-01-01T00:00:00.000+00:00"
	for _, codec := range []PackedColumnarCodec{{}, {Delta: true}} {
		t.Run(codec.Name(), func(t *testing.T) {
			data, err := codec.EncodeBlock(metadata, records)
			if err != nil {
				t.Fatal(err)
			}
			block, err := codec.DecodeBlock(data)
			if err != nil || !reflect.DeepEqual(block.Records, records) {
				t.Fatalf("extreme sequence or exact timestamp changed: %v", err)
			}
			corrupt := append([]byte(nil), data...)
			corrupt[len(corrupt)-5] ^= 1
			if _, err := codec.DecodeBlock(corrupt); err == nil {
				t.Fatal("corrupt payload was accepted")
			}
			changed := append([]byte(nil), data...)
			index := bytes.Index(changed, []byte(columnarSchemaID))
			if index < 0 {
				t.Fatal("schema ID missing from packed block")
			}
			changed[index] ^= 1
			binary.LittleEndian.PutUint32(changed[len(changed)-4:], crc32.ChecksumIEEE(changed[:len(changed)-4]))
			if _, err := codec.DecodeBlock(changed); err == nil || !strings.Contains(err.Error(), "schema") {
				t.Fatalf("unknown schema was not explicitly rejected: %v", err)
			}
		})
	}
}

func TestV2CodecsRejectUnknownSchema(t *testing.T) {
	records, metadata := testDataset(t, 2)
	codecs := []Codec{
		JSONLBlockCodec{}, ColumnarCodec{}, ColumnarCodec{CBOR: true}, ColumnarProtoCodec{},
		PackedColumnarCodec{}, PackedColumnarCodec{Delta: true},
	}
	for _, codec := range codecs {
		t.Run(codec.Name(), func(t *testing.T) {
			data, err := codec.EncodeBlock(metadata, records)
			if err != nil {
				t.Fatal(err)
			}
			index := bytes.Index(data, []byte(columnarSchemaID))
			if index < 0 {
				t.Fatal("schema ID missing from block")
			}
			data[index] ^= 1
			if _, ok := codec.(PackedColumnarCodec); ok {
				binary.LittleEndian.PutUint32(data[len(data)-4:], crc32.ChecksumIEEE(data[:len(data)-4]))
			}
			if _, err := codec.DecodeBlock(data); err == nil || !strings.Contains(err.Error(), "schema") {
				t.Fatalf("unknown schema was not explicitly rejected: %v", err)
			}
		})
	}
}

func TestColumnarProtobufGeneratedInteroperability(t *testing.T) {
	records, metadata := testDataset(t, 6)
	records[1].Sequence += 100
	records[2].Observation.Timestamp = "2026-01-01T00:00:00.123456789+07:00"
	codec := ColumnarProtoCodec{}
	data, err := codec.EncodeBlock(metadata, records)
	if err != nil {
		t.Fatal(err)
	}
	var message telemetrypb.ColumnarBlock
	if err := proto.Unmarshal(data, &message); err != nil {
		t.Fatal(err)
	}
	if len(message.Values) != len(records) || message.Values[0].Value == nil ||
		*message.Values[0].Value != 0 || message.Values[1].Value != nil {
		t.Fatal("generated message did not preserve valid zero and null")
	}
	data, err = proto.Marshal(&message)
	if err != nil {
		t.Fatal(err)
	}
	block, err := codec.DecodeBlock(data)
	if err != nil || block.Metadata != metadata || !reflect.DeepEqual(block.Records, records) {
		t.Fatalf("generated protobuf changed block: %v", err)
	}
	data = protowire.AppendTag(data, 100, protowire.VarintType)
	data = protowire.AppendVarint(data, 1)
	if _, err := codec.DecodeBlock(data); err == nil {
		t.Fatal("unknown protobuf field was silently accepted")
	}
	message.SchemaId = "unknown"
	data, err = proto.Marshal(&message)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := codec.DecodeBlock(data); err == nil {
		t.Fatal("unknown protobuf schema was accepted")
	}
}

func TestColumnarRejectsIncompatibleSchemasAndColumns(t *testing.T) {
	records, metadata := testDataset(t, 2)
	for _, codec := range []ColumnarCodec{{}, {CBOR: true}} {
		t.Run(codec.Name(), func(t *testing.T) {
			data, err := codec.EncodeBlock(metadata, records)
			if err != nil {
				t.Fatal(err)
			}
			var wire columnarBlock
			if codec.CBOR {
				err = strictCBOR.Unmarshal(data, &wire)
			} else {
				err = json.Unmarshal(data, &wire)
			}
			if err != nil {
				t.Fatal(err)
			}
			cases := []struct {
				name   string
				mutate func(*columnarBlock)
			}{
				{"unknown schema", func(w *columnarBlock) { w.SchemaID = "unknown" }},
				{"unsupported version", func(w *columnarBlock) { w.FormatVersion++ }},
				{"reordered metrics", func(w *columnarBlock) { w.Metrics[0], w.Metrics[1] = w.Metrics[1], w.Metrics[0] }},
				{"changed unit", func(w *columnarBlock) { w.Metrics[0].Unit = "mm" }},
				{"unknown metric index", func(w *columnarBlock) { w.MetricIndexes[0] = 255 }},
				{"missing values", func(w *columnarBlock) { w.Values = nil }},
			}
			for _, tc := range cases {
				t.Run(tc.name, func(t *testing.T) {
					var changed columnarBlock
					if codec.CBOR {
						err = strictCBOR.Unmarshal(data, &changed)
					} else {
						err = json.Unmarshal(data, &changed)
					}
					if err != nil {
						t.Fatal(err)
					}
					tc.mutate(&changed)
					var payload []byte
					if codec.CBOR {
						payload, err = canonicalCBOR.Marshal(changed)
					} else {
						payload, err = json.Marshal(changed)
					}
					if err != nil {
						t.Fatal(err)
					}
					if _, err := codec.DecodeBlock(payload); err == nil {
						t.Fatalf("accepted %s", tc.name)
					}
				})
			}
		})
	}
}

func TestColumnarJSONRejectsMissingAndUnknownFields(t *testing.T) {
	records, metadata := testDataset(t, 1)
	codec := ColumnarCodec{}
	data, err := codec.EncodeBlock(metadata, records)
	if err != nil {
		t.Fatal(err)
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(data, &object); err != nil {
		t.Fatal(err)
	}
	delete(object, "values")
	data, err = json.Marshal(object)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := codec.DecodeBlock(data); err == nil || !strings.Contains(err.Error(), "values") {
		t.Fatalf("missing required column was not rejected: %v", err)
	}
	object["values"] = json.RawMessage(`[]`)
	object["unknown"] = json.RawMessage(`true`)
	data, err = json.Marshal(object)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := codec.DecodeBlock(data); err == nil || !strings.Contains(err.Error(), "unknown field") {
		t.Fatalf("unknown field was not rejected: %v", err)
	}
}
