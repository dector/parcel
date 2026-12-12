package pages

import (
	"database/sql"
	"errors"
	"log"
	"net/http"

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
			templ.Handler(newUploadToken(action, back, scope, "")).ServeHTTP(w, r)
			return
		}
		token, err := store.CreateUploadToken(r.Context(), db, uid)
		if err != nil {
			log.Printf("create upload token: %v", err)
			http.Error(w, "Could not create an upload token.", http.StatusInternalServerError)
			return
		}
		templ.Handler(newUploadToken(action, back, scope, token), templ.WithStatus(http.StatusCreated)).ServeHTTP(w, r)
	}
}
