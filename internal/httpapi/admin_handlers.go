package httpapi

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"smart-balcony-farming/internal/app"
)

func versionedManagement(next http.Handler) http.Handler {
	versioned := VersionMiddleware(next)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		versioned.ServeHTTP(w, r)
	})
}

func requiresCSRF(method string) bool {
	return method == http.MethodPost || method == http.MethodPut ||
		method == http.MethodPatch || method == http.MethodDelete
}

func (s *Server) adminCSRF(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method is not allowed")
		return
	}
	if s.AdminAuth == nil {
		writeError(w, http.StatusServiceUnavailable, "administrator_auth_unavailable", "administrator authentication is not configured")
		return
	}
	token, err := randomToken()
	if err != nil {
		s.Logger.Error("administrator CSRF token generation failed", "component", "auth")
		writeError(w, http.StatusInternalServerError, "internal_error", "administrator session could not be started")
		return
	}
	setAdminCookie(w, r, adminCSRFCookie, token, int(loginCSRFTTL.Seconds()), time.Now().Add(loginCSRFTTL))
	writeJSON(w, http.StatusOK, map[string]string{"csrf_token": token})
}

func (s *Server) adminSession(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		session, ok := s.currentAdminSession(w, r)
		if !ok {
			return
		}
		writeJSON(w, http.StatusOK, session)
	case http.MethodPost:
		s.loginAdministrator(w, r)
	case http.MethodDelete:
		if !s.authenticateAdministrator(w, r) {
			return
		}
		cookie, err := r.Cookie(adminSessionCookie)
		if err != nil {
			writeError(w, http.StatusUnauthorized, "administrator_unauthorized", "administrator session is required")
			return
		}
		s.AdminAuth.revoke(cookie.Value)
		clearAdminCookie(w, r, adminSessionCookie)
		clearAdminCookie(w, r, adminCSRFCookie)
		w.WriteHeader(http.StatusNoContent)
	default:
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method is not allowed")
	}
}

func (s *Server) loginAdministrator(w http.ResponseWriter, r *http.Request) {
	if s.AdminAuth == nil {
		writeError(w, http.StatusServiceUnavailable, "administrator_auth_unavailable", "administrator authentication is not configured")
		return
	}
	csrfCookie, err := r.Cookie(adminCSRFCookie)
	if err != nil || !validCSRF(csrfCookie.Value, r.Header.Get("X-CSRF-Token")) {
		writeError(w, http.StatusForbidden, "csrf_failed", "a valid login CSRF token is required")
		return
	}
	var credentials struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := decodeRequest(w, r, 8<<10, &credentials); err != nil {
		writeDecodeError(w, err)
		return
	}
	if !s.AdminAuth.verify(credentials.Username, credentials.Password) {
		writeError(w, http.StatusUnauthorized, "administrator_unauthorized", "administrator credentials are invalid")
		return
	}
	sessionID, session, err := s.AdminAuth.createSession()
	if err != nil {
		s.Logger.Error("administrator session creation failed", "component", "auth")
		writeError(w, http.StatusInternalServerError, "internal_error", "administrator session could not be created")
		return
	}
	setAdminCookie(w, r, adminSessionCookie, sessionID, int(s.AdminAuth.ttl.Seconds()), session.ExpiresAt)
	clearAdminCookie(w, r, adminCSRFCookie)
	writeJSON(w, http.StatusOK, session)
}

func (s *Server) currentAdminSession(w http.ResponseWriter, r *http.Request) (adminSessionInfo, bool) {
	if s.AdminAuth == nil {
		writeError(w, http.StatusServiceUnavailable, "administrator_auth_unavailable", "administrator authentication is not configured")
		return adminSessionInfo{}, false
	}
	cookie, err := r.Cookie(adminSessionCookie)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "administrator_unauthorized", "administrator session is required")
		return adminSessionInfo{}, false
	}
	session, ok := s.AdminAuth.session(cookie.Value)
	if !ok {
		clearAdminCookie(w, r, adminSessionCookie)
		writeError(w, http.StatusUnauthorized, "administrator_unauthorized", "administrator session is invalid or expired")
		return adminSessionInfo{}, false
	}
	return session, true
}

func (s *Server) managementDevices(w http.ResponseWriter, r *http.Request) {
	if !s.authenticateAdministrator(w, r) {
		return
	}
	switch r.Method {
	case http.MethodGet:
		if s.Management == nil {
			writeError(w, http.StatusServiceUnavailable, "database_unavailable", "device management requires PostgreSQL")
			return
		}
		limit, ok := queryLimit(w, r)
		if !ok {
			return
		}
		devices, err := s.Management.ListDevices(r.Context(), limit)
		if err != nil {
			s.writeManagementError(w, err, "managed device listing failed")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"devices": devices})
	case http.MethodPost:
		if s.Readiness == nil || s.DeviceService == nil {
			writeError(w, http.StatusServiceUnavailable, "database_unavailable", "device registration requires PostgreSQL")
			return
		}
		var request struct {
			Name string `json:"name"`
		}
		if err := decodeRequest(w, r, 8<<10, &request); err != nil {
			writeDecodeError(w, err)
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
			"device":     contractJSON(device),
			"credential": map[string]any{"token": plaintextToken},
		})
	default:
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method is not allowed")
	}
}

func (s *Server) managedDevice(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method is not allowed")
		return
	}
	if !s.authenticateAdministrator(w, r) {
		return
	}
	if s.Management == nil {
		writeError(w, http.StatusServiceUnavailable, "database_unavailable", "device management requires PostgreSQL")
		return
	}
	deviceID, ok := managementDeviceID(w, r)
	if !ok {
		return
	}
	device, err := s.Management.Device(r.Context(), deviceID)
	if err != nil {
		s.writeManagementError(w, err, "managed device lookup failed")
		return
	}
	writeJSON(w, http.StatusOK, device)
}

func (s *Server) managedLatestObservations(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method is not allowed")
		return
	}
	if !s.authenticateAdministrator(w, r) {
		return
	}
	if s.Management == nil {
		writeError(w, http.StatusServiceUnavailable, "database_unavailable", "observation history requires PostgreSQL")
		return
	}
	deviceID, ok := managementDeviceID(w, r)
	if !ok {
		return
	}
	observations, err := s.Management.LatestObservations(r.Context(), deviceID)
	if err != nil {
		s.writeManagementError(w, err, "latest managed observations query failed")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"observations": observations})
}

func (s *Server) managedObservationHistory(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method is not allowed")
		return
	}
	if !s.authenticateAdministrator(w, r) {
		return
	}
	if s.Management == nil {
		writeError(w, http.StatusServiceUnavailable, "database_unavailable", "observation history requires PostgreSQL")
		return
	}
	deviceID, ok := managementDeviceID(w, r)
	if !ok {
		return
	}
	limit, ok := queryLimit(w, r)
	if !ok {
		return
	}
	items, err := s.Management.ObservationHistory(r.Context(), deviceID, limit)
	if err != nil {
		s.writeManagementError(w, err, "managed observation history query failed")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"observations": items})
}

func (s *Server) managedEventHistory(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method is not allowed")
		return
	}
	if !s.authenticateAdministrator(w, r) {
		return
	}
	if s.Management == nil {
		writeError(w, http.StatusServiceUnavailable, "database_unavailable", "event history requires PostgreSQL")
		return
	}
	deviceID, ok := managementDeviceID(w, r)
	if !ok {
		return
	}
	limit, ok := queryLimit(w, r)
	if !ok {
		return
	}
	items, err := s.Management.EventHistory(r.Context(), deviceID, limit)
	if err != nil {
		s.writeManagementError(w, err, "managed event history query failed")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"events": items})
}

func (s *Server) managedDesiredState(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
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
		state, err := s.Control.Desired(r.Context(), deviceID)
		if errors.Is(err, app.ErrDesiredStateMissing) {
			if s.Management != nil {
				if _, deviceErr := s.Management.Device(r.Context(), deviceID); deviceErr != nil {
					s.writeManagementError(w, deviceErr, "managed device lookup failed")
					return
				}
			}
			writeError(w, http.StatusNotFound, "desired_state_missing", "no desired state is available")
			return
		}
		if errors.Is(err, app.ErrDeviceNotFound) {
			writeError(w, http.StatusNotFound, "device_not_found", "device does not exist")
			return
		}
		if err != nil {
			s.Logger.Error("desired state query failed", "component", "control")
			writeError(w, http.StatusInternalServerError, "internal_error", "desired state query failed")
			return
		}
		writeJSON(w, http.StatusOK, state)
	case http.MethodPut:
		s.publishDesiredState(w, r)
	default:
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method is not allowed")
	}
}

func (s *Server) managedDesiredStateHistory(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method is not allowed")
		return
	}
	if !s.authenticateAdministrator(w, r) {
		return
	}
	if s.Management == nil {
		writeError(w, http.StatusServiceUnavailable, "database_unavailable", "desired state history requires PostgreSQL")
		return
	}
	deviceID, ok := managementDeviceID(w, r)
	if !ok {
		return
	}
	limit, ok := queryLimit(w, r)
	if !ok {
		return
	}
	items, err := s.Management.DesiredStateHistory(r.Context(), deviceID, limit)
	if err != nil {
		s.writeManagementError(w, err, "desired state history query failed")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"states": items})
}

func (s *Server) deviceReconciliation(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method is not allowed")
		return
	}
	if !s.authenticateAdministrator(w, r) {
		return
	}
	if s.Management == nil {
		writeError(w, http.StatusServiceUnavailable, "database_unavailable", "reconciliation status requires PostgreSQL")
		return
	}
	deviceID, ok := managementDeviceID(w, r)
	if !ok {
		return
	}
	result, err := s.Management.Reconciliation(r.Context(), deviceID)
	if err != nil {
		s.writeManagementError(w, err, "device reconciliation query failed")
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) writeManagementError(w http.ResponseWriter, err error, message string) {
	switch {
	case errors.Is(err, app.ErrDeviceNotFound):
		writeError(w, http.StatusNotFound, "device_not_found", "device does not exist")
	case errors.Is(err, app.ErrInvalidQueryLimit):
		writeError(w, http.StatusBadRequest, "invalid_limit", "limit must be between 1 and 200")
	default:
		s.Logger.Error(message, "component", "management")
		writeError(w, http.StatusInternalServerError, "internal_error", message)
	}
}

func managementDeviceID(w http.ResponseWriter, r *http.Request) (string, bool) {
	deviceID := r.PathValue("deviceID")
	if _, err := uuid.Parse(deviceID); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_device_id", "deviceID must be a UUID")
		return "", false
	}
	return deviceID, true
}

func queryLimit(w http.ResponseWriter, r *http.Request) (int, bool) {
	raw := strings.TrimSpace(r.URL.Query().Get("limit"))
	if raw == "" {
		return 0, true
	}
	limit, err := strconv.Atoi(raw)
	if err != nil || limit < 1 || limit > 200 {
		writeError(w, http.StatusBadRequest, "invalid_limit", "limit must be between 1 and 200")
		return 0, false
	}
	return limit, true
}
