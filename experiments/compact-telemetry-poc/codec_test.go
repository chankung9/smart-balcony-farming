package telemetry

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"hash/crc32"
	"strings"
	"testing"
	"time"

	"github.com/fxamacker/cbor/v2"
	"google.golang.org/protobuf/encoding/protowire"
)

func testDataset(t *testing.T, instants int) ([]Record, Metadata) {
	t.Helper()
	config := DatasetConfig{
		Name: "test", Seed: 42, Start: time.Date(2026, 1, 1, 0, 0, 0, 0, time.FixedZone("UTC+7", 7*60*60)),
		Duration: time.Duration(instants) * time.Minute, Interval: time.Minute,
		ProviderID: "test-provider", DeviceID: "test-device", SiteID: "test-site", Support: "test-support",
	}
	generator, err := NewDatasetGenerator(config)
	if err != nil {
		t.Fatal(err)
	}
	var records []Record
	for {
		record, ok, err := generator.Next()
		if err != nil {
			t.Fatal(err)
		}
		if !ok {
			break
		}
		records = append(records, record)
	}
	if len(records) == 0 {
		t.Fatal("fixture is empty")
	}
	return records, metadataFor(config.DeviceID, records[0].Observation)
}

func TestCodecRecordAndBlockRoundTrips(t *testing.T) {
	records, metadata := testDataset(t, 3)
	codecs := []Codec{JSONCodec{}, CBORCodec{}, ProtoCodec{}, CustomCodec{}}
	for _, codec := range codecs {
		t.Run(codec.Name(), func(t *testing.T) {
			for _, record := range records {
				raw, err := codec.EncodeRecord(record)
				if err != nil {
					t.Fatal(err)
				}
				got, err := codec.DecodeRecord(raw)
				if err != nil {
					t.Fatal(err)
				}
				if !recordsEqual(record, got) {
					t.Fatalf("record round trip differs: %#v != %#v", record, got)
				}
			}
			raw, err := codec.EncodeBlock(metadata, records)
			if err != nil {
				t.Fatal(err)
			}
			block, err := codec.DecodeBlock(raw)
			if err != nil {
				t.Fatal(err)
			}
			if block.Metadata != metadata || len(block.Records) != len(records) {
				t.Fatalf("block metadata or count changed: %+v", block)
			}
			for i := range records {
				if !recordsEqual(records[i], block.Records[i]) {
					t.Fatalf("block round trip differs at %d", i)
				}
			}
		})
	}
}

func TestDeterministicDatasetAndQualityStates(t *testing.T) {
	config := DatasetConfig{
		Name: "repeatable", Seed: 71, Start: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		Duration: 24 * time.Hour, Interval: time.Hour,
		ProviderID: "synthetic", DeviceID: "device", SiteID: "site", Support: "container",
	}
	var manifests []DatasetManifest
	for i := 0; i < 2; i++ {
		generator, err := NewDatasetGenerator(config)
		if err != nil {
			t.Fatal(err)
		}
		for {
			_, ok, err := generator.Next()
			if err != nil {
				t.Fatal(err)
			}
			if !ok {
				break
			}
		}
		manifests = append(manifests, generator.Manifest())
	}
	if manifests[0].CanonicalSHA256 != manifests[1].CanonicalSHA256 {
		t.Fatal("fixed-seed canonical checksum did not reproduce")
	}
	first, _ := testDataset(t, 1)
	changedConfig := DatasetConfig{
		Name: "different-case", Seed: 42, Start: time.Date(2026, 1, 1, 0, 0, 0, 0, time.FixedZone("UTC+7", 7*60*60)),
		Duration: time.Minute, Interval: time.Minute,
		ProviderID: "test-provider", DeviceID: "test-device", SiteID: "test-site", Support: "test-support",
	}
	changedGenerator, err := NewDatasetGenerator(changedConfig)
	if err != nil {
		t.Fatal(err)
	}
	changed, _, err := changedGenerator.Next()
	if err != nil {
		t.Fatal(err)
	}
	if first[0].ID == changed.ID {
		t.Fatal("different dataset cases reused a logical record identity")
	}
	for _, quality := range []string{"valid", "missing", "invalid", "unsupported"} {
		if manifests[0].QualityCounts[quality] == 0 {
			t.Fatalf("quality state %q absent", quality)
		}
	}
	records, _ := testDataset(t, 1)
	var validZero, unavailable bool
	for _, record := range records {
		if record.Observation.QualityStatus == "valid" && record.Observation.Value != nil && *record.Observation.Value == 0 {
			validZero = true
		}
		if record.Observation.QualityStatus != "valid" && record.Observation.Value == nil {
			unavailable = true
		}
	}
	if !validZero || !unavailable {
		t.Fatal("valid zero and null unavailable values were not both generated")
	}
}

func TestCodecRejectsMalformedAndUnsupportedData(t *testing.T) {
	records, metadata := testDataset(t, 1)
	encoded, err := (JSONCodec{}).EncodeRecord(records[0])
	if err != nil {
		t.Fatal(err)
	}
	if _, err := (JSONCodec{}).DecodeRecord(append(encoded, []byte(" trailing")...)); err == nil {
		t.Fatal("JSON decoder accepted trailing data")
	}
	if _, err := (JSONCodec{}).DecodeRecord(append(encoded[:len(encoded)-1], []byte(`,"unexpected":true}`)...)); err == nil {
		t.Fatal("JSON decoder accepted an unknown field")
	}
	badVersion, err := (JSONCodec{}).EncodeBlock(metadata, records)
	if err != nil {
		t.Fatal(err)
	}
	badVersion = bytes.Replace(badVersion, []byte(`"format_version":1`), []byte(`"format_version":2`), 1)
	if _, err := (JSONCodec{}).DecodeBlock(badVersion); err == nil {
		t.Fatal("JSON block decoder accepted unsupported version")
	}
	packed, err := (CustomCodec{}).EncodeBlock(metadata, records)
	if err != nil {
		t.Fatal(err)
	}
	packed[len(packed)-5] ^= 0x40
	if _, err := (CustomCodec{}).DecodeBlock(packed); err == nil {
		t.Fatal("custom decoder accepted corrupt block")
	}
	packed, err = (CustomCodec{}).EncodeBlock(metadata, records)
	if err != nil {
		t.Fatal(err)
	}
	packed[8] = 9
	if _, err := (CustomCodec{}).DecodeBlock(packed); err == nil {
		t.Fatal("custom decoder accepted unsupported format version")
	}
	if _, err := (ProtoCodec{}).DecodeBlock([]byte{0x0a, 0x80}); err == nil {
		t.Fatal("protobuf decoder accepted truncated wire data")
	}
	if _, err := (CBORCodec{}).DecodeBlock([]byte{0xff}); err == nil {
		t.Fatal("CBOR decoder accepted malformed data")
	}
}

func TestSchemaVersionsAndDictionaryChangesAreExplicit(t *testing.T) {
	records, metadata := testDataset(t, 1)
	cborBlock, err := canonicalCBOR.Marshal(toBlockWire(metadata, records))
	if err != nil {
		t.Fatal(err)
	}
	var cborWire blockWire
	if err := strictCBOR.Unmarshal(cborBlock, &cborWire); err != nil {
		t.Fatal(err)
	}
	cborWire.SchemaVersion = 2
	cborBlock, err = canonicalCBOR.Marshal(cborWire)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := (CBORCodec{}).DecodeBlock(cborBlock); err == nil {
		t.Fatal("CBOR decoder accepted unsupported schema version")
	}
	protoBlock, err := (ProtoCodec{}).EncodeBlock(metadata, records)
	if err != nil {
		t.Fatal(err)
	}
	protoBlock = protowire.AppendTag(protoBlock, 2, protowire.VarintType)
	protoBlock = protowire.AppendVarint(protoBlock, 2)
	if _, err := (ProtoCodec{}).DecodeBlock(protoBlock); err == nil {
		t.Fatal("protobuf decoder accepted unsupported schema version")
	}
	customBlock, err := (CustomCodec{}).EncodeBlock(metadata, records)
	if err != nil {
		t.Fatal(err)
	}
	customBlock[9] = 2
	if _, err := (CustomCodec{}).DecodeBlock(customBlock); err == nil {
		t.Fatal("custom decoder accepted unsupported schema version")
	}
	customBlock, err = (CustomCodec{}).EncodeBlock(metadata, records)
	if err != nil {
		t.Fatal(err)
	}
	customBlock[13] = 2
	binary.LittleEndian.PutUint32(customBlock[len(customBlock)-4:], crc32.ChecksumIEEE(customBlock[:len(customBlock)-4]))
	if _, err := (CustomCodec{}).DecodeBlock(customBlock); err == nil || !strings.Contains(err.Error(), "dictionary ID") {
		t.Fatal("custom decoder accepted an unknown dictionary identifier")
	}
}

func TestSchemaCompatibilityAndUnknownFieldPolicy(t *testing.T) {
	records, metadata := testDataset(t, 1)
	recordBytes, err := (JSONCodec{}).EncodeRecord(records[0])
	if err != nil {
		t.Fatal(err)
	}
	var object map[string]any
	if err := json.Unmarshal(recordBytes, &object); err != nil {
		t.Fatal(err)
	}
	observation := object["observation"].(map[string]any)
	delete(observation, "value")
	removedField, _ := json.Marshal(object)
	if _, err := (JSONCodec{}).DecodeRecord(removedField); err == nil {
		t.Fatal("JSON decoder accepted a removed required value field")
	}
	observation["value"] = 0.0
	observation["metric"] = "future_metric"
	unknownMetric, _ := json.Marshal(object)
	if _, err := (JSONCodec{}).DecodeRecord(unknownMetric); err == nil {
		t.Fatal("JSON decoder reinterpreted an unknown metric")
	}
	observation["metric"] = records[0].Observation.Metric
	observation["future_field"] = "unknown"
	unknownJSON, _ := json.Marshal(object)
	if _, err := (JSONCodec{}).DecodeRecord(unknownJSON); err == nil {
		t.Fatal("JSON decoder silently accepted an unknown observation field")
	}
	cborRecord, err := (CBORCodec{}).EncodeRecord(records[0])
	if err != nil {
		t.Fatal(err)
	}
	var cborFields map[string]any
	if err := cbor.Unmarshal(cborRecord, &cborFields); err != nil {
		t.Fatal(err)
	}
	cborFields["future_field"] = true
	cborRecord, err = canonicalCBOR.Marshal(cborFields)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := (CBORCodec{}).DecodeRecord(cborRecord); err == nil {
		t.Fatal("CBOR decoder silently accepted an unknown field")
	}
	pbRecord, err := (ProtoCodec{}).EncodeRecord(records[0])
	if err != nil {
		t.Fatal(err)
	}
	pbRecord = protowire.AppendTag(pbRecord, 100, protowire.BytesType)
	pbRecord = protowire.AppendBytes(pbRecord, []byte("future field"))
	if _, err := (ProtoCodec{}).DecodeRecord(pbRecord); err != nil {
		t.Fatalf("protobuf decoder did not ignore a well-formed unknown field: %v", err)
	}
	unknownMetricRecord := records[0]
	unknownMetricRecord.Observation.Metric = "future_metric"
	if _, err := (ProtoCodec{}).DecodeRecord(marshalProtoRecord(unknownMetricRecord, true)); err == nil {
		t.Fatal("protobuf decoder reinterpreted an unknown metric")
	}
	invalidRange := records[0]
	tooLarge := 1.1
	invalidRange.Observation.Value = &tooLarge
	if _, err := (JSONCodec{}).EncodeRecord(invalidRange); err == nil {
		t.Fatal("encoder accepted a value outside the logical metric range")
	}
	records[1].Observation.ProviderID = "changed-provider"
	if _, err := (JSONCodec{}).EncodeBlock(metadata, records[:2]); err == nil {
		t.Fatal("group encoder accepted changed shared metadata")
	}
}

func TestCustomNullZeroAndTimestampOffset(t *testing.T) {
	records, metadata := testDataset(t, 1)
	zero := 0.0
	records[0].Observation.Value = &zero
	records[0].Observation.QualityStatus = "valid"
	records[0].Observation.Metric = "soil_water_content"
	records[0].Observation.Unit = "m3/m3"
	records[0].Observation.Timestamp = "2026-01-01T00:00:00.123456789+07:00"
	metadata = metadataFor(metadata.DeviceID, records[0].Observation)
	encoded, err := (CustomCodec{}).EncodeBlock(metadata, records[:1])
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := (CustomCodec{}).DecodeBlock(encoded)
	if err != nil {
		t.Fatal(err)
	}
	if !recordsEqual(records[0], decoded.Records[0]) {
		t.Fatalf("custom decoder lost timestamp offset, nanoseconds, or zero")
	}
	if binary.LittleEndian.Uint32(encoded[4:8]) != uint32(len(encoded)) {
		t.Fatal("custom declared block length differs from actual length")
	}
	nullRecord := records[1]
	nullRecord.Observation.Value = nil
	nullRecord.Observation.QualityStatus = "missing"
	nullRecord.Observation.Metric = "soil_water_content"
	nullRecord.Observation.Unit = "m3/m3"
	nullRecord.Observation.Timestamp = "2026-01-01T00:00:00+07:00"
	metadata = metadataFor(metadata.DeviceID, nullRecord.Observation)
	encoded, err = (CustomCodec{}).EncodeBlock(metadata, []Record{nullRecord})
	if err != nil {
		t.Fatal(err)
	}
	decoded, err = (CustomCodec{}).DecodeBlock(encoded)
	if err != nil {
		t.Fatal(err)
	}
	if decoded.Records[0].Observation.Value != nil || decoded.Records[0].Observation.QualityStatus != "missing" {
		t.Fatal("custom decoder collapsed null into a numeric value")
	}
}

func TestBenchmarkMeasurementsAreFiniteAndRoundTrip(t *testing.T) {
	config := DatasetConfig{
		Name: "small-benchmark", Seed: 1, Start: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		Duration: time.Minute, Interval: time.Minute,
		ProviderID: "synthetic", DeviceID: "device", SiteID: "site", Support: "container",
	}
	for _, form := range BenchmarkForms(2) {
		_, row, err := RunBenchmark(config, form, 1)
		if err != nil {
			t.Fatal(err)
		}
		if err := ValidateBenchmarkCase(row); err != nil {
			t.Fatal(err)
		}
		if _, err := json.Marshal(row); err != nil {
			t.Fatalf("benchmark row %s/%s is not JSON serializable: %v", form.Format, form.Form, err)
		}
	}
}

func recordsEqual(a, b Record) bool {
	if a.ID != b.ID || a.Sequence != b.Sequence || a.Observation.Metric != b.Observation.Metric ||
		a.Observation.Unit != b.Observation.Unit || a.Observation.Timestamp != b.Observation.Timestamp ||
		a.Observation.ProviderID != b.Observation.ProviderID || a.Observation.SourceType != b.Observation.SourceType ||
		a.Observation.QualityStatus != b.Observation.QualityStatus ||
		a.Observation.SpatialContext != b.Observation.SpatialContext ||
		a.Observation.TemporalResolution != b.Observation.TemporalResolution {
		return false
	}
	if a.Observation.Value == nil || b.Observation.Value == nil {
		return a.Observation.Value == nil && b.Observation.Value == nil
	}
	return *a.Observation.Value == *b.Observation.Value
}
