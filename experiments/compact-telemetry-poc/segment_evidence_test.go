package telemetry

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
	"time"
)

type segmentEvidence struct {
	Candidate          string  `json:"candidate"`
	Dataset            string  `json:"dataset"`
	CanonicalSHA256    string  `json:"canonical_sha256"`
	Observations       uint64  `json:"observations"`
	Recovered          uint64  `json:"recovered"`
	Blocks             int     `json:"blocks"`
	SegmentFiles       int     `json:"segment_files"`
	PayloadBytes       int64   `json:"payload_bytes"`
	FrameBytes         int64   `json:"frame_bytes"`
	LogicalFileBytes   int64   `json:"logical_file_bytes"`
	AllocatedFileBytes *int64  `json:"allocated_file_bytes"`
	AllocationError    string  `json:"allocation_error,omitempty"`
	SampledHeapBytes   uint64  `json:"sampled_peak_heap_alloc_bytes"`
	AppendSeconds      float64 `json:"append_wall_seconds"`
	RecoverySeconds    float64 `json:"recovery_wall_seconds"`
}

func TestColumnarSegmentPhysicalEvidence(t *testing.T) {
	maxBytes := int64(32 << 20)
	maxSegments := 8
	const blockRecords = 256
	blocksPerSegment := 8
	maxHeap := uint64(256 << 20)
	maxWall := 5 * time.Minute

	config := DatasetConfigFor(BenchmarkCases()[0], false, 20261207)
	codecs := []Codec{
		JSONLBlockCodec{}, ColumnarCodec{}, ColumnarCodec{CBOR: true}, ColumnarProtoCodec{},
		PackedColumnarCodec{}, PackedColumnarCodec{Delta: true},
	}
	largeVariant := os.Getenv("TELEMETRY_V2_LARGE_VARIANT")
	if largeVariant != "" {
		if largeVariant != "regular" && largeVariant != "irregular" {
			t.Fatal("TELEMETRY_V2_LARGE_VARIANT must be regular or irregular")
		}
		config = DatasetConfigFor(BenchmarkCases()[len(BenchmarkCases())-1], largeVariant == "irregular", 20261207)
		codecs = []Codec{PackedColumnarCodec{Delta: true}}
		maxBytes = 512 << 20
		maxSegments = 512
		blocksPerSegment = 32
	}
	manifestBytes, err := os.ReadFile(filepath.Join("results", "manifests", config.Name+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var baseline DatasetManifest
	if err := json.Unmarshal(manifestBytes, &baseline); err != nil {
		t.Fatal(err)
	}
	var results []segmentEvidence
	for _, codec := range codecs {
		t.Run(codec.Name(), func(t *testing.T) {
			dir := t.TempDir()
			generator, err := NewDatasetGenerator(config)
			if err != nil {
				t.Fatal(err)
			}
			result := segmentEvidence{Candidate: codec.Name(), Dataset: config.Name}
			var segment *os.File
			defer func() {
				if segment != nil {
					if err := segment.Close(); err != nil {
						t.Errorf("close segment during cleanup: %v", err)
					}
				}
			}()
			var paths []string
			var records []Record
			var metadata Metadata
			start := time.Now()
			overallStart := start
			checkLimits := func() {
				t.Helper()
				var memory runtime.MemStats
				runtime.ReadMemStats(&memory)
				if memory.HeapAlloc > result.SampledHeapBytes {
					result.SampledHeapBytes = memory.HeapAlloc
				}
				if memory.HeapAlloc > maxHeap {
					t.Fatal("sampled Go heap allocation exceeded 256 MiB limit")
				}
				if time.Since(overallStart) > maxWall {
					t.Fatal("five-minute per-candidate elapsed limit reached")
				}
			}
			flush := func() {
				t.Helper()
				if len(records) == 0 {
					return
				}
				if result.Blocks%blocksPerSegment == 0 {
					checkLimits()
					if largeVariant != "" {
						free, err := freeDiskBytes(dir)
						if err != nil {
							t.Fatalf("check free space: %v", err)
						}
						if free < uint64(10<<30)+uint64(32<<20) {
							t.Fatal("free disk space below 10 GiB reserve plus segment allowance")
						}
					}
					if segment != nil {
						if err := segment.Sync(); err != nil {
							t.Fatal(err)
						}
						if err := segment.Close(); err != nil {
							t.Fatal(err)
						}
						segment = nil
					}
					if len(paths) >= maxSegments {
						t.Fatal("segment resource limit reached")
					}
					path := filepath.Join(dir, fmt.Sprintf("segment-%03d.bin", len(paths)))
					segment, err = os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
					if err != nil {
						t.Fatal(err)
					}
					paths = append(paths, path)
				}
				payload, err := codec.EncodeBlock(metadata, records)
				if err != nil {
					t.Fatal(err)
				}
				if result.PayloadBytes+result.FrameBytes+int64(len(payload)+segmentFrameHeaderBytes) > maxBytes {
					t.Fatal("logical file byte resource limit reached")
				}
				if err := writeSegmentFrame(segment, payload); err != nil {
					t.Fatal(err)
				}
				result.PayloadBytes += int64(len(payload))
				result.FrameBytes += segmentFrameHeaderBytes
				result.Blocks++
				records = records[:0]
			}
			for {
				record, ok, err := generator.Next()
				if err != nil {
					t.Fatal(err)
				}
				if !ok {
					break
				}
				if len(records) == 0 {
					metadata = metadataFor(config.DeviceID, record.Observation)
				}
				records = append(records, record)
				if len(records) == blockRecords {
					flush()
				}
			}
			flush()
			if segment == nil {
				t.Fatal("dataset produced no segment")
			}
			if err := segment.Sync(); err != nil {
				t.Fatal(err)
			}
			if err := segment.Close(); err != nil {
				t.Fatal(err)
			}
			segment = nil
			result.AppendSeconds = time.Since(start).Seconds()
			manifest := generator.Manifest()
			result.CanonicalSHA256 = manifest.CanonicalSHA256
			result.Observations = manifest.ObservationCount
			result.SegmentFiles = len(paths)
			if manifest.CanonicalSHA256 != baseline.CanonicalSHA256 || manifest.ObservationCount != baseline.ObservationCount {
				t.Fatal("dataset differs from historical canonical manifest")
			}
			expected, err := NewDatasetGenerator(config)
			if err != nil {
				t.Fatal(err)
			}
			start = time.Now()
			allocationSupported := true
			var totalAllocation int64
			for _, path := range paths {
				checkLimits()
				info, err := os.Stat(path)
				if err != nil {
					t.Fatal(err)
				}
				result.LogicalFileBytes += info.Size()
				allocation, allocationErr := allocatedFileBytes(path)
				if allocationErr != nil {
					allocationSupported = false
					if result.AllocationError == "" {
						result.AllocationError = allocationErr.Error()
					}
				} else {
					totalAllocation += allocation
				}
				file, err := os.Open(path)
				if err != nil {
					t.Fatal(err)
				}
				if allocationSupported {
					result.AllocatedFileBytes = &totalAllocation
				}
				for {
					payload, err := readSegmentFrame(file)
					if err == io.EOF {
						break
					}
					if err != nil {
						file.Close()
						t.Fatal(err)
					}
					block, err := codec.DecodeBlock(payload)
					if err != nil {
						file.Close()
						t.Fatal(err)
					}
					for _, record := range block.Records {
						want, ok, err := expected.Next()
						if err != nil || !ok || !reflect.DeepEqual(record, want) {
							file.Close()
							t.Fatalf("recovered record %d differs: %v", result.Recovered, err)
						}
						result.Recovered++
					}
				}
				if err := file.Close(); err != nil {
					t.Fatal(err)
				}
			}
			result.RecoverySeconds = time.Since(start).Seconds()
			checkLimits()
			if _, ok, err := expected.Next(); err != nil || ok || result.Recovered != result.Observations {
				t.Fatalf("recovered count mismatch: %d / %d: %v", result.Recovered, result.Observations, err)
			}
			if result.LogicalFileBytes != result.PayloadBytes+result.FrameBytes {
				t.Fatal("physical file size does not match payload and frame accounting")
			}
			results = append(results, result)
			t.Logf("%s: %d records, %d segments, %d blocks, %d logical bytes", codec.Name(),
				result.Recovered, result.SegmentFiles, result.Blocks, result.LogicalFileBytes)
		})
	}
	if path := os.Getenv("TELEMETRY_V2_SEGMENT_EVIDENCE"); path != "" && !t.Failed() {
		output := struct {
			Suite   string            `json:"suite"`
			Go      string            `json:"go_version"`
			OS      string            `json:"os"`
			Arch    string            `json:"architecture"`
			Method  string            `json:"method"`
			Limits  string            `json:"limits"`
			Results []segmentEvidence `json:"results"`
		}{
			Suite: "v2-segment-framing-experiment", Go: runtime.Version(), OS: runtime.GOOS, Arch: runtime.GOARCH,
			Method:  fmt.Sprintf("256 records per block; %d blocks per segment; sync each segment; bounded streaming; schema embedded in columnar encoded payloads; logical and allocated file bytes exclude directory and filesystem metadata, protected state, acknowledgements and losses; no retention or restart durability guarantee", blocksPerSegment),
			Limits:  fmt.Sprintf("%d logical file bytes, %d segments, sampled Go heap <= %d bytes, 5 minutes per candidate; large runs check 10 GiB free-space reserve; isolated test temporary directories", maxBytes, maxSegments, maxHeap),
			Results: results,
		}
		data, err := json.MarshalIndent(output, "", "  ")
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
