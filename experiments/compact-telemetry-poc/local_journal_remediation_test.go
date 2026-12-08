package telemetry

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestLocalJournalRecoversHighSequenceWatermark(t *testing.T) {
	dir := t.TempDir()
	limits := DefaultLocalJournalLimits()
	journal, err := OpenLocalJournal(dir, PackedColumnarCodec{Delta: true}, limits)
	if err != nil {
		t.Fatal(err)
	}
	defer journal.Close()
	t.Cleanup(func() {
		if !journal.closed {
			_ = journal.Close()
		}
	})
	defer journal.Close()
	state := journal.ProtectedState()
	highWatermark := uint64(limits.MaxRecoveryIndexBytes*8 + 1024)
	state.NextSequence = highWatermark
	if err := journal.protected.Update(state); err != nil {
		t.Fatal(err)
	}
	if err := journal.Close(); err != nil {
		t.Fatal(err)
	}

	recovered, err := OpenLocalJournal(dir, PackedColumnarCodec{Delta: true}, limits)
	if err != nil {
		t.Fatalf("recovery rejected a valid high sequence watermark: %v", err)
	}
	defer recovered.Close()
	records, _ := testDataset(t, 1)
	next, err := recovered.Append(records[0].Observation, RetentionP3Routine)
	if err != nil {
		t.Fatal(err)
	}
	if next.Record.Sequence != highWatermark {
		t.Fatalf("sequence reset or skipped unexpectedly: got %d want %d",
			next.Record.Sequence, highWatermark)
	}
}

func TestLocalJournalRecoversSparseHighWatermarkAcrossRestarts(t *testing.T) {
	dir := t.TempDir()
	limits := DefaultLocalJournalLimits()
	limits.MaxBlockRecords = 1
	limits.MaxBufferedRecords = 1
	highWatermark := uint64(limits.MaxRecoveryIndexBytes*8 + 4096)
	records, _ := testDataset(t, 1)
	journal, err := OpenLocalJournal(dir, PackedColumnarCodec{Delta: true}, limits)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if !journal.closed {
			_ = journal.Close()
		}
	})
	first, err := journal.Append(records[0].Observation, RetentionP3Routine)
	if err != nil {
		t.Fatal(err)
	}
	state := journal.ProtectedState()
	state.NextSequence = highWatermark
	if err := journal.protected.Update(state); err != nil {
		t.Fatal(err)
	}
	last, err := journal.Append(records[0].Observation, RetentionP3Routine)
	if err != nil {
		t.Fatal(err)
	}
	if last.Record.Sequence != highWatermark {
		t.Fatalf("high sequence allocation mismatch: got %d want %d", last.Record.Sequence, highWatermark)
	}
	if err := journal.addLoss(LossLedgerEntry{
		Kind: "interrupted_sequence_gap", Reason: "bounded sparse historical range",
		UnknownIdentity: true, UnknownCount: true,
		Ranges: []LossRange{{First: first.Record.Sequence + 1, Last: highWatermark - 1}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := journal.Close(); err != nil {
		t.Fatal(err)
	}

	for restart := 0; restart < 2; restart++ {
		journal, err = OpenLocalJournal(dir, PackedColumnarCodec{Delta: true}, limits)
		if err != nil {
			t.Fatalf("restart %d failed at sparse high watermark: %v", restart+1, err)
		}
		opened := journal
		t.Cleanup(func() {
			if !opened.closed {
				_ = opened.Close()
			}
		})
		stats, err := journal.Stats()
		if err != nil {
			t.Fatal(err)
		}
		if stats.RetainedRecords != uint64(2+restart) || stats.UnclassifiedLosses != 1 {
			t.Fatalf("sparse records or known unknown-range evidence changed: %+v", stats)
		}
		next, err := journal.Append(records[0].Observation, RetentionP3Routine)
		if err != nil {
			t.Fatal(err)
		}
		if next.Record.Sequence != highWatermark+uint64(restart)+1 {
			t.Fatalf("sequence reused across restart %d: got %d", restart+1, next.Record.Sequence)
		}
		if err := journal.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestLocalJournalRecoveryAllocationDoesNotScaleWithSequenceWatermark(t *testing.T) {
	records, _ := testDataset(t, 1)
	recoveryAlloc := func(t *testing.T, watermark uint64) uint64 {
		t.Helper()
		dir := t.TempDir()
		limits := DefaultLocalJournalLimits()
		limits.MaxBlockRecords = 1
		limits.MaxBufferedRecords = 1
		journal, err := OpenLocalJournal(dir, PackedColumnarCodec{Delta: true}, limits)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := journal.Append(records[0].Observation, RetentionP3Routine); err != nil {
			t.Fatal(err)
		}
		state := journal.ProtectedState()
		state.NextSequence = watermark
		if err := journal.protected.Update(state); err != nil {
			t.Fatal(err)
		}
		if err := journal.Close(); err != nil {
			t.Fatal(err)
		}
		runtime.GC()
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		recovered, err := OpenLocalJournal(dir, PackedColumnarCodec{Delta: true}, limits)
		if err != nil {
			t.Fatalf("recovery failed at watermark %d: %v", watermark, err)
		}
		runtime.ReadMemStats(&after)
		if err := recovered.Close(); err != nil {
			t.Fatal(err)
		}
		return after.TotalAlloc - before.TotalAlloc
	}

	low := recoveryAlloc(t, 2)
	highWatermark := uint64(DefaultLocalJournalLimits().MaxRecoveryIndexBytes*8 + 1024)
	high := recoveryAlloc(t, highWatermark)
	const allowedDifference = 4 << 20
	if high > low+allowedDifference {
		t.Fatalf("recovery allocation grew with lifetime watermark: low=%d high=%d allowed-difference=%d",
			low, high, allowedDifference)
	}
}

func TestLocalJournalFailsClosedWhenNewestSequenceBoundaryIsUnreadable(t *testing.T) {
	for _, corruption := range []struct {
		name   string
		offset int64
		value  byte
	}{
		{name: "header", offset: 0, value: 0},
		{name: "checksum", offset: protectedStateHeader + 24, value: 0xff},
	} {
		t.Run(corruption.name, func(t *testing.T) {
			dir := t.TempDir()
			journal, err := OpenLocalJournal(dir, PackedColumnarCodec{Delta: true}, DefaultLocalJournalLimits())
			if err != nil {
				t.Fatal(err)
			}
			records, _ := testDataset(t, 1)
			if _, err := journal.Append(records[0].Observation, RetentionP3Routine); err != nil {
				t.Fatal(err)
			}
			newestSlot := journal.protected.slot
			journal.failed = true
			stateFile, err := os.OpenFile(filepath.Join(dir, "protected-state.bin"), os.O_RDWR, 0)
			if err != nil {
				t.Fatal(err)
			}
			offset := int64(newestSlot*journal.protected.slotSize) + corruption.offset
			if _, err := stateFile.WriteAt([]byte{corruption.value}, offset); err != nil {
				_ = stateFile.Close()
				t.Fatal(err)
			}
			if err := stateFile.Sync(); err != nil {
				_ = stateFile.Close()
				t.Fatal(err)
			}
			if err := stateFile.Close(); err != nil {
				t.Fatal(err)
			}
			if err := journal.Close(); err != nil {
				t.Fatal(err)
			}
			if _, err := OpenLocalJournal(dir, PackedColumnarCodec{Delta: true}, DefaultLocalJournalLimits()); err == nil {
				t.Fatal("recovery fell back to an older sequence boundary")
			}
		})
	}
}

func TestLocalJournalRecoversFromCorruptOlderProtectedSlot(t *testing.T) {
	dir := t.TempDir()
	journal, err := OpenLocalJournal(dir, PackedColumnarCodec{Delta: true}, DefaultLocalJournalLimits())
	if err != nil {
		t.Fatal(err)
	}
	records, _ := testDataset(t, 1)
	first, err := journal.Append(records[0].Observation, RetentionP3Routine)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := journal.Flush(); err != nil {
		t.Fatal(err)
	}
	newestSlot := journal.protected.slot
	olderSlot := 1 - newestSlot
	journal.failed = true
	stateFile, err := os.OpenFile(filepath.Join(dir, "protected-state.bin"), os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := stateFile.WriteAt([]byte{0xff}, int64(olderSlot*journal.protected.slotSize+protectedStateHeader)); err != nil {
		_ = stateFile.Close()
		t.Fatal(err)
	}
	if err := stateFile.Sync(); err != nil {
		_ = stateFile.Close()
		t.Fatal(err)
	}
	if err := stateFile.Close(); err != nil {
		t.Fatal(err)
	}
	if err := journal.Close(); err != nil {
		t.Fatal(err)
	}

	recovered, err := OpenLocalJournal(dir, PackedColumnarCodec{Delta: true}, DefaultLocalJournalLimits())
	if err != nil {
		t.Fatalf("newest valid protected state was not recovered: %v", err)
	}
	defer recovered.Close()
	next, err := recovered.Append(records[0].Observation, RetentionP3Routine)
	if err != nil {
		t.Fatal(err)
	}
	if next.Record.Sequence <= first.Record.Sequence {
		t.Fatalf("sequence was reused after older-slot corruption: first=%d next=%d",
			first.Record.Sequence, next.Record.Sequence)
	}
}

func TestLocalJournalLossLedgerContinuesPastOriginalBound(t *testing.T) {
	dir := t.TempDir()
	limits := DefaultLocalJournalLimits()
	limits.MaxLossLedgerBytes = 2048
	journal, err := OpenLocalJournal(dir, PackedColumnarCodec{Delta: true}, limits)
	if err != nil {
		t.Fatal(err)
	}
	defer journal.Close()
	state := journal.ProtectedState()
	const count = 100
	state.NextSequence = count + 1
	if err := journal.protected.Update(state); err != nil {
		t.Fatal(err)
	}
	for sequence := uint64(1); sequence <= count; sequence++ {
		id, err := newUUIDv4()
		if err != nil {
			t.Fatal(err)
		}
		entry := LossLedgerEntry{
			Kind: "rejected_incoming", Reason: fmt.Sprintf("bounded-ledger-cycle-%03d", sequence),
			Priority: RetentionP4Debug,
			Records:  []LostRecordIdentity{{Sequence: sequence, ID: id}},
		}
		if err := journal.addLoss(entry); err != nil {
			t.Fatalf("loss %d failed before compaction could preserve it: %v", sequence, err)
		}
	}
	stats, err := journal.Stats()
	if err != nil {
		t.Fatal(err)
	}
	if stats.RejectedRecords != count || stats.LossLedgerBytes > limits.MaxLossLedgerBytes {
		t.Fatalf("bounded loss accounting incorrect after compaction: %+v", stats)
	}
	if err := journal.Close(); err != nil {
		t.Fatal(err)
	}
	recovered, err := OpenLocalJournal(dir, PackedColumnarCodec{Delta: true}, limits)
	if err != nil {
		t.Fatal(err)
	}
	defer recovered.Close()
	stats, err = recovered.Stats()
	if err != nil {
		t.Fatal(err)
	}
	if stats.RejectedRecords != count || stats.LossLedgerBytes > limits.MaxLossLedgerBytes {
		t.Fatalf("restart lost aggregate loss counts or exceeded ledger bound: %+v", stats)
	}
}

func TestLocalJournalRecoversInterruptedLossCompaction(t *testing.T) {
	for _, faultPoint := range []string{
		"before-loss-summary-commit",
		"before-loss-summary-slot-write",
		"before-loss-summary-sync",
		"after-loss-summary-first-slot",
		"after-loss-summary-commit",
		"after-loss-ledger-truncate",
	} {
		t.Run(faultPoint, func(t *testing.T) {
			dir := t.TempDir()
			limits := DefaultLocalJournalLimits()
			limits.MaxLossLedgerBytes = 2048
			journal, err := OpenLocalJournal(dir, PackedColumnarCodec{Delta: true}, limits)
			if err != nil {
				t.Fatal(err)
			}
			state := journal.ProtectedState()
			state.NextSequence = 101
			if err := journal.protected.Update(state); err != nil {
				t.Fatal(err)
			}

			fault := errors.New("injected compaction interruption")
			triggered := false
			journal.faultHook = func(point string) error {
				if point == faultPoint && !triggered {
					triggered = true
					return fault
				}
				return nil
			}
			var failedEntry LossLedgerEntry
			var failedSequence uint64
			failed := false
			for sequence := uint64(1); sequence <= 100; sequence++ {
				entry := remediationLossEntry(t, sequence)
				if err := journal.addLoss(entry); err != nil {
					if !errors.Is(err, fault) {
						t.Fatalf("unexpected append failure at sequence %d: %v", sequence, err)
					}
					failedEntry = entry
					failedSequence = sequence
					failed = true
					break
				}
			}
			if !failed {
				t.Fatal("configured fault boundary was not reached")
			}
			if err := journal.Close(); err != nil {
				t.Fatal(err)
			}

			recovered, err := OpenLocalJournal(dir, PackedColumnarCodec{Delta: true}, limits)
			if err != nil {
				t.Fatal(err)
			}
			defer recovered.Close()
			if err := recovered.addLoss(failedEntry); err != nil {
				t.Fatalf("retry after compaction recovery failed: %v", err)
			}
			for sequence := failedSequence + 1; sequence <= 100; sequence++ {
				entry := remediationLossEntry(t, sequence)
				if err := recovered.addLoss(entry); err != nil {
					t.Fatalf("continued loss recording failed at sequence %d: %v", sequence, err)
				}
			}
			stats, err := recovered.Stats()
			if err != nil {
				t.Fatal(err)
			}
			if stats.RejectedRecords != 100 || stats.LossLedgerBytes > limits.MaxLossLedgerBytes ||
				stats.LossSummary.Compactions == 0 {
				t.Fatalf("compaction recovery lost counts or exceeded bounds: %+v", stats)
			}
		})
	}
}

func TestLocalJournalDoesNotCompactUnresolvedRetentionIntent(t *testing.T) {
	dir := t.TempDir()
	limits := DefaultLocalJournalLimits()
	limits.MaxLossLedgerBytes = 1024
	journal, err := OpenLocalJournal(dir, PackedColumnarCodec{Delta: true}, limits)
	if err != nil {
		t.Fatal(err)
	}
	defer journal.Close()
	if err := journal.addLoss(LossLedgerEntry{
		Kind: "capacity_eviction_intent", Reason: "unresolved test intent",
		Priority: RetentionP4Debug, Segment: filepath.Join("telemetry-P4", "block-segment-00000001.ctj"),
		Records: []LostRecordIdentity{{Sequence: 1, ID: "00000000-0000-4000-8000-000000000001"}},
	}); err != nil {
		t.Fatal(err)
	}
	state := journal.ProtectedState()
	state.NextSequence = 100
	if err := journal.protected.Update(state); err != nil {
		t.Fatal(err)
	}
	var compactionErr error
	for sequence := uint64(2); sequence < 100; sequence++ {
		compactionErr = journal.addLoss(remediationLossEntry(t, sequence))
		if compactionErr != nil {
			break
		}
	}
	if compactionErr == nil || !strings.Contains(compactionErr.Error(), "unresolved") {
		t.Fatalf("full ledger did not fail closed around unresolved retention intent: %v", compactionErr)
	}
	if journal.summary.Snapshot().CompactedEntries != 0 {
		t.Fatal("unresolved retention evidence was compacted")
	}
	intentFound := false
	if err := journal.ledger.Scan(func(entry LossLedgerEntry) error {
		if entry.Kind == "capacity_eviction_intent" {
			intentFound = true
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if !intentFound {
		t.Fatal("unresolved retention intent was removed")
	}
}

func TestLocalJournalRejectsLossWriteBeyondTransientBudget(t *testing.T) {
	limits := DefaultLocalJournalLimits()
	limits.MaxSegmentBytes = 512
	limits.MaxLossLedgerBytes = 1024
	limits.MaxTotalBytes = int64(limits.MaxProtectedStateBytes*2+2*lossSummarySlotSize) +
		limits.MaxLossLedgerBytes + segmentFrameHeaderBytes + 2
	dir := t.TempDir()
	journal, err := OpenLocalJournal(dir, PackedColumnarCodec{Delta: true}, limits)
	if err != nil {
		t.Fatal(err)
	}
	defer journal.Close()
	entry := remediationLossEntry(t, 1)
	encoded, err := journal.makeLossEntry(entry)
	if err != nil {
		t.Fatal(err)
	}
	entryBytes, err := encodedLossEntryBytes(encoded)
	if err != nil {
		t.Fatal(err)
	}
	stats, err := journal.Stats()
	if err != nil {
		t.Fatal(err)
	}
	fillBytes := stats.TransientLimitBytes - stats.TotalBytes - entryBytes + 1
	if fillBytes <= 0 || fillBytes > limits.MaxTemporaryBytes {
		t.Fatalf("test fixture cannot fit within configured temporary budget: %d", fillBytes)
	}
	tempPath := filepath.Join(dir, "bounded-test.tmp")
	if err := os.WriteFile(tempPath, make([]byte, int(fillBytes)), 0o600); err != nil {
		t.Fatal(err)
	}
	before, err := journal.ledger.StoredBytes()
	if err != nil {
		t.Fatal(err)
	}
	if err := journal.addLoss(entry); err == nil || !strings.Contains(err.Error(), "transient") {
		t.Fatalf("loss write beyond transient budget was not rejected explicitly: %v", err)
	}
	after, err := journal.ledger.StoredBytes()
	if err != nil {
		t.Fatal(err)
	}
	if after != before {
		t.Fatalf("loss event was written despite transient-budget rejection: before=%d after=%d", before, after)
	}
}

func TestLocalJournalRejectsRecoveryWithOverBudgetTemporaryFiles(t *testing.T) {
	dir := t.TempDir()
	tempPath := filepath.Join(dir, "pending-compaction.tmp")
	if err := os.WriteFile(tempPath, make([]byte, 65), 0o600); err != nil {
		t.Fatal(err)
	}
	limits := DefaultLocalJournalLimits()
	limits.MaxTemporaryBytes = 64
	if _, err := OpenLocalJournal(dir, PackedColumnarCodec{Delta: true}, limits); err == nil ||
		!strings.Contains(err.Error(), "temporary storage exceeds") {
		t.Fatalf("recovery did not reject over-budget temporary storage: %v", err)
	}
	if _, err := os.Stat(tempPath); err != nil {
		t.Fatalf("temporary evidence changed during rejected recovery: %v", err)
	}
}

func TestLocalJournalEnforcesQuarantineBudgetBeforeRename(t *testing.T) {
	dir := t.TempDir()
	laneDir := filepath.Join(dir, "telemetry-P4")
	if err := os.MkdirAll(laneDir, 0o700); err != nil {
		t.Fatal(err)
	}
	badPath := filepath.Join(laneDir, "block-segment-malformed.ctj")
	if err := os.WriteFile(badPath, []byte("bad"), 0o600); err != nil {
		t.Fatal(err)
	}
	limits := DefaultLocalJournalLimits()
	limits.MaxQuarantineFiles = 0
	if _, err := OpenLocalJournal(dir, PackedColumnarCodec{Delta: true}, limits); err == nil {
		t.Fatal("journal opened despite a zero-file quarantine budget")
	}
	if _, err := os.Stat(badPath); err != nil {
		t.Fatalf("over-budget quarantine entry was moved before rejection: %v", err)
	}
}

func TestLocalJournalMeasuresProtectedStateWriteAmplification(t *testing.T) {
	records, _ := testDataset(t, 2)
	const appendCount = 100
	run := func(t *testing.T) LocalJournalStats {
		t.Helper()
		limits := DefaultLocalJournalLimits()
		limits.MaxBlockRecords = 10
		limits.MaxBufferedRecords = 10
		journal, err := OpenLocalJournal(t.TempDir(), PackedColumnarCodec{Delta: true}, limits)
		if err != nil {
			t.Fatal(err)
		}
		defer journal.Close()
		before, err := journal.Stats()
		if err != nil {
			t.Fatal(err)
		}
		for i := 0; i < appendCount; i++ {
			result, err := journal.Append(records[i%len(records)].Observation, RetentionP3Routine)
			if err != nil || result.State == AppendRejected {
				t.Fatalf("append %d failed: result=%+v err=%v", i, result, err)
			}
		}
		if _, err := journal.Flush(); err != nil {
			t.Fatal(err)
		}
		after, err := journal.Stats()
		if err != nil {
			t.Fatal(err)
		}
		after.ProtectedStateSyncOps -= before.ProtectedStateSyncOps
		after.ProtectedStateWriteOps -= before.ProtectedStateWriteOps
		after.ProtectedStateBytesWritten -= before.ProtectedStateBytesWritten
		return after
	}
	first := run(t)
	second := run(t)
	expectedSyncs := uint64(appendCount + appendCount/10)
	if first.ProtectedStateSyncOps != expectedSyncs ||
		first.ProtectedStateWriteOps != expectedSyncs ||
		first.ProtectedStateBytesWritten == 0 {
		t.Fatalf("unexpected protected-state persistence cost: syncs=%d writes=%d bytes=%d",
			first.ProtectedStateSyncOps, first.ProtectedStateWriteOps, first.ProtectedStateBytesWritten)
	}
	if first.ProtectedStateSyncOps != second.ProtectedStateSyncOps ||
		first.ProtectedStateBytesWritten != second.ProtectedStateBytesWritten ||
		first.TotalApplicationBytesWritten != second.TotalApplicationBytesWritten {
		t.Fatalf("identical deterministic workload produced unstable write measurements: first=%+v second=%+v",
			first, second)
	}
}

func TestLocalJournalProtectedStateFaultsDoNotExposeUnconfirmedIdentity(t *testing.T) {
	for _, faultPoint := range []string{
		"before-protected-state-write",
		"after-protected-state-write-before-sync",
		"before-protected-state-sync",
		"after-protected-state-sync",
	} {
		t.Run(faultPoint, func(t *testing.T) {
			dir := t.TempDir()
			limits := DefaultLocalJournalLimits()
			limits.MaxBlockRecords = 1
			limits.MaxBufferedRecords = 1
			journal, err := OpenLocalJournal(dir, PackedColumnarCodec{Delta: true}, limits)
			if err != nil {
				t.Fatal(err)
			}
			defer journal.Close()
			originalDevice := journal.DeviceID()
			journal.faultHook = func(point string) error {
				if point == faultPoint {
					return errors.New("injected protected-state fault")
				}
				return nil
			}
			records, _ := testDataset(t, 1)
			result, err := journal.Append(records[0].Observation, RetentionP3Routine)
			if err == nil || result.Record.ID != "" {
				t.Fatalf("failed identity reservation exposed an unconfirmed record: result=%+v err=%v",
					result, err)
			}
			if closeErr := journal.Close(); closeErr != nil {
				t.Fatal(closeErr)
			}
			recovered, err := OpenLocalJournal(dir, PackedColumnarCodec{Delta: true}, limits)
			if err != nil {
				t.Fatalf("recovery failed after %s: %v", faultPoint, err)
			}
			defer recovered.Close()
			if recovered.DeviceID() != originalDevice {
				t.Fatal("device identity changed after protected-state write failure")
			}
			if len(recovered.ProtectedState().Pending) != 0 {
				t.Fatal("recovery left an unresolved pending identity")
			}
		})
	}
}

func TestLocalJournalLossLedgerWriteFaultsRetainOneKnownOutcome(t *testing.T) {
	for _, faultPoint := range []string{
		"before-loss-ledger-write",
		"after-loss-ledger-frame-header",
		"after-loss-ledger-write-before-sync",
		"before-loss-ledger-sync",
		"after-loss-ledger-sync",
	} {
		t.Run(faultPoint, func(t *testing.T) {
			dir := t.TempDir()
			limits := DefaultLocalJournalLimits()
			journal, err := OpenLocalJournal(dir, PackedColumnarCodec{Delta: true}, limits)
			if err != nil {
				t.Fatal(err)
			}
			defer journal.Close()
			records, _ := testDataset(t, 1)
			appended, err := journal.Append(records[0].Observation, RetentionP3Routine)
			if err != nil {
				t.Fatal(err)
			}
			journal.faultHook = func(point string) error {
				if point == faultPoint {
					return errors.New("injected loss-ledger fault")
				}
				return nil
			}
			if err := journal.rejectBuffered(RetentionP3Routine, "injected test rejection"); err == nil {
				t.Fatal("loss-ledger fault was not returned")
			}
			if err := journal.Close(); err != nil {
				t.Fatal(err)
			}
			recovered, err := OpenLocalJournal(dir, PackedColumnarCodec{Delta: true}, limits)
			if err != nil {
				t.Fatal(err)
			}
			defer recovered.Close()
			identityEvents := 0
			if err := recovered.LossEvents(func(entry LossLedgerEntry) error {
				for _, identity := range entry.Records {
					if identity.ID == appended.Record.ID {
						identityEvents++
					}
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			if identityEvents != 1 || len(recovered.ProtectedState().Pending) != 0 {
				t.Fatalf("loss-ledger fault duplicated or dropped identity outcome: occurrences=%d state=%+v",
					identityEvents, recovered.ProtectedState())
			}
		})
	}
}

func TestLocalJournalDoesNotConfirmBeforeProtectedCommitAfterBlockSync(t *testing.T) {
	dir := t.TempDir()
	limits := DefaultLocalJournalLimits()
	limits.MaxBlockRecords = 1
	limits.MaxBufferedRecords = 1
	journal, err := OpenLocalJournal(dir, PackedColumnarCodec{Delta: true}, limits)
	if err != nil {
		t.Fatal(err)
	}
	defer journal.Close()
	journal.faultHook = func(point string) error {
		if point == "after-block-sync-before-protected-state" {
			return errors.New("injected post-sync protected-state interruption")
		}
		return nil
	}
	records, _ := testDataset(t, 1)
	result, err := journal.Append(records[0].Observation, RetentionP3Routine)
	if err == nil || result.State != AppendWritten {
		t.Fatalf("synchronized block was incorrectly confirmed before protected completion: result=%+v err=%v",
			result, err)
	}
	if err := journal.Close(); err != nil {
		t.Fatal(err)
	}
	recovered, err := OpenLocalJournal(dir, PackedColumnarCodec{Delta: true}, limits)
	if err != nil {
		t.Fatal(err)
	}
	defer recovered.Close()
	retained := 0
	if err := recovered.Scan(func(entry LocalJournalEntry) error {
		if entry.Record.ID == result.Record.ID {
			retained++
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if retained != 1 || len(recovered.ProtectedState().Pending) != 0 {
		t.Fatalf("durable block identity was not reconciled exactly once: retained=%d pending=%+v",
			retained, recovered.ProtectedState().Pending)
	}
}

func TestLocalJournalRetentionCannotEvictProtectedState(t *testing.T) {
	dir := t.TempDir()
	limits := DefaultLocalJournalLimits()
	limits.MaxBlockRecords = 20
	limits.MaxBufferedRecords = 20
	limits.MaxSegments = 8
	limits.MaxProtectedStateBytes = 1024
	limits.MaxLossLedgerBytes = 4096
	journal, err := OpenLocalJournal(dir, JSONLBlockCodec{}, limits)
	if err != nil {
		t.Fatal(err)
	}
	defer journal.Close()
	deviceID := journal.DeviceID()
	if err := journal.UpdateProtectedReferences("policy-retention-v1", "config-retention-v1"); err != nil {
		t.Fatal(err)
	}
	records, _ := testDataset(t, 1)
	for i := 0; i < 40; i++ {
		if _, err := journal.Append(records[0].Observation, RetentionP4Debug); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := journal.Flush(); err != nil {
		t.Fatal(err)
	}
	if _, err := journal.Append(records[0].Observation, RetentionP1Critical); err != nil {
		t.Fatal(err)
	}
	buffer := journal.buffers[RetentionP1Critical]
	payload, err := journal.codec.EncodeBlock(buffer.metadata, buffer.records)
	if err != nil {
		t.Fatal(err)
	}
	frameBytes := int64(segmentFrameHeaderBytes + 1 + len(journal.codec.Name()) + len(payload))
	stats, err := journal.Stats()
	if err != nil {
		t.Fatal(err)
	}
	rotate, err := journal.stores[RetentionP1Critical].NeedsRotation(frameBytes)
	if err != nil {
		t.Fatal(err)
	}
	_, projectedBytes, _, projectedLedger, err := journal.planEvictions(
		RetentionP1Critical, frameBytes, rotate, stats, buffer.records,
	)
	if err != nil {
		t.Fatal(err)
	}
	journal.limits.MaxTotalBytes = projectedBytes + journal.limits.MaxLossLedgerBytes - projectedLedger
	if _, err := journal.Flush(); err != nil {
		t.Fatal(err)
	}
	state := journal.ProtectedState()
	if state.DeviceID != deviceID || state.ActivePolicyRef != "policy-retention-v1" ||
		state.ActiveConfigurationRef != "config-retention-v1" {
		t.Fatalf("telemetry retention altered protected state: %+v", state)
	}
	stats, err = journal.Stats()
	if err != nil {
		t.Fatal(err)
	}
	if stats.EvictedRecords != 40 || stats.RetainedRecords != 1 {
		t.Fatalf("expected P4 eviction while retaining P1: %+v", stats)
	}
	if err := journal.Close(); err != nil {
		t.Fatal(err)
	}
	recovered, err := OpenLocalJournal(dir, JSONLBlockCodec{}, journal.limits)
	if err != nil {
		t.Fatal(err)
	}
	defer recovered.Close()
	state = recovered.ProtectedState()
	if state.DeviceID != deviceID || state.ActivePolicyRef != "policy-retention-v1" ||
		state.ActiveConfigurationRef != "config-retention-v1" {
		t.Fatalf("protected state changed across eviction recovery: %+v", state)
	}
	next, err := recovered.Append(records[0].Observation, RetentionP1Critical)
	if err != nil {
		t.Fatal(err)
	}
	if next.Record.Sequence <= state.NextSequence-1 {
		t.Fatal("sequence was reused after retention and restart")
	}
}

func TestLocalJournalEnforcesSegmentCountWithoutOverEviction(t *testing.T) {
	dir := t.TempDir()
	limits := DefaultLocalJournalLimits()
	limits.MaxBlockRecords = 1
	limits.MaxBufferedRecords = 1
	limits.MaxSegmentBytes = 512
	limits.MaxSegments = 1
	journal, err := OpenLocalJournal(dir, PackedColumnarCodec{Delta: true}, limits)
	if err != nil {
		t.Fatal(err)
	}
	defer journal.Close()
	records, _ := testDataset(t, 1)
	var accepted int
	var rejected LocalAppendResult
	for i := 0; i < 10; i++ {
		result, appendErr := journal.Append(records[i%len(records)].Observation, RetentionP3Routine)
		if appendErr != nil {
			if result.State != AppendRejected {
				t.Fatalf("segment-capacity error was not an explicit rejection: %+v %v", result, appendErr)
			}
			rejected = result
			break
		}
		accepted++
	}
	if accepted == 0 || rejected.State != AppendRejected {
		t.Fatalf("expected segment-count pressure after durable records: accepted=%d rejected=%+v", accepted, rejected)
	}
	stats, err := journal.Stats()
	if err != nil {
		t.Fatal(err)
	}
	if stats.SegmentCount > limits.MaxSegments || stats.RetainedRecords != uint64(accepted) ||
		stats.RejectedRecords != 1 {
		t.Fatalf("segment limit exceeded or same-priority data was silently evicted: %+v", stats)
	}
}

func TestLocalJournalRejectsSimultaneousByteAndSegmentPressure(t *testing.T) {
	dir := t.TempDir()
	limits := DefaultLocalJournalLimits()
	limits.MaxBlockRecords = 1
	limits.MaxBufferedRecords = 1
	limits.MaxSegments = 1
	journal, err := OpenLocalJournal(dir, PackedColumnarCodec{Delta: true}, limits)
	if err != nil {
		t.Fatal(err)
	}
	defer journal.Close()
	records, _ := testDataset(t, 1)
	first, err := journal.Append(records[0].Observation, RetentionP3Routine)
	if err != nil || first.State != AppendDurable {
		t.Fatalf("initial block did not become durable: result=%+v err=%v", first, err)
	}
	stats, err := journal.Stats()
	if err != nil {
		t.Fatal(err)
	}
	journal.limits.MaxSegmentBytes = stats.TelemetryBytes
	journal.limits.MaxTotalBytes = stats.TotalBytes + journal.limits.MaxLossLedgerBytes
	rejected, err := journal.Append(records[0].Observation, RetentionP3Routine)
	if err == nil || rejected.State != AppendRejected {
		t.Fatalf("simultaneous byte and segment pressure was not explicit: result=%+v err=%v",
			rejected, err)
	}
	if !strings.Contains(err.Error(), "capacity exceeded") {
		t.Fatalf("unexpected capacity failure: %v", err)
	}
	stats, err = journal.Stats()
	if err != nil {
		t.Fatal(err)
	}
	if stats.SegmentCount != 1 || stats.RetainedRecords != 1 || stats.EvictedRecords != 0 ||
		stats.TotalBytes > stats.TransientLimitBytes {
		t.Fatalf("simultaneous pressure exceeded bounds or lost retained data: %+v", stats)
	}
}
func remediationLossEntry(t *testing.T, sequence uint64) LossLedgerEntry {
	t.Helper()
	id, err := newUUIDv4()
	if err != nil {
		t.Fatal(err)
	}
	return LossLedgerEntry{
		Kind: "rejected_incoming", Reason: fmt.Sprintf("bounded-ledger-cycle-%03d", sequence),
		Priority: RetentionP4Debug,
		Records:  []LostRecordIdentity{{Sequence: sequence, ID: id}},
	}
}
