package virtualnode

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	telemetry "compact-telemetry-poc"
	"smart-balcony-farming/internal/contracts"
)

type APIClient struct {
	BaseURL    string
	DeviceID   string
	Token      string
	HTTPClient *http.Client
}

type APIError struct {
	StatusCode int
	RetryAfter time.Duration
}

func (e APIError) Error() string {
	return fmt.Sprintf("backend returned HTTP %d", e.StatusCode)
}

func (c APIClient) client() *http.Client {
	if c.HTTPClient != nil {
		return c.HTTPClient
	}
	return &http.Client{Timeout: 4 * time.Second}
}

func (c APIClient) endpoint(path string) (string, error) {
	base, err := url.Parse(c.BaseURL)
	if err != nil || (base.Scheme != "http" && base.Scheme != "https") || base.Host == "" {
		return "", fmt.Errorf("backend URL must be an absolute HTTP or HTTPS URL")
	}
	base.Path = strings.TrimRight(base.Path, "/") + path
	return base.String(), nil
}

func (c APIClient) Desired(ctx context.Context) (contracts.DesiredState, error) {
	var state contracts.DesiredState
	if err := c.request(ctx, http.MethodGet, "/devices/me/desired-state", nil, &state); err != nil {
		return state, err
	}
	return state, nil
}

func (c APIClient) Report(ctx context.Context, state contracts.ReportedState) error {
	return c.request(ctx, http.MethodPost, "/devices/me/reported-state", state, nil)
}

func (c APIClient) SyncTelemetry(ctx context.Context, journal *telemetry.LocalJournal, outbox *eventOutbox) (int, error) {
	pending, err := journal.PendingSyncRecords()
	if err != nil {
		return 0, fmt.Errorf("read buffered telemetry: %w", err)
	}
	if len(pending) == 0 {
		return 0, nil
	}
	if len(pending) > 64 {
		pending = pending[:64]
	}
	group := contracts.GroupedTelemetry{Messages: make([]contracts.Message, 0, len(pending))}
	recordByID := make(map[string]telemetry.Record, len(pending))
	for _, entry := range pending {
		record := entry.Record
		if record.Sequence > uint64(^uint64(0)>>1) {
			return 0, fmt.Errorf("buffered telemetry sequence exceeds PostgreSQL BIGINT")
		}
		events, err := outbox.Read(record.ID)
		if err != nil {
			return 0, fmt.Errorf("read buffered device events: %w", err)
		}
		observation := contracts.Observation{
			Metric: record.Observation.Metric, Value: record.Observation.Value,
			Unit: record.Observation.Unit, Timestamp: record.Observation.Timestamp,
			ProviderID: entry.Record.Observation.ProviderID, SourceType: entry.Record.Observation.SourceType,
			QualityStatus: record.Observation.QualityStatus,
			SpatialContext: map[string]any{
				"site_id": record.Observation.SpatialContext.SiteID,
				"support": record.Observation.SpatialContext.Support,
			},
			TemporalResolution: record.Observation.TemporalResolution,
		}
		sentAt, err := time.Parse(time.RFC3339Nano, observation.Timestamp)
		if err != nil {
			return 0, fmt.Errorf("parse buffered observation timestamp: %w", err)
		}
		messageType := "telemetry"
		if len(events) > 0 {
			messageType = "mixed"
		}
		group.Messages = append(group.Messages, contracts.Message{
			MessageID: record.ID, DeviceID: c.DeviceID, Type: messageType,
			Sequence: int64(record.Sequence), Observations: []contracts.Observation{observation},
			Events: events, SentAt: sentAt,
		})
		recordByID[record.ID] = record
	}
	var response contracts.GroupedAcknowledgement
	if err := c.request(ctx, http.MethodPost, "/devices/me/telemetry", group, &response); err != nil {
		return 0, err
	}
	acknowledged := 0
	for _, ack := range response.Messages {
		record, ok := recordByID[ack.MessageID]
		if !ok || ack.Sequence != int64(record.Sequence) {
			return acknowledged, fmt.Errorf("backend acknowledged an unknown buffered identity")
		}
		switch ack.Status {
		case "accepted", "duplicate":
			if err := journal.AcknowledgeSyncRecord(record); err != nil {
				return acknowledged, fmt.Errorf("persist backend acknowledgement: %w", err)
			}
			if err := outbox.Remove(record.ID); err != nil {
				return acknowledged, fmt.Errorf("remove acknowledged device event: %w", err)
			}
			acknowledged++
		case "retryable":
			return acknowledged, fmt.Errorf("backend requested retry for message %s", ack.MessageID)
		case "rejected", "conflict":
			return acknowledged, fmt.Errorf("backend %s buffered message %s (%s)", ack.Status, ack.MessageID, ack.Code)
		default:
			return acknowledged, fmt.Errorf("backend returned unknown acknowledgement status for message %s", ack.MessageID)
		}
	}
	if len(response.Messages) != len(group.Messages) {
		return acknowledged, fmt.Errorf("backend returned a partial acknowledgement set")
	}
	return acknowledged, nil
}

func (c APIClient) request(ctx context.Context, method, path string, input, output any) error {
	endpoint, err := c.endpoint(path)
	if err != nil {
		return err
	}
	var body io.Reader
	if input != nil {
		data, err := json.Marshal(input)
		if err != nil {
			return fmt.Errorf("encode backend request: %w", err)
		}
		body = bytes.NewReader(data)
	}
	request, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return fmt.Errorf("create backend request: %w", err)
	}
	request.Header.Set("X-API-Versions", "1")
	request.Header.Set("Authorization", "Bearer "+c.Token)
	if input != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	response, err := c.client().Do(request)
	if err != nil {
		return fmt.Errorf("send backend request: %w", err)
	}
	defer response.Body.Close()
	responseBody, err := io.ReadAll(io.LimitReader(response.Body, (1<<20)+1))
	if err != nil {
		return fmt.Errorf("read backend response: %w", err)
	}
	if len(responseBody) > 1<<20 {
		return fmt.Errorf("backend response exceeds the configured limit")
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return APIError{StatusCode: response.StatusCode, RetryAfter: parseRetryAfter(response.Header.Get("Retry-After"))}
	}
	if output != nil {
		decoder := json.NewDecoder(bytes.NewReader(responseBody))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(output); err != nil {
			return fmt.Errorf("decode backend response: %w", err)
		}
	}
	return nil
}

func parseRetryAfter(value string) time.Duration {
	if value == "" {
		return 0
	}
	if seconds, err := strconv.Atoi(value); err == nil && seconds >= 0 {
		return time.Duration(seconds) * time.Second
	}
	if at, err := http.ParseTime(value); err == nil {
		if delay := time.Until(at); delay > 0 {
			return delay
		}
	}
	return 0
}

func retryDelay(attempt int, apiError error) time.Duration {
	var statusError APIError
	if errors.As(apiError, &statusError) && statusError.RetryAfter > 0 {
		return statusError.RetryAfter
	}
	delay := time.Second
	for index := 1; index < attempt && delay < time.Minute/2; index++ {
		delay *= 2
	}
	if delay > time.Minute {
		delay = time.Minute
	}
	delay += time.Duration(rand.Int64N(int64(delay/2) + 1))
	if delay > time.Minute {
		delay = time.Minute
	}
	return delay
}
