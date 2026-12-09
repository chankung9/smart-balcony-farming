package httpapi

import (
	"bytes"
	"crypto/tls"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestAdministratorSessionCSRFDeviceBoundaryAndLogout(t *testing.T) {
	server := testServer(t)
	mux := NewMux(server)

	csrfRequest := httptest.NewRequest(http.MethodGet, "/management/csrf", nil)
	csrfRequest.Header.Set("X-API-Versions", "1")
	csrfResponse := httptest.NewRecorder()
	mux.ServeHTTP(csrfResponse, csrfRequest)
	var csrfBody struct {
		Token string `json:"csrf_token"`
	}
	if err := json.Unmarshal(csrfResponse.Body.Bytes(), &csrfBody); err != nil {
		t.Fatal(err)
	}
	var preAuthCookie *http.Cookie
	for _, cookie := range csrfResponse.Result().Cookies() {
		if cookie.Name == adminCSRFCookie {
			preAuthCookie = cookie
		}
	}
	if preAuthCookie == nil || csrfBody.Token == "" {
		t.Fatal("login CSRF bootstrap was incomplete")
	}

	for _, test := range []struct {
		name       string
		cookie     *http.Cookie
		csrf       string
		wantStatus int
	}{
		{name: "missing cookie", csrf: csrfBody.Token, wantStatus: http.StatusForbidden},
		{name: "missing header", cookie: preAuthCookie, wantStatus: http.StatusForbidden},
		{name: "wrong header", cookie: preAuthCookie, csrf: "wrong", wantStatus: http.StatusForbidden},
	} {
		t.Run(test.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodPost, "/management/session",
				strings.NewReader(`{"username":"test-admin","password":"test-admin-password"}`))
			request.Header.Set("X-API-Versions", "1")
			if test.csrf != "" {
				request.Header.Set("X-CSRF-Token", test.csrf)
			}
			if test.cookie != nil {
				request.AddCookie(test.cookie)
			}
			response := httptest.NewRecorder()
			mux.ServeHTTP(response, request)
			if response.Code != test.wantStatus {
				t.Fatalf("login status = %d, want %d", response.Code, test.wantStatus)
			}
		})
	}

	badPassword := httptest.NewRequest(http.MethodPost, "/management/session",
		strings.NewReader(`{"username":"test-admin","password":"wrong"}`))
	badPassword.Header.Set("X-API-Versions", "1")
	badPassword.Header.Set("X-CSRF-Token", csrfBody.Token)
	badPassword.AddCookie(preAuthCookie)
	badPasswordResponse := httptest.NewRecorder()
	mux.ServeHTTP(badPasswordResponse, badPassword)
	if badPasswordResponse.Code != http.StatusUnauthorized {
		t.Fatalf("invalid credentials status = %d, want 401", badPasswordResponse.Code)
	}

	session := loginTestAdmin(t, mux)
	if !session.cookie.HttpOnly || session.cookie.SameSite != http.SameSiteStrictMode ||
		session.cookie.Path != "/management" || session.cookie.Secure {
		t.Fatalf("unexpected local administrator cookie properties: %+v", session.cookie)
	}

	noCSRF := httptest.NewRequest(http.MethodPost, "/management/devices", bytes.NewBufferString(`{"name":"blocked"}`))
	noCSRF.Header.Set("X-API-Versions", "1")
	noCSRF.AddCookie(session.cookie)
	noCSRFResponse := httptest.NewRecorder()
	mux.ServeHTTP(noCSRFResponse, noCSRF)
	if noCSRFResponse.Code != http.StatusForbidden {
		t.Fatalf("management mutation without CSRF status = %d, want 403", noCSRFResponse.Code)
	}

	if response := sendAdminRequest(t, mux, http.MethodPost, "/management/devices",
		`{"name":"session-protected"}`, session); response.Code != http.StatusCreated {
		t.Fatalf("session-authenticated registration status = %d, body = %s", response.Code, response.Body.String())
	}

	deviceRequest := httptest.NewRequest(http.MethodGet, "/devices/me", nil)
	deviceRequest.Header.Set("X-API-Versions", "1")
	deviceRequest.AddCookie(session.cookie)
	deviceResponse := httptest.NewRecorder()
	mux.ServeHTTP(deviceResponse, deviceRequest)
	if deviceResponse.Code != http.StatusUnauthorized {
		t.Fatalf("administrator cookie authenticated a device request: status %d", deviceResponse.Code)
	}

	logoutWithoutCSRF := httptest.NewRequest(http.MethodDelete, "/management/session", nil)
	logoutWithoutCSRF.Header.Set("X-API-Versions", "1")
	logoutWithoutCSRF.AddCookie(session.cookie)
	logoutWithoutCSRFResponse := httptest.NewRecorder()
	mux.ServeHTTP(logoutWithoutCSRFResponse, logoutWithoutCSRF)
	if logoutWithoutCSRFResponse.Code != http.StatusForbidden {
		t.Fatalf("logout without CSRF status = %d, want 403", logoutWithoutCSRFResponse.Code)
	}

	logout := sendAdminRequest(t, mux, http.MethodDelete, "/management/session", "", session)
	if logout.Code != http.StatusNoContent {
		t.Fatalf("logout status = %d, want 204", logout.Code)
	}
	sessionRequest := httptest.NewRequest(http.MethodGet, "/management/session", nil)
	sessionRequest.Header.Set("X-API-Versions", "1")
	sessionRequest.AddCookie(session.cookie)
	sessionResponse := httptest.NewRecorder()
	mux.ServeHTTP(sessionResponse, sessionRequest)
	if sessionResponse.Code != http.StatusUnauthorized {
		t.Fatalf("revoked session status = %d, want 401", sessionResponse.Code)
	}
}

func TestAdministratorCookieIsSecureOverHTTPSAndSessionExpires(t *testing.T) {
	server := testServer(t)
	mux := NewMux(server)
	csrfRequest := httptest.NewRequest(http.MethodGet, "https://example.test/management/csrf", nil)
	csrfRequest.Header.Set("X-API-Versions", "1")
	csrfRequest.TLS = &tls.ConnectionState{}
	csrfResponse := httptest.NewRecorder()
	mux.ServeHTTP(csrfResponse, csrfRequest)
	var csrfBody struct {
		Token string `json:"csrf_token"`
	}
	if err := json.Unmarshal(csrfResponse.Body.Bytes(), &csrfBody); err != nil {
		t.Fatal(err)
	}
	var csrfCookie *http.Cookie
	for _, cookie := range csrfResponse.Result().Cookies() {
		if cookie.Name == adminCSRFCookie {
			csrfCookie = cookie
		}
	}
	if csrfCookie == nil || !csrfCookie.Secure || !csrfCookie.HttpOnly ||
		csrfCookie.SameSite != http.SameSiteStrictMode {
		t.Fatalf("HTTPS CSRF cookie lacks required security attributes: %+v", csrfCookie)
	}

	login := httptest.NewRequest(http.MethodPost, "https://example.test/management/session",
		strings.NewReader(`{"username":"test-admin","password":"test-admin-password"}`))
	login.Header.Set("X-API-Versions", "1")
	login.Header.Set("X-CSRF-Token", csrfBody.Token)
	login.AddCookie(csrfCookie)
	login.TLS = &tls.ConnectionState{}
	loginResponse := httptest.NewRecorder()
	mux.ServeHTTP(loginResponse, login)
	if loginResponse.Code != http.StatusOK {
		t.Fatalf("HTTPS login status = %d, body = %s", loginResponse.Code, loginResponse.Body.String())
	}
	var sessionCookie *http.Cookie
	for _, cookie := range loginResponse.Result().Cookies() {
		if cookie.Name == adminSessionCookie {
			sessionCookie = cookie
		}
	}
	if sessionCookie == nil || !sessionCookie.Secure || !sessionCookie.HttpOnly ||
		sessionCookie.SameSite != http.SameSiteStrictMode || sessionCookie.MaxAge <= 0 {
		t.Fatalf("HTTPS session cookie lacks required security attributes: %+v", sessionCookie)
	}

	sessionID := sessionCookie.Value
	server.AdminAuth.now = func() time.Time { return time.Now().Add(server.AdminAuth.ttl + time.Second) }
	expired := httptest.NewRequest(http.MethodGet, "https://example.test/management/session", nil)
	expired.Header.Set("X-API-Versions", "1")
	expired.AddCookie(sessionCookie)
	expired.TLS = &tls.ConnectionState{}
	expiredResponse := httptest.NewRecorder()
	mux.ServeHTTP(expiredResponse, expired)
	if expiredResponse.Code != http.StatusUnauthorized {
		t.Fatalf("expired session status = %d, want 401", expiredResponse.Code)
	}
	if _, ok := server.AdminAuth.session(sessionID); ok {
		t.Fatal("expired server-side session remains valid")
	}
}
