package virtualnode

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"smart-balcony-farming/internal/contracts"
)

func TestLocalAutomationContinuesAndProtectedStateSurvivesRestart(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	defer server.Close()
	directory := filepath.Join(t.TempDir(), "node")
	deviceID := uuid.NewString()
	node, err := New(Options{
		Client:        APIClient{BaseURL: server.URL, DeviceID: deviceID, Token: "device-token"},
		DataDirectory: directory, StartAt: time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatal(err)
	}

	first, err := node.ProcessInterval()
	if err != nil {
		t.Fatalf("local automation depended on the unavailable backend: %v", err)
	}
	if first.RequestedWaterL != 1.2 || first.DeliveredWaterL != 1.2 ||
		len(first.Events) != 1 || first.Events[0].EventType != "actuation_simulated" {
		t.Fatalf("requested and simulated actuator outcomes were not distinguished: %+v", first)
	}
	if first.WaterBalance.IrrigationL != first.DeliveredWaterL {
		t.Fatal("water balance used requested rather than simulated delivery")
	}
	if err := node.Close(); err != nil {
		t.Fatal(err)
	}

	restarted, err := New(Options{
		Client:        APIClient{BaseURL: server.URL, DeviceID: deviceID, Token: "device-token"},
		DataDirectory: directory,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer restarted.Close()
	second, err := restarted.ProcessInterval()
	if err != nil {
		t.Fatal(err)
	}
	if second.Step != 1 || second.ActiveRevision != 0 {
		t.Fatalf("logical state did not survive restart: %+v", second)
	}
	pending, err := restarted.journal.PendingSyncRecords()
	if err != nil {
		t.Fatal(err)
	}
	if len(pending) != 2 || pending[0].Record.Sequence != 1 || pending[1].Record.Sequence != 2 {
		t.Fatalf("persistent journal identity/sequence changed: %+v", pending)
	}
}

func TestDesiredStateActivationValidatesBeforeChangingActiveSnapshot(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	defer server.Close()
	node, err := New(Options{
		Client:        APIClient{BaseURL: server.URL, DeviceID: uuid.NewString(), Token: "device-token"},
		DataDirectory: filepath.Join(t.TempDir(), "node"),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer node.Close()
	invalid := defaultDesiredState()
	invalid.Revision, invalid.PolicyVersion, invalid.ConfigurationVersion = 2, 1, 1
	invalid.Policy.Rules[0].Actions[0].Actuator = "mains_relay"
	if err := node.activate(invalid); err == nil {
		t.Fatal("node activated an unsupported desired policy")
	}
	if node.activeRevision() != 0 {
		t.Fatal("invalid desired state replaced the last valid active snapshot")
	}
	valid := defaultDesiredState()
	valid.Revision, valid.PolicyVersion, valid.ConfigurationVersion = 1, 1, 1
	if err := node.activate(valid); err != nil {
		t.Fatal(err)
	}
	stale := valid
	stale.Revision = 0
	stale.Policy.Version = "stale"
	if err := node.activate(stale); err != nil {
		t.Fatal(err)
	}
	if node.activeRevision() != 1 {
		t.Fatal("stale desired revision regressed the active policy")
	}
}

func TestTelemetrySyncPersistsPartialAcknowledgementsAndStableIdentity(t *testing.T) {
	var mu sync.Mutex
	calls := 0
	var firstRequestIDs []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/devices/me/telemetry" || r.Method != http.MethodPost ||
			r.Header.Get("X-API-Versions") != "1" || r.Header.Get("Authorization") != "Bearer device-token" {
			http.Error(w, "unexpected request", http.StatusBadRequest)
			return
		}
		var grouped contracts.GroupedTelemetry
		if err := json.NewDecoder(r.Body).Decode(&grouped); err != nil {
			http.Error(w, "invalid telemetry", http.StatusBadRequest)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		calls++
		acks := contracts.GroupedAcknowledgement{Messages: make([]contracts.MessageAcknowledgement, 0, len(grouped.Messages))}
		for i, message := range grouped.Messages {
			firstRequestIDs = append(firstRequestIDs, message.MessageID)
			status := "accepted"
			if calls == 1 && i == 1 {
				status = "retryable"
			}
			acks.Messages = append(acks.Messages, contracts.MessageAcknowledgement{
				MessageID: message.MessageID, Sequence: message.Sequence, Status: status,
			})
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(acks)
	}))
	defer server.Close()

	node, err := New(Options{
		Client:        APIClient{BaseURL: server.URL, DeviceID: uuid.NewString(), Token: "device-token"},
		DataDirectory: filepath.Join(t.TempDir(), "node"),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer node.Close()
	if _, err := node.ProcessInterval(); err != nil {
		t.Fatal(err)
	}
	if _, err := node.ProcessInterval(); err != nil {
		t.Fatal(err)
	}
	acknowledged, err := node.client.SyncTelemetry(context.Background(), node.journal, node.outbox)
	if err == nil || acknowledged != 1 {
		t.Fatalf("partial acknowledgement result = %d, %v", acknowledged, err)
	}
	pending, err := node.journal.PendingSyncRecords()
	if err != nil || len(pending) != 1 || pending[0].Record.Sequence != 2 {
		t.Fatalf("partial acknowledgement discarded retained records: pending=%v error=%v", pending, err)
	}
	acknowledged, err = node.client.SyncTelemetry(context.Background(), node.journal, node.outbox)
	if err != nil || acknowledged != 1 {
		t.Fatalf("reconnect sync result = %d, %v", acknowledged, err)
	}
	pending, err = node.journal.PendingSyncRecords()
	if err != nil || len(pending) != 0 {
		t.Fatalf("acknowledged telemetry remains pending: %v, %v", pending, err)
	}
	mu.Lock()
	defer mu.Unlock()
	if calls != 2 || len(firstRequestIDs) != 3 || firstRequestIDs[0] == firstRequestIDs[1] ||
		firstRequestIDs[2] != firstRequestIDs[1] {
		t.Fatalf("retries did not preserve stable message identities: calls=%d IDs=%v", calls, firstRequestIDs)
	}
}

func TestAPIClientRetriesUseBackendRetryAfter(t *testing.T) {
	delay := retryDelay(8, APIError{StatusCode: http.StatusTooManyRequests, RetryAfter: 30 * time.Second})
	if delay != 30*time.Second {
		t.Fatalf("Retry-After was not honored: %s", delay)
	}
}
