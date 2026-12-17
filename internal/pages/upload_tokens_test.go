package pages

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"parcel/internal/store"
)

func TestUploadTokenListDates(t *testing.T) {
	ctx := t.Context()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "data.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	// Tokens created before timestamps were recorded have no creation date.
	if _, err := db.ExecContext(ctx, `INSERT INTO upload_tokens (uid, token_hash) VALUES ('legacy', zeroblob(32))`); err != nil {
		t.Fatal(err)
	}
	uid, secret, err := store.CreateUploadToken(ctx, db, "")
	if err != nil {
		t.Fatal(err)
	}
	token, err := store.FindUploadToken(ctx, db, uid)
	if err != nil {
		t.Fatal(err)
	}
	created, err := time.Parse(time.RFC3339, token.CreatedAt)
	if err != nil {
		t.Fatalf("new token should have a creation timestamp: %v", err)
	}

	if token.LastUsedAt != "" {
		t.Fatalf("new token should have no recorded use, got %q", token.LastUsedAt)
	}

	r := httptest.NewRequest(http.MethodGet, "/api/apps", nil)
	r.Header.Set("Authorization", "Bearer "+secret)
	apiResponse := httptest.NewRecorder()
	listAppsAPIHandler(db).ServeHTTP(apiResponse, r)
	if apiResponse.Code != http.StatusOK {
		t.Fatalf("authenticated API call returned %d, want 200", apiResponse.Code)
	}
	token, err = store.FindUploadToken(ctx, db, uid)
	if err != nil {
		t.Fatal(err)
	}
	lastUsed, err := time.Parse(time.RFC3339, token.LastUsedAt)
	if err != nil || lastUsed.Before(created) {
		t.Fatalf("expected usage at or after creation, got %q", token.LastUsedAt)
	}

	w := httptest.NewRecorder()
	listUploadTokensHandler(db).ServeHTTP(w, httptest.NewRequest(http.MethodGet, uploadTokensPath, nil))
	if w.Code != http.StatusOK {
		t.Fatalf("got status %d, want 200", w.Code)
	}
	for _, want := range []string{
		`Created <time datetime="` + token.CreatedAt + `">` + created.Format("2 Jan 2006, 15:04 UTC") + `</time>`,
		"Creation date unknown",
		`Last used: <time datetime="` + token.LastUsedAt + `">` + lastUsed.Format("2 Jan 2006, 15:04 UTC") + `</time>`,
		"Last used: Not recorded",
	} {
		if !strings.Contains(w.Body.String(), want) {
			t.Errorf("token list is missing %q", want)
		}
	}
}
