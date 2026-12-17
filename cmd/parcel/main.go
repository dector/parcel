package main

import (
	"context"
	"fmt"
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
	ctx := context.Background()
	if args := os.Args[1:]; len(args) > 0 {
		if len(args) != 5 || args[0] != "ctl" || args[1] != "user" || args[2] != "new" || args[3] != "--name" || args[4] == "" {
			return fmt.Errorf("usage: parcel [ctl user new --name USERNAME]")
		}
		return createUser(ctx, args[4])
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
