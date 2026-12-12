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

func registerUploadTokenRoutes(mux *http.ServeMux, db *sql.DB) {
	handler := uploadTokenHandler(db)
	protect := http.NewCrossOriginProtection().Handler
	for _, path := range []string{"/upload-tokens/new", "/apps/{uid}/upload-tokens/new"} {
		mux.Handle("GET "+path, handler)
		mux.Handle("POST "+path, protect(handler))
	}
	mux.HandleFunc("GET /upload-tokens", listUploadTokensHandler(db))
	mux.HandleFunc("GET /upload-tokens/{tokenID}/revoke", confirmRevokeUploadTokenHandler(db))
	mux.Handle("POST /upload-tokens/{tokenID}/revoke", protect(revokeUploadTokenHandler(db)))
}

func revokeUploadTokenPath(tokenID string) string {
	return "/upload-tokens/" + url.PathEscape(tokenID) + "/revoke"
}

func listUploadTokensHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		privateUploadResponse(w)
		tokens, err := store.ListUploadTokens(r.Context(), db)
		if err != nil {
			log.Printf("list upload tokens: %v", err)
			http.Error(w, "Could not load upload tokens.", http.StatusInternalServerError)
			return
		}
		templ.Handler(uploadTokenList(tokens)).ServeHTTP(w, r)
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
		templ.Handler(confirmRevokeUploadToken(token)).ServeHTTP(w, r)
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
		http.Redirect(w, r, "/upload-tokens", http.StatusSeeOther)
	}
}

func uploadTokenHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		privateUploadResponse(w)
		uid := r.PathValue("uid")
		action, back, scope := "/upload-tokens/new", "/", "All apps"
		if uid != "" {
			app, err := store.FindApplication(r.Context(), db, uid)
			if errors.Is(err, sql.ErrNoRows) {
				http.NotFound(w, r)
				return
			}
			if err != nil {
				log.Printf("load app for upload token: %v", err)
				http.Error(w, "Could not load the application.", http.StatusInternalServerError)
				return
			}
			back = applicationPath(uid)
			action, scope = back+"/upload-tokens/new", app.Name
		}

		if r.Method != http.MethodPost {
			templ.Handler(newUploadToken(action, back, scope, "", "")).ServeHTTP(w, r)
			return
		}
		tokenID, token, err := store.CreateUploadToken(r.Context(), db, uid)
		if err != nil {
			log.Printf("create upload token: %v", err)
			http.Error(w, "Could not create an upload token.", http.StatusInternalServerError)
			return
		}
		templ.Handler(newUploadToken(action, back, scope, tokenID, token), templ.WithStatus(http.StatusCreated)).ServeHTTP(w, r)
	}
}
