package telemetry

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"
)

const crashHarnessScenarioEnv = "TELEMETRY_CRASH_HARNESS_SCENARIO"

type crashHarnessReady struct {
	scenario string
	deviceID string
	recordID string
	sequence uint64
	maxTotal int64
}

func TestLocalJournalCrashBoundaryHarness(t *testing.T) {
	for _, scenario := range []string{
		"allocation",
		"block-write",
		"retention-intent",
		"retention-remove",
		"loss-compaction",
	} {
		t.Run(scenario, func(t *testing.T) {
			runLocalJournalCrashBoundary(t, scenario)
		})
	}
}

func TestLocalJournalCrashBoundaryChild(t *testing.T) {
	scenario := os.Getenv(crashHarnessScenarioEnv)
	if scenario == "" {
		t.Skip("subprocess-only crash harness worker")
	}

	dir := os.Getenv("TELEMETRY_CRASH_HARNESS_DIR")
	if dir == "" {
		t.Fatal("crash harness child is missing its journal directory")
	}
	runLocalJournalCrashHarnessChild(t, scenario, dir)
	t.Fatal("child did not stop at the selected crash boundary")
}

func runLocalJournalCrashBoundary(t *testing.T, scenario string) {
	t.Helper()
	dir := t.TempDir()
	command := exec.Command(os.Args[0], "-test.run=^TestLocalJournalCrashBoundaryChild$")
	command.Env = append(os.Environ(),
		crashHarnessScenarioEnv+"="+scenario,
		"TELEMETRY_CRASH_HARNESS_DIR="+dir,
	)
	stdout, err := command.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdin, err := command.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	command.Stderr = &stderr
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}

	type readyResult struct {
		line string
		err  error
	}
	readyChannel := make(chan readyResult, 1)
	go func() {
		line, readErr := bufio.NewReader(stdout).ReadString('\n')
		readyChannel <- readyResult{line: line, err: readErr}
	}()

	readyTimer := time.NewTimer(30 * time.Second)
	defer readyTimer.Stop()
	var line string
	select {
	case result := <-readyChannel:
		line = result.line
		if result.err != nil {
			stopCrashHarnessChild(t, command, stdin)
			t.Fatalf("child did not reach %s boundary: line=%q err=%v stderr=%s",
				scenario, line, result.err, stderr.String())
		}
	case <-readyTimer.C:
		stopCrashHarnessChild(t, command, stdin)
		t.Fatalf("child did not reach %s boundary within 30 seconds; stderr=%s",
			scenario, stderr.String())
	}

	ready, err := parseCrashHarnessReady(line)
	if err != nil {
		stopCrashHarnessChild(t, command, stdin)
		t.Fatalf("invalid child boundary confirmation %q: %v; stderr=%s",
			line, err, stderr.String())
	}
	if ready.scenario != scenario || ready.deviceID == "" {
		stopCrashHarnessChild(t, command, stdin)
		t.Fatalf("child confirmed unexpected or incomplete boundary: %+v", ready)
	}

	if err := command.Process.Kill(); err != nil {
		_ = stdin.Close()
		_ = command.Wait()
		t.Fatalf("abruptly terminate child at %s: %v", scenario, err)
	}
	_ = stdin.Close()
	waitChannel := make(chan error, 1)
	go func() { waitChannel <- command.Wait() }()
	select {
	case waitErr := <-waitChannel:
		if waitErr == nil || command.ProcessState == nil || command.ProcessState.Success() {
			t.Fatalf("child at %s did not exit from abrupt termination: %v", scenario, waitErr)
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("child at %s did not exit within 5 seconds after termination", scenario)
	}

	limits := crashHarnessLimits(scenario, ready.maxTotal)
	recovered, err := OpenLocalJournal(dir, JSONLBlockCodec{}, limits)
	if err != nil {
		t.Fatalf("reopen after abrupt %s termination: %v; child stderr=%s",
			scenario, err, stderr.String())
	}
	recoveredClosed := false
	defer func() {
		if !recoveredClosed {
			_ = recovered.Close()
		}
	}()
	if recovered.DeviceID() != ready.deviceID {
		t.Fatalf("device identity changed after %s: got=%s want=%s",
			scenario, recovered.DeviceID(), ready.deviceID)
	}
	state := recovered.ProtectedState()
	if state.NextSequence <= ready.sequence {
		t.Fatalf("%s reused or failed to advance exposed sequence %d: %+v",
			scenario, ready.sequence, state)
	}
	if len(state.Pending) != 0 {
		t.Fatalf("%s left unresolved allocation state after recovery: %+v", scenario, state.Pending)
	}

	firstStats, err := recovered.Stats()
	if err != nil {
		t.Fatal(err)
	}
	firstOutcomeCount := -1
	switch scenario {
	case "allocation":
		firstOutcomeCount = allocationOutcomeCount(t, recovered, ready.recordID)
		if firstOutcomeCount != 1 {
			t.Fatalf("interrupted allocation outcomes=%d; want exactly one; ready=%+v state=%+v stats=%+v",
				firstOutcomeCount, ready, state, firstStats)
		}
	case "block-write":
		retained := crashHarnessHasRecord(t, recovered, ready.recordID, ready.sequence)
		firstOutcomeCount = allocationOutcomeCount(t, recovered, ready.recordID)
		if retained == (firstOutcomeCount != 0) || firstOutcomeCount > 1 {
			t.Fatalf("pre-sync record has neither one recoverable state nor one explicit loss: retained=%v outcomes=%d",
				retained, firstOutcomeCount)
		}
	case "block-sync":
		if !crashHarnessHasRecord(t, recovered, ready.recordID, ready.sequence) ||
			allocationOutcomeCount(t, recovered, ready.recordID) != 0 {
			t.Fatalf("synchronized record was not recovered exactly once: id=%s", ready.recordID)
		}
	case "retention-intent", "retention-remove":
		assertRetentionRecovered(t, recovered, Record{ID: ready.recordID, Sequence: ready.sequence})
		if count := retentionCompletionCount(t, recovered); count != 1 {
			t.Fatalf("%s recovery recorded %d retention completions; want one", scenario, count)
		}
	case "loss-compaction":
		if firstStats.LossSummary.Compactions == 0 || firstStats.RejectedRecords == 0 {
			t.Fatalf("interrupted compaction did not preserve compacted loss accounting: %+v", firstStats)
		}
	default:
		t.Fatalf("unsupported crash harness scenario %q", scenario)
	}

	if err := recovered.Close(); err != nil {
		t.Fatal(err)
	}
	recoveredClosed = true
	restarted, err := OpenLocalJournal(dir, JSONLBlockCodec{}, limits)
	if err != nil {
		t.Fatalf("repeated restart after %s: %v", scenario, err)
	}
	defer restarted.Close()
	if restarted.DeviceID() != ready.deviceID ||
		restarted.ProtectedState().NextSequence != state.NextSequence ||
		len(restarted.ProtectedState().Pending) != 0 {
		t.Fatalf("repeated %s restart changed protected identity or sequence state: %+v",
			scenario, restarted.ProtectedState())
	}
	secondStats, err := restarted.Stats()
	if err != nil {
		t.Fatal(err)
	}
	if secondStats.RejectedRecords != firstStats.RejectedRecords ||
		secondStats.EvictedRecords != firstStats.EvictedRecords ||
		secondStats.LossSummary.Compactions != firstStats.LossSummary.Compactions {
		t.Fatalf("repeated %s restart duplicated or changed loss accounting: first=%+v second=%+v",
			scenario, firstStats, secondStats)
	}
	switch scenario {
	case "allocation", "block-write":
		if count := allocationOutcomeCount(t, restarted, ready.recordID); count != firstOutcomeCount {
			t.Fatalf("repeated %s restart changed record outcome count", scenario)
		}
	case "block-sync":
		if !crashHarnessHasRecord(t, restarted, ready.recordID, ready.sequence) {
			t.Fatalf("repeated restart lost synchronized record %s", ready.recordID)
		}
	case "retention-intent", "retention-remove":
		assertRetentionRecovered(t, restarted, Record{ID: ready.recordID, Sequence: ready.sequence})
		if count := retentionCompletionCount(t, restarted); count != 1 {
			t.Fatalf("repeated retention restart duplicated completion: %d", count)
		}
	}
	if err := restarted.UpdateProtectedReferences("crash-harness-recovered", "crash-harness-recovered"); err != nil {
		t.Fatalf("safe operation after %s recovery failed: %v", scenario, err)
	}
}

func stopCrashHarnessChild(t *testing.T, command *exec.Cmd, stdin io.Closer) {
	t.Helper()
	if command.Process != nil {
		_ = command.Process.Kill()
	}
	_ = stdin.Close()
	_ = command.Wait()
}

func parseCrashHarnessReady(line string) (crashHarnessReady, error) {
	fields := strings.Split(strings.TrimSpace(line), "|")
	if len(fields) != 6 || fields[0] != "READY" {
		return crashHarnessReady{}, fmt.Errorf("expected six READY fields, got %d", len(fields))
	}
	sequence, err := strconv.ParseUint(fields[4], 10, 64)
	if err != nil {
		return crashHarnessReady{}, fmt.Errorf("parse sequence: %w", err)
	}
	maxTotal, err := strconv.ParseInt(fields[5], 10, 64)
	if err != nil {
		return crashHarnessReady{}, fmt.Errorf("parse capacity limit: %w", err)
	}
	return crashHarnessReady{
		scenario: fields[1],
		deviceID: fields[2],
		recordID: fields[3],
		sequence: sequence,
		maxTotal: maxTotal,
	}, nil
}

func crashHarnessLimits(scenario string, maxTotal int64) LocalJournalLimits {
	limits := DefaultLocalJournalLimits()
	switch scenario {
	case "block-write", "block-sync":
		limits.MaxBlockRecords = 1
		limits.MaxBufferedRecords = 1
	case "retention-intent", "retention-remove":
		limits.MaxBlockRecords = 20
		limits.MaxBufferedRecords = 20
		limits.MaxSegments = 8
		limits.MaxProtectedStateBytes = 1024
		limits.MaxLossLedgerBytes = 4096
		limits.MaxTotalBytes = maxTotal
	case "loss-compaction":
		limits.MaxLossLedgerBytes = 2048
	}
	return limits
}

func runLocalJournalCrashHarnessChild(t *testing.T, scenario, dir string) {
	t.Helper()
	limits := crashHarnessLimits(scenario, 0)
	var journal *LocalJournal
	var boundaryRecord Record
	switch scenario {
	case "allocation", "block-write", "block-sync":
		var err error
		journal, err = OpenLocalJournal(dir, JSONLBlockCodec{}, limits)
		if err != nil {
			t.Fatal(err)
		}
		defer journal.Close()
	case "retention-intent", "retention-remove":
		_, journal, limits, boundaryRecord = prepareRetentionFaultJournalAt(t, dir)
	case "loss-compaction":
		var err error
		journal, err = OpenLocalJournal(dir, JSONLBlockCodec{}, limits)
		if err != nil {
			t.Fatal(err)
		}
		defer journal.Close()
		state := journal.protected.State()
		state.NextSequence = 101
		if err := journal.protected.Update(state); err != nil {
			t.Fatal(err)
		}
	default:
		t.Fatalf("unknown child crash scenario %q", scenario)
	}

	target := map[string]string{
		"allocation":       "after-protected-state-sync",
		"block-write":      "after-block-write-before-sync",
		"block-sync":       "after-block-sync-before-protected-state",
		"retention-intent": "after-eviction-intent-before-remove",
		"retention-remove": "after-eviction-remove-before-complete",
		"loss-compaction":  "after-loss-summary-commit",
	}[scenario]
	journal.faultHook = func(point string) error {
		if point != target {
			return nil
		}
		state := crashHarnessProtectedStateOnDisk(journal)
		recordID := boundaryRecord.ID
		sequence := boundaryRecord.Sequence
		if len(state.Pending) > 0 {
			pending := state.Pending[len(state.Pending)-1]
			recordID = pending.ID
			sequence = pending.Sequence
		}
		fmt.Fprintf(os.Stdout, "READY|%s|%s|%s|%d|%d\n",
			scenario, state.DeviceID, recordID, sequence, journal.limits.MaxTotalBytes)
		_, _ = io.Copy(io.Discard, os.Stdin)
		return fmt.Errorf("crash harness released at %s", point)
	}

	switch scenario {
	case "allocation", "block-write", "block-sync":
		observations, _ := testDataset(t, 1)
		if _, err := journal.Append(observations[0].Observation, RetentionP3Routine); err != nil {
			t.Fatalf("trigger %s boundary: %v", scenario, err)
		}
	case "retention-intent", "retention-remove":
		if _, err := journal.Flush(); err != nil {
			t.Fatalf("trigger %s boundary: %v", scenario, err)
		}
	case "loss-compaction":
		for sequence := uint64(1); sequence <= 100; sequence++ {
			entry := remediationLossEntry(t, sequence)
			boundaryRecord = Record{
				ID:       entry.Records[0].ID,
				Sequence: entry.Records[0].Sequence,
			}
			if err := journal.addLoss(entry); err != nil {
				t.Fatalf("trigger loss compaction at sequence %d: %v", sequence, err)
			}
		}
	}
}

func crashHarnessHasRecord(t *testing.T, journal *LocalJournal, id string, sequence uint64) bool {
	t.Helper()
	found := false
	if err := journal.Scan(func(entry LocalJournalEntry) error {
		if entry.Record.ID == id && entry.Record.Sequence == sequence {
			found = true
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return found
}

func crashHarnessProtectedStateOnDisk(journal *LocalJournal) ProtectedState {
	var newest ProtectedState
	var newestGeneration uint64
	raw := make([]byte, journal.protected.slotSize)
	for slot := 0; slot < 2; slot++ {
		n, err := journal.protected.file.ReadAt(raw, int64(slot*journal.protected.slotSize))
		if err != nil || n != len(raw) {
			continue
		}
		state, generation, empty, err := decodeProtectedSlot(raw)
		if err == nil && !empty && generation > newestGeneration {
			newest = state
			newestGeneration = generation
		}
	}
	if newestGeneration == 0 {
		return journal.protected.State()
	}
	return newest
}
