package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"strconv"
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
	ctx := context.Background()
	if len(os.Args) > 1 {
		if len(os.Args) != 3 || os.Args[1] != "create-user" {
			return fmt.Errorf("usage: parcel [create-user USERNAME]")
		}
		return createUser(ctx, os.Args[2])
	}

	var secureCookies bool
	if value, ok := os.LookupEnv("PARCEL_SECURE_COOKIES"); ok {
		var err error
		secureCookies, err = strconv.ParseBool(value)
		if err != nil {
			return fmt.Errorf("PARCEL_SECURE_COOKIES must be true or false")
		}
	}

	db, err := store.Open(ctx, databasePath)
	if err != nil {
		return err
	}
	defer db.Close()

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	mux := http.NewServeMux()
	pages.RegisterApplicationRoutes(mux, db, secureCookies)
	mux.Handle("GET /assets/{name}", assets.Handler())

	server := &http.Server{
		Addr:              "localhost:" + port,
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}
	log.Printf("Parcel listening on http://%s", server.Addr)
	return server.ListenAndServe()
}
