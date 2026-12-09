package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"smart-balcony-farming/internal/app"
	"smart-balcony-farming/internal/contracts"
	"smart-balcony-farming/internal/db"
)

type testLogger struct{}

func (testLogger) Info(string, ...any)  {}
func (testLogger) Error(string, ...any) {}

type testReadiness struct{}

func (testReadiness) Ping(context.Context) error { return nil }

func testServer() *Server {
	return &Server{
		DeviceService:  app.NewDeviceService(db.NewMemoryDevices()),
		Readiness:      testReadiness{},
		BootstrapToken: "stage1-test-admin",
		Logger:         testLogger{},
	}
}

func TestVersionMiddlewareCases(t *testing.T) {
	handler := VersionMiddleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	tests := []struct {
		name       string
		header     string
		wantStatus int
		wantCode   string
	}{
		{"accept", "1", http.StatusOK, ""},
		{"missing", "", http.StatusBadRequest, "api_version_missing"},
		{"malformed", "one", http.StatusBadRequest, "api_version_malformed"},
		{"unsupported", "2", http.StatusBadRequest, "api_version_unsupported"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodGet, "/devices/me", nil)
			if tt.header != "" {
				request.Header.Set("X-API-Versions", tt.header)
			}
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d", response.Code, tt.wantStatus)
			}
			if tt.wantCode != "" && !bytes.Contains(response.Body.Bytes(), []byte(tt.wantCode)) {
				t.Fatalf("body %q does not contain %q", response.Body.String(), tt.wantCode)
			}
			if tt.wantStatus == http.StatusOK && response.Header().Get("X-API-Versions") != "1" {
				t.Fatalf("response version header = %q", response.Header().Get("X-API-Versions"))
			}
		})
	}
}

func TestRegistrationAndDeviceAuthentication(t *testing.T) {
	server := testServer()
	mux := NewMux(server)

	register := httptest.NewRequest(http.MethodPost, "/management/devices",
		bytes.NewBufferString(`{"name":"virtual-device-1"}`))
	register.Header.Set("X-API-Versions", "1")
	register.Header.Set("Authorization", "Bearer stage1-test-admin")
	registerResponse := httptest.NewRecorder()
	mux.ServeHTTP(registerResponse, register)
	if registerResponse.Code != http.StatusCreated {
		t.Fatalf("registration status = %d, body = %s", registerResponse.Code, registerResponse.Body.String())
	}

	var payload struct {
		Device struct {
			ID string `json:"id"`
		} `json:"device"`
		Credential struct {
			Token string `json:"token"`
		} `json:"credential"`
	}
	if err := json.Unmarshal(registerResponse.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Device.ID == "" || payload.Credential.Token == "" {
		t.Fatal("registration did not return device identity and a plaintext credential")
	}

	valid := httptest.NewRequest(http.MethodGet, "/devices/me", nil)
	valid.Header.Set("X-API-Versions", "1")
	valid.Header.Set("Authorization", "Bearer "+payload.Credential.Token)
	validResponse := httptest.NewRecorder()
	mux.ServeHTTP(validResponse, valid)
	if validResponse.Code != http.StatusOK {
		t.Fatalf("valid auth status = %d, body = %s", validResponse.Code, validResponse.Body.String())
	}

	invalid := httptest.NewRequest(http.MethodGet, "/devices/me", nil)
	invalid.Header.Set("X-API-Versions", "1")
	invalid.Header.Set("Authorization", "Bearer invalid-token")
	invalidResponse := httptest.NewRecorder()
	mux.ServeHTTP(invalidResponse, invalid)
	if invalidResponse.Code != http.StatusUnauthorized {
		t.Fatalf("invalid auth status = %d", invalidResponse.Code)
	}
}

func TestUnauthorizedBootstrapRegistration(t *testing.T) {
	mux := NewMux(testServer())
	request := httptest.NewRequest(http.MethodPost, "/management/devices",
		bytes.NewBufferString(`{"name":"forbidden-device"}`))
	request.Header.Set("X-API-Versions", "1")
	request.Header.Set("Authorization", "Bearer wrong-admin-token")
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, request)
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("unauthorized registration status = %d, body = %s", response.Code, response.Body.String())
	}
}

type failingRegistrationRepository struct {
	err error
}

func (r failingRegistrationRepository) RegisterDevice(context.Context, string, []byte) (contracts.Device, error) {
	return contracts.Device{}, r.err
}

func (r failingRegistrationRepository) AuthenticateDevice(context.Context, []byte) (contracts.Device, error) {
	return contracts.Device{}, app.ErrInvalidDevice
}

func TestRegistrationErrors(t *testing.T) {
	tests := []struct {
		name       string
		body       string
		repoErr    error
		wantStatus int
		wantCode   string
	}{
		{"empty", `{"name":""}`, nil, http.StatusBadRequest, "invalid_device_name"},
		{"whitespace", `{"name":" \t "}`, nil, http.StatusBadRequest, "invalid_device_name"},
		{"nul", `{"name":"device\u0000name"}`, nil, http.StatusBadRequest, "invalid_device_name"},
		{"wrong type", `{"name":123}`, nil, http.StatusBadRequest, "invalid_payload"},
		{"duplicate", `{"name":"device"}`, app.ErrDeviceConflict, http.StatusConflict, "device_conflict"},
		{"database failure", `{"name":"device"}`, errors.New("database failure"), http.StatusInternalServerError, "internal_error"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := testServer()
			if tt.repoErr != nil {
				server.DeviceService = app.NewDeviceService(failingRegistrationRepository{err: tt.repoErr})
			}
			request := httptest.NewRequest(http.MethodPost, "/management/devices", bytes.NewBufferString(tt.body))
			request.Header.Set("X-API-Versions", "1")
			request.Header.Set("Authorization", "Bearer stage1-test-admin")
			response := httptest.NewRecorder()
			NewMux(server).ServeHTTP(response, request)
			if response.Code != tt.wantStatus || !bytes.Contains(response.Body.Bytes(), []byte(tt.wantCode)) {
				t.Fatalf("status = %d, body = %s; want %d and %s", response.Code, response.Body.String(), tt.wantStatus, tt.wantCode)
			}
		})
	}
}

func TestDuplicateRegistration(t *testing.T) {
	mux := NewMux(testServer())
	for _, want := range []int{http.StatusCreated, http.StatusConflict} {
		request := httptest.NewRequest(http.MethodPost, "/management/devices", bytes.NewBufferString(`{"name":"duplicate"}`))
		request.Header.Set("X-API-Versions", "1")
		request.Header.Set("Authorization", "Bearer stage1-test-admin")
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, request)
		if response.Code != want {
			t.Fatalf("status = %d, want %d", response.Code, want)
		}
	}
}

type telemetryRepositoryStub struct {
	duplicate bool
}

func (r telemetryRepositoryStub) ProcessMessage(context.Context, string, contracts.Message, []byte, []byte) (bool, error) {
	return r.duplicate, nil
}

func (telemetryRepositoryStub) LatestObservations(context.Context, string) ([]contracts.Observation, error) {
	return nil, nil
}

func TestGroupedTelemetryRequiresDeviceAuthenticationAndAcknowledgesMessages(t *testing.T) {
	server := testServer()
	memory := db.NewMemoryDevices()
	server.DeviceService = app.NewDeviceService(memory)
	server.Telemetry = app.NewTelemetryService(telemetryRepositoryStub{})
	mux := NewMux(server)

	register := httptest.NewRequest(http.MethodPost, "/management/devices", bytes.NewBufferString(`{"name":"telemetry-node"}`))
	register.Header.Set("X-API-Versions", "1")
	register.Header.Set("Authorization", "Bearer stage1-test-admin")
	registered := httptest.NewRecorder()
	mux.ServeHTTP(registered, register)
	var registration struct {
		Device struct {
			ID string `json:"id"`
		} `json:"device"`
		Credential struct {
			Token string `json:"token"`
		} `json:"credential"`
	}
	if err := json.Unmarshal(registered.Body.Bytes(), &registration); err != nil {
		t.Fatal(err)
	}
	if registration.Device.ID == "" || registration.Credential.Token == "" {
		t.Fatal("device registration did not return credentials")
	}

	messageID := "4597f088-6069-4c77-aeb1-12c4d2c927fd"
	body := `{"messages":[{"message_id":"` + messageID + `","device_id":"` + registration.Device.ID +
		`","type":"telemetry","sequence":1,"sent_at":"2020-01-01T00:00:00Z","observations":[` +
		`{"metric":"soil_water_content","value":0.2,"unit":"m3/m3","timestamp":"2020-01-01T00:00:00Z",` +
		`"provider_id":"virtual-node","source_type":"simulation","quality_status":"valid",` +
		`"spatial_context":{"site_id":"balcony","support":"container"},"temporal_resolution":"PT15M"}]}]}`
	request := httptest.NewRequest(http.MethodPost, "/devices/me/telemetry", strings.NewReader(body))
	request.Header.Set("X-API-Versions", "1")
	request.Header.Set("Authorization", "Bearer "+registration.Credential.Token)
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, request)
	if response.Code != http.StatusOK || response.Header().Get("X-API-Versions") != "1" ||
		!bytes.Contains(response.Body.Bytes(), []byte(`"status":"accepted"`)) {
		t.Fatalf("grouped telemetry response = %d %s", response.Code, response.Body.String())
	}

	request = httptest.NewRequest(http.MethodPost, "/devices/me/telemetry", strings.NewReader(body))
	request.Header.Set("X-API-Versions", "1")
	response = httptest.NewRecorder()
	mux.ServeHTTP(response, request)
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated telemetry status = %d", response.Code)
	}
}

func TestTelemetryRejectsUnsupportedContentEncodingAndInvalidBatchItem(t *testing.T) {
	server := testServer()
	server.Telemetry = app.NewTelemetryService(telemetryRepositoryStub{})
	mux := NewMux(server)
	register := httptest.NewRequest(http.MethodPost, "/management/devices", strings.NewReader(`{"name":"decode-node"}`))
	register.Header.Set("X-API-Versions", "1")
	register.Header.Set("Authorization", "Bearer stage1-test-admin")
	registered := httptest.NewRecorder()
	mux.ServeHTTP(registered, register)
	var registration struct {
		Device struct {
			ID string `json:"id"`
		} `json:"device"`
		Credential struct {
			Token string `json:"token"`
		} `json:"credential"`
	}
	if err := json.Unmarshal(registered.Body.Bytes(), &registration); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name     string
		body     string
		encoding string
		status   int
		wantCode string
	}{
		{"unsupported encoding", `{"messages":[]}`, "gzip", http.StatusUnsupportedMediaType, "unsupported_encoding"},
		{"invalid uuid", `{"messages":[{"message_id":"bad","device_id":"` + registration.Device.ID +
			`","type":"telemetry","sequence":1,"sent_at":"2020-01-01T00:00:00Z"}]}`, "", http.StatusOK, "invalid_message"},
	} {
		t.Run(test.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodPost, "/devices/me/telemetry", strings.NewReader(test.body))
			request.Header.Set("X-API-Versions", "1")
			request.Header.Set("Authorization", "Bearer "+registration.Credential.Token)
			if test.encoding != "" {
				request.Header.Set("Content-Encoding", test.encoding)
			}
			response := httptest.NewRecorder()
			mux.ServeHTTP(response, request)
			if response.Code != test.status || !bytes.Contains(response.Body.Bytes(), []byte(test.wantCode)) {
				t.Fatalf("status=%d body=%s, want status %d and %s", response.Code, response.Body.String(), test.status, test.wantCode)
			}
		})
	}
}
