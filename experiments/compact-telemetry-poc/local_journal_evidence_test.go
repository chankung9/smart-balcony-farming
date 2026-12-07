package telemetry

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
	"time"
)

type localJournalPhysicalResult struct {
	Dataset                   string  `json:"dataset"`
	Codec                     string  `json:"codec"`
	Observations              uint64  `json:"observations"`
	Recovered                 uint64  `json:"recovered"`
	IdentitySHA256            string  `json:"identity_sha256"`
	CanonicalSHA256           string  `json:"canonical_sha256"`
	PayloadBytes              int64   `json:"payload_bytes"`
	FrameBytes                int64   `json:"frame_bytes"`
	CodecIDBytes              int64   `json:"codec_id_bytes"`
	ProtectedStateBytes       int64   `json:"protected_state_bytes"`
	LossLedgerBytes           int64   `json:"loss_ledger_bytes"`
	QuarantineBytes           int64   `json:"quarantine_bytes"`
	TotalLogicalBytes         int64   `json:"total_logical_bytes"`
	TransientLimitBytes       int64   `json:"transient_limit_bytes"`
	AllocatedFileBytes        *int64  `json:"allocated_file_bytes"`
	AllocationError           string  `json:"allocation_error,omitempty"`
	SegmentCount              int     `json:"segment_count"`
	FileCount                 int     `json:"file_count"`
	EvictedRecords            uint64  `json:"evicted_records"`
	AppendSeconds             float64 `json:"append_seconds"`
	RecoveryOpenSeconds       float64 `json:"recovery_open_seconds"`
	RecoveryScanSeconds       float64 `json:"recovery_scan_seconds"`
	SampledPeakHeapAllocBytes uint64  `json:"sampled_peak_heap_alloc_bytes"`
}

func TestLocalJournalPhysicalStage1Evidence(t *testing.T) {
	outputPath := os.Getenv("TELEMETRY_V2_STAGE1_EVIDENCE")
	if outputPath == "" {
		t.Skip("set TELEMETRY_V2_STAGE1_EVIDENCE to run bounded Stage 1 physical workloads")
	}
	if _, err := os.Stat(outputPath); err == nil {
		t.Fatalf("refusing to overwrite existing Stage 1 evidence %q", outputPath)
	} else if !os.IsNotExist(err) {
		t.Fatalf("inspect Stage 1 evidence path: %v", err)
	}
	const reserveBytes = uint64(10 << 30)
	const workingAllowance = uint64(512 << 20)
	const heapSoftLimit = uint64(256 << 20)
	const elapsedLimit = 10 * time.Minute
	free, err := freeDiskBytes(".")
	if err != nil {
		t.Fatalf("check free disk space: %v", err)
	}
	if free < reserveBytes+workingAllowance {
		t.Fatalf("insufficient free disk: have %d bytes; require %d", free, reserveBytes+workingAllowance)
	}

	cases := make([]DatasetConfig, 0, 3)
	for _, benchmark := range BenchmarkCases() {
		switch benchmark.ID {
		case "B01-1d-1m", "B02-30d-5m":
			cases = append(cases, DatasetConfigFor(benchmark, false, 20261207))
		}
	}
	if len(cases) != 2 {
		t.Fatalf("expected B01 and B02 benchmark definitions, found %d", len(cases))
	}
	larger := cases[1]
	larger.Name = "STAGE1-90d-5m"
	larger.Duration *= 3
	cases = append(cases, larger)

	limits := DefaultLocalJournalLimits()
	limits.MaxBlockRecords = 256
	limits.MaxBufferedRecords = 1024
	limits.MaxSegmentBytes = 1 << 20
	limits.MaxSegments = 512
	limits.MaxTotalBytes = 256 << 20
	evidence := make([]localJournalPhysicalResult, 0, len(cases))
	for _, dataset := range cases {
		result := runLocalJournalPhysicalCase(t, dataset, limits, reserveBytes,
			workingAllowance, heapSoftLimit, elapsedLimit)
		evidence = append(evidence, result)
		t.Logf("%s: retained=%d files=%d logical=%d bytes append=%.2fs recovery-open=%.2fs scan=%.2fs heap=%d",
			result.Dataset, result.Recovered, result.FileCount, result.TotalLogicalBytes,
			result.AppendSeconds, result.RecoveryOpenSeconds, result.RecoveryScanSeconds,
			result.SampledPeakHeapAllocBytes)
	}
	if err := os.MkdirAll(filepath.Dir(outputPath), 0o700); err != nil {
		t.Fatalf("create evidence directory: %v", err)
	}
	temp, err := os.CreateTemp(filepath.Dir(outputPath), ".stage1-evidence-*.tmp")
	if err != nil {
		t.Fatal(err)
	}
	tempPath := temp.Name()
	defer os.Remove(tempPath)
	output := struct {
		Suite        string                       `json:"suite"`
		Go           string                       `json:"go"`
		OS           string                       `json:"os"`
		Architecture string                       `json:"architecture"`
		Method       string                       `json:"method"`
		FreeReserve  uint64                       `json:"minimum_free_reserve_bytes"`
		Limits       LocalJournalLimits           `json:"configured_limits"`
		Results      []localJournalPhysicalResult `json:"results"`
	}{
		Suite: "v2-stage1-local-journal", Go: runtime.Version(), OS: runtime.GOOS,
		Architecture: runtime.GOARCH,
		Method:       "R06 delta packed binary; stream generated records through P3 journal lane; sync on bounded blocks; close/reopen and stream-compare observations and persistent identities; allocated bytes are Windows-only and exclude directory/filesystem metadata; sampled Go heap is not a hard process limit; process termination is not a power-loss test.",
		FreeReserve:  reserveBytes, Limits: limits, Results: evidence,
	}
	encoder := json.NewEncoder(temp)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(output); err != nil {
		_ = temp.Close()
		t.Fatal(err)
	}
	if err := temp.Sync(); err != nil {
		_ = temp.Close()
		t.Fatal(err)
	}
	if err := temp.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tempPath, outputPath); err != nil {
		t.Fatalf("publish Stage 1 evidence: %v", err)
	}
}

func runLocalJournalPhysicalCase(
	t *testing.T,
	config DatasetConfig,
	limits LocalJournalLimits,
	reserveBytes, workingAllowance, heapSoftLimit uint64,
	elapsedLimit time.Duration,
) localJournalPhysicalResult {
	t.Helper()
	dir := t.TempDir()
	free, err := freeDiskBytes(dir)
	if err != nil {
		t.Fatalf("%s free-space check: %v", config.Name, err)
	}
	if free < reserveBytes+workingAllowance {
		t.Fatalf("%s free space %d is below reserve plus workload allowance %d",
			config.Name, free, reserveBytes+workingAllowance)
	}
	generator, err := NewDatasetGenerator(config)
	if err != nil {
		t.Fatal(err)
	}
	journal, err := OpenLocalJournal(dir, PackedColumnarCodec{Delta: true}, limits)
	if err != nil {
		t.Fatal(err)
	}
	closed := false
	t.Cleanup(func() {
		if !closed {
			_ = journal.Close()
		}
	})
	start := time.Now()
	var peakHeap uint64
	sampleHeap := func() {
		var memory runtime.MemStats
		runtime.ReadMemStats(&memory)
		if memory.HeapAlloc > peakHeap {
			peakHeap = memory.HeapAlloc
		}
		if peakHeap > heapSoftLimit {
			t.Fatalf("%s sampled heap %d exceeds soft target %d", config.Name, peakHeap, heapSoftLimit)
		}
		if time.Since(start) > elapsedLimit {
			t.Fatalf("%s elapsed time exceeded %s", config.Name, elapsedLimit)
		}
	}
	identityHash := sha256.New()
	var appended uint64
	for {
		record, ok, err := generator.Next()
		if err != nil {
			t.Fatal(err)
		}
		if !ok {
			break
		}
		result, err := journal.Append(record.Observation, RetentionP3Routine)
		if err != nil {
			t.Fatalf("%s append record %d: %v", config.Name, appended, err)
		}
		if result.State == AppendRejected {
			t.Fatalf("%s rejected record %d", config.Name, appended)
		}
		_, _ = fmt.Fprintf(identityHash, "%d:%s\n", result.Record.Sequence, result.Record.ID)
		appended++
		if appended%1024 == 0 {
			sampleHeap()
			free, err := freeDiskBytes(dir)
			if err != nil {
				t.Fatalf("%s periodic free-space check: %v", config.Name, err)
			}
			if free < reserveBytes {
				t.Fatalf("%s free disk space fell below reserve", config.Name)
			}
		}
	}
	if _, err := journal.Flush(); err != nil {
		t.Fatalf("%s final flush: %v", config.Name, err)
	}
	appendSeconds := time.Since(start).Seconds()
	if err := journal.Close(); err != nil {
		t.Fatalf("%s close: %v", config.Name, err)
	}
	closed = true
	recoveryStart := time.Now()
	recovered, err := OpenLocalJournal(dir, PackedColumnarCodec{Delta: true}, limits)
	if err != nil {
		t.Fatalf("%s recovery open: %v", config.Name, err)
	}
	recoveryOpenSeconds := time.Since(recoveryStart).Seconds()
	recoveredClosed := false
	t.Cleanup(func() {
		if !recoveredClosed {
			_ = recovered.Close()
		}
	})
	expected, err := NewDatasetGenerator(config)
	if err != nil {
		t.Fatal(err)
	}
	recoveredIdentityHash := sha256.New()
	var recoveredCount uint64
	scanStart := time.Now()
	if err := recovered.Scan(func(entry LocalJournalEntry) error {
		want, ok, err := expected.Next()
		if err != nil {
			return err
		}
		if !ok || !reflect.DeepEqual(entry.Record.Observation, want.Observation) {
			return fmt.Errorf("%s observation mismatch at recovered record %d", config.Name, recoveredCount)
		}
		_, _ = fmt.Fprintf(recoveredIdentityHash, "%d:%s\n", entry.Record.Sequence, entry.Record.ID)
		recoveredCount++
		if recoveredCount%1024 == 0 {
			sampleHeap()
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	scanSeconds := time.Since(scanStart).Seconds()
	if recoveredCount != appended {
		t.Fatalf("%s recovered %d records; expected %d", config.Name, recoveredCount, appended)
	}
	if _, ok, err := expected.Next(); err != nil || ok {
		t.Fatalf("%s regenerated observations remain or failed after scan: %v", config.Name, err)
	}
	if hex.EncodeToString(identityHash.Sum(nil)) != hex.EncodeToString(recoveredIdentityHash.Sum(nil)) {
		t.Fatalf("%s logical record identities changed during recovery", config.Name)
	}
	manifest := generator.Manifest()
	stats, err := recovered.Stats()
	if err != nil {
		t.Fatal(err)
	}
	if stats.RetainedRecords != recoveredCount || stats.TotalBytes > stats.TransientLimitBytes {
		t.Fatalf("%s journal accounting or transient bound failed: %+v", config.Name, stats)
	}
	result := localJournalPhysicalResult{
		Dataset: config.Name, Codec: recovered.codec.Name(), Observations: appended,
		Recovered:           recoveredCount,
		IdentitySHA256:      hex.EncodeToString(recoveredIdentityHash.Sum(nil)),
		CanonicalSHA256:     manifest.CanonicalSHA256,
		ProtectedStateBytes: stats.ProtectedStateBytes, LossLedgerBytes: stats.LossLedgerBytes,
		QuarantineBytes: stats.QuarantineBytes, TotalLogicalBytes: stats.TotalBytes,
		TransientLimitBytes: stats.TransientLimitBytes, SegmentCount: stats.SegmentCount,
		EvictedRecords: stats.EvictedRecords, AppendSeconds: appendSeconds,
		RecoveryOpenSeconds: recoveryOpenSeconds, RecoveryScanSeconds: scanSeconds,
		SampledPeakHeapAllocBytes: peakHeap,
	}
	for _, priority := range allRetentionPriorities() {
		storeStats := recovered.stores[priority].Stats()
		result.PayloadBytes += storeStats.PayloadBytes
		result.FrameBytes += storeStats.FrameBytes
		result.CodecIDBytes += storeStats.CodecIDBytes
	}
	if err := filepath.WalkDir(dir, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.Type().IsRegular() {
			result.FileCount++
			allocated, err := allocatedFileBytes(path)
			if err != nil {
				result.AllocatedFileBytes = nil
				if result.AllocationError == "" {
					result.AllocationError = err.Error()
				}
			} else if result.AllocationError == "" {
				if result.AllocatedFileBytes == nil {
					result.AllocatedFileBytes = new(int64)
				}
				*result.AllocatedFileBytes += allocated
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if result.FileCount > limits.MaxSegments+8 {
		t.Fatalf("%s file count %d exceeded configured ceiling %d",
			config.Name, result.FileCount, limits.MaxSegments+8)
	}
	if err := recovered.Close(); err != nil {
		t.Fatal(err)
	}
	recoveredClosed = true
	sampleHeap()
	return result
}
