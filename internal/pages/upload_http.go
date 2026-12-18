package pages

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/a-h/templ"

	"parcel/internal/ids"
	"parcel/internal/store"
)

func registerAPKUploadRoutes(mux *http.ServeMux, db *sql.DB) {
	u := &apkUploads{db: db, pending: make(map[string]*pendingAPK)}
	protect := http.NewCrossOriginProtection().Handler
	mux.HandleFunc("GET /apps/{uid}/upload", u.form)
	mux.Handle("POST /apps/{uid}/upload", protect(http.HandlerFunc(u.stage)))
	mux.HandleFunc("GET /apps/{uid}/upload/{token}", u.preview)
	mux.Handle("POST /apps/{uid}/upload/{token}", protect(http.HandlerFunc(u.confirm)))
	mux.Handle("POST /apps/{uid}/upload/{token}/cancel", protect(http.HandlerFunc(u.cancel)))
}

func (u *apkUploads) form(w http.ResponseWriter, r *http.Request) {
	privateUploadResponse(w)
	app, ok := u.findApp(w, r)
	if ok {
		templ.Handler(uploadAPKForm(r.PathValue("uid"), app.Name, "")).ServeHTTP(w, r)
	}
}

func (u *apkUploads) stage(w http.ResponseWriter, r *http.Request) {
	privateUploadResponse(w)
	app, ok := u.findApp(w, r)
	if !ok {
		return
	}
	uid := r.PathValue("uid")
	async := r.Header.Get("Accept") == "application/json"
	showError := func(status int, message string) {
		if async {
			http.Error(w, message, status)
		} else {
			templ.Handler(uploadAPKForm(uid, app.Name, message), templ.WithStatus(status)).ServeHTTP(w, r)
		}
	}

	staged, err := stageAPK(w, r, false)
	if err != nil {
		var limit *http.MaxBytesError
		switch {
		case errors.Is(err, errAPKTooLarge), errors.As(err, &limit):
			showError(http.StatusRequestEntityTooLarge, "Choose an APK no larger than 150 MB.")
		case errors.Is(err, errUploadForm):
			showError(http.StatusBadRequest, "Choose one APK file to upload.")
		case errors.Is(err, errInvalidAPK):
			showError(http.StatusUnprocessableEntity, "Could not read the package ID or version code from this APK. Choose a valid Android APK.")
		default:
			log.Printf("stage APK: %v", err)
			showError(http.StatusInternalServerError, "Could not stage the APK. Try again.")
		}
		return
	}
	keep := false
	defer func() {
		if !keep {
			removeUploadFile(staged.path)
		}
	}()

	owner, err := store.AndroidPackageOwner(r.Context(), u.db, staged.summary.PackageID)
	if err != nil {
		log.Printf("look up APK package owner: %v", err)
		showError(http.StatusInternalServerError, "Could not check the APK’s package ID. Try again.")
		return
	}
	if owner != "" && owner != uid {
		showError(http.StatusConflict, "That Android package ID already belongs to another application.")
		return
	}
	staged.appUID = uid
	staged.appName = app.Name
	staged.summary.NewPackage = owner == ""
	token, err := ids.NewUploadUID()
	if err != nil {
		log.Printf("generate APK preview token: %v", err)
		showError(http.StatusInternalServerError, "Could not stage the APK. Try again.")
		return
	}
	u.add(token, staged)
	keep = true
	location := applicationPath(uid) + "/upload/" + token
	if !async {
		http.Redirect(w, r, location, http.StatusSeeOther)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(map[string]string{"previewURL": location})
}

func (u *apkUploads) preview(w http.ResponseWriter, r *http.Request) {
	privateUploadResponse(w)
	uid, token := r.PathValue("uid"), r.PathValue("token")
	staged := u.get(uid, token, false)
	if staged == nil {
		u.unavailable(w, r)
		return
	}
	templ.Handler(uploadAPKPreview(uid, staged.appName, token, staged.summary)).ServeHTTP(w, r)
}

func (u *apkUploads) confirm(w http.ResponseWriter, r *http.Request) {
	privateUploadResponse(w)
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Could not read the confirmation form.", http.StatusBadRequest)
		return
	}
	label := strings.TrimSpace(r.PostForm.Get("package_label"))
	if !utf8.ValidString(label) || utf8.RuneCountInString(label) > 120 || strings.ContainsRune(label, 0) {
		http.Error(w, "Enter a valid package label of at most 120 characters.", http.StatusBadRequest)
		return
	}

	notes, err := normalizeReleaseNotes(r.PostForm.Get("release_notes"))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	uid := r.PathValue("uid")
	staged := u.get(uid, r.PathValue("token"), true)
	if staged == nil {
		u.unavailable(w, r)
		return
	}
	defer removeUploadFile(staged.path)

	staged.metadata.ReleaseNotes = notes
	_, err = saveAPK(r.Context(), u.db, staged, label, false)
	if err == nil {
		http.Redirect(w, r, applicationPath(uid), http.StatusSeeOther)
		return
	}
	message, status := "Could not save the APK. Upload it again to retry.", http.StatusInternalServerError
	if errors.Is(err, store.ErrPackageExists) {
		message, status = "That Android package ID already belongs to another application.", http.StatusConflict
	} else {
		log.Printf("confirm APK upload: %v", err)
	}
	templ.Handler(uploadAPKForm(uid, staged.appName, message), templ.WithStatus(status)).ServeHTTP(w, r)
}

func (u *apkUploads) cancel(w http.ResponseWriter, r *http.Request) {
	privateUploadResponse(w)
	uid := r.PathValue("uid")
	if staged := u.get(uid, r.PathValue("token"), true); staged != nil {
		removeUploadFile(staged.path)
	}
	http.Redirect(w, r, applicationPath(uid), http.StatusSeeOther)
}

func (u *apkUploads) unavailable(w http.ResponseWriter, r *http.Request) {
	app, ok := u.findApp(w, r)
	if ok {
		templ.Handler(uploadAPKForm(r.PathValue("uid"), app.Name, "This upload is no longer available. Choose an APK to upload again."), templ.WithStatus(http.StatusGone)).ServeHTTP(w, r)
	}
}

func (u *apkUploads) findApp(w http.ResponseWriter, r *http.Request) (store.ApplicationDetails, bool) {
	app, err := store.FindApplication(r.Context(), u.db, r.PathValue("uid"))
	if errors.Is(err, sql.ErrNoRows) {
		http.NotFound(w, r)
	} else if err != nil {
		log.Printf("load application for APK upload: %v", err)
		http.Error(w, "Could not load the application.", http.StatusInternalServerError)
	}
	return app, err == nil
}

func formatAPKSize(sizeBytes int64) string {
	const kb, mb = 1_000, 1_000_000
	if sizeBytes < kb {
		return fmt.Sprintf("%d B", sizeBytes)
	}

	unit, divisor := "KB", float64(kb)
	// Use MB if rounding to one decimal place would otherwise show 1000 KB.
	if sizeBytes >= mb-kb/20 {
		unit, divisor = "MB", float64(mb)
	}
	amount := fmt.Sprintf("%.1f", float64(sizeBytes)/divisor)
	return strings.TrimSuffix(amount, ".0") + " " + unit
}

func privateUploadResponse(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
}
