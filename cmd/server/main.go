// Command server runs the fg-b multi-tenant HTTP API.
package main

import (
	"flag"
	"log"
	"net/http"
	"os"
	"time"

	"fg-b/internal/api"
	"fg-b/internal/store"
)

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func main() {
	addr := flag.String("addr", envOr("FGB_ADDR", ":8080"), "HTTP listen address")
	dbPath := flag.String("db", envOr("FGB_DB", "fgb.db"), "SQLite database file")
	flag.Parse()

	st, err := store.Open(*dbPath)
	if err != nil {
		log.Fatalf("open store: %v", err)
	}
	defer st.Close()

	srv := &http.Server{
		Addr:              *addr,
		Handler:           api.New(st),
		ReadHeaderTimeout: 10 * time.Second,
	}
	log.Printf("fg-b server listening on %s (db %s)", *addr, *dbPath)
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatalf("serve: %v", err)
	}
}
