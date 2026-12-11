# Parcel

## UI structure

- `internal/ui/`: shared `AppLayout`, header, buttons, and icons.
- `internal/pages/`: the catalog page and its application list and inspector. Keep feature-specific components here until another page needs them.
- `internal/ui/assets/`: shared `app.css` and page-specific stylesheets. `AppLayout` loads shared styles first; pages can supply their own stylesheet paths.

Edit `.templ` files, not generated `*_templ.go` files. After changing a template, run `go tool templ fmt .` and `go tool templ generate`.
