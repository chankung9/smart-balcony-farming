package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"smart-balcony-farming/internal/app"
	"smart-balcony-farming/internal/contracts"
)

type Readiness interface {
	Ping(context.Context) error
}

type Server struct {
	DeviceService  *app.DeviceService
	Readiness      Readiness
	BootstrapToken string
	Logger         interface {
		Info(string, ...any)
		Error(string, ...any)
	}
}

func NewMux(server *Server) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/health", server.health)
	mux.HandleFunc("/ready", server.ready)

	management := http.HandlerFunc(server.registerDevice)
	device := http.HandlerFunc(server.deviceMe)
	mux.Handle("/management/devices", VersionMiddleware(management))
	mux.Handle("/devices/me", VersionMiddleware(device))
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

func (s *Server) registerDevice(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method is not allowed")
		return
	}
	if s.Readiness == nil {
		writeError(w, http.StatusServiceUnavailable, "database_unavailable", "device registration requires the PostgreSQL database")
		return
	}
	adminToken, ok := bearerToken(r)
	if !ok || s.BootstrapToken == "" || !constantTimeEqual(adminToken, s.BootstrapToken) {
		writeError(w, http.StatusUnauthorized, "administrator_unauthorized", "administrator credential is invalid")
		return
	}
	var request struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_payload", "request body must be valid JSON")
		return
	}
	device, plaintextToken, err := s.DeviceService.Register(r.Context(), request.Name)
	if errors.Is(err, app.ErrInvalidDeviceName) {
		writeError(w, http.StatusBadRequest, "invalid_device_name", "device name is invalid")
		return
	}
	if errors.Is(err, app.ErrDeviceConflict) {
		writeError(w, http.StatusConflict, "device_conflict", "device identity already exists")
		return
	}
	if err != nil {
		s.Logger.Error("device registration failed", "component", "devices")
		writeError(w, http.StatusInternalServerError, "internal_error", "device registration failed")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"device": contractJSON(device),
		"credential": map[string]any{
			"token": plaintextToken,
		},
	})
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
	raw, ok := bearerToken(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "device_unauthorized", "device bearer credential is required")
		return
	}
	device, err := s.DeviceService.Authenticate(r.Context(), "Bearer "+raw)
	if errors.Is(err, app.ErrInvalidDevice) {
		writeError(w, http.StatusUnauthorized, "device_unauthorized", "device bearer credential is invalid")
		return
	}
	if err != nil {
		s.Logger.Error("device authentication failed", "component", "devices")
		writeError(w, http.StatusInternalServerError, "internal_error", "device authentication failed")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"device": contractJSON(device)})
}

func bearerToken(r *http.Request) (string, bool) {
	authorization := strings.TrimSpace(r.Header.Get("Authorization"))
	if !strings.HasPrefix(authorization, "Bearer ") {
		return "", false
	}
	token := strings.TrimSpace(strings.TrimPrefix(authorization, "Bearer "))
	return token, token != ""
}

func constantTimeEqual(left, right string) bool {
	if len(left) != len(right) {
		return false
	}
	var result byte
	for i := range left {
		result |= left[i] ^ right[i]
	}
	return result == 0
}

func contractJSON(device contracts.Device) contracts.Device {
	return device
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
