package pages

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"net/http"
	"net/url"
	"strings"

	"github.com/a-h/templ"

	"parcel/internal/store"
)

const (
	sessionCookieName = "parcel_session"
	// Browsers cap persistent cookies. Renew on page visits, but never expire the server-side session.
	sessionCookieAge = 400 * 24 * 60 * 60
)

type browserAuth struct {
	db             *sql.DB
	secureCookies  bool
	passwordChecks chan struct{}
}

type sessionKey struct{}

func (a *browserAuth) setCookie(w http.ResponseWriter, r *http.Request, token string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookieName, Value: token, Path: "/", MaxAge: maxAge,
		HttpOnly: true, Secure: a.secureCookies || r.TLS != nil, SameSite: http.SameSiteLaxMode,
	})
}

func (a *browserAuth) requireSession(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		privateUploadResponse(w)
		var token string
		if cookie, err := r.Cookie(sessionCookieName); err == nil {
			token = cookie.Value
		}
		session, err := store.FindSession(r.Context(), a.db, token)
		if errors.Is(err, sql.ErrNoRows) {
			if r.Method == http.MethodGet || r.Method == http.MethodHead {
				query := url.Values{"next": {loginDestination(r.URL.RequestURI())}}
				http.Redirect(w, r, "/login?"+query.Encode(), http.StatusSeeOther)
			} else {
				http.Error(w, "Sign in before trying this action.", http.StatusUnauthorized)
			}
			return
		}
		if err != nil {
			log.Printf("check session: %v", err)
			http.Error(w, "Could not check your session.", http.StatusInternalServerError)
			return
		}
		if r.Method == http.MethodGet || r.Method == http.MethodHead {
			a.setCookie(w, r, token, sessionCookieAge)
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), sessionKey{}, session)))
	})
}

func loginDestination(value string) string {
	u, err := url.ParseRequestURI(value)
	if err != nil || u.Host != "" || u.Scheme != "" || !strings.HasPrefix(u.Path, "/") ||
		strings.HasPrefix(u.Path, "//") || strings.Contains(u.Path, `\`) || u.Path == "/login" {
		return "/"
	}
	return u.RequestURI()
}

func (a *browserAuth) login(w http.ResponseWriter, r *http.Request) {
	privateUploadResponse(w)
	if r.Method != http.MethodPost {
		templ.Handler(loginPage("", loginDestination(r.URL.Query().Get("next")), "")).ServeHTTP(w, r)
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Could not read the login form.", http.StatusBadRequest)
		return
	}
	username := r.PostForm.Get("username")
	destination := loginDestination(r.PostForm.Get("next"))

	select {
	case a.passwordChecks <- struct{}{}:
		defer func() { <-a.passwordChecks }()
	default:
		w.Header().Set("Retry-After", "1")
		http.Error(w, "Too many login attempts at once. Try again shortly.", http.StatusTooManyRequests)
		return
	}

	userID, err := store.Authenticate(r.Context(), a.db, username, r.PostForm.Get("password"))
	if errors.Is(err, sql.ErrNoRows) {
		templ.Handler(loginPage(username, destination, "Incorrect username or password."), templ.WithStatus(http.StatusUnauthorized)).ServeHTTP(w, r)
		return
	}
	if err == nil {
		var token string
		token, err = store.CreateSession(r.Context(), a.db, userID)
		if err == nil {
			a.setCookie(w, r, token, sessionCookieAge)
			http.Redirect(w, r, destination, http.StatusSeeOther)
			return
		}
	}
	log.Printf("login: %v", err)
	http.Error(w, "Could not sign in.", http.StatusInternalServerError)
}

func (a *browserAuth) sessions(w http.ResponseWriter, r *http.Request) {
	current := r.Context().Value(sessionKey{}).(store.SessionIdentity)
	sessions, err := store.ListSessions(r.Context(), a.db, current.UserID)
	if err != nil {
		log.Printf("list sessions: %v", err)
		http.Error(w, "Could not load your sessions.", http.StatusInternalServerError)
		return
	}
	templ.Handler(sessionList(current, sessions)).ServeHTTP(w, r)
}

func (a *browserAuth) revoke(w http.ResponseWriter, r *http.Request) {
	current := r.Context().Value(sessionKey{}).(store.SessionIdentity)
	uid := r.PathValue("uid")
	err := store.RevokeSession(r.Context(), a.db, current.UserID, uid)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		http.NotFound(w, r)
	case err != nil:
		log.Printf("revoke session: %v", err)
		http.Error(w, "Could not revoke the session.", http.StatusInternalServerError)
	case uid == current.UID:
		a.setCookie(w, r, "", -1)
		http.Redirect(w, r, "/login", http.StatusSeeOther)
	default:
		http.Redirect(w, r, "/sessions", http.StatusSeeOther)
	}
}
