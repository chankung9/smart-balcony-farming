package telemetry

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestLocalJournalProtectedStateValidationClosure(t *testing.T) {
	t.Run("missing file in initialized journal", func(t *testing.T) {
		dir, limits := initializedJournalDirectory(t)
		if err := os.Remove(filepath.Join(dir, "protected-state.bin")); err != nil {
			t.Fatal(err)
		}
		if err := expectJournalOpenFailure(dir, limits); err == nil {
			t.Fatal("missing protected state silently generated a new device identity")
		}
		if _, err := os.Stat(filepath.Join(dir, "protected-state.bin")); !os.IsNotExist(err) {
			t.Fatalf("failed recovery recreated protected state: %v", err)
		}
	})

	t.Run("unexpectedly empty file", func(t *testing.T) {
		dir, limits := initializedJournalDirectory(t)
		if err := os.WriteFile(filepath.Join(dir, "protected-state.bin"), nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := expectJournalOpenFailure(dir, limits); err == nil {
			t.Fatal("empty protected state silently generated a new device identity")
		}
	})

	t.Run("both slots invalid", func(t *testing.T) {
		dir, limits := initializedJournalDirectory(t)
		invalidSlots := make([]byte, limits.MaxProtectedStateBytes*2)
		for i := range invalidSlots {
			invalidSlots[i] = 0xff
		}
		if err := os.WriteFile(filepath.Join(dir, "protected-state.bin"), invalidSlots, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := expectJournalOpenFailure(dir, limits); err == nil {
			t.Fatal("both invalid protected-state slots were accepted")
		}
	})

	t.Run("conflicting device identities", func(t *testing.T) {
		dir, limits := initializedJournalDirectory(t)
		state := readProtectedStateFixture(t, dir, limits)
		state.DeviceID = testDifferentUUID(t, state.DeviceID)
		writeProtectedStateSlotFixture(t, dir, limits, 1, 2, state)
		if err := expectJournalOpenFailure(dir, limits); err == nil {
			t.Fatal("protected-state slots with conflicting device identities were accepted")
		}
	})

	t.Run("generation gap", func(t *testing.T) {
		dir, limits := initializedJournalDirectory(t)
		state := readProtectedStateFixture(t, dir, limits)
		writeProtectedStateSlotFixture(t, dir, limits, 1, 4, state)
		if err := expectJournalOpenFailure(dir, limits); err == nil {
			t.Fatal("nonconsecutive protected-state generations were accepted")
		}
	})

	t.Run("zero sequence watermark", func(t *testing.T) {
		dir, limits := initializedJournalDirectory(t)
		state := readProtectedStateFixture(t, dir, limits)
		slot := encodeProtectedStateSlotFixture(t, limits, 2, state)
		binary.LittleEndian.PutUint64(slot[12:20], 0)
		checksumOffset := protectedStateHeader +
			int(binary.LittleEndian.Uint16(slot[40:42]))*24 +
			int(binary.LittleEndian.Uint16(slot[36:38])) +
			int(binary.LittleEndian.Uint16(slot[38:40]))
		binary.LittleEndian.PutUint32(slot[checksumOffset:checksumOffset+4],
			crc32.ChecksumIEEE(slot[:checksumOffset]))
		writeProtectedSlotBytes(t, dir, limits, 1, slot)
		if err := expectJournalOpenFailure(dir, limits); err == nil {
			t.Fatal("invalid newest sequence watermark fell back to an older state")
		}
	})

	t.Run("corrupted newest slot with unchanged watermark", func(t *testing.T) {
		dir := t.TempDir()
		limits := DefaultLocalJournalLimits()
		journal, err := OpenLocalJournal(dir, JSONLBlockCodec{}, limits)
		if err != nil {
			t.Fatal(err)
		}
		records, _ := testDataset(t, 1)
		if _, err := journal.Append(records[0].Observation, RetentionP3Routine); err != nil {
			t.Fatal(err)
		}
		newestSlot := journal.protected.slot
		slotSize := journal.protected.slotSize
		journal.failed = true
		if err := journal.Close(); err != nil {
			t.Fatal(err)
		}
		file, err := os.OpenFile(filepath.Join(dir, "protected-state.bin"), os.O_RDWR, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := file.WriteAt([]byte{0xff}, int64(newestSlot*slotSize+protectedStateHeader)); err != nil {
			_ = file.Close()
			t.Fatal(err)
		}
		if err := file.Sync(); err != nil {
			_ = file.Close()
			t.Fatal(err)
		}
		if err := file.Close(); err != nil {
			t.Fatal(err)
		}
		if err := expectJournalOpenFailure(dir, limits); err == nil {
			t.Fatal("corrupted newest slot with an unchanged sequence watermark was accepted")
		}
	})
}

func TestLocalJournalIncompleteWriteHelpersFailExplicitly(t *testing.T) {
	if _, _, err := writeAtFullCount(incompleteWriterAt{}, []byte("state"), 0); !errors.Is(err, io.ErrShortWrite) {
		t.Fatalf("protected-state writer accepted an incomplete write: %v", err)
	}
	writer := shortFrameWriter{}
	if _, _, err := writeSegmentFrameCount(writer, []byte("frame")); !errors.Is(err, io.ErrShortWrite) {
		t.Fatalf("segment-frame writer accepted an incomplete write: %v", err)
	}
}

func TestLocalJournalAbruptTerminationAfterBlockSync(t *testing.T) {
	const childMode = "TELEMETRY_CRASH_AFTER_BLOCK_SYNC"
	if dir := os.Getenv(childMode); dir != "" {
		limits := DefaultLocalJournalLimits()
		limits.MaxBlockRecords = 1
		limits.MaxBufferedRecords = 1
		journal, err := OpenLocalJournal(dir, JSONLBlockCodec{}, limits)
		if err != nil {
			t.Fatal(err)
		}
		journal.faultHook = func(point string) error {
			if point == "after-block-sync-before-protected-state" {
				fmt.Fprintln(os.Stdout, "READY:after-block-sync-before-protected-state")
				_, _ = io.Copy(io.Discard, os.Stdin)
			}
			return nil
		}
		records, _ := testDataset(t, 1)
		if _, err := journal.Append(records[0].Observation, RetentionP3Routine); err != nil {
			t.Fatal(err)
		}
		t.Fatal("child did not stop at the protected-state completion boundary")
	}

	dir := t.TempDir()
	command := exec.Command(os.Args[0], "-test.run=^TestLocalJournalAbruptTerminationAfterBlockSync$")
	command.Env = append(os.Environ(), childMode+"="+dir)
	stdout, err := command.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdin, err := command.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	line, err := bufio.NewReader(stdout).ReadString('\n')
	if err != nil || strings.TrimSpace(line) != "READY:after-block-sync-before-protected-state" {
		_ = command.Process.Kill()
		_ = command.Wait()
		t.Fatalf("child did not reach the deterministic termination boundary: line=%q err=%v", line, err)
	}
	if err := command.Process.Kill(); err != nil {
		_ = command.Wait()
		t.Fatal(err)
	}
	if err := command.Wait(); err == nil {
		t.Fatal("abruptly terminated child unexpectedly exited successfully")
	}
	_ = stdin.Close()

	limits := DefaultLocalJournalLimits()
	limits.MaxBlockRecords = 1
	limits.MaxBufferedRecords = 1
	recovered, err := OpenLocalJournal(dir, JSONLBlockCodec{}, limits)
	if err != nil {
		t.Fatalf("restart after child termination: %v", err)
	}
	defer recovered.Close()
	retained := 0
	if err := recovered.Scan(func(LocalJournalEntry) error {
		retained++
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if retained != 1 || len(recovered.ProtectedState().Pending) != 0 ||
		recovered.ProtectedState().NextSequence != 2 {
		t.Fatalf("restart failed to reconcile synchronized block exactly once: retained=%d state=%+v",
			retained, recovered.ProtectedState())
	}
}

type incompleteWriterAt struct{}

func (incompleteWriterAt) WriteAt([]byte, int64) (int, error) {
	return 0, nil
}

type shortFrameWriter struct{}

func (shortFrameWriter) Write(data []byte) (int, error) {
	return len(data) - 1, nil
}

func TestLocalJournalProtectedReferenceUpdateRecovery(t *testing.T) {
	for _, faultPoint := range []string{
		"before-protected-state-write",
		"after-protected-state-write-before-sync",
		"after-protected-state-sync",
	} {
		t.Run(faultPoint, func(t *testing.T) {
			dir := t.TempDir()
			limits := DefaultLocalJournalLimits()
			journal, err := OpenLocalJournal(dir, JSONLBlockCodec{}, limits)
			if err != nil {
				t.Fatal(err)
			}
			deviceID := journal.DeviceID()
			before := journal.ProtectedState()
			journal.faultHook = func(point string) error {
				if point == faultPoint {
					return errors.New("injected protected-reference interruption")
				}
				return nil
			}
			if err := journal.UpdateProtectedReferences("policy-new", "configuration-new"); err == nil {
				t.Fatal("interrupted protected-reference update was reported as successful")
			}
			records, _ := testDataset(t, 1)
			if _, err := journal.Append(records[0].Observation, RetentionP3Routine); err == nil {
				t.Fatal("journal remained usable after an indeterminate protected-state update")
			}
			if err := journal.Close(); err != nil {
				t.Fatal(err)
			}

			recovered, err := OpenLocalJournal(dir, JSONLBlockCodec{}, limits)
			if err != nil {
				t.Fatalf("restart after protected-reference interruption: %v", err)
			}
			defer recovered.Close()
			state := recovered.ProtectedState()
			oldReferences := state.ActivePolicyRef == before.ActivePolicyRef &&
				state.ActiveConfigurationRef == before.ActiveConfigurationRef
			newReferences := state.ActivePolicyRef == "policy-new" &&
				state.ActiveConfigurationRef == "configuration-new"
			if recovered.DeviceID() != deviceID || (!oldReferences && !newReferences) {
				t.Fatalf("restart accepted partial or inconsistent protected references: %+v", state)
			}
		})
	}
}

func TestLocalJournalSegmentCreationStorageFailureRecovers(t *testing.T) {
	dir := t.TempDir()
	limits := DefaultLocalJournalLimits()
	limits.MaxBlockRecords = 1
	limits.MaxBufferedRecords = 1
	journal, err := OpenLocalJournal(dir, JSONLBlockCodec{}, limits)
	if err != nil {
		t.Fatal(err)
	}
	deviceID := journal.DeviceID()
	journal.faultHook = func(point string) error {
		if point == "before-segment-create" {
			return errors.New("injected ENOSPC-equivalent segment creation failure")
		}
		return nil
	}
	records, _ := testDataset(t, 1)
	if _, err := journal.Append(records[0].Observation, RetentionP3Routine); err == nil {
		t.Fatal("segment creation failure was not returned")
	}
	if err := journal.Close(); err != nil {
		t.Fatal(err)
	}

	recovered, err := OpenLocalJournal(dir, JSONLBlockCodec{}, limits)
	if err != nil {
		t.Fatalf("recovery after temporary segment-creation failure: %v", err)
	}
	defer recovered.Close()
	if recovered.DeviceID() != deviceID {
		t.Fatal("device identity changed after segment-creation failure")
	}
	continued, err := recovered.Append(records[0].Observation, RetentionP3Routine)
	if err != nil {
		t.Fatalf("append after storage became available: %v", err)
	}
	if continued.Record.Sequence < 2 {
		t.Fatalf("failed allocation sequence was reused: %+v", continued.Record)
	}
}

func TestLocalJournalQuarantinesMalformedSegmentAndContinues(t *testing.T) {
	dir, limits := initializedJournalDirectory(t)
	laneDir := filepath.Join(dir, "telemetry-"+RetentionP4Debug.String())
	badPath := filepath.Join(laneDir, "block-segment-invalid")
	if err := os.WriteFile(badPath, []byte("invalid segment"), 0o600); err != nil {
		t.Fatal(err)
	}
	journal, err := OpenLocalJournal(dir, JSONLBlockCodec{}, limits)
	if err != nil {
		t.Fatalf("quarantine malformed segment: %v", err)
	}
	quarantinePath := filepath.Join(laneDir, "quarantine-block-segment-invalid")
	if _, err := os.Stat(quarantinePath); err != nil {
		t.Fatalf("quarantined segment missing: %v", err)
	}
	stats, err := journal.Stats()
	if err != nil {
		t.Fatal(err)
	}
	if stats.QuarantineFiles != 1 {
		t.Fatalf("quarantine accounting incorrect: %+v", stats)
	}
	if err := journal.Close(); err != nil {
		t.Fatal(err)
	}
	recovered, err := OpenLocalJournal(dir, JSONLBlockCodec{}, limits)
	if err != nil {
		t.Fatalf("restart with existing quarantine: %v", err)
	}
	defer recovered.Close()
	stats, err = recovered.Stats()
	if err != nil {
		t.Fatal(err)
	}
	if stats.QuarantineFiles != 1 {
		t.Fatalf("quarantined content was not preserved across restart: %+v", stats)
	}
	records, _ := testDataset(t, 1)
	if _, err := recovered.Append(records[0].Observation, RetentionP1Critical); err != nil {
		t.Fatalf("journal did not continue after quarantine: %v", err)
	}
	if _, err := recovered.Flush(); err != nil {
		t.Fatal(err)
	}
	retained := 0
	if err := recovered.Scan(func(entry LocalJournalEntry) error {
		if entry.Priority == RetentionP1Critical {
			retained++
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if retained != 1 {
		t.Fatalf("quarantine changed valid retained observations: retained=%d", retained)
	}
}

func TestLocalJournalRetentionRemovalFaultRecovery(t *testing.T) {
	for _, faultPoint := range []string{
		"before-segment-remove",
		"after-segment-remove-before-directory-sync",
	} {
		t.Run(faultPoint, func(t *testing.T) {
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
			journal.limits.MaxTotalBytes = projectedBytes +
				journal.limits.MaxLossLedgerBytes - projectedLedger
			fault := errors.New("injected retention removal boundary")
			journal.faultHook = func(point string) error {
				if point == faultPoint {
					return fault
				}
				return nil
			}
			if _, err := journal.Flush(); !errors.Is(err, fault) {
				t.Fatalf("expected injected fault at %s, got %v", faultPoint, err)
			}
			if err := journal.Close(); err != nil {
				t.Fatal(err)
			}
			recovered, err := OpenLocalJournal(dir, JSONLBlockCodec{}, journal.limits)
			if err != nil {
				t.Fatalf("restart after %s: %v", faultPoint, err)
			}
			defer recovered.Close()
			stats, err = recovered.Stats()
			if err != nil {
				t.Fatal(err)
			}
			if stats.RetainedRecords != 1 || stats.EvictedRecords != 40 {
				t.Fatalf("retention recovery did not complete exactly once: %+v", stats)
			}
			retainedPriorities := 0
			if err := recovered.Scan(func(entry LocalJournalEntry) error {
				if entry.Priority == RetentionP1Critical {
					retainedPriorities++
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			if retainedPriorities != 1 {
				t.Fatalf("incoming protected-priority block was not retained: count=%d", retainedPriorities)
			}
		})
	}
}

func expectJournalOpenFailure(dir string, limits LocalJournalLimits) error {
	journal, err := OpenLocalJournal(dir, JSONLBlockCodec{}, limits)
	if journal != nil {
		if closeErr := journal.Close(); closeErr != nil {
			return closeErr
		}
	}
	return err
}

func initializedJournalDirectory(t *testing.T) (string, LocalJournalLimits) {
	t.Helper()
	dir := t.TempDir()
	limits := DefaultLocalJournalLimits()
	journal, err := OpenLocalJournal(dir, JSONLBlockCodec{}, limits)
	if err != nil {
		t.Fatal(err)
	}
	if err := journal.Close(); err != nil {
		t.Fatal(err)
	}
	return dir, limits
}

func readProtectedStateFixture(t *testing.T, dir string, limits LocalJournalLimits) ProtectedState {
	t.Helper()
	store := &protectedStateStore{
		file:       mustOpenFile(t, filepath.Join(dir, "protected-state.bin")),
		slotSize:   limits.MaxProtectedStateBytes,
		maxPending: limits.MaxBufferedRecords,
	}
	defer store.file.Close()
	raw := make([]byte, limits.MaxProtectedStateBytes)
	n, err := store.file.ReadAt(raw, 0)
	if err != nil || n != len(raw) {
		t.Fatal(err)
	}
	state, _, _, err := decodeProtectedSlot(raw)
	if err != nil {
		t.Fatal(err)
	}
	return state
}

func mustOpenFile(t *testing.T, path string) *os.File {
	t.Helper()
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	return file
}

func testDifferentUUID(t *testing.T, current string) string {
	t.Helper()
	id, err := newUUIDv4()
	if err != nil {
		t.Fatal(err)
	}
	if id == current {
		t.Fatal("generated UUID unexpectedly matched existing device identity")
	}
	return id
}

func encodeProtectedStateSlotFixture(
	t *testing.T, limits LocalJournalLimits, generation uint64, state ProtectedState,
) []byte {
	t.Helper()
	store := protectedStateStore{
		slotSize: limits.MaxProtectedStateBytes, maxPending: limits.MaxBufferedRecords,
	}
	data, err := store.encode(state, generation)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func writeProtectedStateSlotFixture(
	t *testing.T, dir string, limits LocalJournalLimits, slot int, generation uint64, state ProtectedState,
) {
	t.Helper()
	writeProtectedSlotBytes(t, dir, limits, slot, encodeProtectedStateSlotFixture(t, limits, generation, state))
}

func writeProtectedSlotBytes(
	t *testing.T, dir string, limits LocalJournalLimits, slot int, data []byte,
) {
	t.Helper()
	file, err := os.OpenFile(filepath.Join(dir, "protected-state.bin"), os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.WriteAt(data, int64(slot*limits.MaxProtectedStateBytes)); err != nil {
		_ = file.Close()
		t.Fatal(err)
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}
