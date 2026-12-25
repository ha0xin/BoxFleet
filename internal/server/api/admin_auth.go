package api

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	adminSessionCookieName   = "boxfleet_admin_session"
	adminSessionMaxAge       = 30 * 24 * 3600 // 30 days
	adminLoginRateWindow     = 5 * time.Minute
	adminLoginMaxFailures    = 10
	adminSessionDomainMarker = "boxfleet.admin.session.v1"
)

type adminAuthenticator struct {
	token         string
	allowInsecure bool
	tokenDigest   [32]byte
	cookieValue   string

	mu       sync.Mutex
	failures map[string][]time.Time
}

func newAdminAuthenticator(token string, allowInsecure bool) *adminAuthenticator {
	token = strings.TrimSpace(token)
	a := &adminAuthenticator{
		token:         token,
		allowInsecure: allowInsecure,
		tokenDigest:   sha256.Sum256([]byte(token)),
		failures:      make(map[string][]time.Time),
	}
	if token != "" {
		mac := hmac.New(sha256.New, []byte(token))
		_, _ = mac.Write([]byte(adminSessionDomainMarker))
		a.cookieValue = hex.EncodeToString(mac.Sum(nil))
	}
	return a
}

func (a *adminAuthenticator) configured() bool {
	return a.token != "" || a.allowInsecure
}

func (a *adminAuthenticator) verifyToken(presented string) bool {
	if a.token == "" {
		return a.allowInsecure
	}
	presented = strings.TrimSpace(presented)
	if presented == "" {
		return false
	}
	digest := sha256.Sum256([]byte(presented))
	return subtle.ConstantTimeCompare(digest[:], a.tokenDigest[:]) == 1
}

func (a *adminAuthenticator) verifyCookie(r *http.Request) bool {
	if a.token == "" {
		return a.allowInsecure
	}
	cookie, err := r.Cookie(adminSessionCookieName)
	if err != nil || cookie.Value == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(cookie.Value), []byte(a.cookieValue)) == 1
}

func (a *adminAuthenticator) isAuthenticated(r *http.Request) bool {
	if a.token == "" {
		return a.allowInsecure
	}
	if a.verifyToken(bearerToken(r.Header.Get("Authorization"))) {
		return true
	}
	return a.verifyCookie(r)
}

func (a *adminAuthenticator) isRateLimited(clientKey string, now time.Time) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	cutoff := now.Add(-adminLoginRateWindow)
	prev := a.failures[clientKey]
	kept := prev[:0]
	for _, ts := range prev {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	if len(kept) == 0 {
		delete(a.failures, clientKey)
		return false
	}
	a.failures[clientKey] = kept
	return len(kept) >= adminLoginMaxFailures
}

func (a *adminAuthenticator) recordFailure(clientKey string, now time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.failures) > 1024 {
		cutoff := now.Add(-adminLoginRateWindow)
		for k, times := range a.failures {
			if len(times) == 0 || !times[len(times)-1].After(cutoff) {
				delete(a.failures, k)
			}
		}
	}
	a.failures[clientKey] = append(a.failures[clientKey], now)
}

func (a *adminAuthenticator) clearFailures(clientKey string) {
	a.mu.Lock()
	delete(a.failures, clientKey)
	a.mu.Unlock()
}

func isSecureHTTPRequest(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	if strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")), "https") {
		return true
	}
	return strings.Contains(strings.ToLower(r.Header.Get("CF-Visitor")), `"https"`)
}

func loginClientKey(r *http.Request) string {
	if cf := strings.TrimSpace(r.Header.Get("CF-Connecting-IP")); cf != "" {
		return cf
	}
	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err == nil && host != "" {
		return host
	}
	return strings.TrimSpace(r.RemoteAddr)
}

func (a *adminAuthenticator) middleware() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !a.configured() {
				http.Error(w, "admin token is not configured", http.StatusServiceUnavailable)
				return
			}
			if !a.isAuthenticated(r) {
				http.Error(w, "invalid admin token", http.StatusUnauthorized)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func adminAuthSessionHandler(auth *adminAuthenticator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !auth.configured() {
			http.Error(w, "admin token is not configured", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, map[string]any{
			"authenticated": auth.isAuthenticated(r),
			"auth_disabled": auth.token == "" && auth.allowInsecure,
		})
	}
}

func adminAuthLoginHandler(auth *adminAuthenticator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !auth.configured() {
			http.Error(w, "admin token is not configured", http.StatusServiceUnavailable)
			return
		}
		clientKey := loginClientKey(r)
		now := time.Now()
		if auth.isRateLimited(clientKey, now) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusTooManyRequests)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "Too many failed attempts. Please wait a few minutes."})
			return
		}
		var payload struct {
			Token string `json:"token"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&payload); err != nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "Invalid request body"})
			return
		}
		if !auth.verifyToken(payload.Token) {
			auth.recordFailure(clientKey, now)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "Invalid admin token"})
			return
		}
		auth.clearFailures(clientKey)
		if auth.cookieValue != "" {
			http.SetCookie(w, &http.Cookie{
				Name:     adminSessionCookieName,
				Value:    auth.cookieValue,
				Path:     "/",
				HttpOnly: true,
				Secure:   isSecureHTTPRequest(r),
				SameSite: http.SameSiteLaxMode,
				MaxAge:   adminSessionMaxAge,
			})
		}
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, map[string]any{"authenticated": true})
	}
}

func adminAuthLogoutHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{
			Name:     adminSessionCookieName,
			Value:    "",
			Path:     "/",
			HttpOnly: true,
			Secure:   isSecureHTTPRequest(r),
			SameSite: http.SameSiteLaxMode,
			MaxAge:   -1,
		})
		w.WriteHeader(http.StatusNoContent)
	}
}
