// Command bank-tx-api runs the standalone bank-tx HTTP API and web UI,
// built on github.com/muly/api.
//
// Environment variables:
//
//	PORT                   listen port (default 8080)
//	STORE                  "memory" (default) or "firestore"
//	FIRESTORE_PROJECT_ID   GCP project for STORE=firestore (falls back to
//	                       GOOGLE_CLOUD_PROJECT, then GCP_PROJECT, then the
//	                       project detected from application default credentials)
//	FIRESTORE_DATABASE_ID  optional named Firestore database (default "(default)")
//	API_ONLY               set to true to serve only the JSON API (api package)
//	                       without the HTML UI (ui package); "/" then redirects
//	                       to /api/tx instead of /tx
//
// The memory store needs no GCP credentials, so the server runs locally and
// in dev right away; its data is lost when the process restarts.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"cloud.google.com/go/firestore"
	"github.com/muly/api/db"
	banktxapi "github.com/muly/bank-tx/api"
	banktxui "github.com/muly/bank-tx/ui"
)

func main() {
	if err := run(); err != nil {
		log.Printf("bank-tx-api: %v", err)
		os.Exit(1)
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	store, storeName, closeStore, err := openStore(ctx)
	if err != nil {
		return err
	}
	defer closeStore()

	srv := &http.Server{
		Addr:              ":" + port,
		Handler:           standaloneHandler(store, apiOnly()),
		ReadHeaderTimeout: 10 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		log.Printf("bank-tx-api listening on :%s (store: %s)", port, storeName)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return srv.Shutdown(shutdownCtx)
}

// standaloneHandler mounts the JSON API (github.com/muly/bank-tx/api) and,
// unless apiOnly is set, the HTML UI (github.com/muly/bank-tx/ui) on one
// mux, plus the standalone-only routes "/" and "/health". Neither package's
// AddHandlers registers "/" or "/health", so host applications such as
// exp-api can own those paths.
//
// API-only mode: set API_ONLY=true to skip the UI entirely.
func standaloneHandler(store db.Store, apiOnly bool) http.Handler {
	mux := http.NewServeMux()
	banktxapi.NewServer(store).AddHandlers(mux)
	home := "/api/tx"
	if !apiOnly {
		banktxui.NewServer(store).AddHandlers(mux)
		home = "/tx"
	}
	mux.Handle("GET /health", banktxapi.HealthHandler())
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, home, http.StatusFound)
	})
	return mux
}

// apiOnly reports whether API_ONLY is set to a true value.
func apiOnly() bool {
	v, err := strconv.ParseBool(strings.TrimSpace(os.Getenv("API_ONLY")))
	return err == nil && v
}

// openStore picks the store from STORE. It returns the store, a name for
// logging, and a close function.
func openStore(ctx context.Context) (db.Store, string, func(), error) {
	switch kind := strings.ToLower(strings.TrimSpace(os.Getenv("STORE"))); kind {
	case "", "memory":
		return db.NewMemoryStore(), "memory", func() {}, nil
	case "firestore":
		project := firstEnv("FIRESTORE_PROJECT_ID", "GOOGLE_CLOUD_PROJECT", "GCP_PROJECT")
		if project == "" {
			project = firestore.DetectProjectID
		}
		var (
			client *firestore.Client
			err    error
		)
		if dbID := os.Getenv("FIRESTORE_DATABASE_ID"); dbID != "" {
			client, err = firestore.NewClientWithDatabase(ctx, project, dbID)
		} else {
			client, err = firestore.NewClient(ctx, project)
		}
		if err != nil {
			return nil, "", nil, fmt.Errorf("firestore client: %w", err)
		}
		return db.NewFirestoreStore(db.DB{FirestoreClient: client}), "firestore", func() { client.Close() }, nil
	default:
		return nil, "", nil, fmt.Errorf("unknown STORE %q (want memory or firestore)", kind)
	}
}

func firstEnv(keys ...string) string {
	for _, k := range keys {
		if v := strings.TrimSpace(os.Getenv(k)); v != "" {
			return v
		}
	}
	return ""
}
