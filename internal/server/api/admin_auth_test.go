package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAdminCookieLoginSessionAndLogout(t *testing.T) {
	store := openAPITestDB(t)
	router := NewRouter(Options{
		DB:         store,
		AdminToken: "super-secret-token",
	})

	// Unauthenticated session check returns 200 { authenticated: false } (no 401 noise).
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/admin/auth/session", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("session status = %d", rec.Code)
	}
	var session struct {
		Authenticated bool `json:"authenticated"`
		AuthDisabled  bool `json:"auth_disabled"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&session); err != nil {
		t.Fatal(err)
	}
	if session.Authenticated || session.AuthDisabled {
		t.Fatalf("unexpected initial session: %+v", session)
	}

	// Wrong token returns 401 and sets no cookie.
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/admin/auth/login", bytes.NewBufferString(`{"token":"wrong"}`)))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("bad login status = %d", rec.Code)
	}
	if len(rec.Result().Cookies()) != 0 {
		t.Fatalf("bad login unexpectedly set cookies")
	}

	// Valid token returns 200 and sets HttpOnly SameSite=Lax cookie.
	rec = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/admin/auth/login", bytes.NewBufferString(`{"token":"super-secret-token"}`))
	req.Header.Set("X-Forwarded-Proto", "https")
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("good login status = %d body=%s", rec.Code, rec.Body.String())
	}
	cookies := rec.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != adminSessionCookieName {
		t.Fatalf("unexpected cookies: %+v", cookies)
	}
	c := cookies[0]
	if !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteLaxMode || c.Value == "super-secret-token" {
		t.Fatalf("unsafe cookie attributes: %+v", c)
	}

	// Cookie authenticates both /auth/session and protected admin APIs.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/admin/overview", nil)
	req.AddCookie(c)
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("protected overview with cookie = %d", rec.Code)
	}

	// Logout clears the cookie.
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/admin/auth/logout", nil))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("logout status = %d", rec.Code)
	}
	cleared := rec.Result().Cookies()
	if len(cleared) != 1 || cleared[0].MaxAge >= 0 {
		t.Fatalf("logout did not clear cookie: %+v", cleared)
	}
}
