package telemetry

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestLocalJournalIdentityProtectedStateAndCodecRestart(t *testing.T) {
	records, _ := testDataset(t, 1)
	codecs := []struct {
		name  string
		codec Codec
	}{
		{name: "R01", codec: JSONLBlockCodec{}},
		{name: "R02", codec: ColumnarCodec{}},
		{name: "R03", codec: ColumnarCodec{CBOR: true}},
		{name: "R04", codec: ColumnarProtoCodec{}},
		{name: "R05", codec: PackedColumnarCodec{}},
		{name: "R06", codec: PackedColumnarCodec{Delta: true}},
	}
	for _, candidate := range codecs {
		t.Run(candidate.name, func(t *testing.T) {
			limits := DefaultLocalJournalLimits()
			limits.MaxBlockRecords = 1
			limits.MaxBufferedRecords = 1
			dir := filepath.Join(t.TempDir(), candidate.name)
			journal, err := OpenLocalJournal(dir, candidate.codec, limits)
			if err != nil {
				t.Fatal(err)
			}
			deviceID := journal.DeviceID()
			if err := journal.UpdateProtectedReferences("policy-v1", "config-v1"); err != nil {
				t.Fatal(err)
			}
			first, err := journal.Append(records[0].Observation, RetentionP2Actuator)
			if err != nil {
				t.Fatal(err)
			}
			if first.State != AppendDurable {
				t.Fatalf("single-record block was not durably confirmed: %s", first.State)
			}
			if err := journal.Close(); err != nil {
				t.Fatal(err)
			}

			restarted, err := OpenLocalJournal(dir, candidate.codec, limits)
			if err != nil {
				t.Fatal(err)
			}
			state := restarted.ProtectedState()
			if restarted.DeviceID() != deviceID || state.ActivePolicyRef != "policy-v1" ||
				state.ActiveConfigurationRef != "config-v1" {
				t.Fatalf("protected state changed across restart: %+v", state)
			}
			var retained []LocalJournalEntry
			if err := restarted.Scan(func(entry LocalJournalEntry) error {
				retained = append(retained, entry)
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			if len(retained) != 1 || retained[0].Record.ID != first.Record.ID ||
				retained[0].Record.Sequence != first.Record.Sequence {
				t.Fatalf("record identity did not survive restart: %+v", retained)
			}
			second, err := restarted.Append(records[0].Observation, RetentionP2Actuator)
			if err != nil {
				t.Fatal(err)
			}
			if second.Record.Sequence <= first.Record.Sequence || second.Record.ID == first.Record.ID {
				t.Fatalf("sequence or identity was reused after restart: first=%+v second=%+v",
					first.Record, second.Record)
			}
			if err := restarted.Close(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestLocalJournalRecoversInterruptedRetentionAfterDurableIncomingBlock(t *testing.T) {
	records, _ := testDataset(t, 1)
	limits := DefaultLocalJournalLimits()
	limits.MaxBlockRecords = 20
	limits.MaxBufferedRecords = 20
	limits.MaxSegments = 8
	limits.MaxProtectedStateBytes = 1024
	limits.MaxLossLedgerBytes = 4096
	dir := t.TempDir()
	journal, err := OpenLocalJournal(dir, JSONLBlockCodec{}, limits)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if !journal.closed {
			_ = journal.Close()
		}
	})
	for i := 0; i < 40; i++ {
		if _, err := journal.Append(records[0].Observation, RetentionP4Debug); err != nil {
			t.Fatalf("append debug record %d: %v", i, err)
		}
	}
	if _, err := journal.Flush(); err != nil {
		t.Fatalf("flush debug records: %v", err)
	}
	if _, err := journal.Append(records[0].Observation, RetentionP1Critical); err != nil {
		t.Fatalf("buffer incoming critical record: %v", err)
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
	if projectedBytes >= stats.TotalBytes+frameBytes {
		t.Fatalf("test data does not require eviction: current=%d frame=%d projected=%d",
			stats.TotalBytes, frameBytes, projectedBytes)
	}
	journal.limits.MaxTotalBytes = projectedBytes +
		journal.limits.MaxLossLedgerBytes - projectedLedger

	fault := errors.New("simulated termination after durable eviction intent")
	journal.faultHook = func(point string) error {
		if point == "after-eviction-intent-before-remove" {
			return fault
		}
		return nil
	}
	if _, err := journal.Flush(); !errors.Is(err, fault) {
		t.Fatalf("expected injected interruption, got %v", err)
	}
	if err := journal.Close(); err != nil {
		t.Fatalf("close after injected interruption: %v", err)
	}

	recovered, err := OpenLocalJournal(dir, JSONLBlockCodec{}, journal.limits)
	if err != nil {
		t.Fatalf("recover interrupted retention: %v", err)
	}
	var retained []LocalJournalEntry
	if err := recovered.Scan(func(entry LocalJournalEntry) error {
		retained = append(retained, entry)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(retained) != 1 || retained[0].Priority != RetentionP1Critical {
		t.Fatalf("recovery did not finish the intended lower-priority eviction: %+v", retained)
	}
	stats, err = recovered.Stats()
	if err != nil {
		t.Fatal(err)
	}
	if stats.EvictedRecords != 40 || stats.RetainedRecords != 1 {
		t.Fatalf("recovered loss accounting is incorrect: %+v", stats)
	}
	if err := recovered.Close(); err != nil {
		t.Fatal(err)
	}
	recoveredAgain, err := OpenLocalJournal(dir, JSONLBlockCodec{}, journal.limits)
	if err != nil {
		t.Fatalf("repeat journal recovery: %v", err)
	}
	defer recoveredAgain.Close()
	stats, err = recoveredAgain.Stats()
	if err != nil {
		t.Fatal(err)
	}
	if stats.EvictedRecords != 40 || stats.RetainedRecords != 1 {
		t.Fatalf("repeated recovery duplicated or changed retention accounting: %+v", stats)
	}
}

func TestLocalJournalRecoversSequenceAfterAbruptProcessExit(t *testing.T) {
	const dirEnv = "COMPACT_TELEMETRY_CRASH_JOURNAL_DIR"
	dir := t.TempDir()
	limits := DefaultLocalJournalLimits()
	records, _ := testDataset(t, 1)
	journal, err := OpenLocalJournal(dir, JSONLBlockCodec{}, limits)
	if err != nil {
		t.Fatal(err)
	}
	deviceID := journal.DeviceID()
	if err := journal.Close(); err != nil {
		t.Fatal(err)
	}

	command := exec.Command(os.Args[0], "-test.run=^TestLocalJournalCrashChild$")
	command.Env = append(os.Environ(), dirEnv+"="+dir)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("abrupt-exit child failed: %v\n%s", err, output)
	}

	recovered, err := OpenLocalJournal(dir, JSONLBlockCodec{}, limits)
	if err != nil {
		t.Fatal(err)
	}
	defer recovered.Close()
	if recovered.DeviceID() != deviceID {
		t.Fatal("abrupt process exit changed persistent device identity")
	}
	var losses []LossLedgerEntry
	if err := recovered.LossEvents(func(entry LossLedgerEntry) error {
		if entry.Kind == "interrupted_buffered_allocation" {
			losses = append(losses, entry)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(losses) != 1 || len(losses[0].Records) != 1 ||
		losses[0].Records[0].Sequence != 1 || losses[0].Records[0].ID == "" {
		t.Fatalf("abruptly interrupted allocation was not explicitly recovered: %+v", losses)
	}
	next, err := recovered.Append(records[0].Observation, RetentionP3Routine)
	if err != nil {
		t.Fatal(err)
	}
	if next.Record.Sequence <= losses[0].Records[0].Sequence ||
		next.Record.ID == losses[0].Records[0].ID {
		t.Fatalf("abrupt exit caused identity or sequence reuse: %+v", next.Record)
	}
}

func TestLocalJournalCrashChild(t *testing.T) {
	dir := os.Getenv("COMPACT_TELEMETRY_CRASH_JOURNAL_DIR")
	if dir == "" {
		return
	}
	records, _ := testDataset(t, 1)
	journal, err := OpenLocalJournal(dir, JSONLBlockCodec{}, DefaultLocalJournalLimits())
	if err != nil {
		t.Fatal(err)
	}
	result, err := journal.Append(records[0].Observation, RetentionP3Routine)
	if err != nil {
		t.Fatal(err)
	}
	if result.State != AppendBuffered {
		t.Fatalf("child allocation unexpectedly reached durable state: %s", result.State)
	}
	os.Exit(0)
}

func TestLocalJournalRejectsCorruptProtectedIdentityState(t *testing.T) {
	dir := t.TempDir()
	limits := DefaultLocalJournalLimits()
	journal, err := OpenLocalJournal(dir, JSONLBlockCodec{}, limits)
	if err != nil {
		t.Fatal(err)
	}
	if err := journal.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "protected-state.bin"),
		make([]byte, limits.MaxProtectedStateBytes*2), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenLocalJournal(dir, JSONLBlockCodec{}, limits); err == nil {
		t.Fatal("corrupt identity state was silently replaced with a new device identity")
	}
}

func TestLocalJournalRejectsTamperedLossLedgerEntryIdentity(t *testing.T) {
	dir := t.TempDir()
	entry := LossLedgerEntry{ID: "tampered", Kind: "capacity_eviction_complete", Reason: "test"}
	payload, err := json.Marshal(entry)
	if err != nil {
		t.Fatal(err)
	}
	file, err := os.OpenFile(filepath.Join(dir, "loss-ledger.ctj"), os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if err := writeSegmentFrame(file, payload); err != nil {
		_ = file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenLocalJournal(dir, JSONLBlockCodec{}, DefaultLocalJournalLimits()); err == nil {
		t.Fatal("tampered loss-ledger entry ID was accepted")
	}
}

func TestLocalJournalDoesNotDuplicateInterruptedRejectionLoss(t *testing.T) {
	records, _ := testDataset(t, 1)
	limits := DefaultLocalJournalLimits()
	limits.MaxBlockRecords = 2
	limits.MaxBufferedRecords = 2
	dir := t.TempDir()
	journal, err := OpenLocalJournal(dir, JSONLBlockCodec{}, limits)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := journal.Append(records[0].Observation, RetentionP3Routine); err != nil {
		t.Fatal(err)
	}
	fault := errors.New("simulated interruption after loss-ledger sync")
	journal.faultHook = func(point string) error {
		if point == "after-rejection-loss-before-protected-state" {
			return fault
		}
		return nil
	}
	if err := journal.rejectBuffered(RetentionP3Routine, "test rejection"); !errors.Is(err, fault) {
		t.Fatalf("expected rejection interruption, got %v", err)
	}
	if err := journal.Close(); err != nil {
		t.Fatal(err)
	}
	recovered, err := OpenLocalJournal(dir, JSONLBlockCodec{}, limits)
	if err != nil {
		t.Fatal(err)
	}
	defer recovered.Close()
	rejected, interrupted := 0, 0
	if err := recovered.LossEvents(func(entry LossLedgerEntry) error {
		switch entry.Kind {
		case "rejected_incoming":
			rejected++
		case "interrupted_buffered_allocation":
			interrupted++
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if rejected != 1 || interrupted != 0 || len(recovered.ProtectedState().Pending) != 0 {
		t.Fatalf("recovery duplicated or lost rejection accounting: rejected=%d interrupted=%d state=%+v",
			rejected, interrupted, recovered.ProtectedState())
	}
}

func TestLocalJournalDoesNotConfirmBlockBeforeSynchronization(t *testing.T) {
	records, _ := testDataset(t, 1)
	limits := DefaultLocalJournalLimits()
	limits.MaxBlockRecords = 1
	limits.MaxBufferedRecords = 1
	dir := t.TempDir()
	journal, err := OpenLocalJournal(dir, JSONLBlockCodec{}, limits)
	if err != nil {
		t.Fatal(err)
	}
	fault := errors.New("simulated failure before block synchronization")
	journal.faultHook = func(point string) error {
		if point == "after-block-write-before-sync" {
			return fault
		}
		return nil
	}
	result, err := journal.Append(records[0].Observation, RetentionP3Routine)
	if !errors.Is(err, fault) {
		t.Fatalf("expected synchronization boundary failure, got %v", err)
	}
	if result.State != AppendWritten {
		t.Fatalf("unsynchronized block was reported as %s instead of written-not-confirmed", result.State)
	}
	if err := journal.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestLocalJournalRejectsLowerPriorityWhenOnlyHigherPriorityDataExists(t *testing.T) {
	records, _ := testDataset(t, 1)
	limits := DefaultLocalJournalLimits()
	limits.MaxBlockRecords = 1
	limits.MaxBufferedRecords = 1
	dir := t.TempDir()
	journal, err := OpenLocalJournal(dir, JSONLBlockCodec{}, limits)
	if err != nil {
		t.Fatal(err)
	}
	critical, err := journal.Append(records[0].Observation, RetentionP1Critical)
	if err != nil {
		t.Fatal(err)
	}
	stats, err := journal.Stats()
	if err != nil {
		t.Fatal(err)
	}
	originalMaxTotal := journal.limits.MaxTotalBytes
	journal.limits.MaxTotalBytes = stats.TotalBytes + 1
	rejected, err := journal.Append(records[0].Observation, RetentionP4Debug)
	if err == nil || rejected.State != AppendRejected {
		t.Fatalf("capacity pressure did not explicitly reject lower-priority data: result=%+v err=%v",
			rejected, err)
	}
	journal.limits.MaxTotalBytes = originalMaxTotal
	if err := journal.Close(); err != nil {
		t.Fatal(err)
	}
	recovered, err := OpenLocalJournal(dir, JSONLBlockCodec{}, journal.limits)
	if err != nil {
		t.Fatal(err)
	}
	defer recovered.Close()
	var retained []LocalJournalEntry
	if err := recovered.Scan(func(entry LocalJournalEntry) error {
		retained = append(retained, entry)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(retained) != 1 || retained[0].Record.ID != critical.Record.ID ||
		retained[0].Priority != RetentionP1Critical {
		t.Fatalf("higher-priority record was evicted: %+v", retained)
	}
	var rejectedReported bool
	if err := recovered.LossEvents(func(entry LossLedgerEntry) error {
		if entry.Kind == "rejected_incoming" && len(entry.Records) == 1 &&
			entry.Records[0].ID == rejected.Record.ID {
			rejectedReported = true
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if !rejectedReported {
		t.Fatal("rejected incoming record was not identified in persistent loss accounting")
	}
}

func TestLocalJournalIsolatesCorruptMiddleBlock(t *testing.T) {
	records, _ := testDataset(t, 1)
	limits := DefaultLocalJournalLimits()
	limits.MaxBlockRecords = 1
	limits.MaxBufferedRecords = 1
	dir := t.TempDir()
	journal, err := OpenLocalJournal(dir, JSONLBlockCodec{}, limits)
	if err != nil {
		t.Fatal(err)
	}
	var appended []Record
	for i := 0; i < 3; i++ {
		result, err := journal.Append(records[i].Observation, RetentionP3Routine)
		if err != nil {
			t.Fatal(err)
		}
		appended = append(appended, result.Record)
	}
	segment := journal.stores[RetentionP3Routine].SegmentPaths()[0]
	if err := journal.Close(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(segment)
	if err != nil {
		t.Fatal(err)
	}
	offset := 0
	for frameIndex := 0; frameIndex < 1; frameIndex++ {
		length := int(binary.LittleEndian.Uint32(data[offset+4 : offset+8]))
		offset += segmentFrameHeaderBytes + length
	}
	middleLength := int(binary.LittleEndian.Uint32(data[offset+4 : offset+8]))
	if middleLength < 1 {
		t.Fatalf("invalid middle frame length %d", middleLength)
	}
	data[offset+segmentFrameHeaderBytes+middleLength-1] ^= 0x80
	if err := os.WriteFile(segment, data, 0o600); err != nil {
		t.Fatal(err)
	}

	recovered, err := OpenLocalJournal(dir, JSONLBlockCodec{}, limits)
	if err != nil {
		t.Fatal(err)
	}
	defer recovered.Close()
	var retained []LocalJournalEntry
	if err := recovered.Scan(func(entry LocalJournalEntry) error {
		retained = append(retained, entry)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(retained) != 2 || retained[0].Record.ID != appended[0].ID ||
		retained[1].Record.ID != appended[2].ID {
		t.Fatalf("valid blocks around corruption were not isolated: %+v", retained)
	}
	var reported bool
	if err := recovered.LossEvents(func(entry LossLedgerEntry) error {
		if entry.Kind == "corrupt_or_incomplete_frame" && entry.UnknownCount {
			reported = true
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if !reported {
		t.Fatal("corrupt middle block was not explicitly reported as indeterminate loss")
	}
}

func TestLocalJournalRecoversValidBlocksAfterIncompleteFinalFrame(t *testing.T) {
	dir, segment, limits, appended := makeThreeBlockJournal(t)
	data, err := os.ReadFile(segment)
	if err != nil {
		t.Fatal(err)
	}
	lastOffset := segmentFrameOffset(t, data, 2)
	if err := os.WriteFile(segment, data[:len(data)-5], 0o600); err != nil {
		t.Fatal(err)
	}
	recovered, err := OpenLocalJournal(dir, JSONLBlockCodec{}, limits)
	if err != nil {
		t.Fatal(err)
	}
	defer recovered.Close()
	var retained []LocalJournalEntry
	if err := recovered.Scan(func(entry LocalJournalEntry) error {
		retained = append(retained, entry)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(retained) != 2 || retained[0].Record.ID != appended[0].ID ||
		retained[1].Record.ID != appended[1].ID || lastOffset >= len(data)-5 {
		t.Fatalf("incomplete final frame damaged complete preceding blocks: %+v", retained)
	}
	var reported bool
	if err := recovered.LossEvents(func(entry LossLedgerEntry) error {
		if entry.Kind == "corrupt_or_incomplete_frame" && entry.UnknownCount {
			reported = true
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if !reported {
		t.Fatal("incomplete final frame was not explicitly reported")
	}
}

func TestLocalJournalTruncatesUnlocatableCorruptFrameHeader(t *testing.T) {
	dir, segment, limits, appended := makeThreeBlockJournal(t)
	data, err := os.ReadFile(segment)
	if err != nil {
		t.Fatal(err)
	}
	middleOffset := segmentFrameOffset(t, data, 1)
	data[middleOffset] ^= 0x80
	if err := os.WriteFile(segment, data, 0o600); err != nil {
		t.Fatal(err)
	}
	recovered, err := OpenLocalJournal(dir, JSONLBlockCodec{}, limits)
	if err != nil {
		t.Fatal(err)
	}
	defer recovered.Close()
	var retained []LocalJournalEntry
	if err := recovered.Scan(func(entry LocalJournalEntry) error {
		retained = append(retained, entry)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(retained) != 1 || retained[0].Record.ID != appended[0].ID {
		t.Fatalf("recovery accepted bytes after an unlocatable frame header: %+v", retained)
	}
	var unknown bool
	if err := recovered.LossEvents(func(entry LossLedgerEntry) error {
		if entry.Kind == "corrupt_or_incomplete_frame" && entry.UnknownIdentity && entry.UnknownCount {
			unknown = true
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if !unknown {
		t.Fatal("unlocatable tail damage was not reported as unknown loss")
	}
}

func makeThreeBlockJournal(t *testing.T) (string, string, LocalJournalLimits, []Record) {
	t.Helper()
	observations, _ := testDataset(t, 1)
	limits := DefaultLocalJournalLimits()
	limits.MaxBlockRecords = 1
	limits.MaxBufferedRecords = 1
	dir := t.TempDir()
	journal, err := OpenLocalJournal(dir, JSONLBlockCodec{}, limits)
	if err != nil {
		t.Fatal(err)
	}
	var appended []Record
	for i := 0; i < 3; i++ {
		result, err := journal.Append(observations[i].Observation, RetentionP3Routine)
		if err != nil {
			t.Fatal(err)
		}
		appended = append(appended, result.Record)
	}
	segment := journal.stores[RetentionP3Routine].SegmentPaths()[0]
	if err := journal.Close(); err != nil {
		t.Fatal(err)
	}
	return dir, segment, limits, appended
}

func segmentFrameOffset(t *testing.T, data []byte, frameIndex int) int {
	t.Helper()
	offset := 0
	for index := 0; index < frameIndex; index++ {
		if offset+segmentFrameHeaderBytes > len(data) {
			t.Fatalf("frame %d header exceeds segment length", index)
		}
		length := int(binary.LittleEndian.Uint32(data[offset+4 : offset+8]))
		offset += segmentFrameHeaderBytes + length
	}
	if offset+segmentFrameHeaderBytes > len(data) {
		t.Fatalf("frame %d header exceeds segment length", frameIndex)
	}
	return offset
}
