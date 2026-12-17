package pages

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"parcel/internal/store"
)

func TestCatalogAPI(t *testing.T) {
	t.Chdir(t.TempDir())
	ctx := t.Context()
	db, err := store.Open(ctx, "test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := store.CreateUser(ctx, db, "alice", "test password"); err != nil {
		t.Fatal(err)
	}
	const packageID = "com.example.app"
	appUID, err := store.CreateApplication(ctx, db, "Example", packageID, "Example Android")
	if err != nil {
		t.Fatal(err)
	}
	emptyUID, err := store.CreateApplication(ctx, db, "Empty", "", "")
	if err != nil {
		t.Fatal(err)
	}
	const apk = "test APK bytes"
	dir := filepath.Join(apkStorageRoot, appUID, "apk")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 11; i++ {
		uid := fmt.Sprintf("upload-%02d", i)
		path := filepath.Join(dir, uid+".apk")
		if err := store.SaveAPK(ctx, db, store.APKUpload{
			UID: uid, AppUID: appUID, PackageID: packageID, VersionCode: int64(i), VersionName: "release",
			OriginalFilename: "example.apk", SizeBytes: int64(len(apk)), StoragePath: path,
		}); err != nil {
			t.Fatal(err)
		}
		if i == 11 {
			if err := os.WriteFile(path, []byte(apk), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := db.ExecContext(ctx, `UPDATE uploads SET lost = 1 WHERE uid = 'upload-01'`); err != nil {
		t.Fatal(err)
	}

	mux := http.NewServeMux()
	RegisterApplicationRoutes(mux, db)
	var cookie *http.Cookie
	request := func(method, path, body string, status int, crossSite ...bool) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, "https://parcel.example"+path, strings.NewReader(body))
		if body != "" {
			r.Header.Set("Content-Type", "application/json")
		}
		if len(crossSite) != 0 {
			r.Header.Set("Sec-Fetch-Site", "cross-site")
		}
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != status || w.Header().Get("Location") != "" {
			t.Fatalf("%s %s: got %d with body %s, want %d without a redirect", method, path, w.Code, w.Body, status)
		}
		return w
	}
	decode := func(w *httptest.ResponseRecorder, value any) {
		t.Helper()
		if w.Header().Get("Content-Type") != "application/json" {
			t.Fatalf("expected JSON, got %v", w.Header())
		}
		if err := json.Unmarshal(w.Body.Bytes(), value); err != nil {
			t.Fatal(err)
		}
	}

	const sessionPath = "/api/v1/session"
	const credentials = `{"username":"alice","password":"test password"}`
	var apiError map[string]string
	decode(request("GET", catalogAppsPath, "", 401), &apiError)
	if apiError["error"] != "invalid_session" {
		t.Fatal(apiError)
	}
	request("POST", sessionPath, credentials, 403, true)
	request("POST", sessionPath, credentials+` {}`, 400)
	request("POST", sessionPath, `{"username":"alice","password":"wrong"}`, 401)
	login := request("POST", sessionPath, credentials, 200)
	var identity map[string]string
	decode(login, &identity)
	cookies := login.Result().Cookies()
	if identity["username"] != "alice" || len(cookies) != 1 || cookies[0].Name != sessionCookieName || !cookies[0].Secure || !cookies[0].HttpOnly {
		t.Fatal("sign-in should return the username and a secure session cookie")
	}
	cookie = cookies[0]

	var catalog struct{ Apps []catalogAPIApp }
	decode(request("GET", catalogAppsPath, "", 200), &catalog)
	apps := map[string]catalogAPIApp{}
	for _, app := range catalog.Apps {
		apps[app.UID] = app
	}
	if len(apps) != 2 || !apps[appUID].HasAndroid || apps[emptyUID].Name != "Empty" || apps[emptyUID].HasAndroid {
		t.Fatal(catalog)
	}
	request("GET", "/api/v1/apps", "", 401) // A session is not an upload token.
	request("DELETE", sessionPath, "", 403, true)
	builds := catalogAppsPath + "/" + appUID + "/builds"
	var page struct {
		Builds     []catalogAPIBuild
		NextCursor *string
	}
	decode(request("GET", builds, "", 200), &page)
	if len(page.Builds) != 10 || page.Builds[0].UID != "upload-11" || page.NextCursor == nil || *page.NextCursor != "upload-02" {
		t.Fatal(page)
	}
	decode(request("GET", builds+"?before="+url.QueryEscape(*page.NextCursor), "", 200), &page)
	if len(page.Builds) != 1 || page.Builds[0].DownloadAvailable || page.NextCursor != nil {
		t.Fatal(page)
	}
	decode(request("GET", catalogAppsPath+"/"+emptyUID+"/builds", "", 200), &page)
	if page.Builds == nil || len(page.Builds) != 0 || page.NextCursor != nil {
		t.Fatal(page)
	}
	request("GET", builds+"?before=unknown", "", 400)
	request("GET", catalogAppsPath+"/unknown/builds", "", 404)

	var details catalogAPIBuildDetails
	downloadPath := builds + "/upload-11/download"
	decode(request("GET", builds+"/upload-11", "", 200), &details)
	if details.PackageID != packageID || details.PackageLabel != "Example Android" || details.VersionCode != 11 || details.DownloadPath == nil || *details.DownloadPath != downloadPath {
		t.Fatal(details)
	}
	download := request("GET", downloadPath, "", 200)
	if download.Body.String() != apk || download.Header().Get("Content-Type") != "application/vnd.android.package-archive" || download.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("expected a private APK download", download.Header())
	}
	decode(request("GET", builds+"/upload-01", "", 200), &details)
	if details.DownloadAvailable || details.DownloadPath != nil {
		t.Fatal(details)
	}
	request("GET", builds+"/upload-01/download", "", 404) // Marked lost.
	request("GET", builds+"/upload-02/download", "", 404) // Missing on disk.
	request("GET", catalogAppsPath+"/"+emptyUID+"/builds/upload-11", "", 404)

	logout := request("DELETE", sessionPath, "", 204)
	if cookies := logout.Result().Cookies(); len(cookies) != 1 || cookies[0].MaxAge != -1 {
		t.Fatal("sign-out should clear the cookie")
	}
	request("GET", downloadPath, "", 401)
}
