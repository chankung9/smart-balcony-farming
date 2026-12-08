package telemetry

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	ContentTypeJSONL       = "application/x-ndjson"
	ContentTypeGroupedJSON = "application/vnd.telemetry.grouped+json"
	ContentTypeCBOR        = "application/vnd.telemetry+cbor"
	ContentTypeProtobuf    = "application/vnd.telemetry+protobuf"
	ContentTypeCustom      = "application/vnd.telemetry.custom"
)

const MaxRetryAttempts = 16
const MaxReceiverRecords = 100000
const MaxRequestHeaderBytes = 16 << 10

type SyncAcknowledgement struct {
	BatchID              string   `json:"batch_id"`
	AcceptedSequences    []uint64 `json:"accepted_sequences"`
	RejectedSequences    []uint64 `json:"rejected_sequences,omitempty"`
	ConflictedSequences  []uint64 `json:"conflicted_sequences,omitempty"`
	HighestContiguousSeq uint64   `json:"highest_contiguous_sequence"`
	DurabilityBoundary   string   `json:"durability_boundary"`
}

type Receiver struct {
	mu                    sync.Mutex
	MaxPayloadBytes       int64
	MaxAcceptedPerRequest int
	MaxAcceptedRecords    uint64
	records               map[string]string
	sequences             map[string]map[uint64]bool
	highestContiguous     map[string]uint64
	acceptedCount         uint64
}

func NewReceiver(maxPayloadBytes int64) *Receiver {
	return &Receiver{
		MaxPayloadBytes: maxPayloadBytes, MaxAcceptedRecords: MaxReceiverRecords,
		records: make(map[string]string), sequences: make(map[string]map[uint64]bool),
		highestContiguous: make(map[string]uint64),
	}
}

func (r *Receiver) ServeHTTP(writer http.ResponseWriter, request *http.Request) {
	if request.Method != http.MethodPost || request.URL.Path != "/v1/telemetry" {
		http.Error(writer, "not found", http.StatusNotFound)
		return
	}
	headerBytes := 0
	for name, values := range request.Header {
		headerBytes += len(name)
		for _, value := range values {
			headerBytes += len(value)
		}
	}
	if headerBytes > MaxRequestHeaderBytes {
		http.Error(writer, "request headers exceed configured maximum", http.StatusRequestHeaderFieldsTooLarge)
		return
	}
	if r.MaxPayloadBytes <= 0 || r.MaxPayloadBytes > MaxPayloadBytes ||
		r.MaxAcceptedRecords == 0 || r.MaxAcceptedRecords > MaxReceiverRecords {
		http.Error(writer, "receiver payload limit must be within supported bounds", http.StatusInternalServerError)
		return
	}
	format := request.Header.Get("X-Telemetry-Format")
	if request.Header.Get("X-Format-Version") != strconv.Itoa(FormatVersion) ||
		request.Header.Get("X-Schema-Version") != strconv.Itoa(SchemaVersion) {
		http.Error(writer, "unsupported format or schema version", http.StatusUnsupportedMediaType)
		return
	}
	deviceID := request.Header.Get("X-Device-ID")
	batchID := request.Header.Get("X-Batch-ID")
	if deviceID == "" || batchID == "" || len(deviceID) > 128 || len(batchID) > 128 {
		http.Error(writer, "device and batch identity are required", http.StatusBadRequest)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(writer, request.Body, r.MaxPayloadBytes))
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			http.Error(writer, "payload exceeds configured maximum", http.StatusRequestEntityTooLarge)
			return
		}
		http.Error(writer, "malformed request body", http.StatusBadRequest)
		return
	}
	records, err := decodeSyncPayload(format, request.Header.Get("Content-Type"), deviceID, body)
	if err != nil {
		http.Error(writer, err.Error(), http.StatusBadRequest)
		return
	}
	if len(records) == 0 || len(records) > MaxBlockRecords {
		http.Error(writer, "batch record count outside supported bounds", http.StatusBadRequest)
		return
	}
	ack := r.accept(deviceID, batchID, records)
	writer.Header().Set("Content-Type", "application/json")
	writer.WriteHeader(http.StatusOK)
	if err := json.NewEncoder(writer).Encode(ack); err != nil {
		return
	}
}

func (r *Receiver) accept(deviceID, batchID string, records []Record) SyncAcknowledgement {
	r.mu.Lock()
	defer r.mu.Unlock()
	ack := SyncAcknowledgement{
		BatchID: batchID, DurabilityBoundary: "in-memory receiver process lifetime only",
	}
	limit := len(records)
	if r.MaxAcceptedPerRequest > 0 && limit > r.MaxAcceptedPerRequest {
		limit = r.MaxAcceptedPerRequest
	}
	if r.sequences[deviceID] == nil {
		r.sequences[deviceID] = make(map[uint64]bool)
	}
	for i, record := range records {
		if i >= limit {
			ack.RejectedSequences = append(ack.RejectedSequences, record.Sequence)
			continue
		}
		canonical, _ := json.Marshal(record)
		digest := sha256.Sum256(canonical)
		key := deviceID + ":" + record.ID
		hash := hex.EncodeToString(digest[:])
		if existing, ok := r.records[key]; ok {
			if existing != hash {
				ack.RejectedSequences = append(ack.RejectedSequences, record.Sequence)
				ack.ConflictedSequences = append(ack.ConflictedSequences, record.Sequence)
				continue
			}
		} else {
			if r.acceptedCount >= r.MaxAcceptedRecords {
				ack.RejectedSequences = append(ack.RejectedSequences, record.Sequence)
				continue
			}
			r.records[key] = hash
			r.acceptedCount++
		}
		r.sequences[deviceID][record.Sequence] = true
		ack.AcceptedSequences = append(ack.AcceptedSequences, record.Sequence)
	}
	next := r.highestContiguous[deviceID] + 1
	for r.sequences[deviceID][next] {
		r.highestContiguous[deviceID] = next
		next++
	}
	ack.HighestContiguousSeq = r.highestContiguous[deviceID]
	return ack
}

func (r *Receiver) AcceptedCount() uint64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.acceptedCount
}

type SyncRequest struct {
	Format      string
	ContentType string
	DeviceID    string
	BatchID     string
	Payload     []byte
}

type SyncClient struct {
	HTTPClient *http.Client
}

type HTTPStatusError struct {
	StatusCode int
	Message    string
}

func (e HTTPStatusError) Error() string {
	return fmt.Sprintf("telemetry receiver returned HTTP %d: %s", e.StatusCode, e.Message)
}

func (c SyncClient) Send(ctx context.Context, endpoint string, in SyncRequest) (SyncAcknowledgement, []byte, error) {
	client := c.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(in.Payload))
	if err != nil {
		return SyncAcknowledgement{}, nil, fmt.Errorf("create telemetry request: %w", err)
	}
	request.Header.Set("Content-Type", in.ContentType)
	request.Header.Set("X-Telemetry-Format", in.Format)
	request.Header.Set("X-Format-Version", strconv.Itoa(FormatVersion))
	request.Header.Set("X-Schema-Version", strconv.Itoa(SchemaVersion))
	request.Header.Set("X-Device-ID", in.DeviceID)
	request.Header.Set("X-Batch-ID", in.BatchID)
	response, err := client.Do(request)
	if err != nil {
		return SyncAcknowledgement{}, nil, fmt.Errorf("send telemetry batch: %w", err)
	}
	defer response.Body.Close()
	responseBody, err := io.ReadAll(io.LimitReader(response.Body, MaxPayloadBytes))
	if err != nil {
		return SyncAcknowledgement{}, nil, fmt.Errorf("read telemetry acknowledgement: %w", err)
	}
	if response.StatusCode != http.StatusOK {
		return SyncAcknowledgement{}, responseBody, HTTPStatusError{StatusCode: response.StatusCode, Message: strings.TrimSpace(string(responseBody))}
	}
	var ack SyncAcknowledgement
	if err := json.Unmarshal(responseBody, &ack); err != nil {
		return SyncAcknowledgement{}, responseBody, fmt.Errorf("decode telemetry acknowledgement: %w", err)
	}
	if ack.BatchID != in.BatchID {
		return SyncAcknowledgement{}, responseBody, fmt.Errorf("acknowledgement batch identity mismatch")
	}
	return ack, responseBody, nil
}

type RetryScheduler interface {
	Wait(context.Context, time.Duration) error
}

type LogicalScheduler struct {
	Delays []time.Duration
}

func (s *LogicalScheduler) Wait(ctx context.Context, delay time.Duration) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.Delays = append(s.Delays, delay)
	return nil
}

type RetryPolicy struct {
	MaxAttempts int
	BaseDelay   time.Duration
	MaxDelay    time.Duration
	Seed        int64
}

type RetryResult struct {
	Acknowledgement SyncAcknowledgement
	Attempts        int
	RequestBytes    uint64
	AckBytes        uint64
	RetryBytes      uint64
}

type JournalSyncSummary struct {
	SentRecords         uint64 `json:"sent_records"`
	Acknowledged        uint64 `json:"acknowledged_records"`
	RemainingRecords    uint64 `json:"remaining_records"`
	RequestCount        uint64 `json:"request_count"`
	RetransmissionBytes uint64 `json:"retransmission_bytes"`
}

func SynchronizeJournal(
	ctx context.Context,
	client SyncClient,
	endpoint string,
	journal *Journal,
	format string,
	batchSize int,
	policy RetryPolicy,
	scheduler RetryScheduler,
) (JournalSyncSummary, error) {
	if journal == nil || batchSize < 1 || batchSize > MaxBlockRecords {
		return JournalSyncSummary{}, fmt.Errorf("journal and batch size are required")
	}
	pending := journal.Pending()
	summary := JournalSyncSummary{SentRecords: uint64(len(pending))}
	for start := 0; start < len(pending); start += batchSize {
		end := start + batchSize
		if end > len(pending) {
			end = len(pending)
		}
		group := pending[start:end]
		records := make([]Record, len(group))
		for i, entry := range group {
			records[i] = entry.Record
		}
		metadata := metadataFor(journal.DeviceID(), records[0].Observation)
		contentType, payload, err := EncodeSyncPayload(format, metadata, records)
		if err != nil {
			return summary, err
		}
		batchID := fmt.Sprintf("%s-%d-%d", journal.DeviceID(), records[0].Sequence, records[len(records)-1].Sequence)
		retry, err := client.SendWithRetry(ctx, endpoint, SyncRequest{
			Format: format, ContentType: contentType, DeviceID: journal.DeviceID(),
			BatchID: batchID, Payload: payload,
		}, policy, scheduler)
		summary.RequestCount += uint64(retry.Attempts)
		summary.RetransmissionBytes += retry.RetryBytes
		if err != nil {
			return summary, err
		}
		allowed := make(map[uint64]bool, len(group))
		for _, record := range records {
			allowed[record.Sequence] = true
		}
		for _, sequence := range retry.Acknowledgement.AcceptedSequences {
			if !allowed[sequence] {
				return summary, fmt.Errorf("receiver acknowledged sequence %d outside submitted batch", sequence)
			}
			if err := journal.Acknowledge(sequence); err != nil {
				return summary, fmt.Errorf("persist accepted sequence %d: %w", sequence, err)
			}
			summary.Acknowledged++
		}
	}
	summary.RemainingRecords = uint64(len(journal.Pending()))
	return summary, nil
}

func (c SyncClient) SendWithRetry(ctx context.Context, endpoint string, in SyncRequest, policy RetryPolicy, scheduler RetryScheduler) (RetryResult, error) {
	if policy.MaxAttempts < 1 || policy.MaxAttempts > MaxRetryAttempts ||
		policy.BaseDelay < 0 || policy.MaxDelay < policy.BaseDelay || scheduler == nil {
		return RetryResult{}, fmt.Errorf("retry policy and scheduler are invalid")
	}
	random := rand.New(rand.NewSource(policy.Seed))
	result := RetryResult{}
	for attempt := 1; attempt <= policy.MaxAttempts; attempt++ {
		result.Attempts = attempt
		result.RequestBytes += uint64(len(in.Payload))
		ack, ackBody, err := c.Send(ctx, endpoint, in)
		result.AckBytes += uint64(len(ackBody))
		if err == nil {
			result.Acknowledgement = ack
			return result, nil
		}
		var statusError HTTPStatusError
		if errors.As(err, &statusError) && statusError.StatusCode < http.StatusInternalServerError {
			return result, err
		}
		if attempt == policy.MaxAttempts {
			return result, err
		}
		result.RetryBytes += uint64(len(in.Payload))
		delay := boundedRetryDelay(attempt, policy, random)
		if err := scheduler.Wait(ctx, delay); err != nil {
			return result, fmt.Errorf("retry scheduling interrupted: %w", err)
		}
	}
	return result, fmt.Errorf("retry attempts exhausted")
}

func boundedRetryDelay(attempt int, policy RetryPolicy, random *rand.Rand) time.Duration {
	delay := policy.BaseDelay
	for i := 1; i < attempt; i++ {
		if delay >= policy.MaxDelay/2 {
			delay = policy.MaxDelay
			break
		}
		delay *= 2
	}
	if delay > policy.MaxDelay {
		delay = policy.MaxDelay
	}
	jitterRange := int64(policy.BaseDelay / 2)
	if jitterRange > 0 {
		delay += time.Duration(random.Int63n(jitterRange + 1))
	}
	if delay > policy.MaxDelay {
		delay = policy.MaxDelay
	}
	return delay
}

func EncodeSyncPayload(format string, metadata Metadata, records []Record) (string, []byte, error) {
	switch format {
	case "jsonl":
		codec := JSONCodec{}
		var out bytes.Buffer
		for _, record := range records {
			raw, err := codec.EncodeRecord(record)
			if err != nil {
				return "", nil, err
			}
			out.Write(raw)
			out.WriteByte('\n')
		}
		if out.Len() > MaxPayloadBytes {
			return "", nil, fmt.Errorf("JSON Lines payload exceeds maximum size")
		}
		return ContentTypeJSONL, out.Bytes(), nil
	case "grouped-json":
		raw, err := (JSONCodec{}).EncodeBlock(metadata, records)
		return ContentTypeGroupedJSON, raw, err
	case "cbor-block":
		raw, err := (CBORCodec{}).EncodeBlock(metadata, records)
		return ContentTypeCBOR, raw, err
	case "protobuf-block":
		raw, err := (ProtoCodec{}).EncodeBlock(metadata, records)
		return ContentTypeProtobuf, raw, err
	case "custom-packed":
		raw, err := (CustomCodec{}).EncodeBlock(metadata, records)
		return ContentTypeCustom, raw, err
	case "cbor-record", "protobuf-record":
		var out bytes.Buffer
		for _, record := range records {
			var raw []byte
			var err error
			if format == "cbor-record" {
				raw, err = (CBORCodec{}).EncodeRecord(record)
			} else {
				raw, err = (ProtoCodec{}).EncodeRecord(record)
			}
			if err != nil {
				return "", nil, err
			}
			if len(raw) > MaxPayloadBytes {
				return "", nil, fmt.Errorf("individual record exceeds payload limit")
			}
			_ = binary.Write(&out, binary.LittleEndian, uint32(len(raw)))
			out.Write(raw)
			if out.Len() > MaxPayloadBytes {
				return "", nil, fmt.Errorf("individual-record batch exceeds maximum payload")
			}
		}
		contentType := ContentTypeCBOR
		if format == "protobuf-record" {
			contentType = ContentTypeProtobuf
		}
		return contentType, out.Bytes(), nil
	default:
		return "", nil, fmt.Errorf("unsupported telemetry format %q", format)
	}
}

func decodeSyncPayload(format, contentType, deviceID string, body []byte) ([]Record, error) {
	if len(body) > MaxPayloadBytes {
		return nil, fmt.Errorf("payload exceeds maximum size")
	}
	var records []Record
	switch format {
	case "jsonl":
		if contentType != ContentTypeJSONL {
			return nil, fmt.Errorf("content type does not match JSON Lines format")
		}
		scanner := bufio.NewScanner(bytes.NewReader(body))
		scanner.Buffer(make([]byte, 4096), MaxPayloadBytes)
		for scanner.Scan() {
			if len(records) >= MaxBlockRecords {
				return nil, fmt.Errorf("batch record count exceeds maximum")
			}
			raw := bytes.TrimSpace(scanner.Bytes())
			if len(raw) == 0 {
				continue
			}
			record, err := (JSONCodec{}).DecodeRecord(raw)
			if err != nil {
				return nil, err
			}
			records = append(records, record)
		}
		if err := scanner.Err(); err != nil {
			return nil, fmt.Errorf("scan JSON Lines payload: %w", err)
		}
	case "grouped-json", "cbor-block", "protobuf-block", "custom-packed":
		expected := map[string]string{
			"grouped-json": ContentTypeGroupedJSON, "cbor-block": ContentTypeCBOR,
			"protobuf-block": ContentTypeProtobuf, "custom-packed": ContentTypeCustom,
		}[format]
		if contentType != expected {
			return nil, fmt.Errorf("content type does not match declared format")
		}
		var block Block
		var err error
		switch format {
		case "grouped-json":
			block, err = (JSONCodec{}).DecodeBlock(body)
		case "cbor-block":
			block, err = (CBORCodec{}).DecodeBlock(body)
		case "protobuf-block":
			block, err = (ProtoCodec{}).DecodeBlock(body)
		case "custom-packed":
			block, err = (CustomCodec{}).DecodeBlock(body)
		}
		if err != nil {
			return nil, err
		}
		if block.Metadata.DeviceID != deviceID {
			return nil, fmt.Errorf("payload device identity does not match request")
		}
		records = block.Records
	case "cbor-record", "protobuf-record":
		expected := ContentTypeCBOR
		if format == "protobuf-record" {
			expected = ContentTypeProtobuf
		}
		if contentType != expected {
			return nil, fmt.Errorf("content type does not match declared format")
		}
		for len(body) > 0 {
			if len(body) < 4 {
				return nil, fmt.Errorf("incomplete record length prefix")
			}
			length := int(binary.LittleEndian.Uint32(body[:4]))
			body = body[4:]
			if length < 1 || length > MaxPayloadBytes || length > len(body) {
				return nil, fmt.Errorf("record length outside payload bounds")
			}
			raw, remainder := body[:length], body[length:]
			var record Record
			var err error
			if format == "cbor-record" {
				record, err = (CBORCodec{}).DecodeRecord(raw)
			} else {
				record, err = (ProtoCodec{}).DecodeRecord(raw)
			}
			if err != nil {
				return nil, err
			}
			records = append(records, record)
			if len(records) > MaxBlockRecords {
				return nil, fmt.Errorf("batch record count exceeds maximum")
			}
			body = remainder
		}
	default:
		return nil, fmt.Errorf("unsupported telemetry format %q", format)
	}
	for i := range records {
		if err := records[i].Validate(); err != nil {
			return nil, fmt.Errorf("record %d: %w", i, err)
		}
	}
	return records, nil
}
