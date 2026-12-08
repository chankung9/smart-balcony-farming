package telemetry

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func v2CompatibilityFixture(t *testing.T) ([]Record, string) {
	t.Helper()
	config := DatasetConfig{
		Name: "v2-compatibility-v1", Seed: 20261207,
		Start:    time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		Duration: 2 * time.Hour, Interval: 5 * time.Minute, Irregular: true,
		ProviderID: "synthetic-v2-a", DeviceID: "synthetic-v2-device",
		SiteID: "synthetic-site", Support: "container",
	}
	generator, err := NewDatasetGenerator(config)
	if err != nil {
		t.Fatal(err)
	}
	hasher := sha256.New()
	var records []Record
	for {
		record, ok, err := generator.Next()
		if err != nil {
			t.Fatal(err)
		}
		if !ok {
			break
		}
		if record.Sequence > 30 {
			record.Sequence += 7
		}
		if len(records) >= 60 {
			record.Observation.ProviderID = "synthetic-v2-b"
		}
		if len(records) == 0 {
			record.Observation.Metric = "dry_yield"
			record.Observation.Unit = "t/ha"
			record.Observation.Timestamp = "2026-01-01T00:00:00.000+00:00"
		}
		if err := record.Validate(); err != nil {
			t.Fatal(err)
		}
		canonical, err := json.Marshal(record)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = hasher.Write(canonical)
		_, _ = hasher.Write([]byte{'\n'})
		records = append(records, record)
	}
	return records, hex.EncodeToString(hasher.Sum(nil))
}

func TestV2FixtureAndCrossCodecRegrouping(t *testing.T) {
	records, checksum := v2CompatibilityFixture(t)
	repeat, repeatedChecksum := v2CompatibilityFixture(t)
	if len(records) != 120 || checksum != repeatedChecksum || !reflect.DeepEqual(records, repeat) {
		t.Fatal("versioned compatibility fixture did not reproduce")
	}
	qualities := make(map[string]bool)
	for _, record := range records {
		qualities[record.Observation.QualityStatus] = true
	}
	for _, quality := range []string{"valid", "missing", "invalid", "unsupported"} {
		if !qualities[quality] {
			t.Fatalf("fixture missing quality %q", quality)
		}
	}
	if records[0].Observation.Value == nil || *records[0].Observation.Value != 0 ||
		records[30].Sequence-records[29].Sequence != 8 ||
		records[59].Observation.ProviderID == records[60].Observation.ProviderID {
		t.Fatal("fixture is missing zero, sequence gap or provider transition")
	}
	codecs := []Codec{
		JSONLBlockCodec{}, ColumnarCodec{}, ColumnarCodec{CBOR: true}, ColumnarProtoCodec{},
		PackedColumnarCodec{}, PackedColumnarCodec{Delta: true},
	}
	for _, storage := range codecs {
		for _, wire := range codecs {
			t.Run(storage.Name()+"-to-"+wire.Name(), func(t *testing.T) {
				for start := 0; start < len(records); start += 60 {
					group := records[start : start+60]
					metadata := metadataFor("synthetic-v2-device", group[0].Observation)
					payload, err := storage.EncodeBlock(metadata, group)
					if err != nil {
						t.Fatal(err)
					}
					block, err := storage.DecodeBlock(payload)
					if err != nil {
						t.Fatal(err)
					}
					for offset := 0; offset < len(group); offset += 20 {
						encoded, err := wire.EncodeBlock(metadata, block.Records[offset:offset+20])
						if err != nil {
							t.Fatal(err)
						}
						decoded, err := wire.DecodeBlock(encoded)
						if err != nil || !reflect.DeepEqual(decoded.Records, group[offset:offset+20]) || decoded.Metadata != metadata {
							t.Fatalf("cross-codec re-encoding changed records: %v", err)
						}
					}
				}
			})
		}
	}
	t.Logf("v2 fixture records=%d canonical_sha256=%s", len(records), checksum)
	if path := os.Getenv("TELEMETRY_V2_FIXTURE_MANIFEST"); path != "" && !t.Failed() {
		manifest := struct {
			Name              string `json:"name"`
			GeneratorVersion  string `json:"generator_version"`
			Seed              int    `json:"seed"`
			ObservationCount  int    `json:"observation_count"`
			CanonicalSHA256   string `json:"canonical_sha256"`
			FixtureExtensions string `json:"fixture_extensions"`
		}{
			Name: "v2-compatibility-v1", GeneratorVersion: GeneratorVersion, Seed: 20261207,
			ObservationCount: len(records), CanonicalSHA256: checksum,
			FixtureExtensions: "irregular timestamps, exact noncanonical timestamp, dry_yield, sequence gap, provider transition, all quality states and valid zero",
		}
		data, err := json.MarshalIndent(manifest, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, append(data, '\n'), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}
