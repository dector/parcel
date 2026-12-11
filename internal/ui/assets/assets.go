package assets

import (
	"embed"
	"net/http"
)

//go:embed *.css
var styles embed.FS

func Handler() http.Handler {
	return http.StripPrefix("/assets/", http.FileServerFS(styles))
}
