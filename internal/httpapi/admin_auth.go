package httpapi

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"
)

const (
	adminSessionCookie = "sbf_admin_session"
	adminCSRFCookie    = "sbf_admin_csrf"
	AdminSessionTTL    = 8 * time.Hour
	loginCSRFTTL       = 5 * time.Minute
)

type AdminAuth struct {
	username string
	hash     []byte
	ttl      time.Duration
	now      func() time.Time

	mu       sync.Mutex
	sessions map[[sha256.Size]byte]adminSession
}

type adminSession struct {
	csrfToken string
	expiresAt time.Time
}

type adminSessionInfo struct {
	Username  string    `json:"username"`
	CSRFToken string    `json:"csrf_token"`
	ExpiresAt time.Time `json:"expires_at"`
}

func NewAdminAuth(username, passwordHash string, ttl time.Duration) (*AdminAuth, error) {
	username = strings.TrimSpace(username)
	if username == "" || len(username) > 128 {
		return nil, fmt.Errorf("administrator username must contain 1 to 128 characters")
	}
	cost, err := bcrypt.Cost([]byte(passwordHash))
	if err != nil || cost < bcrypt.DefaultCost {
		return nil, fmt.Errorf("administrator password hash must be a bcrypt hash with cost %d or higher", bcrypt.DefaultCost)
	}
	if ttl <= 0 {
		return nil, fmt.Errorf("administrator session duration must be positive")
	}
	return &AdminAuth{
		username: username,
		hash:     []byte(passwordHash),
		ttl:      ttl,
		now:      time.Now,
		sessions: make(map[[sha256.Size]byte]adminSession),
	}, nil
}

func (a *AdminAuth) verify(username, password string) bool {
	usernameMatches := subtle.ConstantTimeCompare([]byte(username), []byte(a.username)) == 1
	passwordErr := bcrypt.CompareHashAndPassword(a.hash, []byte(password))
	return usernameMatches && passwordErr == nil
}

func (a *AdminAuth) createSession() (string, adminSessionInfo, error) {
	sessionID, err := randomToken()
	if err != nil {
		return "", adminSessionInfo{}, err
	}
	csrfToken, err := randomToken()
	if err != nil {
		return "", adminSessionInfo{}, err
	}
	expiresAt := a.now().Add(a.ttl)
	idHash, ok := sessionHash(sessionID)
	if !ok {
		return "", adminSessionInfo{}, fmt.Errorf("generated administrator session token is invalid")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.removeExpiredLocked()
	a.sessions[idHash] = adminSession{csrfToken: csrfToken, expiresAt: expiresAt}
	return sessionID, adminSessionInfo{
		Username: a.username, CSRFToken: csrfToken, ExpiresAt: expiresAt.UTC(),
	}, nil
}

func (a *AdminAuth) session(sessionID string) (adminSessionInfo, bool) {
	idHash, ok := sessionHash(sessionID)
	if !ok {
		return adminSessionInfo{}, false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.removeExpiredLocked()
	session, exists := a.sessions[idHash]
	if !exists {
		return adminSessionInfo{}, false
	}
	return adminSessionInfo{
		Username: a.username, CSRFToken: session.csrfToken, ExpiresAt: session.expiresAt.UTC(),
	}, true
}

func (a *AdminAuth) revoke(sessionID string) {
	idHash, ok := sessionHash(sessionID)
	if !ok {
		return
	}
	a.mu.Lock()
	delete(a.sessions, idHash)
	a.mu.Unlock()
}

func (a *AdminAuth) removeExpiredLocked() {
	now := a.now()
	for id, session := range a.sessions {
		if !now.Before(session.expiresAt) {
			delete(a.sessions, id)
		}
	}
}

func randomToken() (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("generate administrator token: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

func sessionHash(sessionID string) ([sha256.Size]byte, bool) {
	raw, err := base64.RawURLEncoding.DecodeString(sessionID)
	if err != nil || len(raw) != 32 {
		return [sha256.Size]byte{}, false
	}
	return sha256.Sum256(raw), true
}

func validCSRF(cookieToken, headerToken string) bool {
	return cookieToken != "" && headerToken != "" &&
		subtle.ConstantTimeCompare([]byte(cookieToken), []byte(headerToken)) == 1
}

func setAdminCookie(w http.ResponseWriter, r *http.Request, name, value string, maxAge int, expires time.Time) {
	http.SetCookie(w, &http.Cookie{
		Name: name, Value: value, Path: "/management", Expires: expires.UTC(),
		MaxAge: maxAge, HttpOnly: true, Secure: requestUsesHTTPS(r), SameSite: http.SameSiteStrictMode,
	})
}

func clearAdminCookie(w http.ResponseWriter, r *http.Request, name string) {
	setAdminCookie(w, r, name, "", -1, time.Unix(1, 0))
}

func requestUsesHTTPS(r *http.Request) bool {
	return r.TLS != nil || strings.EqualFold(r.URL.Scheme, "https")
}
