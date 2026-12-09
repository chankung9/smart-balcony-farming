package telemetry

import (
	"path/filepath"
	"testing"
)

func TestLocalJournalUsesRegisteredDeviceIdentityAcrossRestart(t *testing.T) {
	records, _ := testDataset(t, 1)
	limits := DefaultLocalJournalLimits()
	limits.MaxBlockRecords = 1
	limits.MaxBufferedRecords = 1
	dir := filepath.Join(t.TempDir(), "journal")
	deviceID, err := newUUIDv4()
	if err != nil {
		t.Fatal(err)
	}
	journal, err := OpenLocalJournalForDevice(dir, deviceID, JSONLBlockCodec{}, limits)
	if err != nil {
		t.Fatal(err)
	}
	if journal.DeviceID() != deviceID {
		t.Fatal("journal did not bind the registered device identity")
	}
	if err := journal.Close(); err != nil {
		t.Fatal(err)
	}

	journal, err = OpenLocalJournalForDevice(dir, deviceID, JSONLBlockCodec{}, limits)
	if err != nil {
		t.Fatal(err)
	}
	defer journal.Close()
	if journal.DeviceID() != deviceID {
		t.Fatal("registered device identity changed after restart")
	}
	otherID, err := newUUIDv4()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := OpenLocalJournalForDevice(dir, otherID, JSONLBlockCodec{}, limits); err == nil {
		t.Fatal("journal allowed a different registered identity")
	}
	if _, err := journal.Append(records[0].Observation, RetentionP3Routine); err != nil {
		t.Fatal(err)
	}
	if journal.DeviceID() != deviceID {
		t.Fatal("failed identity change altered the protected device identity")
	}
}

func TestLocalJournalRejectsInvalidConfiguredDeviceIdentity(t *testing.T) {
	if _, err := OpenLocalJournalForDevice(t.TempDir(), "not-a-uuid", JSONLBlockCodec{}, DefaultLocalJournalLimits()); err == nil {
		t.Fatal("journal accepted an invalid device identity")
	}
}
