package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"smart-balcony-farming/internal/app"
	"smart-balcony-farming/internal/contracts"
)

type managementAPIFixture struct {
	device         contracts.ManagedDevice
	latest         []contracts.ObservationHistoryItem
	history        []contracts.ObservationHistoryItem
	events         []contracts.EventHistoryItem
	desiredHistory []contracts.DesiredStateHistoryItem
	reconciliation contracts.Reconciliation
}

func (f *managementAPIFixture) ListManagedDevices(context.Context, int) ([]contracts.ManagedDevice, error) {
	return []contracts.ManagedDevice{f.device}, nil
}

func (f *managementAPIFixture) ManagedDevice(context.Context, string) (contracts.ManagedDevice, error) {
	return f.device, nil
}

func (f *managementAPIFixture) LatestObservationHistory(context.Context, string) ([]contracts.ObservationHistoryItem, error) {
	return f.latest, nil
}

func (f *managementAPIFixture) ObservationHistory(context.Context, string, int) ([]contracts.ObservationHistoryItem, error) {
	return f.history, nil
}

func (f *managementAPIFixture) EventHistory(context.Context, string, int) ([]contracts.EventHistoryItem, error) {
	return f.events, nil
}

func (f *managementAPIFixture) DesiredStateHistory(context.Context, string, int) ([]contracts.DesiredStateHistoryItem, error) {
	return f.desiredHistory, nil
}

func (f *managementAPIFixture) Reconciliation(context.Context, string) (contracts.Reconciliation, error) {
	return f.reconciliation, nil
}

type controlAPIFixture struct {
	desired  contracts.DesiredState
	reported contracts.ReportedState
}

func (f controlAPIFixture) PublishDesiredState(context.Context, string, contracts.Policy, contracts.NodeConfiguration) (contracts.DesiredState, error) {
	return f.desired, nil
}

func (f controlAPIFixture) DesiredState(context.Context, string) (contracts.DesiredState, error) {
	return f.desired, nil
}

func (f controlAPIFixture) ReportState(context.Context, string, contracts.ReportedState) (bool, error) {
	return true, nil
}

func (f controlAPIFixture) LatestReportedState(context.Context, string) (contracts.ReportedState, error) {
	return f.reported, nil
}

func TestProtectedManagementAPIsExposeHistoryAndReconciliation(t *testing.T) {
	deviceID := uuid.NewString()
	now := time.Now().UTC()
	desired := contracts.DesiredState{
		Revision: 1, PolicyVersion: 1, ConfigurationVersion: 1,
		Policy: contracts.Policy{PolicyID: "test", Version: "1.0.0"},
	}
	reported := contracts.ReportedState{
		DesiredRevision: 1, PolicyVersion: 1, ConfigurationVersion: 1,
		ActivePolicyVersion: "1.0.0", ActiveConfiguration: "1", ReportedAt: now, Status: "running",
	}
	fixture := &managementAPIFixture{
		device: contracts.ManagedDevice{
			Device:     contracts.Device{ID: deviceID, Name: "test-node", Status: "active", CreatedAt: now},
			LastSeenAt: &now,
		},
		latest: []contracts.ObservationHistoryItem{{ID: uuid.NewString(), Observation: contracts.Observation{
			Metric: "soil_water_content", SourceType: "simulation",
		}, IngestedAt: now}},
		history: []contracts.ObservationHistoryItem{{ID: uuid.NewString(), Observation: contracts.Observation{
			Metric: "soil_water_content", SourceType: "simulation",
		}, IngestedAt: now}},
		events:         []contracts.EventHistoryItem{{ID: uuid.NewString(), EventType: "safety_rejection", OccurredAt: now}},
		desiredHistory: []contracts.DesiredStateHistoryItem{{DesiredState: desired, CreatedAt: now}},
		reconciliation: contracts.Reconciliation{Desired: &desired, Reported: &reported},
	}
	server := testServer(t)
	server.Management = app.NewManagementService(fixture)
	server.Control = app.NewControlService(controlAPIFixture{desired: desired, reported: reported})
	mux := NewMux(server)
	session := loginTestAdmin(t, mux)

	for _, test := range []struct {
		path       string
		wantStatus int
		wantBody   string
	}{
		{"/management/devices", http.StatusOK, `"name":"test-node"`},
		{"/management/devices/" + deviceID, http.StatusOK, `"freshness_assessment":"recent_activity"`},
		{"/management/devices/" + deviceID + "/observations/latest", http.StatusOK, `"source_type":"simulation"`},
		{"/management/devices/" + deviceID + "/observations", http.StatusOK, `"ingested_at"`},
		{"/management/devices/" + deviceID + "/events", http.StatusOK, `"safety_rejection"`},
		{"/management/devices/" + deviceID + "/desired-state", http.StatusOK, `"revision":1`},
		{"/management/devices/" + deviceID + "/desired-state/history", http.StatusOK, `"created_at"`},
		{"/management/devices/" + deviceID + "/reported-state", http.StatusOK, `"active_policy_version":"1.0.0"`},
		{"/management/devices/" + deviceID + "/reconciliation", http.StatusOK, `"status":"reconciled"`},
	} {
		t.Run(test.path, func(t *testing.T) {
			response := sendAdminRequest(t, mux, http.MethodGet, test.path, "", session)
			if response.Code != test.wantStatus || !strings.Contains(response.Body.String(), test.wantBody) {
				t.Fatalf("GET %s = %d %s, want %d containing %s", test.path, response.Code, response.Body.String(), test.wantStatus, test.wantBody)
			}
		})
	}

	unauthorized := httptest.NewRequest(http.MethodGet, "/management/devices", nil)
	unauthorized.Header.Set("X-API-Versions", "1")
	unauthorizedResponse := httptest.NewRecorder()
	mux.ServeHTTP(unauthorizedResponse, unauthorized)
	if unauthorizedResponse.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated device listing status = %d, want 401", unauthorizedResponse.Code)
	}

	invalidLimit := sendAdminRequest(t, mux, http.MethodGet, "/management/devices?limit=201", "", session)
	if invalidLimit.Code != http.StatusBadRequest || !strings.Contains(invalidLimit.Body.String(), "invalid_limit") {
		t.Fatalf("invalid limit response = %d %s", invalidLimit.Code, invalidLimit.Body.String())
	}

	invalidDeviceID := sendAdminRequest(t, mux, http.MethodPut,
		"/management/devices/not-a-uuid/desired-state", `{"policy":{},"configuration":{}}`, session)
	if invalidDeviceID.Code != http.StatusBadRequest || !strings.Contains(invalidDeviceID.Body.String(), "invalid_device_id") {
		t.Fatalf("invalid desired-state device ID response = %d %s", invalidDeviceID.Code, invalidDeviceID.Body.String())
	}
}

func TestDashboardIsEmbeddedInBackendAndFetchesManagementAPI(t *testing.T) {
	mux := NewMux(testServer(t))
	request := httptest.NewRequest(http.MethodGet, "/", nil)
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "Administrator sign in") {
		t.Fatalf("dashboard response = %d %s", response.Code, response.Body.String())
	}
	request = httptest.NewRequest(http.MethodGet, "/app.js", nil)
	response = httptest.NewRecorder()
	mux.ServeHTTP(response, request)
	var js = response.Body.String()
	for _, endpoint := range []string{
		"/management/devices?limit=100",
		"/observations/latest",
		"/observations?limit=20",
		"/events?limit=20",
		"/reconciliation",
	} {
		if !strings.Contains(js, endpoint) {
			t.Errorf("embedded dashboard does not request %s", endpoint)
		}
	}
}
