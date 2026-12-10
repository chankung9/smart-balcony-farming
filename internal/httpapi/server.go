package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"smart-balcony-farming/internal/app"
	"smart-balcony-farming/internal/contracts"
	"smart-balcony-farming/internal/dashboard"
)

type Readiness interface {
	Ping(context.Context) error
}

type Server struct {
	DeviceService *app.DeviceService
	Telemetry     *app.TelemetryService
	Control       *app.ControlService
	Management    *app.ManagementService
	AdminAuth     *AdminAuth
	Readiness     Readiness
	Logger        interface {
		Info(string, ...any)
		Error(string, ...any)
	}
}

func NewMux(server *Server) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/health", server.health)
	mux.HandleFunc("/ready", server.ready)

	mux.Handle("/management/csrf", versionedManagement(http.HandlerFunc(server.adminCSRF)))
	mux.Handle("/management/session", versionedManagement(http.HandlerFunc(server.adminSession)))
	mux.Handle("/management/devices", versionedManagement(http.HandlerFunc(server.managementDevices)))
	mux.Handle("/management/devices/{deviceID}", versionedManagement(http.HandlerFunc(server.managedDevice)))
	mux.Handle("/management/devices/{deviceID}/observations/latest", versionedManagement(http.HandlerFunc(server.managedLatestObservations)))
	mux.Handle("/management/devices/{deviceID}/observations", versionedManagement(http.HandlerFunc(server.managedObservationHistory)))
	mux.Handle("/management/devices/{deviceID}/events", versionedManagement(http.HandlerFunc(server.managedEventHistory)))
	mux.Handle("/management/devices/{deviceID}/desired-state", versionedManagement(http.HandlerFunc(server.managedDesiredState)))
	mux.Handle("/management/devices/{deviceID}/desired-state/history", versionedManagement(http.HandlerFunc(server.managedDesiredStateHistory)))
	mux.Handle("/management/devices/{deviceID}/reported-state", versionedManagement(http.HandlerFunc(server.getReportedState)))
	mux.Handle("/management/devices/{deviceID}/reconciliation", versionedManagement(http.HandlerFunc(server.deviceReconciliation)))

	device := http.HandlerFunc(server.deviceMe)
	telemetry := http.HandlerFunc(server.ingestTelemetry)
	latestObservations := http.HandlerFunc(server.latestObservations)
	desiredState := http.HandlerFunc(server.getDesiredState)
	reportState := http.HandlerFunc(server.reportState)
	mux.Handle("/devices/me", VersionMiddleware(device))
	mux.Handle("/devices/me/telemetry", VersionMiddleware(telemetry))
	mux.Handle("/devices/me/observations/latest", VersionMiddleware(latestObservations))
	mux.Handle("/devices/me/desired-state", VersionMiddleware(desiredState))
	mux.Handle("/devices/me/reported-state", VersionMiddleware(reportState))
	mux.Handle("/", dashboard.Handler())
	return mux
}

func (s *Server) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok"})
}

func (s *Server) ready(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), time.Second)
	defer cancel()
	if s.Readiness == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"status": "not_ready", "database": "unavailable"})
		return
	}
	if err := s.Readiness.Ping(ctx); err != nil {
		s.Logger.Error("database readiness check failed", "component", "postgres")
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"status": "not_ready", "database": "unavailable"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "ready", "database": "ready"})
}

func (s *Server) deviceMe(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method is not allowed")
		return
	}
	if s.Readiness == nil {
		writeError(w, http.StatusServiceUnavailable, "database_unavailable", "device authentication requires the PostgreSQL database")
		return
	}
	device, ok := s.authenticateDevice(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"device": contractJSON(device)})
}

func (s *Server) ingestTelemetry(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method is not allowed")
		return
	}
	if s.Telemetry == nil {
		writeError(w, http.StatusServiceUnavailable, "database_unavailable", "telemetry ingestion requires PostgreSQL")
		return
	}
	device, ok := s.authenticateDevice(w, r)
	if !ok {
		return
	}
	var grouped contracts.GroupedTelemetry
	if err := decodeRequest(w, r, 1<<20, &grouped); err != nil {
		writeDecodeError(w, err)
		return
	}
	if len(grouped.Messages) == 0 || len(grouped.Messages) > 128 {
		writeError(w, http.StatusBadRequest, "invalid_batch", "messages must contain between 1 and 128 entries")
		return
	}
	writeJSON(w, http.StatusOK, contracts.GroupedAcknowledgement{
		Messages: s.Telemetry.Ingest(r.Context(), device.ID, grouped.Messages),
	})
}

func (s *Server) latestObservations(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method is not allowed")
		return
	}
	if s.Telemetry == nil {
		writeError(w, http.StatusServiceUnavailable, "database_unavailable", "observation history requires PostgreSQL")
		return
	}
	device, ok := s.authenticateDevice(w, r)
	if !ok {
		return
	}
	observations, err := s.Telemetry.Latest(r.Context(), device.ID)
	if err != nil {
		s.Logger.Error("latest observations query failed", "component", "telemetry")
		writeError(w, http.StatusInternalServerError, "internal_error", "latest observations query failed")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"observations": observations})
}

func (s *Server) getDesiredState(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method is not allowed")
		return
	}
	if s.Control == nil {
		writeError(w, http.StatusServiceUnavailable, "database_unavailable", "desired state requires PostgreSQL")
		return
	}
	device, ok := s.authenticateDevice(w, r)
	if !ok {
		return
	}
	state, err := s.Control.Desired(r.Context(), device.ID)
	if errors.Is(err, app.ErrDesiredStateMissing) {
		writeError(w, http.StatusNotFound, "desired_state_missing", "no desired state is available")
		return
	}
	if err != nil {
		s.Logger.Error("desired state query failed", "component", "control")
		writeError(w, http.StatusInternalServerError, "internal_error", "desired state query failed")
		return
	}
	writeJSON(w, http.StatusOK, state)
}

func (s *Server) reportState(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method is not allowed")
		return
	}
	if s.Control == nil {
		writeError(w, http.StatusServiceUnavailable, "database_unavailable", "reported state requires PostgreSQL")
		return
	}
	device, ok := s.authenticateDevice(w, r)
	if !ok {
		return
	}
	var report contracts.ReportedState
	if err := decodeRequest(w, r, 64<<10, &report); err != nil {
		writeDecodeError(w, err)
		return
	}
	_, err := s.Control.Report(r.Context(), device.ID, report)
	if err != nil {
		if errors.Is(err, app.ErrInvalidReport) {
			writeError(w, http.StatusConflict, "reported_revision_conflict", "reported state references an unknown desired revision")
			return
		}
		if errors.Is(err, app.ErrInvalidReportedState) {
			writeError(w, http.StatusBadRequest, "invalid_reported_state", "reported state is invalid")
			return
		}
		s.Logger.Error("reported state persistence failed", "component", "control")
		writeError(w, http.StatusInternalServerError, "internal_error", "reported state persistence failed")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "accepted"})
}

func (s *Server) publishDesiredState(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPut {
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method is not allowed")
		return
	}
	if !s.authenticateAdministrator(w, r) {
		return
	}
	if s.Control == nil {
		writeError(w, http.StatusServiceUnavailable, "database_unavailable", "desired state management requires PostgreSQL")
		return
	}
	deviceID, ok := managementDeviceID(w, r)
	if !ok {
		return
	}
	var request struct {
		Policy        contracts.Policy            `json:"policy"`
		Configuration contracts.NodeConfiguration `json:"configuration"`
	}
	if err := decodeRequest(w, r, 256<<10, &request); err != nil {
		writeDecodeError(w, err)
		return
	}
	state, err := s.Control.Publish(r.Context(), deviceID, request.Policy, request.Configuration)
	if err != nil {
		if errors.Is(err, app.ErrDeviceNotFound) {
			writeError(w, http.StatusNotFound, "device_not_found", "device does not exist")
			return
		}
		if errors.Is(err, app.ErrInvalidPolicy) || errors.Is(err, app.ErrInvalidConfiguration) {
			writeError(w, http.StatusUnprocessableEntity, "invalid_desired_state", "policy or configuration is invalid")
			return
		}
		s.Logger.Error("desired state publication failed", "component", "control")
		writeError(w, http.StatusInternalServerError, "internal_error", "desired state publication failed")
		return
	}
	writeJSON(w, http.StatusCreated, state)
}

func (s *Server) getReportedState(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method is not allowed")
		return
	}
	if !s.authenticateAdministrator(w, r) {
		return
	}
	if s.Control == nil {
		writeError(w, http.StatusServiceUnavailable, "database_unavailable", "reported state requires PostgreSQL")
		return
	}
	deviceID, ok := managementDeviceID(w, r)
	if !ok {
		return
	}
	state, err := s.Control.LatestReported(r.Context(), deviceID)
	if errors.Is(err, app.ErrDesiredStateMissing) {
		if s.Management != nil {
			if _, deviceErr := s.Management.Device(r.Context(), deviceID); deviceErr != nil {
				s.writeManagementError(w, deviceErr, "managed device lookup failed")
				return
			}
		}
		writeError(w, http.StatusNotFound, "reported_state_missing", "no reported state is available")
		return
	}
	if err != nil {
		s.Logger.Error("reported state query failed", "component", "control")
		writeError(w, http.StatusInternalServerError, "internal_error", "reported state query failed")
		return
	}
	writeJSON(w, http.StatusOK, state)
}

func (s *Server) authenticateDevice(w http.ResponseWriter, r *http.Request) (contracts.Device, bool) {
	raw, ok := bearerToken(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "device_unauthorized", "device bearer credential is required")
		return contracts.Device{}, false
	}
	device, err := s.DeviceService.Authenticate(r.Context(), "Bearer "+raw)
	if errors.Is(err, app.ErrInvalidDevice) {
		writeError(w, http.StatusUnauthorized, "device_unauthorized", "device bearer credential is invalid")
		return contracts.Device{}, false
	}
	if err != nil {
		s.Logger.Error("device authentication failed", "component", "devices")
		writeError(w, http.StatusInternalServerError, "internal_error", "device authentication failed")
		return contracts.Device{}, false
	}
	return device, true
}

func (s *Server) authenticateAdministrator(w http.ResponseWriter, r *http.Request) bool {
	if s.AdminAuth == nil {
		writeError(w, http.StatusServiceUnavailable, "administrator_auth_unavailable", "administrator authentication is not configured")
		return false
	}
	cookie, err := r.Cookie(adminSessionCookie)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "administrator_unauthorized", "administrator session is required")
		return false
	}
	session, ok := s.AdminAuth.session(cookie.Value)
	if !ok {
		clearAdminCookie(w, r, adminSessionCookie)
		writeError(w, http.StatusUnauthorized, "administrator_unauthorized", "administrator session is invalid or expired")
		return false
	}
	if requiresCSRF(r.Method) && !validCSRF(session.CSRFToken, r.Header.Get("X-CSRF-Token")) {
		writeError(w, http.StatusForbidden, "csrf_failed", "a valid CSRF token is required")
		return false
	}
	return true
}

type decodeRequestError struct {
	status  int
	code    string
	message string
}

func (e decodeRequestError) Error() string { return e.message }

func decodeRequest(w http.ResponseWriter, r *http.Request, maxBytes int64, target any) error {
	if encoding := strings.TrimSpace(r.Header.Get("Content-Encoding")); encoding != "" && encoding != "identity" {
		return decodeRequestError{status: http.StatusUnsupportedMediaType, code: "unsupported_encoding", message: "request content encoding is not supported"}
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			return decodeRequestError{status: http.StatusRequestEntityTooLarge, code: "payload_too_large", message: "request payload exceeds the configured limit"}
		}
		return decodeRequestError{status: http.StatusBadRequest, code: "invalid_payload", message: "request body must be valid JSON"}
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return decodeRequestError{status: http.StatusBadRequest, code: "invalid_payload", message: "request body must contain one JSON document"}
	}
	return nil
}

func writeDecodeError(w http.ResponseWriter, err error) {
	var requestError decodeRequestError
	if !errors.As(err, &requestError) {
		writeError(w, http.StatusBadRequest, "invalid_payload", "request body is invalid")
		return
	}
	writeError(w, requestError.status, requestError.code, requestError.message)
}

func bearerToken(r *http.Request) (string, bool) {
	authorization := strings.TrimSpace(r.Header.Get("Authorization"))
	if !strings.HasPrefix(authorization, "Bearer ") {
		return "", false
	}
	token := strings.TrimSpace(strings.TrimPrefix(authorization, "Bearer "))
	return token, token != ""
}

func contractJSON(device contracts.Device) contracts.Device {
	return device
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(value); err != nil {
		slog.Error("HTTP response encoding failed", "error", err)
	}
}
