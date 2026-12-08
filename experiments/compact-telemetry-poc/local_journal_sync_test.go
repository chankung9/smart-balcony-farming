package telemetry

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

func syncJournalFixture(
	t *testing.T, recordCount int, faultHook func(string) error,
) (*LocalJournal, LocalJournalLimits, []Record, Observation) {
	t.Helper()
	source, _ := testDataset(t, 1)
	observation := cloneObservation(source[0].Observation)
	codec := PackedColumnarCodec{Delta: true}
	deviceID, err := newUUIDv4()
	if err != nil {
		t.Fatal(err)
	}
	recordID, err := newUUIDv4()
	if err != nil {
		t.Fatal(err)
	}
	maxPayload := 0
	maxFrame := int64(0)
	for sequence := uint64(1); sequence <= 16; sequence++ {
		candidate := Record{ID: recordID, Sequence: sequence, Observation: cloneObservation(observation)}
		payload, err := codec.EncodeBlock(metadataFor(deviceID, observation), []Record{candidate})
		if err != nil {
			t.Fatal(err)
		}
		if len(payload) > maxPayload {
			maxPayload = len(payload)
		}
		frameBytes := int64(segmentFrameHeaderBytes + 1 + len(codec.Name()) + len(payload))
		if frameBytes > maxFrame {
			maxFrame = frameBytes
		}
	}
	limits := DefaultLocalJournalLimits()
	limits.MaxBlockRecords = 1
	limits.MaxBlockBytes = maxPayload
	limits.MaxSegmentBytes = maxFrame
	limits.MaxSegments = recordCount + 2
	if limits.MaxSegments < 4 {
		limits.MaxSegments = 4
	}
	dir := t.TempDir()
	var journal *LocalJournal
	if faultHook == nil {
		journal, err = OpenLocalJournal(dir, codec, limits)
	} else {
		journal, err = openLocalJournalWithFaultHook(dir, codec, limits, faultHook)
	}
	if err != nil {
		t.Fatal(err)
	}
	records := make([]Record, 0, recordCount)
	for i := 0; i < recordCount; i++ {
		result, err := journal.Append(observation, RetentionP3Routine)
		if err != nil {
			_ = journal.Close()
			t.Fatalf("append record %d: %v", i, err)
		}
		if result.State != AppendDurable {
			_ = journal.Close()
			t.Fatalf("record %d is not durable: %s", i, result.State)
		}
		records = append(records, result.Record)
	}
	stats, err := journal.Stats()
	if err != nil {
		_ = journal.Close()
		t.Fatal(err)
	}
	if stats.SegmentCount != recordCount {
		_ = journal.Close()
		t.Fatalf("fixture expected one record per segment, got %d segments for %d records",
			stats.SegmentCount, recordCount)
	}
	return journal, limits, records, observation
}

func testSyncPolicy(attempts int) RetryPolicy {
	return RetryPolicy{MaxAttempts: attempts, BaseDelay: 0, MaxDelay: 0}
}

func syncJournalSharedSegmentFixture(t *testing.T, recordCount int) (*LocalJournal, []Record) {
	t.Helper()
	source, _ := testDataset(t, 1)
	limits := DefaultLocalJournalLimits()
	limits.MaxBlockRecords = recordCount
	limits.MaxBlockBytes = MaxPayloadBytes
	limits.MaxSegmentBytes = 1 << 20
	limits.MaxSegments = 4
	journal, err := OpenLocalJournal(t.TempDir(), PackedColumnarCodec{Delta: true}, limits)
	if err != nil {
		t.Fatal(err)
	}
	records := make([]Record, 0, recordCount)
	for i := 0; i < recordCount; i++ {
		result, err := journal.Append(source[0].Observation, RetentionP3Routine)
		if err != nil {
			_ = journal.Close()
			t.Fatalf("append shared-segment record %d: %v", i, err)
		}
		records = append(records, result.Record)
	}
	if _, err := journal.Flush(); err != nil {
		_ = journal.Close()
		t.Fatal(err)
	}
	stats, err := journal.Stats()
	if err != nil || stats.SegmentCount != 1 {
		_ = journal.Close()
		t.Fatalf("expected one shared segment, stats=%+v err=%v", stats, err)
	}
	return journal, records
}

func syncJournalMixedMetadataFixture(t *testing.T) (*LocalJournal, []Record) {
	t.Helper()
	source, _ := testDataset(t, 1)
	limits := DefaultLocalJournalLimits()
	limits.MaxBlockRecords = 1
	limits.MaxSegments = 8
	journal, err := OpenLocalJournal(t.TempDir(), PackedColumnarCodec{Delta: true}, limits)
	if err != nil {
		t.Fatal(err)
	}
	base := cloneObservation(source[0].Observation)
	records := make([]Record, 0, 5)
	for i := 0; i < 5; i++ {
		observation := cloneObservation(base)
		if i == 2 || i == 3 {
			observation.ProviderID = "alternate-provider"
		}
		if i == 4 {
			observation.ProviderID = "alternate-provider"
			observation.SourceType = "sensor"
		}
		result, err := journal.Append(observation, RetentionP3Routine)
		if err != nil {
			_ = journal.Close()
			t.Fatalf("append mixed-metadata record %d: %v", i, err)
		}
		records = append(records, result.Record)
	}
	return journal, records
}

func TestSyncLocalJournalSY01NormalUploadAndCrossCodec(t *testing.T) {
	journal, records := syncJournalMixedMetadataFixture(t)
	defer func() {
		if err := journal.Close(); err != nil {
			t.Error(err)
		}
	}()
	receiver := NewReceiver(MaxPayloadBytes)
	var reconstructed []Record
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		payload, err := io.ReadAll(request.Body)
		if err != nil {
			http.Error(writer, err.Error(), http.StatusBadRequest)
			return
		}
		decoded, err := decodeSyncPayload(
			request.Header.Get("X-Telemetry-Format"),
			request.Header.Get("Content-Type"),
			request.Header.Get("X-Device-ID"),
			payload,
		)
		if err != nil {
			http.Error(writer, err.Error(), http.StatusBadRequest)
			return
		}
		reconstructed = append(reconstructed, decoded...)
		request.Body = io.NopCloser(bytes.NewReader(payload))
		receiver.ServeHTTP(writer, request)
	}))
	defer server.Close()

	summary, err := SynchronizeLocalJournal(
		context.Background(), SyncClient{HTTPClient: server.Client()}, server.URL+"/v1/telemetry",
		journal, "grouped-json", 2, testSyncPolicy(1), &LogicalScheduler{},
	)
	if err != nil {
		t.Fatal(err)
	}
	if summary.SentRecords != 5 || summary.Acknowledged != 5 || summary.RemainingRecords != 0 ||
		summary.RequestCount != 3 || receiver.AcceptedCount() != 5 {
		t.Fatalf("bounded upload did not complete as expected: %+v accepted=%d", summary, receiver.AcceptedCount())
	}
	if !reflect.DeepEqual(reconstructed, records) {
		t.Fatalf("wire decoding changed locally stored records:\n got: %#v\nwant: %#v", reconstructed, records)
	}
	stats, err := journal.Stats()
	if err != nil {
		t.Fatal(err)
	}
	if stats.RetainedRecords != 0 || stats.AcknowledgementFiles != 0 {
		t.Fatalf("fully acknowledged segments were not reclaimed: %+v", stats)
	}
}

func TestSyncLocalJournalSY02OfflineAccumulation(t *testing.T) {
	journal, limits, records, _ := syncJournalFixture(t, 5, nil)
	defer func() {
		if err := journal.Close(); err != nil {
			t.Error(err)
		}
	}()
	server := httptest.NewServer(NewReceiver(MaxPayloadBytes))
	endpoint := server.URL + "/v1/telemetry"
	server.Close()

	summary, err := SynchronizeLocalJournal(
		context.Background(), SyncClient{HTTPClient: &http.Client{}}, endpoint,
		journal, "grouped-json", 2, testSyncPolicy(1), &LogicalScheduler{},
	)
	if err == nil {
		t.Fatal("expected unavailable receiver to fail synchronization")
	}
	pending, pendingErr := journal.PendingSyncRecords()
	if pendingErr != nil {
		t.Fatal(pendingErr)
	}
	stats, statsErr := journal.Stats()
	if statsErr != nil {
		t.Fatal(statsErr)
	}
	if summary.Acknowledged != 0 || len(pending) != len(records) ||
		stats.RetainedRecords != uint64(len(records)) || stats.TotalBytes > limits.MaxTotalBytes {
		t.Fatalf("offline failure changed retained telemetry: summary=%+v pending=%d stats=%+v",
			summary, len(pending), stats)
	}
}

func TestSyncLocalJournalSY03Reconnect(t *testing.T) {
	journal, _, records, _ := syncJournalFixture(t, 4, nil)
	defer func() {
		if err := journal.Close(); err != nil {
			t.Error(err)
		}
	}()
	unavailable := httptest.NewServer(NewReceiver(MaxPayloadBytes))
	endpoint := unavailable.URL + "/v1/telemetry"
	unavailable.Close()
	if _, err := SynchronizeLocalJournal(
		context.Background(), SyncClient{HTTPClient: &http.Client{}}, endpoint,
		journal, "grouped-json", 2, testSyncPolicy(1), &LogicalScheduler{},
	); err == nil {
		t.Fatal("expected synchronization to fail while offline")
	}

	receiver := NewReceiver(MaxPayloadBytes)
	server := httptest.NewServer(receiver)
	defer server.Close()
	summary, err := SynchronizeLocalJournal(
		context.Background(), SyncClient{HTTPClient: server.Client()}, server.URL+"/v1/telemetry",
		journal, "grouped-json", 2, testSyncPolicy(1), &LogicalScheduler{},
	)
	if err != nil {
		t.Fatal(err)
	}
	if summary.SentRecords != uint64(len(records)) || summary.Acknowledged != uint64(len(records)) ||
		summary.RemainingRecords != 0 || receiver.AcceptedCount() != uint64(len(records)) {
		t.Fatalf("reconnect did not upload retained telemetry: %+v accepted=%d",
			summary, receiver.AcceptedCount())
	}
}

func TestSyncLocalJournalSY04LostAckRetryAndContentConflict(t *testing.T) {
	journal, _, records, observation := syncJournalFixture(t, 3, nil)
	defer func() {
		if err := journal.Close(); err != nil {
			t.Error(err)
		}
	}()
	receiver := NewReceiver(MaxPayloadBytes)
	server := httptest.NewServer(receiver)
	defer server.Close()
	transport := &loseFirstAcknowledgementTransport{next: server.Client().Transport}
	client := SyncClient{HTTPClient: &http.Client{Transport: transport}}
	summary, err := SynchronizeLocalJournal(
		context.Background(), client, server.URL+"/v1/telemetry",
		journal, "grouped-json", 3, testSyncPolicy(2), &LogicalScheduler{},
	)
	if err != nil {
		t.Fatal(err)
	}
	if summary.Acknowledged != 3 || summary.RemainingRecords != 0 ||
		summary.RequestCount != 2 || receiver.AcceptedCount() != 3 ||
		len(transport.payloads) != 2 || !bytes.Equal(transport.payloads[0], transport.payloads[1]) {
		t.Fatalf("lost-ACK retry was not idempotent and stable: summary=%+v accepted=%d",
			summary, receiver.AcceptedCount())
	}

	conflict := records[0]
	changedValue := *conflict.Observation.Value + 1
	conflict.Observation.Value = &changedValue
	contentType, payload, err := EncodeSyncPayload(
		"grouped-json", metadataFor(journal.DeviceID(), observation), []Record{conflict},
	)
	if err != nil {
		t.Fatal(err)
	}
	ack, _, err := SyncClient{HTTPClient: server.Client()}.Send(context.Background(),
		server.URL+"/v1/telemetry", SyncRequest{
			Format: "grouped-json", ContentType: contentType, DeviceID: journal.DeviceID(),
			BatchID: "conflicting-content", Payload: payload,
		})
	if err != nil {
		t.Fatal(err)
	}
	if len(ack.ConflictedSequences) != 1 || ack.ConflictedSequences[0] != conflict.Sequence ||
		len(ack.RejectedSequences) != 1 || receiver.AcceptedCount() != 3 {
		t.Fatalf("same-identity content conflict was not explicitly rejected: %+v", ack)
	}
}

func TestSyncLocalJournalSY05PartialAcknowledgementReclamation(t *testing.T) {
	journal, _, records, _ := syncJournalFixture(t, 3, nil)
	defer func() {
		if err := journal.Close(); err != nil {
			t.Error(err)
		}
	}()
	receiver := NewReceiver(MaxPayloadBytes)
	receiver.MaxAcceptedPerRequest = 2
	server := httptest.NewServer(receiver)
	defer server.Close()
	summary, err := SynchronizeLocalJournal(
		context.Background(), SyncClient{HTTPClient: server.Client()}, server.URL+"/v1/telemetry",
		journal, "grouped-json", 3, testSyncPolicy(1), &LogicalScheduler{},
	)
	if err != nil {
		t.Fatal(err)
	}
	pending, err := journal.PendingSyncRecords()
	if err != nil {
		t.Fatal(err)
	}
	stats, err := journal.Stats()
	if err != nil {
		t.Fatal(err)
	}
	if summary.Acknowledged != 2 || summary.RemainingRecords != 1 ||
		len(pending) != 1 || pending[0].Record.ID != records[2].ID ||
		stats.RetainedRecords != 1 || stats.SegmentCount != 1 ||
		stats.EvictedRecords != 0 ||
		receiver.AcceptedCount() != 2 {
		t.Fatalf("partial ACK reclaimed unacknowledged telemetry or retained acknowledged segments: summary=%+v pending=%+v stats=%+v",
			summary, pending, stats)
	}

	t.Run("shared segment preserves unacknowledged member", func(t *testing.T) {
		sharedJournal, sharedRecords := syncJournalSharedSegmentFixture(t, 3)
		defer func() {
			if err := sharedJournal.Close(); err != nil {
				t.Error(err)
			}
		}()
		sharedReceiver := NewReceiver(MaxPayloadBytes)
		sharedReceiver.MaxAcceptedPerRequest = 2
		sharedServer := httptest.NewServer(sharedReceiver)
		defer sharedServer.Close()
		first, err := SynchronizeLocalJournal(
			context.Background(), SyncClient{HTTPClient: sharedServer.Client()},
			sharedServer.URL+"/v1/telemetry", sharedJournal, "grouped-json", 3,
			testSyncPolicy(1), &LogicalScheduler{},
		)
		if err != nil {
			t.Fatal(err)
		}
		pending, err := sharedJournal.PendingSyncRecords()
		if err != nil {
			t.Fatal(err)
		}
		stats, err := sharedJournal.Stats()
		if err != nil {
			t.Fatal(err)
		}
		if first.Acknowledged != 2 || first.RemainingRecords != 1 ||
			len(pending) != 1 || pending[0].Record.ID != sharedRecords[2].ID ||
			stats.RetainedRecords != 3 || stats.SegmentCount != 1 ||
			stats.AcknowledgementFiles != 2 || stats.EvictedRecords != 0 {
			t.Fatalf("partial ACK reclaimed a mixed segment or retried acknowledged records: first=%+v pending=%+v stats=%+v",
				first, pending, stats)
		}
		sharedReceiver.MaxAcceptedPerRequest = 0
		second, err := SynchronizeLocalJournal(
			context.Background(), SyncClient{HTTPClient: sharedServer.Client()},
			sharedServer.URL+"/v1/telemetry", sharedJournal, "grouped-json", 3,
			testSyncPolicy(1), &LogicalScheduler{},
		)
		if err != nil {
			t.Fatal(err)
		}
		stats, err = sharedJournal.Stats()
		if err != nil {
			t.Fatal(err)
		}
		if second.Acknowledged != 1 || second.RemainingRecords != 0 ||
			stats.RetainedRecords != 0 || stats.AcknowledgementFiles != 0 ||
			sharedReceiver.AcceptedCount() != 3 {
			t.Fatalf("fully acknowledged shared segment was not safely reclaimed: second=%+v stats=%+v accepted=%d",
				second, stats, sharedReceiver.AcceptedCount())
		}
	})
}

func TestSyncLocalJournalSY06RestartRecovery(t *testing.T) {
	var injected bool
	journal, limits, records, _ := syncJournalFixture(t, 3, func(point string) error {
		if point == "after-sync-ack-persist-before-reclaim" && !injected {
			injected = true
			return errors.New("injected restart boundary")
		}
		return nil
	})
	dir := journal.dir
	deviceID := journal.DeviceID()
	receiver := NewReceiver(MaxPayloadBytes)
	server := httptest.NewServer(receiver)
	defer server.Close()
	_, err := SynchronizeLocalJournal(
		context.Background(), SyncClient{HTTPClient: server.Client()}, server.URL+"/v1/telemetry",
		journal, "grouped-json", 3, testSyncPolicy(1), &LogicalScheduler{},
	)
	if err == nil || !injected {
		_ = journal.Close()
		t.Fatalf("expected persisted-ACK reclamation interruption, injected=%v err=%v", injected, err)
	}
	beforeRestart, err := journal.Stats()
	if err != nil {
		_ = journal.Close()
		t.Fatal(err)
	}
	if beforeRestart.RetainedRecords != 3 || beforeRestart.AcknowledgementFiles != 1 {
		_ = journal.Close()
		t.Fatalf("ACK was not durably recorded before reclamation: %+v", beforeRestart)
	}
	if err := journal.Close(); err != nil {
		t.Fatal(err)
	}

	restarted, err := OpenLocalJournal(dir, PackedColumnarCodec{Delta: true}, limits)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := restarted.Close(); err != nil {
			t.Error(err)
		}
	}()
	if restarted.DeviceID() != deviceID {
		t.Fatalf("device identity changed across restart: got %s want %s", restarted.DeviceID(), deviceID)
	}
	pending, err := restarted.PendingSyncRecords()
	if err != nil {
		t.Fatal(err)
	}
	if len(pending) != 2 || pending[0].Record.ID != records[1].ID || pending[1].Record.ID != records[2].ID {
		t.Fatalf("restart did not preserve ACK state and unacknowledged records: %+v", pending)
	}
	summary, err := SynchronizeLocalJournal(
		context.Background(), SyncClient{HTTPClient: server.Client()}, server.URL+"/v1/telemetry",
		restarted, "grouped-json", 2, testSyncPolicy(1), &LogicalScheduler{},
	)
	if err != nil {
		t.Fatal(err)
	}
	if summary.Acknowledged != 2 || summary.RemainingRecords != 0 ||
		receiver.AcceptedCount() != uint64(len(records)) {
		t.Fatalf("synchronization did not resume idempotently after restart: %+v accepted=%d",
			summary, receiver.AcceptedCount())
	}
}
