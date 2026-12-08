package telemetry

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
	"time"
)

type stage4Candidate struct {
	id    string
	codec Codec
}

type stage4DatasetResult struct {
	ID                    string              `json:"id"`
	DurationSeconds       int64               `json:"duration_seconds"`
	IntervalSeconds       int64               `json:"interval_seconds"`
	ObservationCount      int                 `json:"observation_count"`
	ObservationSHA256     string              `json:"observation_sha256"`
	CandidateMeasurements []stage4Measurement `json:"candidate_measurements"`
}

type stage4Measurement struct {
	CandidateID                   string  `json:"candidate_id"`
	CodecName                     string  `json:"codec_name"`
	RetainedRecords               uint64  `json:"retained_records"`
	EvictedRecords                uint64  `json:"evicted_records"`
	RejectedRecords               uint64  `json:"rejected_records"`
	PayloadBytesWritten           int64   `json:"payload_bytes_written"`
	FrameBytesWritten             int64   `json:"frame_bytes_written"`
	CodecIDBytesWritten           int64   `json:"codec_id_bytes_written"`
	TelemetryBytes                int64   `json:"telemetry_bytes"`
	ProtectedStateBytes           int64   `json:"protected_state_bytes"`
	LossLedgerBytes               int64   `json:"loss_ledger_bytes"`
	LossSummaryBytes              int64   `json:"loss_summary_bytes"`
	AcknowledgementBytes          int64   `json:"acknowledgement_bytes"`
	TotalLogicalBytes             int64   `json:"total_logical_bytes"`
	FilesystemAllocatedBytes      *int64  `json:"filesystem_allocated_bytes"`
	FilesystemFileCount           int     `json:"filesystem_file_count"`
	SegmentCount                  int     `json:"segment_count"`
	IdentityAndObservationRecover bool    `json:"identity_and_observation_recovered"`
	AppendSeconds                 float64 `json:"append_seconds"`
	FlushSeconds                  float64 `json:"flush_seconds"`
	CloseSeconds                  float64 `json:"close_seconds"`
	ReopenSeconds                 float64 `json:"reopen_seconds"`
	ScanSeconds                   float64 `json:"scan_seconds"`
}

type stage4JournalEvidence struct {
	Stage             string                `json:"stage"`
	Seed              int64                 `json:"seed"`
	HostOS            string                `json:"host_os"`
	HostArchitecture  string                `json:"host_architecture"`
	GoVersion         string                `json:"go_version"`
	MeasurementMethod string                `json:"measurement_method"`
	JournalLimits     LocalJournalLimits    `json:"journal_limits"`
	Datasets          []stage4DatasetResult `json:"datasets"`
	Limitations       []string              `json:"limitations"`
}

func TestStage4TargetedJournalComparison(t *testing.T) {
	outputPath := os.Getenv("TELEMETRY_V2_STAGE4_EVIDENCE")
	if outputPath == "" {
		t.Skip("set TELEMETRY_V2_STAGE4_EVIDENCE to run the opt-in Stage 4 physical comparison")
	}
	if _, err := os.Stat(outputPath); err == nil {
		t.Fatalf("refusing to overwrite existing evidence file %q", outputPath)
	} else if !os.IsNotExist(err) {
		t.Fatalf("inspect evidence path: %v", err)
	}

	const seed int64 = 20261207
	candidates := []stage4Candidate{
		{id: "R01", codec: JSONLBlockCodec{}},
		{id: "R02", codec: ColumnarCodec{}},
		{id: "R03", codec: ColumnarCodec{CBOR: true}},
		{id: "R06", codec: PackedColumnarCodec{Delta: true}},
	}
	wantedCases := map[string]bool{
		"B01-1d-15m":  true,
		"B02-30d-15m": true,
	}
	limits := DefaultLocalJournalLimits()
	limits.MaxTotalBytes = 256 << 20
	limits.MaxSegments = 512
	limits.MaxSegmentBytes = 1 << 20
	limits.MaxBlockRecords = 256
	limits.MaxBlockBytes = 1 << 20
	limits.MaxBufferedRecords = 1024

	evidence := stage4JournalEvidence{
		Stage:             "Stage 4 targeted equal-cohort complete LocalJournal comparison",
		Seed:              seed,
		HostOS:            runtime.GOOS,
		HostArchitecture:  runtime.GOARCH,
		GoVersion:         runtime.Version(),
		MeasurementMethod: "Single sequential run per candidate and dataset. The same canonical observations are appended at P3 priority, explicitly flushed, then each journal is closed, reopened, scanned, and compared. Application write counters are captured after flush and before close; logical journal bytes include protected state and loss/accounting files. Windows allocated bytes are summed per regular file and exclude directory/filesystem metadata. No network request, ACK, TLS, or HTTP-header bytes are included.",
		JournalLimits:     limits,
		Limitations: []string{
			"Only B01-1d-15m and B02-30d-15m regular cohorts and R01/R02/R03/R06 were measured.",
			"Each candidate/dataset pair is one physical run; timing values are descriptive and have no repeated-trial dispersion.",
			"The test receiver, network synchronization, acknowledgement markers, and production backend are not part of this storage measurement.",
			"Filesystem allocation excludes directory/MFT and other filesystem overhead and is host-specific.",
		},
	}

	for _, benchmarkCase := range BenchmarkCases() {
		if !wantedCases[benchmarkCase.ID] {
			continue
		}
		config := DatasetConfigFor(benchmarkCase, false, seed)
		generator, err := NewDatasetGenerator(config)
		if err != nil {
			t.Fatalf("create %s generator: %v", benchmarkCase.ID, err)
		}

		observations := make([]Observation, 0)
		datasetHash := sha256.New()
		for {
			record, ok, err := generator.Next()
			if err != nil {
				t.Fatalf("generate %s observations: %v", benchmarkCase.ID, err)
			}
			if !ok {
				break
			}
			observations = append(observations, record.Observation)
			encoded, err := json.Marshal(record.Observation)
			if err != nil {
				t.Fatalf("hash %s observation: %v", benchmarkCase.ID, err)
			}
			_, _ = datasetHash.Write(encoded)
			_, _ = datasetHash.Write([]byte{'\n'})
		}
		if len(observations) == 0 {
			t.Fatalf("%s generated no observations", benchmarkCase.ID)
		}

		datasetResult := stage4DatasetResult{
			ID:                    benchmarkCase.ID,
			DurationSeconds:       int64(benchmarkCase.Duration.Seconds()),
			IntervalSeconds:       int64(benchmarkCase.Interval.Seconds()),
			ObservationCount:      len(observations),
			ObservationSHA256:     hex.EncodeToString(datasetHash.Sum(nil)),
			CandidateMeasurements: make([]stage4Measurement, 0, len(candidates)),
		}

		for _, candidate := range candidates {
			journalDir := filepath.Join(t.TempDir(), benchmarkCase.ID, candidate.id)
			journal, err := OpenLocalJournal(journalDir, candidate.codec, limits)
			if err != nil {
				t.Fatalf("open %s %s journal: %v", benchmarkCase.ID, candidate.id, err)
			}

			expectedRecords := make([]Record, 0, len(observations))
			appendStarted := time.Now()
			for i, observation := range observations {
				result, err := journal.Append(observation, RetentionP3Routine)
				if err != nil {
					t.Fatalf("append %s %s record %d: %v", benchmarkCase.ID, candidate.id, i, err)
				}
				expectedRecords = append(expectedRecords, result.Record)
			}
			appendSeconds := time.Since(appendStarted).Seconds()

			flushStarted := time.Now()
			if _, err := journal.Flush(); err != nil {
				t.Fatalf("flush %s %s journal: %v", benchmarkCase.ID, candidate.id, err)
			}
			flushSeconds := time.Since(flushStarted).Seconds()
			writeStats, err := journal.Stats()
			if err != nil {
				t.Fatalf("read %s %s write stats: %v", benchmarkCase.ID, candidate.id, err)
			}

			closeStarted := time.Now()
			if err := journal.Close(); err != nil {
				t.Fatalf("close %s %s journal: %v", benchmarkCase.ID, candidate.id, err)
			}
			closeSeconds := time.Since(closeStarted).Seconds()

			reopenStarted := time.Now()
			reopened, err := OpenLocalJournal(journalDir, candidate.codec, limits)
			if err != nil {
				t.Fatalf("reopen %s %s journal: %v", benchmarkCase.ID, candidate.id, err)
			}
			reopenSeconds := time.Since(reopenStarted).Seconds()

			recoveredRecords := make([]Record, 0, len(observations))
			scanStarted := time.Now()
			if err := reopened.Scan(func(entry LocalJournalEntry) error {
				recoveredRecords = append(recoveredRecords, entry.Record)
				return nil
			}); err != nil {
				t.Fatalf("scan %s %s journal: %v", benchmarkCase.ID, candidate.id, err)
			}
			scanSeconds := time.Since(scanStarted).Seconds()

			stats, err := reopened.Stats()
			if err != nil {
				t.Fatalf("read %s %s journal stats: %v", benchmarkCase.ID, candidate.id, err)
			}
			if stats.RetainedRecords != uint64(len(observations)) || stats.EvictedRecords != 0 || stats.RejectedRecords != 0 {
				t.Fatalf("%s %s unequal retained cohort: retained=%d evicted=%d rejected=%d expected=%d",
					benchmarkCase.ID, candidate.id, stats.RetainedRecords, stats.EvictedRecords,
					stats.RejectedRecords, len(observations))
			}
			recordsMatch := reflect.DeepEqual(recoveredRecords, expectedRecords)
			if !recordsMatch {
				t.Fatalf("%s %s changed record identity, sequence, ordering, or observation on restart",
					benchmarkCase.ID, candidate.id)
			}

			allocatedBytes := int64(0)
			fileCount := 0
			var allocatedBytesResult *int64
			if runtime.GOOS == "windows" {
				allocated, files, err := stage4FilesystemAllocation(journalDir)
				if err != nil {
					t.Fatalf("measure %s %s allocated bytes: %v", benchmarkCase.ID, candidate.id, err)
				}
				allocatedBytes = allocated
				fileCount = files
				allocatedBytesResult = &allocatedBytes
			}
			if err := reopened.Close(); err != nil {
				t.Fatalf("close reopened %s %s journal: %v", benchmarkCase.ID, candidate.id, err)
			}

			datasetResult.CandidateMeasurements = append(datasetResult.CandidateMeasurements, stage4Measurement{
				CandidateID:                   candidate.id,
				CodecName:                     candidate.codec.Name(),
				RetainedRecords:               stats.RetainedRecords,
				EvictedRecords:                stats.EvictedRecords,
				RejectedRecords:               stats.RejectedRecords,
				PayloadBytesWritten:           writeStats.PayloadBytesWritten,
				FrameBytesWritten:             writeStats.FrameBytesWritten,
				CodecIDBytesWritten:           writeStats.CodecIDBytesWritten,
				TelemetryBytes:                stats.TelemetryBytes,
				ProtectedStateBytes:           stats.ProtectedStateBytes,
				LossLedgerBytes:               stats.LossLedgerBytes,
				LossSummaryBytes:              stats.LossSummaryBytes,
				AcknowledgementBytes:          stats.AcknowledgementBytes,
				TotalLogicalBytes:             stats.TotalBytes,
				FilesystemAllocatedBytes:      allocatedBytesResult,
				FilesystemFileCount:           fileCount,
				SegmentCount:                  stats.SegmentCount,
				IdentityAndObservationRecover: recordsMatch,
				AppendSeconds:                 appendSeconds,
				FlushSeconds:                  flushSeconds,
				CloseSeconds:                  closeSeconds,
				ReopenSeconds:                 reopenSeconds,
				ScanSeconds:                   scanSeconds,
			})
		}
		evidence.Datasets = append(evidence.Datasets, datasetResult)
	}

	if len(evidence.Datasets) != len(wantedCases) {
		t.Fatalf("selected %d datasets, expected %d", len(evidence.Datasets), len(wantedCases))
	}
	if err := os.MkdirAll(filepath.Dir(outputPath), 0755); err != nil {
		t.Fatalf("create evidence directory: %v", err)
	}
	data, err := json.MarshalIndent(evidence, "", "  ")
	if err != nil {
		t.Fatalf("encode Stage 4 evidence: %v", err)
	}
	if err := os.WriteFile(outputPath, append(data, '\n'), 0644); err != nil {
		t.Fatalf("write Stage 4 evidence: %v", err)
	}
	t.Logf("wrote equal-cohort journal evidence to %s", outputPath)
}

func stage4FilesystemAllocation(root string) (int64, int, error) {
	var totalBytes int64
	var fileCount int
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		allocated, err := allocatedFileBytes(path)
		if err != nil {
			return err
		}
		totalBytes += allocated
		fileCount++
		return nil
	})
	return totalBytes, fileCount, err
}
