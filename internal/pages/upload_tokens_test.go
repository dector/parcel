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
		`Created: <time datetime="` + token.CreatedAt + `">` + created.Format("2 Jan 2006, 15:04 UTC") + `</time>`,
		"Created: Unknown",
		`Last used: <time datetime="` + token.LastUsedAt + `">` + lastUsed.Format("2 Jan 2006, 15:04 UTC") + `</time>`,
		"Last used: Not recorded",
	} {
		if !strings.Contains(w.Body.String(), want) {
			t.Errorf("token list is missing %q", want)
		}
	}
}

func TestUploadTokenProjectFilter(t *testing.T) {
	ctx := t.Context()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "data.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	createProject := func(name string) string {
		t.Helper()
		uid, err := store.CreateApplication(ctx, db, name, "", "")
		if err != nil {
			t.Fatal(err)
		}
		return uid
	}
	createToken := func(appUID string) string {
		t.Helper()
		uid, _, err := store.CreateUploadToken(ctx, db, appUID)
		if err != nil {
			t.Fatal(err)
		}
		return uid
	}
	first := createProject("Project One")
	second := createProject("Project Two")
	createProject("Project Without Tokens")
	firstToken := createToken(first)
	createToken(first)
	secondToken := createToken(second)
	globalToken := createToken("")

	get := func(path string) string {
		t.Helper()
		w := httptest.NewRecorder()
		listUploadTokensHandler(db).ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != http.StatusOK {
			t.Fatalf("%s returned %d, want 200", path, w.Code)
		}
		return w.Body.String()
	}
	all := get(uploadTokensPath)
	filtered := get(uploadTokensForAppPath(first))
	for _, want := range []string{`<span id="upload-token-filter-label">Filter by: All</span>`, `type="checkbox" name="app" value="" checked`, `</svg> New</a>`, `<code>` + globalToken + `</code>`} {
		if !strings.Contains(all, want) {
			t.Errorf("unfiltered list is missing %q", want)
		}
	}
	for _, want := range []string{`<span id="upload-token-filter-label">Filter by: Project One</span>`, `type="checkbox" name="app" value="` + first + `" checked`, `<code>` + firstToken + `</code>`} {
		if !strings.Contains(filtered, want) {
			t.Errorf("filtered list is missing %q", want)
		}
	}
	for _, body := range []string{all, filtered} {
		for _, uid := range []string{first, second} {
			if count := strings.Count(body, `type="checkbox" name="app" value="`+uid+`"`); count != 1 {
				t.Errorf("got %d filter checkboxes for %s, want 1", count, uid)
			}
		}
		if strings.Contains(body, "Project Without Tokens") {
			t.Error("filter includes a project without tokens")
		}
	}
	for _, uid := range []string{secondToken, globalToken} {
		if strings.Contains(filtered, `<code>`+uid+`</code>`) {
			t.Errorf("filtered list shows out-of-scope token %s", uid)
		}
	}

	for _, uid := range []string{first, second} {
		if !strings.Contains(all, `name="app" value="`+uid+`" checked`) {
			t.Errorf("All should check project %s", uid)
		}
	}
	selectedAll := get(uploadTokensPath + "?filter=1&app=&app=" + first + "&app=" + second)
	if !strings.Contains(selectedAll, `<code>`+globalToken+`</code>`) {
		t.Error("applying All should still include global tokens")
	}
	cleared := get(uploadTokensPath + "?filter=1")
	if !strings.Contains(cleared, "No projects selected.") || strings.Contains(cleared, `class="upload-token-card"`) || strings.Contains(cleared, ` checked`) {
		t.Error("applying with every checkbox cleared should show no tokens and no checked options")
	}
}

func TestUploadTokenPagination(t *testing.T) {
	ctx := t.Context()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "data.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	appUID, err := store.CreateApplication(ctx, db, "Paged Project", "", "")
	if err != nil {
		t.Fatal(err)
	}
	var oldest string
	for i := range 11 {
		uid, _, err := store.CreateUploadToken(ctx, db, appUID)
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			oldest = uid
		}
	}
	if _, _, err := store.CreateUploadToken(ctx, db, ""); err != nil {
		t.Fatal(err)
	}

	handler := listUploadTokensHandler(db)
	for _, tc := range []struct {
		page, count int
		pageLabel   string
		datastar    bool
	}{
		{1, 10, "Page 1 of 2", false},
		{2, 1, "Page 2 of 2", true},
		{99, 1, "Page 2 of 2", true},
	} {
		r := httptest.NewRequest(http.MethodGet, uploadTokensPagePath([]string{appUID}, tc.page), nil)
		if tc.datastar {
			r.Header.Set("Datastar-Request", "true")
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		body := w.Body.String()
		if w.Code != http.StatusOK || !strings.Contains(body, tc.pageLabel) || strings.Count(body, `class="application-panel upload-token-card"`) != tc.count {
			t.Errorf("page %d: want status 200, %q and %d tokens", tc.page, tc.pageLabel, tc.count)
		}
		if tc.datastar {
			if strings.Contains(body, "<html") || !strings.Contains(body, `id="upload-token-results"`) || !strings.Contains(body, `<code>`+oldest+`</code>`) {
				t.Errorf("page %d: want only the results patch containing the oldest project token", tc.page)
			}
		}
	}
}

func TestUploadTokenRevocationDialog(t *testing.T) {
	ctx := t.Context()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "data.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	appUID, err := store.CreateApplication(ctx, db, "Example Project", "", "")
	if err != nil {
		t.Fatal(err)
	}
	tokenUID, _, err := store.CreateUploadToken(ctx, db, appUID)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.CreateUploadToken(ctx, db, ""); err != nil {
		t.Fatal(err)
	}

	mux := http.NewServeMux()
	registerUploadTokenRoutes(mux, db)
	request := func(method, path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(method, path, nil))
		return w
	}

	all := request(http.MethodGet, uploadTokensPath)
	if all.Code != http.StatusOK {
		t.Fatalf("list returned %d, want 200", all.Code)
	}
	body := all.Body.String()
	for _, want := range []string{`>All projects</p>`, `>Example Project</a>`, `>ID:</span> <code>` + tokenUID + `</code>`} {
		if !strings.Contains(body, want) {
			t.Errorf("token list is missing %q", want)
		}
	}
	for _, unwanted := range []string{"Scope:", "Token ID"} {
		if strings.Contains(body, unwanted) {
			t.Errorf("token list still shows %q", unwanted)
		}
	}

	filteredPath := uploadTokensForAppPath(appUID)
	revokePath := revokeUploadTokenPath(tokenUID, []string{appUID}, 1)
	dialogID := "revoke-upload-token-" + tokenUID
	filtered := request(http.MethodGet, filteredPath)
	if filtered.Code != http.StatusOK {
		t.Fatalf("filtered list returned %d, want 200", filtered.Code)
	}
	for _, want := range []string{
		`href="` + revokePath + `" data-revoke-dialog="` + dialogID + `"`,
		`<dialog class="upload-token-dialog" id="` + dialogID + `"`,
		`action="` + revokePath + `" method="post"`,
		`formmethod="dialog" autofocus`,
	} {
		if !strings.Contains(filtered.Body.String(), want) {
			t.Errorf("filtered token list is missing %q", want)
		}
	}
	if fallback := request(http.MethodGet, revokePath); fallback.Code != http.StatusOK {
		t.Errorf("fallback confirmation returned %d, want 200", fallback.Code)
	}
	if revoked := request(http.MethodPost, revokePath); revoked.Code != http.StatusSeeOther || revoked.Header().Get("Location") != filteredPath {
		t.Errorf("revoke returned %d with location %q, want 303 to %q", revoked.Code, revoked.Header().Get("Location"), filteredPath)
	}
	if count, err := store.CountAppUploadTokens(ctx, db, appUID); err != nil || count != 0 {
		t.Errorf("app has %d tokens after revocation, want 0 (err: %v)", count, err)
	}
}
