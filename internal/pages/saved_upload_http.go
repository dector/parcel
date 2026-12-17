package pages

import (
	"database/sql"
	"errors"
	"log"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/a-h/templ"

	"parcel/internal/store"
)

func savedUploadPath(appUID, uploadUID string) string {
	return applicationPath(appUID) + "/uploads/" + url.PathEscape(uploadUID)
}

func uploadsBeforePath(appUID, before string) string {
	return applicationPath(appUID) + "?before=" + url.QueryEscape(before)
}

func uploadDetailsHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		upload, ok := loadSavedUpload(w, r, db)
		if ok {
			templ.Handler(savedUploadDetails(r.PathValue("uid"), upload)).ServeHTTP(w, r)
		}
	}
}

func uploadDownloadHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		upload, ok := loadSavedUpload(w, r, db)
		if !ok {
			return
		}
		serveSavedAPK(w, r, r.PathValue("uid"), upload, "private", func(status int, message string) {
			if status == http.StatusNotFound {
				http.NotFound(w, r)
				return
			}
			http.Error(w, message, status)
		})
	}
}

func serveSavedAPK(w http.ResponseWriter, r *http.Request, appUID string, upload store.UploadDetails, cacheControl string, writeError func(int, string)) {
	if upload.Lost {
		writeError(http.StatusNotFound, "APK not found.")
		return
	}
	relativePath := filepath.Join(appUID, "apk", upload.UID+".apk")
	if filepath.Clean(upload.StoragePath) != filepath.Join(apkStorageRoot, relativePath) {
		log.Printf("unexpected storage path for APK upload %s", upload.UID)
		writeError(http.StatusNotFound, "APK not found.")
		return
	}
	// Use the checked path and prevent symlinks from escaping the upload directory.
	file, err := os.OpenInRoot(apkStorageRoot, relativePath)
	if errors.Is(err, os.ErrNotExist) {
		writeError(http.StatusNotFound, "APK not found.")
		return
	}
	if err != nil {
		log.Printf("open saved APK: %v", err)
		writeError(http.StatusInternalServerError, "Could not open the saved APK.")
		return
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		log.Printf("stat saved APK: %v", err)
		writeError(http.StatusInternalServerError, "Could not read the saved APK.")
		return
	}
	if !info.Mode().IsRegular() {
		writeError(http.StatusNotFound, "APK not found.")
		return
	}
	w.Header().Set("Content-Type", "application/vnd.android.package-archive")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{
		"filename": downloadFilename(upload.Filename),
	}))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", cacheControl)
	http.ServeContent(w, r, "", info.ModTime(), file)
}

func loadSavedUpload(w http.ResponseWriter, r *http.Request, db *sql.DB) (store.UploadDetails, bool) {
	upload, err := store.FindApplicationUpload(r.Context(), db, r.PathValue("uid"), r.PathValue("upload"))
	if errors.Is(err, sql.ErrNoRows) {
		http.NotFound(w, r)
	} else if err != nil {
		log.Printf("load APK upload: %v", err)
		http.Error(w, "Could not load the upload.", http.StatusInternalServerError)
	}
	return upload, err == nil
}

func downloadFilename(filename string) string {
	filename = strings.ToValidUTF8(filename, "_")
	filename = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, filename)
	filename = strings.TrimSpace(path.Base(strings.ReplaceAll(filename, `\`, "/")))
	switch filename {
	case "", ".", "..", "/":
		return "build.apk"
	default:
		return filename
	}
}

func formatUploadTimestamp(uploadedAt string) string {
	date, err := time.Parse(time.RFC3339, uploadedAt)
	if err != nil {
		return uploadedAt
	}
	return date.UTC().Format("2 Jan 2006, 15:04:05 UTC")
}
