package telemetry

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
	"time"
)

type blockStoreEvidence struct {
	Candidate          string  `json:"candidate"`
	Dataset            string  `json:"dataset"`
	CanonicalSHA256    string  `json:"canonical_sha256"`
	Observations       uint64  `json:"observations"`
	Recovered          uint64  `json:"recovered"`
	Blocks             uint64  `json:"blocks"`
	SegmentFiles       int     `json:"segment_files"`
	PayloadBytes       int64   `json:"payload_bytes"`
	FrameBytes         int64   `json:"frame_bytes"`
	CodecIDBytes       int64   `json:"codec_id_bytes"`
	LogicalFileBytes   int64   `json:"logical_file_bytes"`
	AllocatedFileBytes *int64  `json:"allocated_file_bytes"`
	AllocationError    string  `json:"allocation_error,omitempty"`
	SampledHeapBytes   uint64  `json:"sampled_peak_heap_alloc_bytes"`
	AppendSeconds      float64 `json:"append_wall_seconds"`
	OpenSeconds        float64 `json:"recovery_open_wall_seconds"`
	ScanSeconds        float64 `json:"recovery_scan_wall_seconds"`
}

func TestBlockStorePhysicalEvidence(t *testing.T) {
	const blockRecords = 256
	const heapLimit = uint64(256 << 20)
	const reserve = uint64(10 << 30)
	const wallLimit = 5 * time.Minute
	config := DatasetConfigFor(BenchmarkCases()[0], false, 20261207)
	codecs := []Codec{
		JSONLBlockCodec{}, ColumnarCodec{}, ColumnarCodec{CBOR: true}, ColumnarProtoCodec{},
		PackedColumnarCodec{}, PackedColumnarCodec{Delta: true},
	}
	largeVariant := os.Getenv("TELEMETRY_V2_STORE_LARGE_VARIANT")
	requestedDataset := os.Getenv("TELEMETRY_V2_STORE_DATASET")
	maxStorage := int64(32 << 20)
	maxSegments := 512
	if largeVariant != "" && requestedDataset != "" {
		t.Fatal("select either a B06 variant or a matrix dataset, not both")
	}
	if largeVariant != "" {
		if largeVariant != "regular" && largeVariant != "irregular" {
			t.Fatal("TELEMETRY_V2_STORE_LARGE_VARIANT must be regular or irregular")
		}
		config = DatasetConfigFor(BenchmarkCases()[len(BenchmarkCases())-1], largeVariant == "irregular", 20261207)
		codecs = []Codec{PackedColumnarCodec{Delta: true}}
		maxStorage = 512 << 20
	}
	if requestedDataset != "" {
		found := false
		for _, benchmark := range BenchmarkCases() {
			for _, irregular := range []bool{false, true} {
				candidate := DatasetConfigFor(benchmark, irregular, 20261207)
				if candidate.Name == requestedDataset {
					config = candidate
					found = true
				}
			}
		}
		if !found {
			t.Fatalf("unknown matrix dataset %q", requestedDataset)
		}
		maxStorage = 2 << 30
		maxSegments = 2048
	}
	manifestBytes, err := os.ReadFile(filepath.Join("results", "manifests", config.Name+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var baseline DatasetManifest
	if err := json.Unmarshal(manifestBytes, &baseline); err != nil {
		t.Fatal(err)
	}
	var evidence []blockStoreEvidence
	for _, codec := range codecs {
		t.Run(codec.Name(), func(t *testing.T) {
			dir := t.TempDir()
			limits := BlockStoreLimits{MaxBlockRecords: blockRecords, MaxBlockBytes: MaxPayloadBytes,
				MaxSegmentBytes: 1 << 20, MaxSegments: maxSegments, MaxStorageBytes: maxStorage}
			store, err := OpenBlockStore(dir, codec, limits)
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				if store != nil {
					if err := store.Close(); err != nil {
						t.Errorf("close block store: %v", err)
					}
				}
			}()
			generator, err := NewDatasetGenerator(config)
			if err != nil {
				t.Fatal(err)
			}
			result := blockStoreEvidence{Candidate: codec.Name(), Dataset: config.Name}
			start := time.Now()
			overallStart := start
			checkLimits := func() {
				t.Helper()
				var memory runtime.MemStats
				runtime.ReadMemStats(&memory)
				if memory.HeapAlloc > result.SampledHeapBytes {
					result.SampledHeapBytes = memory.HeapAlloc
				}
				if memory.HeapAlloc > heapLimit || time.Since(overallStart) > wallLimit {
					t.Fatal("sampled heap or elapsed-time limit reached")
				}
				if largeVariant != "" || requestedDataset != "" {
					free, err := freeDiskBytes(dir)
					if err != nil {
						t.Fatalf("check free disk space: %v", err)
					}
					if free < reserve+uint64(32<<20) {
						t.Fatal("free disk fell below reserve and allowance")
					}
				}
			}
			var batch []Record
			var metadata Metadata
			var batches int
			flush := func() {
				t.Helper()
				if len(batch) == 0 {
					return
				}
				if batches%32 == 0 {
					checkLimits()
				}
				if err := store.AppendBlock(metadata, batch); err != nil {
					t.Fatal(err)
				}
				batches++
				batch = batch[:0]
			}
			for {
				record, ok, err := generator.Next()
				if err != nil {
					t.Fatal(err)
				}
				if !ok {
					break
				}
				if len(batch) == 0 {
					metadata = metadataFor(config.DeviceID, record.Observation)
				}
				batch = append(batch, record)
				if len(batch) == blockRecords {
					flush()
				}
			}
			flush()
			if err := store.Sync(); err != nil {
				t.Fatal(err)
			}
			stats := store.Stats()
			if err := store.Close(); err != nil {
				t.Fatal(err)
			}
			store = nil
			result.AppendSeconds = time.Since(start).Seconds()
			manifest := generator.Manifest()
			result.CanonicalSHA256 = manifest.CanonicalSHA256
			result.Observations = manifest.ObservationCount
			if manifest.CanonicalSHA256 != baseline.CanonicalSHA256 || manifest.ObservationCount != baseline.ObservationCount {
				t.Fatal("source differs from historical canonical manifest")
			}
			start = time.Now()
			store, err = OpenBlockStore(dir, codec, limits)
			if err != nil {
				t.Fatal(err)
			}
			result.OpenSeconds = time.Since(start).Seconds()
			if got := store.Stats(); got != stats {
				t.Fatalf("recovered block accounting differs: %+v vs %+v", got, stats)
			}
			expected, err := NewDatasetGenerator(config)
			if err != nil {
				t.Fatal(err)
			}
			start = time.Now()
			if err := store.Scan(func(block Block) error {
				for _, record := range block.Records {
					want, ok, err := expected.Next()
					if err != nil || !ok || !reflect.DeepEqual(record, want) {
						return fmt.Errorf("recovered record %d mismatch: %v", result.Recovered, err)
					}
					result.Recovered++
				}
				if result.Recovered%(blockRecords*32) == 0 {
					checkLimits()
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			result.ScanSeconds = time.Since(start).Seconds()
			checkLimits()
			if _, ok, err := expected.Next(); err != nil || ok || result.Recovered != result.Observations {
				t.Fatalf("recovered count mismatch: %d / %d: %v", result.Recovered, result.Observations, err)
			}
			result.Blocks, result.SegmentFiles = stats.Blocks, stats.Segments
			result.PayloadBytes, result.FrameBytes = stats.PayloadBytes, stats.FrameBytes
			result.CodecIDBytes, result.LogicalFileBytes = stats.CodecIDBytes, stats.StoredBytes
			var allocated int64
			allocationSupported := true
			for _, path := range store.paths {
				size, err := allocatedFileBytes(path)
				if err != nil {
					allocationSupported = false
					if result.AllocationError == "" {
						result.AllocationError = err.Error()
					}
				} else {
					allocated += size
				}
			}
			if allocationSupported {
				result.AllocatedFileBytes = &allocated
			}
			evidence = append(evidence, result)
			t.Logf("%s: %d recovered, %d segments, %d blocks, %d logical bytes",
				codec.Name(), result.Recovered, result.SegmentFiles, result.Blocks, result.LogicalFileBytes)
		})
	}
	if path := os.Getenv("TELEMETRY_V2_STORE_EVIDENCE"); path != "" && !t.Failed() {
		output := struct {
			Suite   string               `json:"suite"`
			Go      string               `json:"go_version"`
			OS      string               `json:"os"`
			Arch    string               `json:"architecture"`
			Method  string               `json:"method"`
			Limits  string               `json:"limits"`
			Results []blockStoreEvidence `json:"results"`
		}{
			Suite: "v2-block-store-prototype", Go: runtime.Version(), OS: runtime.GOOS, Arch: runtime.GOARCH,
			Method:  "256 records per block, 1 MiB segment limit, sync on rotation and before close, reopen validates all frames, scan compares regenerated records. Payload includes embedded schema. Logical and allocated bytes exclude directory/filesystem metadata and do not include unimplemented state, acknowledgements or losses. No retention or hardware power-loss guarantee.",
			Limits:  fmt.Sprintf("%d stored bytes, %d segment files, sampled Go heap <= %d bytes, five minutes per candidate; matrix runs check 10 GiB free-space reserve; Go-owned temporary directory", maxStorage, maxSegments, heapLimit),
			Results: evidence,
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
