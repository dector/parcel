package assets

import (
	"embed"
	"net/http"
)

//go:embed *.css *.js *.svg
var files embed.FS

func Handler() http.Handler {
	return http.StripPrefix("/assets/", http.FileServerFS(files))
}
