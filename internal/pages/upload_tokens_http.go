package pages

import (
	"database/sql"
	"errors"
	"log"
	"net/http"
	"net/url"

	"github.com/a-h/templ"

	"parcel/internal/store"
)

const (
	uploadTokensPath   = "/admin/tokens"
	newUploadTokenPath = uploadTokensPath + "/new"
	globalTokenScope   = "global"
	allProjectsLabel   = "All projects"
)

func registerUploadTokenRoutes(mux *http.ServeMux, db *sql.DB) {
	create := createUploadTokenHandler(db)
	protect := http.NewCrossOriginProtection().Handler
	mux.Handle("GET /admin", http.RedirectHandler(uploadTokensPath, http.StatusSeeOther))
	mux.HandleFunc("GET "+uploadTokensPath, listUploadTokensHandler(db))
	mux.Handle("GET "+newUploadTokenPath, create)
	mux.Handle("POST "+newUploadTokenPath, protect(create))
	mux.HandleFunc("GET "+uploadTokensPath+"/{tokenID}/revoke", confirmRevokeUploadTokenHandler(db))
	mux.Handle("POST "+uploadTokensPath+"/{tokenID}/revoke", protect(revokeUploadTokenHandler(db)))
}

func uploadTokensForAppPath(appUID string) string {
	return withUploadTokenAppFilter(uploadTokensPath, appUID)
}

func revokeUploadTokenPath(tokenID, appUID string) string {
	return withUploadTokenAppFilter(uploadTokensPath+"/"+url.PathEscape(tokenID)+"/revoke", appUID)
}

func withUploadTokenAppFilter(path, appUID string) string {
	if appUID == "" {
		return path
	}
	return path + "?" + url.Values{"app": {appUID}}.Encode()
}

func listUploadTokensHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		privateUploadResponse(w)
		appUID := r.URL.Query().Get("app")
		var appName string
		if appUID != "" {
			app, err := store.FindApplication(r.Context(), db, appUID)
			if errors.Is(err, sql.ErrNoRows) {
				http.NotFound(w, r)
				return
			}
			if err != nil {
				log.Printf("load app for upload token filter: %v", err)
				http.Error(w, "Could not load the application.", http.StatusInternalServerError)
				return
			}
			appName = app.Name
		}
		tokens, err := store.ListUploadTokens(r.Context(), db, appUID)
		if err != nil {
			log.Printf("list upload tokens: %v", err)
			http.Error(w, "Could not load upload tokens.", http.StatusInternalServerError)
			return
		}
		templ.Handler(uploadTokenList(tokens, appUID, appName)).ServeHTTP(w, r)
	}
}

func confirmRevokeUploadTokenHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		privateUploadResponse(w)
		token, err := store.FindUploadToken(r.Context(), db, r.PathValue("tokenID"))
		if errors.Is(err, sql.ErrNoRows) {
			http.NotFound(w, r)
			return
		}
		if err != nil {
			log.Printf("load upload token: %v", err)
			http.Error(w, "Could not load the upload token.", http.StatusInternalServerError)
			return
		}
		templ.Handler(confirmRevokeUploadToken(token, r.URL.Query().Get("app"))).ServeHTTP(w, r)
	}
}

func revokeUploadTokenHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		privateUploadResponse(w)
		if err := store.RevokeUploadToken(r.Context(), db, r.PathValue("tokenID")); err != nil {
			log.Printf("revoke upload token: %v", err)
			http.Error(w, "Could not revoke the upload token.", http.StatusInternalServerError)
			return
		}
		http.Redirect(w, r, uploadTokensForAppPath(r.URL.Query().Get("app")), http.StatusSeeOther)
	}
}

func createUploadTokenHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		privateUploadResponse(w)
		if r.Method == http.MethodPost {
			r.Body = http.MaxBytesReader(w, r.Body, 4<<10)
			if err := r.ParseForm(); err != nil {
				http.Error(w, "Could not read the upload token form.", http.StatusBadRequest)
				return
			}
		}

		apps, err := store.ListCatalogApplications(r.Context(), db)
		if err != nil {
			log.Printf("list applications for upload token: %v", err)
			http.Error(w, "Could not load applications.", http.StatusInternalServerError)
			return
		}
		if r.Method != http.MethodPost {
			templ.Handler(newUploadToken(apps, "")).ServeHTTP(w, r)
			return
		}

		var uid, scope string
		values := r.PostForm["scope"]
		if len(values) == 1 {
			if values[0] == globalTokenScope {
				scope = allProjectsLabel
			} else {
				for _, app := range apps {
					if values[0] == "app:"+app.UID {
						uid, scope = app.UID, app.Name
						break
					}
				}
			}
		}
		if scope == "" {
			templ.Handler(newUploadToken(apps, "Choose All projects or an existing project."), templ.WithStatus(http.StatusUnprocessableEntity)).ServeHTTP(w, r)
			return
		}
		tokenID, token, err := store.CreateUploadToken(r.Context(), db, uid)
		if err != nil {
			log.Printf("create upload token: %v", err)
			http.Error(w, "Could not create an upload token.", http.StatusInternalServerError)
			return
		}
		templ.Handler(createdUploadToken(scope, tokenID, token), templ.WithStatus(http.StatusCreated)).ServeHTTP(w, r)
	}
}
