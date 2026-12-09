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
	"time"

	"golang.org/x/crypto/bcrypt"
	"smart-balcony-farming/internal/app"
	"smart-balcony-farming/internal/contracts"
	"smart-balcony-farming/internal/db"
)

type testLogger struct{}

func (testLogger) Info(string, ...any)  {}
func (testLogger) Error(string, ...any) {}

type testReadiness struct{}

func (testReadiness) Ping(context.Context) error { return nil }

func testServer(t *testing.T) *Server {
	t.Helper()
	hash, err := bcrypt.GenerateFromPassword([]byte("test-admin-password"), bcrypt.DefaultCost)
	if err != nil {
		t.Fatal(err)
	}
	admin, err := NewAdminAuth("test-admin", string(hash), time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	return &Server{
		DeviceService: app.NewDeviceService(db.NewMemoryDevices()),
		Readiness:     testReadiness{},
		AdminAuth:     admin,
		Logger:        testLogger{},
	}
}

type adminTestSession struct {
	cookie *http.Cookie
	csrf   string
}

func loginTestAdmin(t *testing.T, mux http.Handler) adminTestSession {
	t.Helper()
	csrfRequest := httptest.NewRequest(http.MethodGet, "/management/csrf", nil)
	csrfRequest.Header.Set("X-API-Versions", "1")
	csrfResponse := httptest.NewRecorder()
	mux.ServeHTTP(csrfResponse, csrfRequest)
	if csrfResponse.Code != http.StatusOK {
		t.Fatalf("CSRF bootstrap status = %d, body = %s", csrfResponse.Code, csrfResponse.Body.String())
	}
	var csrfBody struct {
		Token string `json:"csrf_token"`
	}
	if err := json.Unmarshal(csrfResponse.Body.Bytes(), &csrfBody); err != nil || csrfBody.Token == "" {
		t.Fatalf("invalid CSRF bootstrap response: %s", csrfResponse.Body.String())
	}
	var preAuthCookie *http.Cookie
	for _, cookie := range csrfResponse.Result().Cookies() {
		if cookie.Name == adminCSRFCookie {
			preAuthCookie = cookie
		}
	}
	if preAuthCookie == nil {
		t.Fatal("CSRF bootstrap did not set its cookie")
	}
	loginRequest := httptest.NewRequest(http.MethodPost, "/management/session",
		strings.NewReader(`{"username":"test-admin","password":"test-admin-password"}`))
	loginRequest.Header.Set("X-API-Versions", "1")
	loginRequest.Header.Set("X-CSRF-Token", csrfBody.Token)
	loginRequest.AddCookie(preAuthCookie)
	loginResponse := httptest.NewRecorder()
	mux.ServeHTTP(loginResponse, loginRequest)
	if loginResponse.Code != http.StatusOK {
		t.Fatalf("administrator login status = %d, body = %s", loginResponse.Code, loginResponse.Body.String())
	}
	var sessionBody adminSessionInfo
	if err := json.Unmarshal(loginResponse.Body.Bytes(), &sessionBody); err != nil || sessionBody.CSRFToken == "" {
		t.Fatalf("invalid administrator session response: %s", loginResponse.Body.String())
	}
	var sessionCookie *http.Cookie
	for _, cookie := range loginResponse.Result().Cookies() {
		if cookie.Name == adminSessionCookie {
			sessionCookie = cookie
		}
	}
	if sessionCookie == nil {
		t.Fatal("administrator login did not set a session cookie")
	}
	return adminTestSession{cookie: sessionCookie, csrf: sessionBody.CSRFToken}
}

func sendAdminRequest(t *testing.T, mux http.Handler, method, path, body string, session adminTestSession) *httptest.ResponseRecorder {
	t.Helper()
	var reader *strings.Reader
	if body == "" {
		reader = strings.NewReader("")
	} else {
		reader = strings.NewReader(body)
	}
	request := httptest.NewRequest(method, path, reader)
	request.Header.Set("X-API-Versions", "1")
	request.AddCookie(session.cookie)
	if requiresCSRF(method) {
		request.Header.Set("X-CSRF-Token", session.csrf)
	}
	if body != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, request)
	return response
}

func registerTestDevice(t *testing.T, mux http.Handler, name string) *httptest.ResponseRecorder {
	t.Helper()
	session := loginTestAdmin(t, mux)
	return sendAdminRequest(t, mux, http.MethodPost, "/management/devices",
		`{"name":"`+name+`"}`, session)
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
	server := testServer(t)
	mux := NewMux(server)

	registerResponse := registerTestDevice(t, mux, "virtual-device-1")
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

func TestLegacyBearerDoesNotAuthorizeAdministrator(t *testing.T) {
	mux := NewMux(testServer(t))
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
			server := testServer(t)
			if tt.repoErr != nil {
				server.DeviceService = app.NewDeviceService(failingRegistrationRepository{err: tt.repoErr})
			}
			mux := NewMux(server)
			session := loginTestAdmin(t, mux)
			response := sendAdminRequest(t, mux, http.MethodPost, "/management/devices", tt.body, session)
			if response.Code != tt.wantStatus || !bytes.Contains(response.Body.Bytes(), []byte(tt.wantCode)) {
				t.Fatalf("status = %d, body = %s; want %d and %s", response.Code, response.Body.String(), tt.wantStatus, tt.wantCode)
			}
		})
	}
}

func TestDuplicateRegistration(t *testing.T) {
	mux := NewMux(testServer(t))
	for _, want := range []int{http.StatusCreated, http.StatusConflict} {
		response := registerTestDevice(t, mux, "duplicate")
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
	server := testServer(t)
	memory := db.NewMemoryDevices()
	server.DeviceService = app.NewDeviceService(memory)
	server.Telemetry = app.NewTelemetryService(telemetryRepositoryStub{})
	mux := NewMux(server)

	registered := registerTestDevice(t, mux, "telemetry-node")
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
	server := testServer(t)
	server.Telemetry = app.NewTelemetryService(telemetryRepositoryStub{})
	mux := NewMux(server)
	registered := registerTestDevice(t, mux, "decode-node")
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
