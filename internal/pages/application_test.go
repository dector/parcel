package pages

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"parcel/internal/store"
)

func TestApplicationShowsBuildSizes(t *testing.T) {
	ctx := t.Context()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "data.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	const packageID = "com.example.app"
	uid, err := store.CreateApplication(ctx, db, "Example", packageID, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, upload := range []store.APKUpload{
		{UID: "first", OriginalFilename: "first.apk", SizeBytes: 1_500_000, VersionCode: 1},
		{UID: "second", OriginalFilename: "second.apk", SizeBytes: 750_000, VersionCode: 2},
	} {
		upload.AppUID = uid
		upload.PackageID = packageID
		upload.StoragePath = upload.OriginalFilename
		if err := store.SaveAPK(ctx, db, upload); err != nil {
			t.Fatal(err)
		}
	}

	r := httptest.NewRequest(http.MethodGet, applicationPath(uid), nil)
	r.SetPathValue("uid", uid)
	w := httptest.NewRecorder()
	applicationDetailHandler(db).ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("got status %d, want 200", w.Code)
	}
	for _, want := range []string{
		`<span title="1500000 bytes">1.5 MB</span>`,
		`<span title="750000 bytes">750 KB</span>`,
	} {
		if !strings.Contains(w.Body.String(), want) {
			t.Errorf("build list is missing %q", want)
		}
	}
}
