package telemetry

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestHTTPPartialAcknowledgementDuplicatesAndOutOfOrder(t *testing.T) {
	records, metadata := testDataset(t, 2)
	receiver := NewReceiver(MaxPayloadBytes)
	receiver.MaxAcceptedPerRequest = 2
	server := httptest.NewServer(receiver)
	defer server.Close()
	contentType, payload, err := EncodeSyncPayload("grouped-json", metadata, records[:3])
	if err != nil {
		t.Fatal(err)
	}
	request := SyncRequest{Format: "grouped-json", ContentType: contentType, DeviceID: metadata.DeviceID, BatchID: "batch-a", Payload: payload}
	client := SyncClient{}
	ack, _, err := client.Send(context.Background(), server.URL+"/v1/telemetry", request)
	if err != nil {
		t.Fatal(err)
	}
	if len(ack.AcceptedSequences) != 2 || len(ack.RejectedSequences) != 1 {
		t.Fatalf("expected partial acknowledgement, got %+v", ack)
	}
	receiver.MaxAcceptedPerRequest = 0
	ack, _, err = client.Send(context.Background(), server.URL+"/v1/telemetry", request)
	if err != nil {
		t.Fatal(err)
	}
	if len(ack.AcceptedSequences) != 3 || receiver.AcceptedCount() != 3 {
		t.Fatalf("safe retry duplicated or lost records: ack=%+v accepted=%d", ack, receiver.AcceptedCount())
	}
	conflict := records[0]
	changed := *conflict.Observation.Value + 0.01
	conflict.Observation.Value = &changed
	conflictRaw, err := (JSONCodec{}).EncodeBlock(metadata, []Record{conflict})
	if err != nil {
		t.Fatal(err)
	}
	conflictRequest := SyncRequest{
		Format: "grouped-json", ContentType: ContentTypeGroupedJSON,
		DeviceID: metadata.DeviceID, BatchID: "conflict", Payload: conflictRaw,
	}
	conflictAck, _, err := client.Send(context.Background(), server.URL+"/v1/telemetry", conflictRequest)
	if err != nil {
		t.Fatal(err)
	}
	if len(conflictAck.RejectedSequences) != 1 || receiver.AcceptedCount() != 3 {
		t.Fatalf("conflicting identity was not detected: %+v", conflictAck)
	}
	outOfOrder := []Record{records[5], records[0], records[1], records[2], records[3], records[4]}
	orderedPayload, err := (JSONCodec{}).EncodeBlock(metadata, outOfOrder)
	if err != nil {
		t.Fatal(err)
	}
	outOfOrderRequest := SyncRequest{
		Format: "grouped-json", ContentType: ContentTypeGroupedJSON,
		DeviceID: metadata.DeviceID, BatchID: "out-of-order", Payload: orderedPayload,
	}
	outOfOrderAck, _, err := client.Send(context.Background(), server.URL+"/v1/telemetry", outOfOrderRequest)
	if err != nil {
		t.Fatal(err)
	}
	if outOfOrderAck.HighestContiguousSeq != 6 {
		t.Fatalf("out-of-order delivery was not reconciled: %+v", outOfOrderAck)
	}
	if !strings.Contains(ack.DurabilityBoundary, "process lifetime") {
		t.Fatalf("receiver durability boundary not reported: %q", ack.DurabilityBoundary)
	}
}

func TestHTTPRejectsUnsupportedMalformedAndOversizedRequests(t *testing.T) {
	_, metadata := testDataset(t, 1)
	server := httptest.NewServer(NewReceiver(32))
	defer server.Close()
	client := &http.Client{Timeout: time.Second}
	tests := []struct {
		name       string
		format     string
		content    string
		version    string
		payload    []byte
		wantStatus int
	}{
		{"oversized", "jsonl", ContentTypeJSONL, "1", make([]byte, 33), http.StatusRequestEntityTooLarge},
		{"malformed", "jsonl", ContentTypeJSONL, "1", []byte("{"), http.StatusBadRequest},
		{"unsupported", "jsonl", ContentTypeJSONL, "99", []byte("{}"), http.StatusUnsupportedMediaType},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			request, err := http.NewRequest(http.MethodPost, server.URL+"/v1/telemetry", strings.NewReader(string(test.payload)))
			if err != nil {
				t.Fatal(err)
			}
			request.Header.Set("Content-Type", test.content)
			request.Header.Set("X-Telemetry-Format", test.format)
			request.Header.Set("X-Format-Version", test.version)
			request.Header.Set("X-Schema-Version", "1")
			request.Header.Set("X-Device-ID", metadata.DeviceID)
			request.Header.Set("X-Batch-ID", "invalid-case")
			response, err := client.Do(request)
			if err != nil {
				t.Fatal(err)
			}
			response.Body.Close()
			if response.StatusCode != test.wantStatus {
				t.Fatalf("status %d, want %d", response.StatusCode, test.wantStatus)
			}
		})
	}
}

type failOnceTransport struct {
	calls int
	next  http.RoundTripper
}

func (t *failOnceTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	t.calls++
	if t.calls == 1 {
		return nil, errors.New("injected connection interruption")
	}
	return t.next.RoundTrip(request)
}

func TestRetryUsesStablePayloadAndInjectableLogicalSchedule(t *testing.T) {
	records, metadata := testDataset(t, 1)
	receiver := NewReceiver(MaxPayloadBytes)
	server := httptest.NewServer(receiver)
	defer server.Close()
	contentType, payload, err := EncodeSyncPayload("jsonl", metadata, records[:2])
	if err != nil {
		t.Fatal(err)
	}
	transport := &failOnceTransport{next: http.DefaultTransport}
	client := SyncClient{HTTPClient: &http.Client{Transport: transport}}
	scheduler := &LogicalScheduler{}
	result, err := client.SendWithRetry(context.Background(), server.URL+"/v1/telemetry", SyncRequest{
		Format: "jsonl", ContentType: contentType, DeviceID: metadata.DeviceID,
		BatchID: "stable-batch", Payload: payload,
	}, RetryPolicy{MaxAttempts: 3, BaseDelay: 10 * time.Millisecond, MaxDelay: 25 * time.Millisecond, Seed: 9}, scheduler)
	if err != nil {
		t.Fatal(err)
	}
	if result.Attempts != 2 || result.RetryBytes != uint64(len(payload)) ||
		result.Acknowledgement.BatchID != "stable-batch" || transport.calls != 2 || len(scheduler.Delays) != 1 {
		t.Fatalf("retry was not stable and bounded: %+v delays=%v calls=%d", result, scheduler.Delays, transport.calls)
	}
	if scheduler.Delays[0] < 10*time.Millisecond || scheduler.Delays[0] > 15*time.Millisecond {
		t.Fatalf("unexpected deterministic backoff delay %s", scheduler.Delays[0])
	}
}

type loseFirstAcknowledgementTransport struct {
	calls    int
	payloads [][]byte
	next     http.RoundTripper
}

func (t *loseFirstAcknowledgementTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	payload, err := io.ReadAll(request.Body)
	if err != nil {
		return nil, err
	}
	t.payloads = append(t.payloads, append([]byte(nil), payload...))
	request.Body = io.NopCloser(bytes.NewReader(payload))
	response, err := t.next.RoundTrip(request)
	if err != nil {
		return nil, err
	}
	t.calls++
	if t.calls == 1 {
		_, _ = io.Copy(io.Discard, response.Body)
		_ = response.Body.Close()
		return nil, errors.New("injected lost acknowledgement")
	}
	return response, nil
}

func TestLostAcknowledgementRetryIsIdempotent(t *testing.T) {
	records, metadata := testDataset(t, 1)
	receiver := NewReceiver(MaxPayloadBytes)
	server := httptest.NewServer(receiver)
	defer server.Close()
	contentType, payload, err := EncodeSyncPayload("grouped-json", metadata, records[:3])
	if err != nil {
		t.Fatal(err)
	}
	transport := &loseFirstAcknowledgementTransport{next: http.DefaultTransport}
	client := SyncClient{HTTPClient: &http.Client{Transport: transport}}
	result, err := client.SendWithRetry(context.Background(), server.URL+"/v1/telemetry", SyncRequest{
		Format: "grouped-json", ContentType: contentType, DeviceID: metadata.DeviceID,
		BatchID: "lost-ack-retry", Payload: payload,
	}, RetryPolicy{MaxAttempts: 2, BaseDelay: time.Millisecond, MaxDelay: time.Millisecond}, &LogicalScheduler{})
	if err != nil {
		t.Fatal(err)
	}
	if result.Attempts != 2 || receiver.AcceptedCount() != 3 || len(transport.payloads) != 2 ||
		!bytes.Equal(transport.payloads[0], transport.payloads[1]) {
		t.Fatalf("lost ack retry changed identities/payload or duplicated effects: %+v count=%d", result, receiver.AcceptedCount())
	}
}

func TestJournalAcknowledgesOnlyAcceptedRecords(t *testing.T) {
	records, _ := testDataset(t, 1)
	journal, err := OpenJournal(t.TempDir(), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	for _, record := range records[:3] {
		if _, err := journal.Enqueue(record.Observation, PriorityNormal); err != nil {
			t.Fatal(err)
		}
	}
	receiver := NewReceiver(MaxPayloadBytes)
	receiver.MaxAcceptedPerRequest = 2
	server := httptest.NewServer(receiver)
	defer server.Close()
	policy := RetryPolicy{MaxAttempts: 1, BaseDelay: time.Millisecond, MaxDelay: time.Millisecond}
	first, err := SynchronizeJournal(context.Background(), SyncClient{}, server.URL+"/v1/telemetry", journal, "grouped-json", 3, policy, &LogicalScheduler{})
	if err != nil {
		t.Fatal(err)
	}
	if first.Acknowledged != 2 || first.RemainingRecords != 1 || len(journal.Pending()) != 1 {
		t.Fatalf("partial ack removed unconfirmed record: %+v", first)
	}
	receiver.MaxAcceptedPerRequest = 0
	second, err := SynchronizeJournal(context.Background(), SyncClient{}, server.URL+"/v1/telemetry", journal, "grouped-json", 3, policy, &LogicalScheduler{})
	if err != nil {
		t.Fatal(err)
	}
	if second.Acknowledged != 1 || second.RemainingRecords != 0 || receiver.AcceptedCount() != 3 {
		t.Fatalf("retry did not complete remaining record: %+v", second)
	}
}

func TestAllNetworkCodecsAreAccepted(t *testing.T) {
	records, metadata := testDataset(t, 1)
	cases := []string{"jsonl", "grouped-json", "cbor-record", "cbor-block", "protobuf-record", "protobuf-block", "custom-packed"}
	for _, format := range cases {
		t.Run(format, func(t *testing.T) {
			contentType, payload, err := EncodeSyncPayload(format, metadata, records[:3])
			if err != nil {
				t.Fatal(err)
			}
			decoded, err := decodeSyncPayload(format, contentType, metadata.DeviceID, payload)
			if err != nil {
				t.Fatal(err)
			}
			if len(decoded) != 3 {
				t.Fatalf("decoded %d records", len(decoded))
			}
		})
	}
}

func TestNetworkBenchmarkMeasuresAcknowledgementsAndRetransmission(t *testing.T) {
	config := DatasetConfig{
		Name: "network-test", Seed: 3, Start: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		Duration: time.Minute, Interval: time.Minute,
		ProviderID: "synthetic", DeviceID: "network-device", SiteID: "site", Support: "container",
	}
	rows, err := RunNetworkBenchmark(config, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 7 {
		t.Fatalf("got %d network formats, want 7", len(rows))
	}
	for _, row := range rows {
		if row.AcceptedLogicalRecords != 5 || row.RetransmissionRequestCount != 1 ||
			row.RetransmissionPayloadBytes == 0 || row.RetransmissionAckBodyBytes == 0 ||
			row.TotalApplicationLayerBytes != row.SerializedPayloadBytes+row.AcknowledgementBodyBytes {
			t.Fatalf("network measurement incomplete for %s: %+v", row.Format, row)
		}
	}
}
