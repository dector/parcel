# Parcel

## Login and sessions

From the same working directory you use to run Parcel, create an account:

```sh
go run ./cmd/parcel ctl user new --name alice
```

Enter a password of at least 3 characters at the hidden prompt. For an installed binary, run `parcel ctl user new --name alice` instead. There is no public signup. All accounts have the same access to the catalog, APK downloads, and upload token management. Existing API upload tokens still work without a browser login.

Use **Sessions** in the header to sign out this browser or revoke another session on your account. Sessions have no server-side expiry. Parcel renews the browser cookie when you visit a signed-in page, but clearing cookies or leaving them unused beyond the browser’s lifetime limit can still require signing in again.

For local access, use `http://localhost:8080` (or your configured port). Session cookies always use the `Secure` flag, which browsers allow on localhost. For network access, put Parcel behind an HTTPS reverse proxy and rate-limit `POST /login` at the proxy. Preserve the public Host header so same-origin form checks work.

## UI structure

- `internal/ui/`: shared `AppLayout`, header, buttons, and icons.
- `internal/pages/`: the catalog page and its application list and inspector. Keep feature-specific components here until another page needs them.
- `internal/ui/assets/`: shared `app.css` and page-specific stylesheets. `AppLayout` loads shared styles first; pages can supply their own stylesheet paths.

Edit `.templ` files, not generated `*_templ.go` files. After changing a template, run `go tool templ fmt .` and `go tool templ generate`.
