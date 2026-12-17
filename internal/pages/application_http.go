package pages

import (
	"database/sql"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/a-h/templ"

	"parcel/internal/store"
)

type applicationForm struct {
	Name, PackageID, PackageLabel string
	Error                         string
}

var androidPackageID = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_]*(\.[a-zA-Z][a-zA-Z0-9_]*)+$`)

func RegisterApplicationRoutes(mux *http.ServeMux, db *sql.DB) {
	auth := &browserAuth{db: db, passwordChecks: make(chan struct{}, 4)}
	protect := http.NewCrossOriginProtection().Handler
	mux.HandleFunc("GET /login", auth.login)
	mux.Handle("POST /login", protect(http.HandlerFunc(auth.login)))
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		writeUploadAPIJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.Handle("GET /api/v1/apps", listAppsAPIHandler(db))
	mux.Handle("POST /api/v1/apps/{uid}/uploads", uploadAPIHandler(db))
	registerCatalogAPIRoutes(mux, auth)

	browser := http.NewServeMux()
	browser.HandleFunc("GET /sessions", auth.sessions)
	browser.Handle("POST /sessions/{uid}/revoke", protect(http.HandlerFunc(auth.revoke)))
	browser.Handle("GET /{$}", catalogHandler(db))
	browser.Handle("GET /new", templ.Handler(newApplication(applicationForm{})))
	browser.Handle("POST /new", protect(createApplicationHandler(db)))
	browser.Handle("GET /apps/{uid}", applicationDetailHandler(db))
	browser.Handle("GET /apps/{uid}/uploads/{upload}", uploadDetailsHandler(db))
	browser.Handle("GET /apps/{uid}/uploads/{upload}/download", uploadDownloadHandler(db))
	registerAPKUploadRoutes(browser, db)
	registerUploadTokenRoutes(browser, db)
	registerMaintenanceRoutes(browser, db)
	mux.Handle("/", auth.requireSession(browser))
}

func catalogHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		apps, err := store.ListCatalogApplications(r.Context(), db)
		if err != nil {
			log.Printf("load catalog: %v", err)
			http.Error(w, "Could not load the catalog.", http.StatusInternalServerError)
			return
		}
		androidOnly := r.URL.Query().Get("platform") == "android"
		if androidOnly {
			apps = slices.DeleteFunc(apps, func(app store.CatalogApplication) bool { return !app.HasAndroid })
		}
		templ.Handler(Catalog(apps, androidOnly)).ServeHTTP(w, r)
	}
}

func applicationPath(uid string) string {
	return "/apps/" + url.PathEscape(uid)
}

func createApplicationHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
		if err := r.ParseForm(); err != nil {
			http.Error(w, "Could not read the application form.", http.StatusBadRequest)
			return
		}

		form := applicationForm{
			Name:         strings.TrimSpace(r.PostForm.Get("name")),
			PackageID:    strings.TrimSpace(r.PostForm.Get("package_id")),
			PackageLabel: strings.TrimSpace(r.PostForm.Get("package_label")),
		}
		status := http.StatusUnprocessableEntity
		switch {
		case form.Name == "":
			form.Error = "Enter an application name."
		case form.PackageID != "" && !androidPackageID.MatchString(form.PackageID):
			form.Error = "Enter a valid Android package ID, such as com.example.app."
		default:
			uid, err := store.CreateApplication(r.Context(), db, form.Name, form.PackageID, form.PackageLabel)
			if err == nil {
				http.Redirect(w, r, applicationPath(uid), http.StatusSeeOther)
				return
			}
			if errors.Is(err, store.ErrPackageExists) {
				status = http.StatusConflict
				form.Error = "That Android package ID already belongs to an application."
			} else {
				log.Printf("create application: %v", err)
				status = http.StatusInternalServerError
				form.Error = "Could not save the application. Try again."
			}
		}
		templ.Handler(newApplication(form), templ.WithStatus(status)).ServeHTTP(w, r)
	}
}

func applicationDetailHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		uid := r.PathValue("uid")
		app, err := store.FindApplication(r.Context(), db, uid)
		if errors.Is(err, sql.ErrNoRows) {
			http.NotFound(w, r)
			return
		}
		if err != nil {
			log.Printf("load application: %v", err)
			http.Error(w, "Could not load the application.", http.StatusInternalServerError)
			return
		}
		before := r.URL.Query().Get("before")
		uploads, next, err := store.ListApplicationUploads(r.Context(), db, uid, before)
		if errors.Is(err, sql.ErrNoRows) {
			http.NotFound(w, r)
			return
		}
		if err != nil {
			log.Printf("list application uploads: %v", err)
			http.Error(w, "Could not load application uploads.", http.StatusInternalServerError)
			return
		}
		tokenCount, err := store.CountAppUploadTokens(r.Context(), db, uid)
		if err != nil {
			log.Printf("count application upload tokens: %v", err)
			http.Error(w, "Could not count application upload tokens.", http.StatusInternalServerError)
			return
		}
		templ.Handler(applicationDetail(uid, app, uploads, before, next, tokenCount)).ServeHTTP(w, r)
	}
}

func uploadTokenCountLabel(count int) string {
	if count == 1 {
		return "1 upload token"
	}
	return fmt.Sprintf("%d upload tokens", count)
}

func formatApplicationDate(value string) string {
	date, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return value
	}
	return date.UTC().Format("2 Jan 2006, 15:04 UTC")
}

func formatBuildVersion(version store.BuildVersion) string {
	name := version.Name
	if name == "" {
		return fmt.Sprintf("Build %d", version.Code)
	}
	if name[0] >= '0' && name[0] <= '9' {
		name = "v" + name
	}
	return fmt.Sprintf("%s (%d)", name, version.Code)
}

func formatUploadAge(uploadedAt string) string {
	date, err := time.Parse(time.RFC3339, uploadedAt)
	if err != nil {
		return uploadedAt
	}
	age := time.Since(date)
	switch {
	case age < time.Minute:
		return "just now"
	case age < time.Hour:
		return fmt.Sprintf("%dm ago", age/time.Minute)
	case age < 24*time.Hour:
		return fmt.Sprintf("%dh ago", age/time.Hour)
	default:
		return fmt.Sprintf("%dd ago", age/(24*time.Hour))
	}
}
