package telemetry

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"runtime/metrics"
	"strings"
	"testing"
	"time"
)

type heapPeaks struct {
	SampledHeapAlloc uint64 `json:"sampled_peak_heap_alloc_bytes"`
	SampledHeapLive  uint64 `json:"sampled_peak_gc_live_bytes"`
	Samples          int    `json:"samples"`
}

func sampleHeap(stop <-chan struct{}, result chan<- heapPeaks) {
	ticker := time.NewTicker(time.Millisecond)
	defer ticker.Stop()
	var peaks heapPeaks
	sample := func() {
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		v := []metrics.Sample{{Name: "/gc/heap/live:bytes"}}
		metrics.Read(v)
		if m.HeapAlloc > peaks.SampledHeapAlloc {
			peaks.SampledHeapAlloc = m.HeapAlloc
		}
		if live := v[0].Value.Uint64(); live > peaks.SampledHeapLive {
			peaks.SampledHeapLive = live
		}
		peaks.Samples++
	}
	sample()
	for {
		select {
		case <-ticker.C:
			sample()
		case <-stop:
			sample()
			result <- peaks
			return
		}
	}
}

func writeEvidence(t *testing.T, path string, value any) {
	t.Helper()
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(data, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestRepresentativeResourceEvidence(t *testing.T) {
	path := os.Getenv("TELEMETRY_RESOURCE_EVIDENCE")
	if path == "" {
		t.Skip("set TELEMETRY_RESOURCE_EVIDENCE to run resource measurements")
	}
	forms := BenchmarkForms(256)
	warmup := DatasetConfigFor(BenchmarkCase{ID: "warmup", Duration: time.Hour, Interval: time.Minute}, false, 20261207)
	for _, form := range forms {
		if _, _, err := RunBenchmark(warmup, form, 0); err != nil {
			t.Fatal(err)
		}
	}
	type measurement struct {
		Dataset      string    `json:"dataset"`
		Format       string    `json:"format"`
		Form         string    `json:"form"`
		Iteration    int       `json:"iteration"`
		Observations uint64    `json:"observations"`
		Allocated    uint64    `json:"aggregate_allocated_bytes"`
		WallNS       int64     `json:"wall_nanoseconds"`
		ProcessCPUNS uint64    `json:"process_cpu_nanoseconds"`
		Heap         heapPeaks `json:"heap"`
	}
	var rows []measurement
	for _, irregular := range []bool{false, true} {
		config := DatasetConfigFor(BenchmarkCases()[4], irregular, 20261207)
		for iteration := 1; iteration <= 3; iteration++ {
			for _, form := range forms {
				cpuStart, err := processCPUNanoseconds()
				if err != nil {
					t.Fatal(err)
				}
				stop := make(chan struct{})
				peaks := make(chan heapPeaks, 1)
				start := time.Now()
				go sampleHeap(stop, peaks)
				_, row, runErr := RunBenchmark(config, form, iteration)
				close(stop)
				heap := <-peaks
				wall := time.Since(start)
				cpuEnd, err := processCPUNanoseconds()
				if err != nil {
					t.Fatal(err)
				}
				if runErr != nil {
					t.Fatal(runErr)
				}
				if err := ValidateBenchmarkCase(row); err != nil {
					t.Fatal(err)
				}
				rows = append(rows, measurement{config.Name, form.Format, form.Form, iteration,
					row.Observations, row.AllocatedBytes, wall.Nanoseconds(), cpuEnd - cpuStart, heap})
			}
		}
	}
	writeEvidence(t, path, struct {
		GoVersion string        `json:"go_version"`
		OS        string        `json:"os"`
		Arch      string        `json:"architecture"`
		Rows      []measurement `json:"measurements"`
	}{runtime.Version(), runtime.GOOS, runtime.GOARCH, rows})
}

func TestMonthOfflineJournalEvidence(t *testing.T) {
	path := os.Getenv("TELEMETRY_MONTH_JOURNAL_EVIDENCE")
	if path == "" {
		t.Skip("set TELEMETRY_MONTH_JOURNAL_EVIDENCE to run the bounded month-long stress")
	}
	const records = 43200
	const capacity = 32 << 20
	dir := t.TempDir()
	config := DatasetConfigFor(BenchmarkCases()[4], false, 20261207)
	generator, err := NewDatasetGenerator(config)
	if err != nil {
		t.Fatal(err)
	}
	journal, err := OpenJournal(dir, capacity)
	if err != nil {
		t.Fatal(err)
	}
	device := journal.DeviceID()
	ids := make([]string, records)
	start := time.Now()
	for i := 0; i < records; i++ {
		record, ok, err := generator.Next()
		if err != nil || !ok {
			t.Fatalf("generator record %d: ok=%v err=%v", i, ok, err)
		}
		entry, err := journal.Enqueue(record.Observation, PriorityNormal)
		if err != nil {
			t.Fatalf("enqueue record %d: %v", i, err)
		}
		if entry.Sequence != uint64(i+1) || journal.UsedBytes() > capacity {
			t.Fatalf("sequence or capacity mismatch at %d", i)
		}
		ids[i] = entry.ID
	}
	elapsed := time.Since(start)
	files, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var segments int
	var logicalBytes, allocationBytes int64
	for _, file := range files {
		if file.IsDir() {
			t.Fatalf("unexpected directory in journal: %s", file.Name())
		}
		info, err := file.Info()
		if err != nil {
			t.Fatal(err)
		}
		logicalBytes += info.Size()
		allocation, err := allocatedFileBytes(filepath.Join(dir, file.Name()))
		if err != nil {
			t.Fatal(err)
		}
		allocationBytes += allocation
		if strings.HasPrefix(file.Name(), journalSegmentPrefix) {
			segments++
		}
	}
	if segments != records || len(journal.Pending()) != records || journal.Recovery().Evicted != 0 {
		t.Fatal("month-long journal segment, retention, or loss count mismatch")
	}
	start = time.Now()
	restarted, err := OpenJournal(dir, capacity)
	recovery := time.Since(start)
	if err != nil {
		t.Fatal(err)
	}
	pending := restarted.Pending()
	if restarted.DeviceID() != device || len(pending) != records || restarted.Recovery().Recovered != records {
		t.Fatal("month-long restart did not recover all entries and device identity")
	}
	for i, entry := range pending {
		if entry.Record.Sequence != uint64(i+1) || entry.Record.ID != ids[i] {
			t.Fatalf("identity changed on restart at sequence %d", i+1)
		}
	}
	next, err := restarted.Enqueue(pending[len(pending)-1].Record.Observation, PriorityNormal)
	if err != nil {
		t.Fatal(err)
	}
	if next.Sequence != records+1 || next.ID == ids[records-1] || restarted.DeviceID() != device {
		t.Fatal("month-long restart sequence or identity continuity failed")
	}
	writeEvidence(t, path, map[string]any{
		"dataset": config.Name, "observations_enqueued": records, "record_limit": records,
		"capacity_bytes": capacity, "retained_before_restart": records, "retained_after_restart": len(pending),
		"segment_files_before_restart": segments, "logical_file_bytes_before_restart": logicalBytes,
		"allocated_file_bytes_before_restart": allocationBytes, "journal_content_bytes_before_restart": journal.UsedBytes(),
		"enqueue_wall_nanoseconds": elapsed.Nanoseconds(), "enqueue_records_per_second": float64(records) / elapsed.Seconds(),
		"recovery_wall_nanoseconds": recovery.Nanoseconds(), "reported_losses": 0,
		"next_sequence_after_restart": next.Sequence, "device_and_record_continuity_verified": true,
		"allocation_boundary": fmt.Sprintf("Windows file allocation size for %d files; excludes directory/MFT metadata and other filesystem overhead", len(files)),
	})
}

func TestPhysicalOfflineJournalEvidence(t *testing.T) {
	path := os.Getenv("TELEMETRY_JOURNAL_EVIDENCE")
	if path == "" {
		t.Skip("set TELEMETRY_JOURNAL_EVIDENCE to run the bounded filesystem stress")
	}
	const maxRecords = 7200
	const initialCapacity = 8 << 20
	const reducedCapacity = 512 << 10
	dir := t.TempDir()
	config := DatasetConfigFor(BenchmarkCases()[0], false, 20261207)
	generator, err := NewDatasetGenerator(config)
	if err != nil {
		t.Fatal(err)
	}
	journal, err := OpenJournal(dir, initialCapacity)
	if err != nil {
		t.Fatal(err)
	}
	deviceID := journal.DeviceID()
	var last Record
	ids := make([]string, maxRecords)
	start := time.Now()
	for i := 0; i < maxRecords; i++ {
		record, ok, err := generator.Next()
		if err != nil || !ok {
			t.Fatalf("generator record %d: ok=%v err=%v", i, ok, err)
		}
		priority := PriorityLow
		if i < 100 {
			priority = PriorityHigh
		}
		last, err = journal.Enqueue(record.Observation, priority)
		if err != nil {
			t.Fatalf("enqueue record %d: %v", i, err)
		}
		if last.Sequence != uint64(i+1) {
			t.Fatalf("sequence discontinuity at record %d: %d", i, last.Sequence)
		}
		ids[i] = last.ID
	}
	enqueueDuration := time.Since(start)
	if len(journal.Pending()) != maxRecords || journal.UsedBytes() > initialCapacity {
		t.Fatal("initial retention or capacity mismatch")
	}
	files, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var segments int
	var logicalBytes, allocationBytes int64
	for _, file := range files {
		if file.IsDir() {
			t.Fatalf("unexpected directory in journal: %s", file.Name())
		}
		info, err := file.Info()
		if err != nil {
			t.Fatal(err)
		}
		logicalBytes += info.Size()
		allocation, err := allocatedFileBytes(filepath.Join(dir, file.Name()))
		if err != nil {
			t.Fatal(err)
		}
		allocationBytes += allocation
		if strings.HasPrefix(file.Name(), journalSegmentPrefix) {
			segments++
		}
	}
	if segments != maxRecords {
		t.Fatalf("expected %d segments, got %d", maxRecords, segments)
	}
	start = time.Now()
	restarted, err := OpenJournal(dir, initialCapacity)
	recoveryDuration := time.Since(start)
	if err != nil {
		t.Fatal(err)
	}
	recovered := restarted.Pending()
	if restarted.DeviceID() != deviceID || len(recovered) != maxRecords || recovered[maxRecords-1].Record.ID != last.ID || restarted.Recovery().Recovered != maxRecords {
		t.Fatal("restart did not preserve device, entries, or final identity")
	}
	for i, entry := range recovered {
		if entry.Record.Sequence != uint64(i+1) || entry.Record.ID != ids[i] {
			t.Fatalf("identity changed during restart at sequence %d", i+1)
		}
	}
	start = time.Now()
	limited, err := OpenJournal(dir, reducedCapacity)
	retentionDuration := time.Since(start)
	if err != nil {
		t.Fatal(err)
	}
	pending := limited.Pending()
	report := limited.Recovery()
	if limited.UsedBytes() > reducedCapacity || len(pending) >= maxRecords ||
		int(report.Evicted)+len(pending) != maxRecords || len(report.Losses) != int(report.Evicted) {
		t.Fatal("capacity or loss accounting mismatch")
	}
	for i := 0; i < 100; i++ {
		if pending[i].Record.Sequence != uint64(i+1) || pending[i].Priority != PriorityHigh {
			t.Fatalf("high-priority sequence %d was not retained", i+1)
		}
	}
	for i, loss := range report.Losses {
		if loss.Sequence != uint64(i+101) || loss.RecordID != ids[i+100] || !strings.Contains(loss.Reason, "capacity retention") {
			t.Fatalf("incorrect loss event at index %d: %+v", i, loss)
		}
	}
	next, err := limited.Enqueue(last.Observation, PriorityHigh)
	if err != nil {
		t.Fatal(err)
	}
	if next.Sequence != maxRecords+1 || next.ID == last.ID || limited.DeviceID() != deviceID {
		t.Fatal("identity or sequence continuity failed")
	}
	const additionalRecords = 500
	for i := 0; i < additionalRecords; i++ {
		entry, err := limited.Enqueue(last.Observation, PriorityLow)
		if err != nil {
			t.Fatal(err)
		}
		if entry.Sequence != uint64(maxRecords+2+i) || limited.UsedBytes() > reducedCapacity {
			t.Fatal("active enqueue sequence or capacity enforcement failed")
		}
	}
	activeReport := limited.Recovery()
	activeLosses := int(activeReport.Evicted - report.Evicted)
	if activeLosses == 0 || len(activeReport.Losses) != int(activeReport.Evicted) {
		t.Fatal("active capacity retention did not report losses")
	}
	again, err := OpenJournal(dir, reducedCapacity)
	if err != nil {
		t.Fatal(err)
	}
	recoveredAgain := again.Pending()
	if again.DeviceID() != deviceID {
		t.Fatal("post-retention restart did not preserve device identity")
	}
	foundNext := false
	for _, entry := range recoveredAgain {
		foundNext = foundNext || entry.Record.ID == next.ID
	}
	if !foundNext || recoveredAgain[len(recoveredAgain)-1].Record.Sequence != maxRecords+1+additionalRecords {
		t.Fatal("post-retention restart did not preserve identity or latest sequence")
	}
	writeEvidence(t, path, map[string]any{
		"dataset": config.Name, "observations_enqueued": maxRecords,
		"record_limit": maxRecords, "initial_capacity_bytes": initialCapacity,
		"reduced_capacity_bytes": reducedCapacity, "retained_before_reduction": len(recovered),
		"segment_files_before_reduction": segments, "logical_file_bytes_before_reduction": logicalBytes,
		"allocated_file_bytes_before_reduction": allocationBytes, "journal_content_bytes_before_reduction": restarted.UsedBytes(),
		"enqueue_wall_nanoseconds":   enqueueDuration.Nanoseconds(),
		"enqueue_records_per_second": float64(maxRecords) / enqueueDuration.Seconds(),
		"recovery_wall_nanoseconds":  recoveryDuration.Nanoseconds(), "retention_recovery_wall_nanoseconds": retentionDuration.Nanoseconds(),
		"retained_after_reduction": len(pending), "capacity_loss_count": report.Evicted,
		"additional_records_under_capacity_pressure": additionalRecords, "active_capacity_loss_count": activeLosses,
		"retained_after_active_pressure":        len(recoveredAgain),
		"journal_content_bytes_after_reduction": limited.UsedBytes(), "next_sequence_after_restart": next.Sequence,
		"device_identity_and_record_continuity_verified": true,
		"allocation_boundary":                            fmt.Sprintf("Windows file allocation size for %d files; excludes directory/MFT metadata and other filesystem overhead", len(files)),
	})
}
