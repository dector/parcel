package pages

import (
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log"
	"mime"
	"net/http"
	"net/url"

	"parcel/internal/store"
)

const catalogAppsPath = "/api/v1/catalog/apps"

func registerCatalogAPIRoutes(mux *http.ServeMux, auth *browserAuth) {
	api := http.NewServeMux()
	mux.Handle("/api/v1/session", api)
	mux.Handle("/api/v1/catalog/", api)
	protect := http.NewCrossOriginProtection()
	protect.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		privateUploadResponse(w)
		writeUploadAPIError(w, http.StatusForbidden, "cross_origin", "Cross-origin requests are not allowed.")
	}))
	api.Handle("POST /api/v1/session", protect.Handler(http.HandlerFunc(auth.createAPISession)))
	api.Handle("DELETE /api/v1/session", protect.Handler(auth.requireAPISession(auth.deleteAPISession)))
	api.Handle("GET "+catalogAppsPath, auth.requireAPISession(listCatalogAppsAPI(auth.db)))
	api.Handle("GET "+catalogAppsPath+"/{uid}/builds", auth.requireAPISession(listCatalogBuildsAPI(auth.db)))
	api.Handle("GET "+catalogAppsPath+"/{uid}/builds/{upload}", auth.requireAPISession(catalogBuildAPI(auth.db, false)))
	api.Handle("GET "+catalogAppsPath+"/{uid}/builds/{upload}/download", auth.requireAPISession(catalogBuildAPI(auth.db, true)))
}

func (a *browserAuth) createAPISession(w http.ResponseWriter, r *http.Request) {
	privateUploadResponse(w)
	mediaType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if mediaType != "application/json" {
		writeUploadAPIError(w, http.StatusUnsupportedMediaType, "unsupported_media_type", "Send credentials as application/json.")
		return
	}
	var input struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil || decoder.Decode(new(json.RawMessage)) != io.EOF {
		writeUploadAPIError(w, http.StatusBadRequest, "invalid_request", "Send a JSON object with username and password.")
		return
	}

	select {
	case a.passwordChecks <- struct{}{}:
		defer func() { <-a.passwordChecks }()
	default:
		w.Header().Set("Retry-After", "1")
		writeUploadAPIError(w, http.StatusTooManyRequests, "too_many_attempts", "Too many sign-in attempts at once. Try again shortly.")
		return
	}

	userID, err := store.Authenticate(r.Context(), a.db, input.Username, input.Password)
	if errors.Is(err, sql.ErrNoRows) {
		writeUploadAPIError(w, http.StatusUnauthorized, "invalid_credentials", "Incorrect username or password.")
		return
	}
	if err == nil {
		var token string
		token, err = store.CreateSession(r.Context(), a.db, userID)
		if err == nil {
			setSessionCookie(w, token, sessionCookieAge)
			writeUploadAPIJSON(w, http.StatusOK, map[string]string{"username": input.Username})
			return
		}
	}
	catalogAPIInternalError(w, "Could not sign in.", err)
}

func (a *browserAuth) requireAPISession(next func(http.ResponseWriter, *http.Request, store.SessionIdentity)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		privateUploadResponse(w)
		var token string
		if cookie, err := r.Cookie(sessionCookieName); err == nil {
			token = cookie.Value
		}
		session, err := store.FindSession(r.Context(), a.db, token)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			writeUploadAPIError(w, http.StatusUnauthorized, "invalid_session", "A valid session is required.")
		case err != nil:
			catalogAPIInternalError(w, "Could not check your session.", err)
		default:
			if r.Method == http.MethodGet || r.Method == http.MethodHead {
				setSessionCookie(w, token, sessionCookieAge)
			}
			next(w, r, session)
		}
	})
}

func (a *browserAuth) deleteAPISession(w http.ResponseWriter, r *http.Request, session store.SessionIdentity) {
	if err := store.RevokeSession(r.Context(), a.db, session.UserID, session.UID); err != nil && !errors.Is(err, sql.ErrNoRows) {
		catalogAPIInternalError(w, "Could not revoke the session.", err)
		return
	}
	setSessionCookie(w, "", -1)
	w.WriteHeader(http.StatusNoContent)
}

type catalogAPIApp struct {
	UID        string `json:"uid"`
	Name       string `json:"name"`
	HasAndroid bool   `json:"hasAndroid"`
}

type catalogAPIBuild struct {
	UID               string `json:"uid"`
	Filename          string `json:"filename"`
	VersionName       string `json:"versionName"`
	VersionCode       int64  `json:"versionCode"`
	SizeBytes         int64  `json:"sizeBytes"`
	UploadedAt        string `json:"uploadedAt"`
	DownloadAvailable bool   `json:"downloadAvailable"`
}

type catalogAPIBuildDetails struct {
	catalogAPIBuild
	buildMetadataJSON
	PackageID    string  `json:"packageId"`
	PackageLabel string  `json:"packageLabel"`
	DownloadPath *string `json:"downloadPath"`
}

func newCatalogAPIBuild(upload store.ApplicationUpload) catalogAPIBuild {
	return catalogAPIBuild{
		UID: upload.UID, Filename: upload.Filename, SizeBytes: upload.SizeBytes,
		VersionName: upload.Version.Name, VersionCode: upload.Version.Code, UploadedAt: upload.Version.UploadedAt,
		DownloadAvailable: !upload.Lost,
	}
}

func listCatalogAppsAPI(db *sql.DB) func(http.ResponseWriter, *http.Request, store.SessionIdentity) {
	return func(w http.ResponseWriter, r *http.Request, _ store.SessionIdentity) {
		apps, err := store.ListCatalogApplications(r.Context(), db)
		if err != nil {
			catalogAPIInternalError(w, "Could not list apps.", err)
			return
		}
		result := make([]catalogAPIApp, 0, len(apps))
		for _, app := range apps {
			result = append(result, catalogAPIApp{UID: app.UID, Name: app.Name, HasAndroid: app.HasAndroid})
		}
		writeUploadAPIJSON(w, http.StatusOK, map[string][]catalogAPIApp{"apps": result})
	}
}

func listCatalogBuildsAPI(db *sql.DB) func(http.ResponseWriter, *http.Request, store.SessionIdentity) {
	return func(w http.ResponseWriter, r *http.Request, _ store.SessionIdentity) {
		ctx, appUID := r.Context(), r.PathValue("uid")
		query, err := url.ParseQuery(r.URL.RawQuery)
		if err != nil || len(query["before"]) > 1 {
			writeUploadAPIError(w, http.StatusBadRequest, "invalid_cursor", "Pass a single before cursor from the build list.")
			return
		}
		if _, err := store.FindApplication(ctx, db, appUID); errors.Is(err, sql.ErrNoRows) {
			writeUploadAPIError(w, http.StatusNotFound, "app_not_found", "Application not found.")
			return
		} else if err != nil {
			catalogAPIInternalError(w, "Could not load the application.", err)
			return
		}
		uploads, next, err := store.ListApplicationUploads(ctx, db, appUID, query.Get("before"))
		if errors.Is(err, sql.ErrNoRows) {
			writeUploadAPIError(w, http.StatusBadRequest, "invalid_cursor", "The before cursor does not match a build for this app.")
			return
		}
		if err != nil {
			catalogAPIInternalError(w, "Could not list builds.", err)
			return
		}
		page := struct {
			Builds     []catalogAPIBuild `json:"builds"`
			NextCursor *string           `json:"nextCursor"`
		}{Builds: make([]catalogAPIBuild, 0, len(uploads))}
		for _, upload := range uploads {
			page.Builds = append(page.Builds, newCatalogAPIBuild(upload))
		}
		if next != "" {
			page.NextCursor = &next
		}
		writeUploadAPIJSON(w, http.StatusOK, page)
	}
}

func catalogBuildAPI(db *sql.DB, download bool) func(http.ResponseWriter, *http.Request, store.SessionIdentity) {
	return func(w http.ResponseWriter, r *http.Request, _ store.SessionIdentity) {
		appUID := r.PathValue("uid")
		upload, err := store.FindApplicationUpload(r.Context(), db, appUID, r.PathValue("upload"))
		if errors.Is(err, sql.ErrNoRows) {
			writeUploadAPIError(w, http.StatusNotFound, "build_not_found", "Build not found.")
			return
		}
		if err != nil {
			catalogAPIInternalError(w, "Could not load the build.", err)
			return
		}
		if download {
			serveSavedAPK(w, r, appUID, upload, "no-store", func(status int, message string) {
				code := "internal_error"
				if status == http.StatusNotFound {
					code = "apk_not_found"
				}
				writeUploadAPIError(w, status, code, message)
			})
			return
		}
		details := catalogAPIBuildDetails{
			buildMetadataJSON: buildMetadataJSON(upload.BuildMetadata),
			catalogAPIBuild:   newCatalogAPIBuild(upload.ApplicationUpload), PackageID: upload.PackageID, PackageLabel: upload.PackageLabel,
		}
		if details.DownloadAvailable {
			path := catalogAppsPath + "/" + url.PathEscape(appUID) + "/builds/" + url.PathEscape(upload.UID) + "/download"
			details.DownloadPath = &path
		}
		writeUploadAPIJSON(w, http.StatusOK, details)
	}
}

func catalogAPIInternalError(w http.ResponseWriter, message string, err error) {
	log.Printf("catalog API: %s %v", message, err)
	writeUploadAPIError(w, http.StatusInternalServerError, "internal_error", message)
}
