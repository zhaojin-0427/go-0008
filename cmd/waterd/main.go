package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"flag"
	"log"
	"net/http"
	"os/signal"
	"syscall"
	"time"

	"water-pipeline-isolation-verification/httpapi"
	"water-pipeline-isolation-verification/storage/sqlite"
	"water-pipeline-isolation-verification/workflow"
)

type systemClock struct{}

func (systemClock) Now() time.Time { return time.Now() }

type randomIDs struct{}

func (randomIDs) NewID(prefix string) (string, error) {
	bytes := make([]byte, 16)
	if _, err := rand.Read(bytes); err != nil {
		return "", err
	}
	return prefix + "_" + hex.EncodeToString(bytes), nil
}

func main() {
	listenAddress := flag.String("listen", ":8080", "HTTP listen address")
	databasePath := flag.String("db", "water-pipeline.db", "SQLite database path")
	flag.Parse()

	repository, err := sqlite.Open(*databasePath)
	if err != nil {
		log.Fatal(err)
	}
	defer repository.Close()
	service, err := workflow.NewService(repository, systemClock{}, randomIDs{})
	if err != nil {
		log.Fatal(err)
	}
	readiness := sqlite.NewReadiness(repository.CheckIntegrity)
	handler, err := httpapi.New(service, readiness)
	if err != nil {
		log.Fatal(err)
	}

	server := &http.Server{
		Addr:              *listenAddress,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		shutdownContext, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdownContext); err != nil {
			log.Printf("graceful shutdown: %v", err)
		}
	}()

	log.Printf("water pipeline service listening on %s", *listenAddress)
	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatal(err)
	}
}
