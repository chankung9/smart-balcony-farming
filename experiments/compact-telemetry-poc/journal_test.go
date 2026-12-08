package telemetry

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestJournalRestartIdentityAcknowledgementAndRetention(t *testing.T) {
	record, _ := testDataset(t, 1)
	encoded, err := json.Marshal(journalDiskEntry{Record: record[0], Priority: PriorityLow})
	if err != nil {
		t.Fatal(err)
	}
	capacity := int64(len(encoded)+journalFrameOverhead)*2 - 5
	dir := t.TempDir()
	journal, err := OpenJournal(dir, capacity)
	if err != nil {
		t.Fatal(err)
	}
	deviceID := journal.DeviceID()
	first, err := journal.Enqueue(record[0].Observation, PriorityLow)
	if err != nil {
		t.Fatal(err)
	}
	second, err := journal.Enqueue(record[1].Observation, PriorityHigh)
	if err != nil {
		t.Fatal(err)
	}
	pending := journal.Pending()
	if len(pending) != 1 || pending[0].Record.ID != second.ID {
		t.Fatalf("priority retention did not retain high priority entry: %+v", pending)
	}
	report := journal.Recovery()
	if report.Evicted != 1 || len(report.Losses) != 1 || report.Losses[0].Sequence != first.Sequence {
		t.Fatalf("eviction loss was not reported: %+v", report)
	}
	if err := journal.Acknowledge(second.Sequence); err != nil {
		t.Fatal(err)
	}
	restarted, err := OpenJournal(dir, capacity)
	if err != nil {
		t.Fatal(err)
	}
	if restarted.DeviceID() != deviceID || len(restarted.Pending()) != 0 {
		t.Fatal("restart changed device identity or restored acknowledged record")
	}
	third, err := restarted.Enqueue(record[2].Observation, PriorityNormal)
	if err != nil {
		t.Fatal(err)
	}
	if third.Sequence <= second.Sequence || third.ID == second.ID {
		t.Fatalf("identity or sequence reused after restart: %+v", third)
	}
}

func TestJournalRecoversAroundCorruptSegmentsAndReportsLoss(t *testing.T) {
	records, _ := testDataset(t, 1)
	dir := t.TempDir()
	journal, err := OpenJournal(dir, 100000)
	if err != nil {
		t.Fatal(err)
	}
	first, err := journal.Enqueue(records[0].Observation, PriorityNormal)
	if err != nil {
		t.Fatal(err)
	}
	second, err := journal.Enqueue(records[1].Observation, PriorityNormal)
	if err != nil {
		t.Fatal(err)
	}
	firstPath := filepath.Join(dir, segmentName(first.Sequence))
	if err := os.WriteFile(firstPath, []byte{1, 2, 3}, 0o600); err != nil {
		t.Fatal(err)
	}
	restarted, err := OpenJournal(dir, 100000)
	if err != nil {
		t.Fatal(err)
	}
	pending := restarted.Pending()
	if len(pending) != 1 || pending[0].Record.ID != second.ID {
		t.Fatalf("corrupt segment prevented independent recovery: %+v", pending)
	}
	report := restarted.Recovery()
	if report.Corrupted != 1 || report.Incomplete != 1 || len(report.Losses) != 1 {
		t.Fatalf("corrupt data loss was not explicitly reported: %+v", report)
	}
}

func TestJournalSequenceIsPersistedBeforeFailedEnqueue(t *testing.T) {
	records, _ := testDataset(t, 1)
	dir := t.TempDir()
	journal, err := OpenJournal(dir, 1)
	if err != nil {
		t.Fatal(err)
	}

	failed, err := journal.Enqueue(records[0].Observation, PriorityNormal)
	if err == nil {
		t.Fatal("oversized record unexpectedly persisted")
	}
	restarted, err := OpenJournal(dir, 1)
	if err != nil {
		t.Fatal(err)
	}
	next, err := restarted.Enqueue(records[1].Observation, PriorityNormal)
	if err == nil {
		t.Fatal("second oversized record unexpectedly persisted")
	}
	if next.Sequence <= failed.Sequence || next.ID == failed.ID {
		t.Fatal("failed enqueue caused identity or sequence reuse")
	}
}

func TestJournalCopiesObservationValuesAcrossBoundary(t *testing.T) {
	records, _ := testDataset(t, 1)
	journal, err := OpenJournal(t.TempDir(), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	value := *records[0].Observation.Value
	observation := records[0].Observation
	observation.Value = &value
	if _, err := journal.Enqueue(observation, PriorityNormal); err != nil {
		t.Fatal(err)
	}
	value = 0.75
	pending := journal.Pending()
	if *pending[0].Record.Observation.Value != 0 {
		t.Fatal("caller mutation changed the journal's stored observation")
	}
	*pending[0].Record.Observation.Value = 0.5
	if *journal.Pending()[0].Record.Observation.Value != 0 {
		t.Fatal("pending snapshot mutation changed the journal's stored observation")
	}
}
