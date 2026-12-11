package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"time"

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
	pages.RegisterApplicationRoutes(mux, db)
	mux.Handle("GET /assets/{name}", assets.Handler())

	server := &http.Server{
		Addr:              "localhost:" + port,
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}
	log.Printf("Parcel listening on http://%s", server.Addr)
	return server.ListenAndServe()
}
