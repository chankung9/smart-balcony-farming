package telemetry

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestLocalJournalProtectedStorageFaultMatrix(t *testing.T) {
	t.Run("partial ENOSPC-equivalent state write", func(t *testing.T) {
		dir := t.TempDir()
		journal, err := OpenLocalJournal(dir, JSONLBlockCodec{}, DefaultLocalJournalLimits())
		if err != nil {
			t.Fatal(err)
		}
		deviceID := journal.DeviceID()
		injected := errors.New("injected ENOSPC-equivalent protected-state write")
		journal.protected.writerAt = &partialThenErrorWriterAt{
			file: journal.protected.file, prefix: 24, err: injected,
		}
		err = journal.UpdateProtectedReferences("policy-partial", "configuration-partial")
		if !errors.Is(err, injected) {
			t.Fatalf("partial protected-state write error was not surfaced: %v", err)
		}
		if err := journal.Close(); err != nil {
			t.Fatal(err)
		}
		if err := expectJournalOpenFailure(dir, DefaultLocalJournalLimits()); err == nil {
			t.Fatal("restart accepted a partial newest protected-state slot")
		}
		if _, err := os.Stat(filepath.Join(dir, "protected-state.bin")); err != nil {
			t.Fatalf("protected-state evidence disappeared after write failure: %v", err)
		}
		if deviceID == "" {
			t.Fatal("test setup did not initialize a device identity")
		}
	})

	t.Run("sync failure after full slot write", func(t *testing.T) {
		dir := t.TempDir()
		limits := DefaultLocalJournalLimits()
		journal, err := OpenLocalJournal(dir, JSONLBlockCodec{}, limits)
		if err != nil {
			t.Fatal(err)
		}
		deviceID := journal.DeviceID()
		before := journal.ProtectedState()
		injected := errors.New("injected protected-state sync failure")
		journal.faultHook = func(point string) error {
			if point == "before-protected-state-sync" {
				return injected
			}
			return nil
		}
		if err := journal.UpdateProtectedReferences("policy-synced", "configuration-synced"); !errors.Is(err, injected) {
			t.Fatalf("protected-state sync failure was not surfaced: %v", err)
		}
		if err := journal.Close(); err != nil {
			t.Fatal(err)
		}
		recovered, err := OpenLocalJournal(dir, JSONLBlockCodec{}, limits)
		if err != nil {
			t.Fatalf("restart after injected sync failure: %v", err)
		}
		defer recovered.Close()
		state := recovered.ProtectedState()
		oldRefs := state.ActivePolicyRef == before.ActivePolicyRef &&
			state.ActiveConfigurationRef == before.ActiveConfigurationRef
		newRefs := state.ActivePolicyRef == "policy-synced" &&
			state.ActiveConfigurationRef == "configuration-synced"
		if recovered.DeviceID() != deviceID || (!oldRefs && !newRefs) {
			t.Fatalf("sync failure produced inconsistent protected references: %+v", state)
		}
	})
}

func TestLocalJournalTelemetryStorageFaultMatrix(t *testing.T) {
	for _, faultPoint := range []string{
		"after-block-frame-header",
		"before-block-sync",
		"before-segment-create",
	} {
		t.Run(faultPoint, func(t *testing.T) {
			dir := t.TempDir()
			limits := DefaultLocalJournalLimits()
			limits.MaxBlockRecords = 1
			limits.MaxBufferedRecords = 1
			journal, err := OpenLocalJournal(dir, JSONLBlockCodec{}, limits)
			if err != nil {
				t.Fatal(err)
			}
			deviceID := journal.DeviceID()
			injected := fmt.Errorf("injected ENOSPC-equivalent %s", faultPoint)
			journal.faultHook = func(point string) error {
				if point == faultPoint {
					return injected
				}
				return nil
			}
			observations, _ := testDataset(t, 1)
			result, err := journal.Append(observations[0].Observation, RetentionP3Routine)
			if !errors.Is(err, injected) {
				t.Fatalf("expected injected fault at %s, got %v", faultPoint, err)
			}
			if result.Record.ID == "" || result.State == AppendDurable {
				t.Fatalf("failed write was not identified as unconfirmed: %+v", result)
			}
			if err := journal.Close(); err != nil {
				t.Fatal(err)
			}

			recovered, err := OpenLocalJournal(dir, JSONLBlockCodec{}, limits)
			if err != nil {
				t.Fatalf("recover after %s: %v", faultPoint, err)
			}
			if recovered.DeviceID() != deviceID {
				t.Fatal("device identity changed after telemetry storage failure")
			}
			assertRecoveredAllocationOutcome(t, recovered, result.Record, faultPoint == "before-block-sync")
			if got := allocationOutcomeCount(t, recovered, result.Record.ID); got != 1 && faultPoint != "before-block-sync" {
				t.Fatalf("interrupted allocation accounted %d times after recovery", got)
			}
			if faultPoint == "before-block-sync" &&
				allocationOutcomeCount(t, recovered, result.Record.ID) != 0 {
				t.Fatal("surviving pre-sync frame was also accounted as a loss")
			}
			stats, err := recovered.Stats()
			if err != nil {
				t.Fatal(err)
			}
			if stats.TotalBytes > stats.TransientLimitBytes {
				t.Fatalf("recovery after %s exceeded storage budget: %+v", faultPoint, stats)
			}
			beforeRestartCount := allocationOutcomeCount(t, recovered, result.Record.ID)
			if err := recovered.Close(); err != nil {
				t.Fatal(err)
			}
			restarted, err := OpenLocalJournal(dir, JSONLBlockCodec{}, limits)
			if err != nil {
				t.Fatalf("repeated restart after %s: %v", faultPoint, err)
			}
			defer restarted.Close()
			if got := allocationOutcomeCount(t, restarted, result.Record.ID); got != beforeRestartCount {
				t.Fatalf("repeated restart changed allocation accounting: before=%d after=%d",
					beforeRestartCount, got)
			}
			next, err := restarted.Append(observations[0].Observation, RetentionP3Routine)
			if err != nil {
				t.Fatalf("append after storage recovery: %v", err)
			}
			if next.Record.Sequence <= result.Record.Sequence {
				t.Fatalf("sequence reused after telemetry failure: failed=%d next=%d",
					result.Record.Sequence, next.Record.Sequence)
			}
		})
	}
}

func TestLocalJournalSegmentRotationCreationFailure(t *testing.T) {
	dir := t.TempDir()
	limits := DefaultLocalJournalLimits()
	limits.MaxBlockRecords = 1
	limits.MaxBufferedRecords = 1
	journal, err := OpenLocalJournal(dir, JSONLBlockCodec{}, limits)
	if err != nil {
		t.Fatal(err)
	}
	deviceID := journal.DeviceID()
	observations, _ := testDataset(t, 2)
	first, err := journal.Append(observations[0].Observation, RetentionP3Routine)
	if err != nil {
		t.Fatal(err)
	}
	store := journal.stores[RetentionP3Routine]
	nextID, err := newUUIDv4()
	if err != nil {
		t.Fatal(err)
	}
	nextRecord := Record{ID: nextID, Sequence: first.Record.Sequence + 1, Observation: observations[1].Observation}
	payload, err := journal.codec.EncodeBlock(metadataFor(journal.DeviceID(), observations[1].Observation), []Record{nextRecord})
	if err != nil {
		t.Fatal(err)
	}
	nextFrameBytes := int64(segmentFrameHeaderBytes + 1 + len(journal.codec.Name()) + len(payload))
	store.limits.MaxSegmentBytes = store.fileSize + nextFrameBytes - 1
	if store.limits.MaxSegmentBytes < nextFrameBytes {
		t.Fatal("test setup cannot fit one block in the rotated segment")
	}
	injected := errors.New("injected ENOSPC-equivalent rotation failure")
	journal.faultHook = func(point string) error {
		if point == "before-segment-create" {
			return injected
		}
		return nil
	}
	second, err := journal.Append(observations[1].Observation, RetentionP3Routine)
	if !errors.Is(err, injected) {
		t.Fatalf("expected rotation creation failure, got %v", err)
	}
	if second.Record.ID == "" || second.State == AppendDurable {
		t.Fatalf("rotation failure was reported durable: %+v", second)
	}
	if err := journal.Close(); err != nil {
		t.Fatal(err)
	}
	recovered, err := OpenLocalJournal(dir, JSONLBlockCodec{}, limits)
	if err != nil {
		t.Fatalf("recovery after rotation failure: %v", err)
	}
	defer recovered.Close()
	var foundFirst, foundSecond bool
	if err := recovered.Scan(func(entry LocalJournalEntry) error {
		foundFirst = foundFirst || entry.Record.ID == first.Record.ID
		foundSecond = foundSecond || entry.Record.ID == second.Record.ID
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if !foundFirst || foundSecond || allocationOutcomeCount(t, recovered, second.Record.ID) != 1 {
		t.Fatalf("rotation failure damaged prior data or lost its pending outcome: first=%v second=%v",
			foundFirst, foundSecond)
	}
	if recovered.DeviceID() != deviceID {
		t.Fatal("rotation failure changed persistent device identity")
	}
	state := recovered.ProtectedState()
	if state.NextSequence <= second.Record.Sequence || len(state.Pending) != 0 {
		t.Fatalf("rotation recovery reused sequence or left unresolved allocation: %+v", state)
	}
	stats, err := recovered.Stats()
	if err != nil {
		t.Fatal(err)
	}
	if stats.TotalBytes > stats.TransientLimitBytes {
		t.Fatalf("rotation recovery exceeded the transient storage ceiling: %+v", stats)
	}
}

func TestLocalJournalLossLedgerStorageFaultMatrix(t *testing.T) {
	for _, faultPoint := range []string{
		"before-loss-ledger-write",
		"after-loss-ledger-frame-header",
		"before-loss-ledger-sync",
	} {
		t.Run(faultPoint, func(t *testing.T) {
			dir := t.TempDir()
			limits := DefaultLocalJournalLimits()
			journal, err := OpenLocalJournal(dir, JSONLBlockCodec{}, limits)
			if err != nil {
				t.Fatal(err)
			}
			deviceID := journal.DeviceID()
			observations, _ := testDataset(t, 1)
			appended, err := journal.Append(observations[0].Observation, RetentionP3Routine)
			if err != nil {
				t.Fatal(err)
			}
			injected := fmt.Errorf("injected ENOSPC-equivalent %s", faultPoint)
			journal.faultHook = func(point string) error {
				if point == faultPoint {
					return injected
				}
				return nil
			}
			if err := journal.rejectBuffered(RetentionP3Routine, "injected loss-ledger failure"); !errors.Is(err, injected) {
				t.Fatalf("expected loss-ledger fault at %s, got %v", faultPoint, err)
			}
			if err := journal.Close(); err != nil {
				t.Fatal(err)
			}
			recovered, err := OpenLocalJournal(dir, JSONLBlockCodec{}, limits)
			if err != nil {
				t.Fatalf("recovery after %s: %v", faultPoint, err)
			}
			if recovered.DeviceID() != deviceID ||
				recovered.ProtectedState().NextSequence <= appended.Record.Sequence {
				t.Fatalf("ledger failure changed identity or reused sequence: state=%+v",
					recovered.ProtectedState())
			}
			if count := allocationOutcomeCount(t, recovered, appended.Record.ID); count != 1 {
				t.Fatalf("loss-ledger failure produced %d outcomes; want exactly one", count)
			}
			recoveredNextSequence := recovered.ProtectedState().NextSequence
			if err := recovered.Close(); err != nil {
				t.Fatal(err)
			}
			restarted, err := OpenLocalJournal(dir, JSONLBlockCodec{}, limits)
			if err != nil {
				t.Fatalf("repeated restart after %s: %v", faultPoint, err)
			}
			defer restarted.Close()
			if restarted.DeviceID() != deviceID ||
				restarted.ProtectedState().NextSequence != recoveredNextSequence {
				t.Fatalf("repeated ledger restart changed protected identity or sequence: %+v",
					restarted.ProtectedState())
			}
			if count := allocationOutcomeCount(t, restarted, appended.Record.ID); count != 1 {
				t.Fatalf("repeated restart duplicated or dropped loss accounting: %d", count)
			}
		})
	}
}

func TestLocalJournalRetentionPersistenceFaultMatrix(t *testing.T) {
	tests := []struct {
		name       string
		faultPoint string
		occurrence int
	}{
		{name: "before intent write", faultPoint: "before-loss-ledger-write", occurrence: 1},
		{name: "partial intent write", faultPoint: "after-loss-ledger-frame-header", occurrence: 1},
		{name: "after durable intent", faultPoint: "after-eviction-intent-before-remove", occurrence: 1},
		{name: "before segment removal", faultPoint: "before-segment-remove", occurrence: 1},
		{name: "after removal before directory sync", faultPoint: "after-segment-remove-before-directory-sync", occurrence: 1},
		{name: "after removal before completion", faultPoint: "after-eviction-remove-before-complete", occurrence: 1},
		{name: "before completion write", faultPoint: "before-loss-ledger-write", occurrence: 2},
		{name: "partial completion write", faultPoint: "after-loss-ledger-frame-header", occurrence: 2},
		{name: "completion sync failure", faultPoint: "before-loss-ledger-sync", occurrence: 2},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			dir, journal, limits, incoming := prepareRetentionFaultJournal(t)
			deviceID := journal.DeviceID()
			injected := fmt.Errorf("injected retention failure at %s", test.faultPoint)
			matches := 0
			journal.faultHook = func(point string) error {
				if point == test.faultPoint {
					matches++
					if matches == test.occurrence {
						return injected
					}
				}
				return nil
			}
			if _, err := journal.Flush(); !errors.Is(err, injected) {
				t.Fatalf("expected failure at %s occurrence %d, got %v",
					test.faultPoint, test.occurrence, err)
			}
			if err := journal.Close(); err != nil {
				t.Fatal(err)
			}

			recovered, err := OpenLocalJournal(dir, JSONLBlockCodec{}, limits)
			if err != nil {
				t.Fatalf("recover retention interruption: %v", err)
			}
			if recovered.DeviceID() != deviceID {
				t.Fatal("retention failure changed persistent device identity")
			}
			assertRetentionRecovered(t, recovered, incoming)
			firstCount := retentionCompletionCount(t, recovered)
			recoveredNextSequence := recovered.ProtectedState().NextSequence
			if err := recovered.Close(); err != nil {
				t.Fatal(err)
			}

			restarted, err := OpenLocalJournal(dir, JSONLBlockCodec{}, limits)
			if err != nil {
				t.Fatalf("repeat retention recovery: %v", err)
			}
			defer restarted.Close()
			if restarted.DeviceID() != deviceID ||
				restarted.ProtectedState().NextSequence != recoveredNextSequence {
				t.Fatalf("repeated retention restart changed identity or sequence: %+v",
					restarted.ProtectedState())
			}
			assertRetentionRecovered(t, restarted, incoming)
			if count := retentionCompletionCount(t, restarted); count != firstCount || count != 1 {
				t.Fatalf("repeated restart changed completion accounting: first=%d second=%d",
					firstCount, count)
			}
		})
	}
}

func prepareRetentionFaultJournal(t *testing.T) (string, *LocalJournal, LocalJournalLimits, Record) {
	t.Helper()
	return prepareRetentionFaultJournalAt(t, t.TempDir())
}

func prepareRetentionFaultJournalAt(
	t *testing.T, dir string,
) (string, *LocalJournal, LocalJournalLimits, Record) {
	t.Helper()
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
	observations, _ := testDataset(t, 1)
	for i := 0; i < 40; i++ {
		if _, err := journal.Append(observations[0].Observation, RetentionP4Debug); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := journal.Flush(); err != nil {
		t.Fatal(err)
	}
	appended, err := journal.Append(observations[0].Observation, RetentionP1Critical)
	if err != nil {
		t.Fatal(err)
	}
	buffer := journal.buffers[RetentionP1Critical]
	payload, err := journal.codec.EncodeBlock(buffer.metadata, buffer.records)
	if err != nil {
		t.Fatal(err)
	}
	frameBytes := int64(segmentFrameHeaderBytes + 1 + len(journal.codec.Name()) + len(payload))
	stats, err := journal.statsLocked()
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
	limits.MaxTotalBytes = projectedBytes + limits.MaxLossLedgerBytes - projectedLedger
	journal.limits.MaxTotalBytes = limits.MaxTotalBytes
	return dir, journal, limits, appended.Record
}

func assertRetentionRecovered(t *testing.T, journal *LocalJournal, incoming Record) {
	t.Helper()
	stats, err := journal.Stats()
	if err != nil {
		t.Fatal(err)
	}
	if stats.RetainedRecords != 1 || stats.EvictedRecords != 40 {
		t.Fatalf("retention accounting changed across recovery: %+v", stats)
	}
	if stats.TotalBytes > stats.TransientLimitBytes ||
		stats.ProtectedStateBytes > int64(journal.limits.MaxProtectedStateBytes*2) ||
		stats.LossLedgerBytes > journal.limits.MaxLossLedgerBytes {
		t.Fatalf("retention recovery violated configured storage budgets: %+v", stats)
	}
	foundIncoming := false
	p4Records := 0
	if err := journal.Scan(func(entry LocalJournalEntry) error {
		if entry.Record.ID == incoming.ID && entry.Record.Sequence == incoming.Sequence &&
			entry.Priority == RetentionP1Critical {
			foundIncoming = true
		}
		if entry.Priority == RetentionP4Debug {
			p4Records++
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if !foundIncoming || p4Records != 0 || len(journal.ProtectedState().Pending) != 0 {
		t.Fatalf("retention recovery violated incoming/source invariants: incoming=%v P4=%d state=%+v",
			foundIncoming, p4Records, journal.ProtectedState())
	}
}

func retentionCompletionCount(t *testing.T, journal *LocalJournal) int {
	t.Helper()
	count := 0
	if err := journal.LossEvents(func(entry LossLedgerEntry) error {
		if entry.Kind == "capacity_eviction_complete" && entry.KnownLostRecords == 40 {
			count++
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return count
}

func TestLocalJournalRecoveryStatePersistenceFailureIsIdempotent(t *testing.T) {
	dir := t.TempDir()
	limits := DefaultLocalJournalLimits()
	limits.MaxBlockRecords = 20
	limits.MaxBufferedRecords = 20
	journal, err := OpenLocalJournal(dir, JSONLBlockCodec{}, limits)
	if err != nil {
		t.Fatal(err)
	}
	observations, _ := testDataset(t, 1)
	appended, err := journal.Append(observations[0].Observation, RetentionP3Routine)
	if err != nil {
		t.Fatal(err)
	}
	journal.failed = true
	if err := journal.Close(); err != nil {
		t.Fatal(err)
	}

	injected := errors.New("injected recovery protected-state persistence failure")
	_, err = openLocalJournalWithFaultHook(dir, JSONLBlockCodec{}, limits, func(point string) error {
		if point == "before-protected-state-write" {
			return injected
		}
		return nil
	})
	if !errors.Is(err, injected) {
		t.Fatalf("recovery-state persistence fault was not returned: %v", err)
	}

	recovered, err := OpenLocalJournal(dir, JSONLBlockCodec{}, limits)
	if err != nil {
		t.Fatalf("retry recovery after temporary protected-state failure: %v", err)
	}
	if len(recovered.ProtectedState().Pending) != 0 ||
		allocationOutcomeCount(t, recovered, appended.Record.ID) != 1 {
		t.Fatalf("retry did not reconcile allocation exactly once: state=%+v",
			recovered.ProtectedState())
	}
	nextSequence := recovered.ProtectedState().NextSequence
	if err := recovered.Close(); err != nil {
		t.Fatal(err)
	}
	restarted, err := OpenLocalJournal(dir, JSONLBlockCodec{}, limits)
	if err != nil {
		t.Fatalf("second recovery restart: %v", err)
	}
	defer restarted.Close()
	if len(restarted.ProtectedState().Pending) != 0 ||
		restarted.ProtectedState().NextSequence != nextSequence ||
		allocationOutcomeCount(t, restarted, appended.Record.ID) != 1 {
		t.Fatalf("repeated recovery changed protected state or loss accounting: %+v",
			restarted.ProtectedState())
	}
	continued, err := restarted.Append(observations[0].Observation, RetentionP3Routine)
	if err != nil {
		t.Fatal(err)
	}
	if continued.Record.Sequence <= appended.Record.Sequence {
		t.Fatalf("recovery failure caused sequence reuse: failed=%d next=%d",
			appended.Record.Sequence, continued.Record.Sequence)
	}
}

func TestLocalJournalRecoversAfterTemporaryStorageIsRestored(t *testing.T) {
	dir := t.TempDir()
	limits := DefaultLocalJournalLimits()
	limits.MaxTemporaryBytes = 64
	journal, err := OpenLocalJournal(dir, JSONLBlockCodec{}, limits)
	if err != nil {
		t.Fatal(err)
	}
	deviceID := journal.DeviceID()
	if err := journal.Close(); err != nil {
		t.Fatal(err)
	}
	tempPath := filepath.Join(dir, "pending-compaction.tmp")
	if err := os.WriteFile(tempPath, make([]byte, 65), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenLocalJournal(dir, JSONLBlockCodec{}, limits); err == nil {
		t.Fatal("recovery accepted temporary storage beyond the configured budget")
	}
	if err := os.Remove(tempPath); err != nil {
		t.Fatal(err)
	}
	recovered, err := OpenLocalJournal(dir, JSONLBlockCodec{}, limits)
	if err != nil {
		t.Fatalf("recovery did not resume after temporary storage was restored: %v", err)
	}
	defer recovered.Close()
	stats, err := recovered.Stats()
	if err != nil {
		t.Fatal(err)
	}
	if recovered.DeviceID() != deviceID || stats.TemporaryBytes != 0 {
		t.Fatal("temporary-storage recovery changed identity or retained over-budget state")
	}
}

type partialThenErrorWriterAt struct {
	file   *os.File
	prefix int
	err    error
	wrote  bool
}

func (w *partialThenErrorWriterAt) WriteAt(data []byte, offset int64) (int, error) {
	if w.wrote {
		return 0, w.err
	}
	w.wrote = true
	if len(data) > w.prefix {
		data = data[:w.prefix]
	}
	return w.file.WriteAt(data, offset)
}

func assertRecoveredAllocationOutcome(
	t *testing.T, journal *LocalJournal, record Record, shouldBeRetained bool,
) {
	t.Helper()
	found := false
	if err := journal.Scan(func(entry LocalJournalEntry) error {
		if entry.Record.ID == record.ID && entry.Record.Sequence == record.Sequence {
			found = true
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if found != shouldBeRetained {
		t.Fatalf("recovered allocation retained=%v, want %v", found, shouldBeRetained)
	}
	if !found && allocationOutcomeCount(t, journal, record.ID) != 1 {
		t.Fatal("unretained allocation does not have exactly one loss outcome")
	}
	if journal.ProtectedState().NextSequence <= record.Sequence ||
		len(journal.ProtectedState().Pending) != 0 {
		t.Fatalf("allocation recovery rolled back or left pending state: %+v", journal.ProtectedState())
	}
}

func allocationOutcomeCount(t *testing.T, journal *LocalJournal, recordID string) int {
	t.Helper()
	count := 0
	if err := journal.LossEvents(func(entry LossLedgerEntry) error {
		for _, identity := range append(append([]LostRecordIdentity(nil), entry.Records...), entry.IncomingRecords...) {
			if identity.ID == recordID {
				count++
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return count
}
