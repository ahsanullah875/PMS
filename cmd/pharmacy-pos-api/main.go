// Command pharmacy-pos-api is the Pharmacy POS HTTP API server.
package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"pharmacy-pos/internal/host"
	"pharmacy-pos/internal/transport/httpapi"
)

var version = "1.0.1"

func generateSecret() (string, error) {
	secret := make([]byte, 32)
	_, err := rand.Read(secret)
	if err != nil {
		return "", err
	}
	return hex.EncodeToString(secret), nil
}

func main() {
	dataDirFlag := flag.String("data-dir", "", "folder for the database, backups and logs (default: your user configuration folder)")
	demo := flag.Bool("demo", false, "use a SEPARATE demo database (inside <data-dir>/demo) where sample data can be loaded from Settings")
	showVersion := flag.Bool("version", false, "print the version and exit")
	listenAddr := flag.String("listen", ":8080", "address to listen on")
	flag.Parse()
	if *showVersion {
		fmt.Println("pharmacy-pos-api", version)
		return
	}

	dir, err := host.ResolveDataDir(*dataDirFlag, *demo)
	if err != nil {
		log.Fatal("resolve data directory:", err)
	}

	ctx := context.Background()
	hostApp, _, err := host.Open(ctx, host.Config{DataDir: dir, Demo: *demo, Version: version})
	if err != nil {
		log.Fatal("open host app:", err)
	}

	// Generate a secret for the API server
	secret, err := generateSecret()
	if err != nil {
		log.Fatal("generate secret:", err)
	}

	srv, err := httpapi.New(hostApp.App, httpapi.Config{
		Secret:   secret,
		Version:  version,
		Demo:     *demo,
		Notice:   "",
		Shutdown: func() { os.Exit(0) },
	})
	if err != nil {
		log.Fatal("create HTTP server:", err)
	}

	go func() {
		log.Printf("starting API server on %s", *listenAddr)
		server := &http.Server{
			Addr:    *listenAddr,
			Handler: srv.Handler(),
		}
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatal("server error:", err)
		}
	}()

	// Wait for interrupt signal
	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)
	<-sigChan

	log.Println("shutting down API server...")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	if err := hostApp.Close(ctx); err != nil {
		log.Fatal("shut down host app:", err)
	}
	log.Println("API server stopped")
}