package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/a-h/templ"

	"parcel/internal/pages"
	"parcel/internal/store"
	"parcel/internal/ui/assets"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	db, err := store.Open(context.Background(), "data/data.db")
	if err != nil {
		return err
	}
	defer db.Close()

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
	return server.ListenAndServe()
}
