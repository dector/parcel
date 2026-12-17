package pages

import (
	"database/sql"
	"errors"
	"log"
	"net/http"
	"net/url"
	"strconv"

	"github.com/a-h/templ"

	"parcel/internal/store"
)

const (
	uploadTokensPath    = "/admin/tokens"
	newUploadTokenPath  = uploadTokensPath + "/new"
	globalTokenScope    = "global"
	allProjectsLabel    = "All projects"
	uploadTokenPageSize = 10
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

func uploadTokensForAppPath(appUIDs ...string) string {
	return uploadTokensPagePath(appUIDs, 1)
}

func uploadTokensPagePath(appUIDs []string, page int) string {
	return withUploadTokenQuery(uploadTokensPath, appUIDs, page)
}

func revokeUploadTokenPath(tokenID string, appUIDs []string, page int) string {
	return withUploadTokenQuery(uploadTokensPath+"/"+url.PathEscape(tokenID)+"/revoke", appUIDs, page)
}

func withUploadTokenQuery(path string, appUIDs []string, page int) string {
	query := url.Values{}
	switch {
	case len(appUIDs) > 0:
		query["app"] = appUIDs
	case appUIDs != nil:
		query.Set("filter", "1")
	}
	if page > 1 {
		query.Set("page", strconv.Itoa(page))
	}
	if len(query) == 0 {
		return path
	}
	return path + "?" + query.Encode()
}

func uploadTokenPageNumber(r *http.Request) int {
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	return max(1, page)
}

// A nil filter means All; an empty non-nil filter means no projects are selected.
func uploadTokenAppFilter(r *http.Request) []string {
	query := r.URL.Query()
	var appUIDs []string
	if query.Get("filter") == "1" {
		appUIDs = []string{}
	}
	seen := make(map[string]bool)
	for _, uid := range query["app"] {
		if uid == "" { // The All checkbox has an empty value.
			return nil
		}
		if !seen[uid] {
			seen[uid] = true
			appUIDs = append(appUIDs, uid)
		}
	}
	return appUIDs
}

func listUploadTokensHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		privateUploadResponse(w)
		w.Header().Add("Vary", "Datastar-Request")
		appUIDs := uploadTokenAppFilter(r)
		filterLabel := "All"
		if appUIDs != nil && len(appUIDs) == 0 {
			filterLabel = "None"
		} else if len(appUIDs) > 1 {
			filterLabel = strconv.Itoa(len(appUIDs)) + " projects"
		}
		for _, uid := range appUIDs {
			app, err := store.FindApplication(r.Context(), db, uid)
			if errors.Is(err, sql.ErrNoRows) {
				http.NotFound(w, r)
				return
			}
			if err != nil {
				log.Printf("load app for upload token filter: %v", err)
				http.Error(w, "Could not load the application.", http.StatusInternalServerError)
				return
			}
			if len(appUIDs) == 1 {
				filterLabel = app.Name
			}
		}
		page := store.UploadTokenPage{Number: 1, Total: 1}
		if appUIDs == nil || len(appUIDs) > 0 {
			var err error
			page, err = store.ListUploadTokenPage(r.Context(), db, appUIDs, uploadTokenPageNumber(r), uploadTokenPageSize)
			if err != nil {
				log.Printf("list upload tokens: %v", err)
				http.Error(w, "Could not load upload tokens.", http.StatusInternalServerError)
				return
			}
		}
		if r.Header.Get("Datastar-Request") == "true" {
			templ.Handler(uploadTokenListPatch(page, appUIDs, filterLabel)).ServeHTTP(w, r)
			return
		}
		apps, err := store.ListAppsWithUploadTokens(r.Context(), db)
		if err != nil {
			log.Printf("list applications for upload token filter: %v", err)
			http.Error(w, "Could not load projects for the token filter.", http.StatusInternalServerError)
			return
		}
		templ.Handler(uploadTokenList(page, apps, appUIDs, filterLabel)).ServeHTTP(w, r)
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
		templ.Handler(confirmRevokeUploadToken(token, uploadTokenAppFilter(r), uploadTokenPageNumber(r))).ServeHTTP(w, r)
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
		http.Redirect(w, r, uploadTokensPagePath(uploadTokenAppFilter(r), uploadTokenPageNumber(r)), http.StatusSeeOther)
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
