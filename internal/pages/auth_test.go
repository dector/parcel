package pages

import (
	"database/sql"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"parcel/internal/store"
	"parcel/internal/ui/assets"
)

func TestBrowserAuth(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "data.db")
	open := func() *sql.DB {
		t.Helper()
		db, err := store.Open(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = db.Close() })
		return db
	}
	db := open()
	const password = "Sufficiently long test password"
	passwords := map[string]string{"alice": password, "bob": "aé!"}
	for username, password := range passwords {
		if err := store.CreateUser(ctx, db, username, password); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.CreateUser(ctx, db, "charlie", "aé"); err == nil {
		t.Fatal("a two-character password should be rejected")
	}
	if err := store.CreateUser(ctx, db, "alice", "A different test password"); err == nil {
		t.Fatal("creating a duplicate username should fail")
	}
	newMux := func(db *sql.DB) *http.ServeMux {
		mux := http.NewServeMux()
		RegisterApplicationRoutes(mux, db)
		mux.Handle("GET /assets/{name}", assets.Handler())
		return mux
	}
	mux := newMux(db)
	request := func(method, path string, form url.Values, cookie *http.Cookie, headers ...string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, "http://localhost"+path, strings.NewReader(form.Encode()))
		if form != nil {
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		for i := 0; i < len(headers); i += 2 {
			r.Header.Set(headers[i], headers[i+1])
		}
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w
	}
	check := func(w *httptest.ResponseRecorder, status int, location string) {
		t.Helper()
		if got := w.Header().Get("Location"); w.Code != status || got != location {
			t.Fatalf("got status %d and Location %q, want %d and %q", w.Code, got, status, location)
		}
	}
	const download = "/apps/example/uploads/example/download"
	check(request("GET", download, nil, nil), 303, "/login?next="+url.QueryEscape(download))
	check(request("POST", "/new", nil, nil), 401, "")
	check(request("GET", "/assets/app.css", nil, nil), 200, "")
	check(request("GET", "/login", nil, nil), 200, "")

	check(request("POST", "/login", url.Values{"username": {"alice"}, "password": {password}}, nil,
		"Sec-Fetch-Site", "cross-site"), 403, "")
	for _, username := range []string{"alice", "unknown"} {
		w := request("POST", "/login", url.Values{"username": {username}, "password": {"wrong"}}, nil)
		check(w, 401, "")
		if !strings.Contains(w.Body.String(), "Incorrect username or password.") || len(w.Result().Cookies()) != 0 {
			t.Fatal("invalid credentials should show a generic error and issue no cookie")
		}
	}
	login := func(username, next, wantNext string) *http.Cookie {
		t.Helper()
		w := request("POST", "/login", url.Values{"username": {username}, "password": {passwords[username]}, "next": {next}}, nil)
		check(w, 303, wantNext)
		cookies := w.Result().Cookies()
		if len(cookies) != 1 || cookies[0].Name != sessionCookieName || cookies[0].Value == "" ||
			!cookies[0].HttpOnly || !cookies[0].Secure || cookies[0].SameSite != http.SameSiteLaxMode ||
			cookies[0].Path != "/" || cookies[0].MaxAge != sessionCookieAge {
			t.Fatalf("unexpected session cookie attributes")
		}
		return cookies[0]
	}
	alice := login("alice", download, download)
	otherAlice := login("alice", "//elsewhere.example/", "/")
	bob := login("bob", "/", "/")
	identity := func(cookie *http.Cookie) store.SessionIdentity {
		t.Helper()
		session, err := store.FindSession(ctx, db, cookie.Value)
		if err != nil {
			t.Fatal(err)
		}
		return session
	}
	aliceID, otherAliceID, bobID := identity(alice).UID, identity(otherAlice).UID, identity(bob).UID
	if alice.Value == otherAlice.Value || aliceID == otherAliceID {
		t.Fatal("a login must create a distinct session")
	}
	if _, err := db.ExecContext(ctx, `UPDATE sessions SET created_at = '2000-01-01T00:00:00Z'`); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db = open()
	mux = newMux(db)
	w := request("GET", "/sessions", nil, alice)
	check(w, 200, "")
	if html := w.Body.String(); !strings.Contains(html, "This browser") || !strings.Contains(html, otherAliceID) || strings.Contains(html, bobID) || strings.Contains(html, alice.Value) {
		t.Fatal("sessions page should show only the user's session metadata")
	}
	if cookies := w.Result().Cookies(); len(cookies) != 1 || !cookies[0].Secure || cookies[0].Value != alice.Value || cookies[0].MaxAge != sessionCookieAge || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("an old session should survive restart and renew its browser cookie in a private response")
	}

	revoke := func(uid string) string { return "/sessions/" + uid + "/revoke" }
	check(request("POST", revoke(bobID), nil, alice), 404, "")
	check(request("GET", revoke(otherAliceID), nil, alice), 405, "")
	check(request("POST", revoke(otherAliceID), nil, alice, "Origin", "https://elsewhere.example"), 403, "")
	check(request("GET", "/", nil, otherAlice), 200, "")
	check(request("POST", revoke(otherAliceID), nil, alice), 303, "/sessions")
	check(request("GET", "/", nil, otherAlice), 303, "/login?next=%2F")
	check(request("GET", "/", nil, bob), 200, "")

	w = request("POST", revoke(aliceID), nil, alice)
	check(w, 303, "/login")
	if cookies := w.Result().Cookies(); len(cookies) != 1 || !cookies[0].Secure || cookies[0].MaxAge >= 0 {
		t.Fatal("sign out must clear the session cookie with the Secure flag")
	}
	check(request("GET", "/", nil, alice), 303, "/login?next=%2F")

	const upload = "/api/v1/apps/missing/uploads"
	w = request("POST", upload, nil, bob)
	check(w, 401, "")
	if w.Header().Get("WWW-Authenticate") != "Bearer" {
		t.Fatal("automated uploads must keep requiring bearer tokens")
	}
	_, token, err := store.CreateUploadToken(ctx, db, "")
	if err != nil {
		t.Fatal(err)
	}
	w = request("POST", upload, nil, nil, "Authorization", "Bearer "+token)
	check(w, 404, "") // Authentication passed; the target app does not exist.
	if !strings.Contains(w.Body.String(), "app_not_found") {
		t.Fatal("valid bearer tokens must work without a session cookie")
	}
}

func TestLoginDestination(t *testing.T) {
	for _, invalid := range []string{"https://elsewhere.example", "//elsewhere.example", "/%2felsewhere.example", `/\elsewhere.example`, "/%5celsewhere.example", "/login"} {
		if got := loginDestination(invalid); got != "/" {
			t.Errorf("loginDestination(%q) = %q, want /", invalid, got)
		}
	}
	const local = "/apps/example?before=123"
	if got := loginDestination(local); got != local {
		t.Errorf("loginDestination(%q) = %q", local, got)
	}
}
