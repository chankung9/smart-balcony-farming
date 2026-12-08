package telemetry

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
)

type localJournalRetentionEvidence struct {
	Dataset                        string  `json:"dataset"`
	Codec                          string  `json:"codec"`
	MixedPriority                  bool    `json:"mixed_priority"`
	GeneratedObservations          uint64  `json:"generated_observations"`
	DurablyPersistedObservations   uint64  `json:"durably_persisted_observations"`
	RetainedObservations           uint64  `json:"retained_observations"`
	EvictedObservations            uint64  `json:"evicted_observations"`
	RejectedObservations           uint64  `json:"rejected_observations"`
	KnownLostObservations          uint64  `json:"known_lost_observations"`
	IndeterminateLossEvents        uint64  `json:"indeterminate_loss_events"`
	LossLedgerCompactions          uint64  `json:"loss_ledger_compactions"`
	CompactedIdentityReferences    uint64  `json:"compacted_identity_references"`
	CanonicalSHA256                string  `json:"canonical_sha256"`
	PayloadBytesWritten            int64   `json:"payload_bytes_written"`
	FrameBytesWritten              int64   `json:"frame_bytes_written"`
	CodecIDBytesWritten            int64   `json:"codec_id_bytes_written"`
	TelemetryBytesWritten          int64   `json:"telemetry_bytes_written"`
	ProtectedStateBytes            int64   `json:"protected_state_bytes"`
	ProtectedStateBytesWritten     uint64  `json:"protected_state_bytes_written"`
	ProtectedStateWriteOps         uint64  `json:"protected_state_write_ops"`
	ProtectedStateSyncOps          uint64  `json:"protected_state_sync_ops"`
	LossLedgerBytes                int64   `json:"loss_ledger_bytes"`
	LossLedgerBytesWritten         int64   `json:"loss_ledger_bytes_written"`
	LossSummaryBytes               int64   `json:"loss_summary_bytes"`
	LossSummaryBytesWritten        int64   `json:"loss_summary_bytes_written"`
	QuarantineBytes                int64   `json:"quarantine_bytes"`
	TemporaryBytes                 int64   `json:"temporary_bytes"`
	SteadyStateLogicalBytes        int64   `json:"steady_state_logical_bytes"`
	MaximumTransientLogicalBytes   int64   `json:"maximum_transient_logical_bytes"`
	TransientLimitBytes            int64   `json:"transient_limit_bytes"`
	FilesystemAllocatedBytes       *int64  `json:"filesystem_allocated_bytes"`
	FilesystemAllocationLimitation string  `json:"filesystem_allocation_limitation,omitempty"`
	SegmentCount                   int     `json:"segment_count"`
	FileCount                      int     `json:"file_count"`
	TotalApplicationWriteOps       uint64  `json:"total_application_write_ops"`
	TotalApplicationBytesWritten   int64   `json:"total_application_bytes_written"`
	TotalApplicationSyncOps        uint64  `json:"total_application_sync_ops"`
	AppendSeconds                  float64 `json:"append_seconds"`
	RecoveryOpenSeconds            float64 `json:"recovery_open_seconds"`
	RecoveryScanSeconds            float64 `json:"recovery_scan_seconds"`
	AppendObservationsPerSecond    float64 `json:"append_observations_per_second"`
	SampledPeakHeapAllocBytes      uint64  `json:"sampled_peak_heap_alloc_bytes"`
}

func TestLocalJournalPhysicalRetentionRemediationEvidence(t *testing.T) {
	outputPath := os.Getenv("TELEMETRY_V2_STAGE1_REMEDIATION_EVIDENCE")
	if outputPath == "" {
		t.Skip("set TELEMETRY_V2_STAGE1_REMEDIATION_EVIDENCE to run bounded retention workloads")
	}
	if _, err := os.Stat(outputPath); err == nil {
		t.Fatalf("refusing to overwrite remediation evidence %q", outputPath)
	} else if !os.IsNotExist(err) {
		t.Fatalf("inspect remediation evidence path: %v", err)
	}
	free, err := freeDiskBytes(".")
	if err != nil {
		t.Fatal(err)
	}
	if free < 512<<20 {
		t.Fatalf("insufficient free disk for isolated retention evidence: %d bytes", free)
	}

	benchmarks := BenchmarkCases()
	findBenchmark := func(id string) BenchmarkCase {
		for _, candidate := range benchmarks {
			if candidate.ID == id {
				return candidate
			}
		}
		t.Fatalf("required benchmark %q is unavailable", id)
		return BenchmarkCase{}
	}
	oneDay := DatasetConfigFor(findBenchmark("B01-1d-1m"), false, 20261207)
	thirtyDay := DatasetConfigFor(findBenchmark("B02-30d-5m"), false, 20261207)
	larger := thirtyDay
	larger.Name = "STAGE1-90d-5m"
	larger.Duration *= 3
	mixed := thirtyDay
	jsonRetention := thirtyDay

	cases := []struct {
		config DatasetConfig
		codec  Codec
		mixed  bool
	}{
		{config: oneDay, codec: PackedColumnarCodec{Delta: true}},
		{config: thirtyDay, codec: PackedColumnarCodec{Delta: true}},
		{config: larger, codec: PackedColumnarCodec{Delta: true}},
		{config: mixed, codec: PackedColumnarCodec{Delta: true}, mixed: true},
		{config: jsonRetention, codec: JSONLBlockCodec{}},
	}
	limits := DefaultLocalJournalLimits()
	limits.MaxBlockRecords = 64
	limits.MaxBlockBytes = MaxPayloadBytes
	limits.MaxSegmentBytes = 64 << 10
	limits.MaxSegments = 4
	limits.MaxTotalBytes = 320 << 10
	limits.MaxBufferedRecords = 128
	limits.MaxProtectedStateBytes = 8 << 10
	limits.MaxLossLedgerBytes = 256 << 10
	limits.MaxRecoveryIndexBytes = 1 << 20
	limits.MaxQuarantineBytes = 64 << 10
	limits.MaxQuarantineFiles = 8
	limits.MaxTemporaryBytes = 64 << 10

	results := make([]localJournalRetentionEvidence, 0, len(cases))
	for _, workload := range cases {
		result := runLocalJournalRetentionCase(t, workload.config, workload.codec, workload.mixed, limits)
		results = append(results, result)
		t.Logf("%s/%s generated=%d retained=%d evicted=%d rejected=%d logical=%d transient=%d compactions=%d append=%.2fs",
			result.Dataset, result.Codec, result.GeneratedObservations, result.RetainedObservations,
			result.EvictedObservations, result.RejectedObservations, result.SteadyStateLogicalBytes,
			result.MaximumTransientLogicalBytes, result.LossLedgerCompactions, result.AppendSeconds)
	}
	if err := os.MkdirAll(filepath.Dir(outputPath), 0o700); err != nil {
		t.Fatal(err)
	}
	temp, err := os.CreateTemp(filepath.Dir(outputPath), ".stage1-remediation-*.tmp")
	if err != nil {
		t.Fatal(err)
	}
	tempPath := temp.Name()
	defer os.Remove(tempPath)
	output := struct {
		Suite        string                          `json:"suite"`
		Go           string                          `json:"go"`
		OS           string                          `json:"os"`
		Architecture string                          `json:"architecture"`
		Method       string                          `json:"method"`
		Limits       LocalJournalLimits              `json:"configured_limits"`
		Results      []localJournalRetentionEvidence `json:"results"`
	}{
		Suite: "v2-stage1-retention-remediation", Go: runtime.Version(), OS: runtime.GOOS,
		Architecture: runtime.GOARCH,
		Method:       "Deterministic canonical generator data; R06 one-day, thirty-day, ninety-day and mixed-priority runs plus R01 thirty-day retention; isolated temporary journals with byte, segment, ledger, quarantine and transient limits; every run is closed, reopened, record identities are compared, and retained observations are compared to regenerated canonical observations. Logical file bytes exclude filesystem metadata; filesystem allocated bytes are included only when the platform exposes a reliable measurement. Process tests do not establish power-loss durability.",
		Limits:       limits, Results: results,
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
		t.Fatalf("publish remediation evidence: %v", err)
	}
}

func runLocalJournalRetentionCase(
	t *testing.T, config DatasetConfig, codec Codec, mixed bool, limits LocalJournalLimits,
) localJournalRetentionEvidence {
	t.Helper()
	dir := t.TempDir()
	generator, err := NewDatasetGenerator(config)
	if err != nil {
		t.Fatal(err)
	}
	journal, err := OpenLocalJournal(dir, codec, limits)
	if err != nil {
		t.Fatalf("%s journal initialization: %v", config.Name, err)
	}
	t.Cleanup(func() {
		if !journal.closed {
			_ = journal.Close()
		}
	})
	started := time.Now()
	var generated uint64
	var peakHeap uint64
	for {
		record, ok, err := generator.Next()
		if err != nil {
			t.Fatal(err)
		}
		if !ok {
			break
		}
		priority := retentionPriorityFor(generated, mixed, uint64(config.Duration/config.Interval)*5)
		result, appendErr := journal.Append(record.Observation, priority)
		if appendErr != nil && result.State != AppendRejected {
			t.Fatalf("%s append %d returned %s: %v", config.Name, generated+1, result.State, appendErr)
		}
		if result.State == AppendRejected && appendErr == nil {
			t.Fatalf("%s rejected append %d without an explicit error", config.Name, generated+1)
		}
		generated++
		if generated%1024 == 0 {
			var memory runtime.MemStats
			runtime.ReadMemStats(&memory)
			if memory.HeapAlloc > peakHeap {
				peakHeap = memory.HeapAlloc
			}
			if peakHeap > 256<<20 {
				t.Fatalf("%s sampled heap exceeded limit: %d", config.Name, peakHeap)
			}
		}
	}
	manifest := generator.Manifest()
	for attempt := 0; attempt <= len(allRetentionPriorities()); attempt++ {
		if _, err := journal.Flush(); err != nil {
			if !strings.Contains(err.Error(), "capacity exceeded") || attempt == len(allRetentionPriorities()) {
				t.Fatalf("%s final flush: %v", config.Name, err)
			}
			continue
		}
		break
	}
	appendSeconds := time.Since(started).Seconds()
	beforeRestart, err := journal.Stats()
	if err != nil {
		t.Fatal(err)
	}
	retainedBeforeRestart := make(map[uint64]LocalJournalEntry, beforeRestart.RetainedRecords)
	if err := journal.Scan(func(entry LocalJournalEntry) error {
		retainedBeforeRestart[entry.Record.Sequence] = entry
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := journal.Close(); err != nil && !strings.Contains(err.Error(), "capacity exceeded") {
		t.Fatalf("%s close before recovery: %v", config.Name, err)
	}
	recoveryStarted := time.Now()
	recovered, err := OpenLocalJournal(dir, codec, limits)
	if err != nil {
		t.Fatalf("%s recovery open: %v", config.Name, err)
	}
	recoveryOpenSeconds := time.Since(recoveryStarted).Seconds()
	t.Cleanup(func() {
		if !recovered.closed {
			_ = recovered.Close()
		}
	})
	retainedAfterRestart := make(map[uint64]LocalJournalEntry, len(retainedBeforeRestart))
	scanStarted := time.Now()
	if err := recovered.Scan(func(entry LocalJournalEntry) error {
		retainedAfterRestart[entry.Record.Sequence] = entry
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	recoveryScanSeconds := time.Since(scanStarted).Seconds()
	if len(retainedAfterRestart) != len(retainedBeforeRestart) {
		t.Fatalf("%s retained record count changed across restart", config.Name)
	}
	for sequence, expected := range retainedBeforeRestart {
		after, ok := retainedAfterRestart[sequence]
		if !ok || after.Record.ID != expected.Record.ID ||
			!reflect.DeepEqual(after.Record.Observation, expected.Record.Observation) ||
			after.Priority != expected.Priority {
			t.Fatalf("%s retained identity or record changed at sequence %d", config.Name, sequence)
		}
	}
	expectedGenerator, err := NewDatasetGenerator(config)
	if err != nil {
		t.Fatal(err)
	}
	var sequence uint64
	for {
		expected, ok, err := expectedGenerator.Next()
		if err != nil {
			t.Fatal(err)
		}
		if !ok {
			break
		}
		sequence++
		if retained, ok := retainedAfterRestart[sequence]; ok {
			if !reflect.DeepEqual(expected.Observation, retained.Record.Observation) ||
				retentionPriorityFor(sequence-1, mixed, generated) != retained.Priority {
				t.Fatalf("%s retained record differs from canonical input at sequence %d", config.Name, sequence)
			}
		}
	}
	stats, err := recovered.Stats()
	if err != nil {
		t.Fatal(err)
	}
	durablyPersisted := stats.RetainedRecords + stats.EvictedRecords
	if generated != durablyPersisted+stats.RejectedRecords {
		t.Fatalf("%s observation outcomes do not reconcile: generated=%d retained=%d evicted=%d rejected=%d stats=%+v",
			config.Name, generated, stats.RetainedRecords, stats.EvictedRecords, stats.RejectedRecords, stats)
	}
	if stats.TotalBytes > limits.MaxTotalBytes || stats.TotalBytes > stats.TransientLimitBytes ||
		stats.MaxObservedTransientBytes > stats.TransientLimitBytes ||
		stats.SegmentCount > limits.MaxSegments ||
		stats.QuarantineBytes > limits.MaxQuarantineBytes ||
		stats.QuarantineFiles > limits.MaxQuarantineFiles ||
		stats.TemporaryBytes > limits.MaxTemporaryBytes {
		t.Fatalf("%s resource budget exceeded after recovery: %+v", config.Name, stats)
	}
	result := localJournalRetentionEvidence{
		Dataset: config.Name, Codec: codec.Name(), MixedPriority: mixed,
		GeneratedObservations: generated, DurablyPersistedObservations: durablyPersisted,
		RetainedObservations: stats.RetainedRecords, EvictedObservations: stats.EvictedRecords,
		RejectedObservations: stats.RejectedRecords, KnownLostObservations: stats.EvictedRecords + stats.RejectedRecords,
		IndeterminateLossEvents:     stats.UnclassifiedLosses,
		LossLedgerCompactions:       stats.LossSummary.Compactions,
		CompactedIdentityReferences: stats.CompactedIdentityReferences,
		CanonicalSHA256:             manifest.CanonicalSHA256,
		PayloadBytesWritten:         beforeRestart.PayloadBytesWritten, FrameBytesWritten: beforeRestart.FrameBytesWritten,
		CodecIDBytesWritten: beforeRestart.CodecIDBytesWritten, TelemetryBytesWritten: beforeRestart.TelemetryBytesWritten,
		ProtectedStateBytes:        stats.ProtectedStateBytes,
		ProtectedStateBytesWritten: beforeRestart.ProtectedStateBytesWritten,
		ProtectedStateWriteOps:     beforeRestart.ProtectedStateWriteOps,
		ProtectedStateSyncOps:      beforeRestart.ProtectedStateSyncOps,
		LossLedgerBytes:            stats.LossLedgerBytes, LossLedgerBytesWritten: beforeRestart.LossLedgerBytesWritten,
		LossSummaryBytes: stats.LossSummaryBytes, LossSummaryBytesWritten: beforeRestart.LossSummaryBytesWritten,
		QuarantineBytes: stats.QuarantineBytes, TemporaryBytes: stats.TemporaryBytes,
		SteadyStateLogicalBytes:      stats.TotalBytes,
		MaximumTransientLogicalBytes: max64(beforeRestart.MaxObservedTransientBytes, stats.MaxObservedTransientBytes),
		TransientLimitBytes:          stats.TransientLimitBytes,
		SegmentCount:                 stats.SegmentCount, TotalApplicationWriteOps: beforeRestart.TotalApplicationWriteOps,
		TotalApplicationBytesWritten: beforeRestart.TotalApplicationBytesWritten,
		TotalApplicationSyncOps:      beforeRestart.TotalApplicationSyncOps,
		AppendSeconds:                appendSeconds, RecoveryOpenSeconds: recoveryOpenSeconds,
		RecoveryScanSeconds:         recoveryScanSeconds,
		AppendObservationsPerSecond: float64(generated) / appendSeconds,
		SampledPeakHeapAllocBytes:   peakHeap,
	}
	if err := filepath.WalkDir(dir, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.Type().IsRegular() {
			result.FileCount++
			allocated, err := allocatedFileBytes(path)
			if err != nil {
				result.FilesystemAllocatedBytes = nil
				if result.FilesystemAllocationLimitation == "" {
					result.FilesystemAllocationLimitation = err.Error()
				}
				return nil
			}
			if result.FilesystemAllocationLimitation != "" {
				return nil
			}
			if result.FilesystemAllocatedBytes == nil {
				result.FilesystemAllocatedBytes = new(int64)
			}
			*result.FilesystemAllocatedBytes += allocated
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if result.FileCount > limits.MaxSegments+limits.MaxQuarantineFiles+3 {
		t.Fatalf("%s file count %d exceeded configured ceiling", config.Name, result.FileCount)
	}
	if err := recovered.Close(); err != nil {
		t.Fatal(err)
	}
	return result
}

func max64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

func retentionPriorityFor(index uint64, mixed bool, total uint64) RetentionPriority {
	if mixed {
		bucket := index % 100
		switch {
		case bucket < 2:
			return RetentionP1Critical
		case bucket < 10:
			return RetentionP2Actuator
		case bucket < 30:
			return RetentionP3Routine
		default:
			return RetentionP4Debug
		}
	}
	if index < total/2 {
		return RetentionP4Debug
	}
	return RetentionP3Routine
}
