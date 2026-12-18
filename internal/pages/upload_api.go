package pages

import (
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"mime"
	"net/http"
	"net/url"
	"strings"

	"parcel/internal/store"
)

type apiUpload struct {
	buildMetadataJSON
	UploadUID   string `json:"uploadUid"`
	AppUID      string `json:"appUid"`
	PackageID   string `json:"packageId"`
	VersionCode int64  `json:"versionCode"`
	VersionName string `json:"versionName"`
	Filename    string `json:"filename"`
	SizeBytes   int64  `json:"sizeBytes"`
	URL         string `json:"url"`
}

func uploadAPIHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		privateUploadResponse(w)
		scope, ok := requireUploadToken(w, r, db)
		if !ok {
			return
		}
		ctx, uid := r.Context(), r.PathValue("uid")
		if scope != "" && scope != uid {
			writeUploadAPIError(w, http.StatusForbidden, "token_scope", "This token does not allow uploads to this app.")
			return
		}
		query, err := url.ParseQuery(r.URL.RawQuery)
		if err != nil {
			writeUploadAPIError(w, http.StatusBadRequest, "invalid_query", "Could not read the upload query parameters.")
			return
		}
		values, initPackageID := query["init_package_id"]
		if initPackageID {
			if len(values) != 1 || values[0] != "true" {
				writeUploadAPIError(w, http.StatusBadRequest, "invalid_init_package_id", "Use init_package_id=true once to register the APK's package ID.")
				return
			}
			if scope == "" {
				writeUploadAPIError(w, http.StatusForbidden, "package_init_requires_app_token", "Registering a package ID requires an upload token scoped to this app.")
				return
			}
		}

		if _, err := store.FindApplication(ctx, db, uid); errors.Is(err, sql.ErrNoRows) {
			writeUploadAPIError(w, http.StatusNotFound, "app_not_found", "Application not found.")
			return
		} else if err != nil {
			log.Printf("load app for API upload: %v", err)
			writeUploadAPIError(w, http.StatusInternalServerError, "internal_error", "Could not load the application.")
			return
		}

		mediaType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if mediaType != "multipart/form-data" {
			writeUploadAPIError(w, http.StatusUnsupportedMediaType, "unsupported_media_type", "Use multipart/form-data with one apk file.")
			return
		}
		staged, err := stageAPK(w, r, true)
		if err != nil {
			var limit *http.MaxBytesError
			switch {
			case errors.Is(err, errAPKTooLarge), errors.As(err, &limit):
				writeUploadAPIError(w, http.StatusRequestEntityTooLarge, "apk_too_large", "The APK must be no larger than 150 MB.")
			case errors.Is(err, errBuildMetadata):
				writeUploadAPIError(w, http.StatusBadRequest, "invalid_build_metadata", err.Error())
			case errors.Is(err, errUploadForm):
				writeUploadAPIError(w, http.StatusBadRequest, "invalid_form", "Send one file in the apk field, with optional release_notes, git_commit, and git_dirty fields.")
			case errors.Is(err, errInvalidAPK):
				writeUploadAPIError(w, http.StatusUnprocessableEntity, "invalid_apk", "Could not read the package ID or version code from this APK.")
			default:
				log.Printf("stage API upload: %v", err)
				writeUploadAPIError(w, http.StatusInternalServerError, "internal_error", "Could not stage the APK.")
			}
			return
		}
		defer removeUploadFile(staged.path)
		staged.appUID = uid

		uploadUID, err := saveAPK(ctx, db, staged, "", !initPackageID)
		switch {
		case errors.Is(err, store.ErrPackageNotRegistered):
			writeUploadAPIError(w, http.StatusConflict, "package_not_registered_for_app", "The APK's package ID must already be registered to this app.")
		case errors.Is(err, store.ErrPackageExists):
			writeUploadAPIError(w, http.StatusConflict, "package_belongs_to_another_app", "The APK's package ID already belongs to another app.")
		case err != nil:
			log.Printf("save API upload: %v", err)
			writeUploadAPIError(w, http.StatusInternalServerError, "internal_error", "Could not save the APK.")
		default:
			summary := staged.summary
			location := savedUploadPath(uid, uploadUID)
			w.Header().Set("Location", location)
			writeUploadAPIJSON(w, http.StatusCreated, apiUpload{
				buildMetadataJSON: buildMetadataJSON(staged.metadata),
				UploadUID:         uploadUID, AppUID: uid, PackageID: summary.PackageID,
				VersionCode: summary.VersionCode, VersionName: summary.VersionName,
				Filename: summary.Filename, SizeBytes: summary.SizeBytes, URL: location,
			})
		}
	}
}

func requireUploadToken(w http.ResponseWriter, r *http.Request, db *sql.DB) (scope string, ok bool) {
	auth := strings.Fields(r.Header.Get("Authorization"))
	if len(auth) == 2 && strings.EqualFold(auth[0], "Bearer") {
		var err error
		scope, err = store.AuthenticateUploadToken(r.Context(), db, auth[1])
		if err == nil {
			return scope, true
		}
		if !errors.Is(err, sql.ErrNoRows) {
			log.Printf("check upload token: %v", err)
			writeUploadAPIError(w, http.StatusInternalServerError, "internal_error", "Could not check the upload token.")
			return "", false
		}
	}
	w.Header().Set("WWW-Authenticate", "Bearer")
	writeUploadAPIError(w, http.StatusUnauthorized, "invalid_token", "A valid bearer token is required.")
	return "", false
}

func listAppsAPIHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		privateUploadResponse(w)
		scope, ok := requireUploadToken(w, r, db)
		if !ok {
			return
		}
		apps, err := store.ListAppIdentities(r.Context(), db, scope)
		if err != nil {
			log.Printf("list apps for upload token: %v", err)
			writeUploadAPIError(w, http.StatusInternalServerError, "internal_error", "Could not list apps.")
			return
		}
		writeUploadAPIJSON(w, http.StatusOK, apps)
	}
}

func writeUploadAPIError(w http.ResponseWriter, status int, code, message string) {
	writeUploadAPIJSON(w, status, map[string]string{"error": code, "message": message})
}

func writeUploadAPIJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
