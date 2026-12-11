package main

import (
	"log"
	"net/http"
	"os"
	"time"

	"github.com/a-h/templ"

	"parcel/internal/pages"
	"parcel/internal/ui/assets"
)

func main() {
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	mux := http.NewServeMux()
	mux.Handle("GET /{$}", templ.Handler(pages.Catalog()))
	mux.Handle("GET /assets/{name}", assets.Handler())

	server := &http.Server{
		Addr:              "localhost:" + port,
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}
	log.Printf("Parcel listening on http://%s", server.Addr)
	log.Fatal(server.ListenAndServe())
}
