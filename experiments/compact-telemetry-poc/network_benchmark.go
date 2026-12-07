package telemetry

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"time"
)

type NetworkBenchmarkRow struct {
	DatasetID                  string `json:"dataset_id"`
	Format                     string `json:"format"`
	Observations               uint64 `json:"observations"`
	BatchRecords               int    `json:"batch_records"`
	BatchCount                 uint64 `json:"batch_count"`
	SerializedPayloadBytes     uint64 `json:"serialized_payload_bytes"`
	AcknowledgementBodyBytes   uint64 `json:"acknowledgement_body_bytes"`
	HTTPRequestCount           uint64 `json:"http_request_count"`
	RetransmissionPayloadBytes uint64 `json:"retransmission_payload_bytes"`
	RetransmissionAckBodyBytes uint64 `json:"retransmission_ack_body_bytes"`
	RetransmissionRequestCount uint64 `json:"retransmission_request_count"`
	TotalApplicationLayerBytes uint64 `json:"total_application_layer_bytes"`
	AcceptedLogicalRecords     uint64 `json:"accepted_logical_records"`
	MeasurementBoundary        string `json:"measurement_boundary"`
}

type networkAccountingTransport struct {
	next                  http.RoundTripper
	mu                    sync.Mutex
	loseFirstAck          bool
	firstRequestProcessed bool
	requestCount          uint64
	payloadBytes          uint64
	ackBytes              uint64
	retransPayloadBytes   uint64
	retransAckBytes       uint64
	retransRequestCount   uint64
	seenPayloads          map[string]bool
}

func (t *networkAccountingTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	payload, err := io.ReadAll(request.Body)
	if err != nil {
		return nil, err
	}
	request.Body = io.NopCloser(bytes.NewReader(payload))
	digest := sha256.Sum256(payload)
	digestText := hex.EncodeToString(digest[:])
	t.mu.Lock()
	t.requestCount++
	t.payloadBytes += uint64(len(payload))
	isRetransmission := t.seenPayloads[digestText]
	if isRetransmission {
		t.retransPayloadBytes += uint64(len(payload))
		t.retransRequestCount++
	}
	t.seenPayloads[digestText] = true
	t.mu.Unlock()
	response, err := t.next.RoundTrip(request)
	if err != nil {
		return nil, err
	}
	responseBytes, err := io.ReadAll(response.Body)
	if err != nil {
		_ = response.Body.Close()
		return nil, err
	}
	_ = response.Body.Close()
	t.mu.Lock()
	t.ackBytes += uint64(len(responseBytes))
	if isRetransmission {
		t.retransAckBytes += uint64(len(responseBytes))
	}
	drop := t.loseFirstAck && !t.firstRequestProcessed
	if drop {
		t.firstRequestProcessed = true
	}
	t.mu.Unlock()
	if drop {
		return nil, fmt.Errorf("injected lost acknowledgement after receiver acceptance")
	}
	response.Body = io.NopCloser(bytes.NewReader(responseBytes))
	response.ContentLength = int64(len(responseBytes))
	return response, nil
}

func RunNetworkBenchmark(config DatasetConfig, batchSize int) ([]NetworkBenchmarkRow, error) {
	if batchSize < 1 || batchSize > MaxBlockRecords {
		return nil, fmt.Errorf("network batch size must be between 1 and %d", MaxBlockRecords)
	}
	generator, err := NewDatasetGenerator(config)
	if err != nil {
		return nil, err
	}
	var records []Record
	for {
		record, ok, err := generator.Next()
		if err != nil {
			return nil, err
		}
		if !ok {
			break
		}
		records = append(records, record)
	}
	if len(records) == 0 {
		return nil, fmt.Errorf("network benchmark dataset is empty")
	}
	formats := []string{"jsonl", "grouped-json", "cbor-record", "cbor-block", "protobuf-record", "protobuf-block", "custom-packed"}
	var output []NetworkBenchmarkRow
	for _, format := range formats {
		receiver := NewReceiver(MaxPayloadBytes)
		server := httptest.NewServer(receiver)
		accounting := &networkAccountingTransport{
			next: http.DefaultTransport, loseFirstAck: true,
			seenPayloads: make(map[string]bool),
		}
		client := SyncClient{HTTPClient: &http.Client{Transport: accounting, Timeout: 10 * time.Second}}
		scheduler := &LogicalScheduler{}
		for start := 0; start < len(records); start += batchSize {
			end := start + batchSize
			if end > len(records) {
				end = len(records)
			}
			batch := records[start:end]
			metadata := metadataFor(config.DeviceID, batch[0].Observation)
			contentType, payload, err := EncodeSyncPayload(format, metadata, batch)
			if err != nil {
				server.Close()
				return nil, err
			}
			_, err = client.SendWithRetry(context.Background(), server.URL+"/v1/telemetry", SyncRequest{
				Format: format, ContentType: contentType, DeviceID: config.DeviceID,
				BatchID: fmt.Sprintf("%s-%d-%d", config.Name, batch[0].Sequence, batch[len(batch)-1].Sequence),
				Payload: payload,
			}, RetryPolicy{
				MaxAttempts: 2, BaseDelay: time.Millisecond, MaxDelay: time.Millisecond, Seed: config.Seed,
			}, scheduler)
			if err != nil {
				server.Close()
				return nil, fmt.Errorf("HTTP benchmark %s batch starting at %d: %w", format, batch[0].Sequence, err)
			}
		}
		server.Close()
		row := NetworkBenchmarkRow{
			DatasetID: config.Name, Format: format, Observations: uint64(len(records)),
			BatchRecords: batchSize, BatchCount: uint64((len(records) + batchSize - 1) / batchSize),
			SerializedPayloadBytes: accounting.payloadBytes, AcknowledgementBodyBytes: accounting.ackBytes,
			HTTPRequestCount: accounting.requestCount, RetransmissionPayloadBytes: accounting.retransPayloadBytes,
			RetransmissionAckBodyBytes: accounting.retransAckBytes,
			RetransmissionRequestCount: accounting.retransRequestCount,
			TotalApplicationLayerBytes: accounting.payloadBytes + accounting.ackBytes,
			AcceptedLogicalRecords:     receiver.AcceptedCount(),
			MeasurementBoundary:        "Request payload and acknowledgement body bytes at HTTP application layer; headers, TLS, and lower layers excluded. One first-request acknowledgement is deliberately lost and retried.",
		}
		if row.AcceptedLogicalRecords != uint64(len(records)) {
			return nil, fmt.Errorf("HTTP benchmark %s accepted %d of %d logical records", format, row.AcceptedLogicalRecords, len(records))
		}
		output = append(output, row)
	}
	return output, nil
}
