package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/NexusCube-Technology/nexuswork-plugin-nacos/internal/protocol"
)

func main() {
	port := strings.TrimSpace(os.Getenv("PORT"))
	if port == "" {
		port = "8080"
	}
	publicBase := strings.TrimSpace(os.Getenv("PUBLIC_BASE_URL"))
	signingSecret := strings.TrimSpace(os.Getenv("SIGNING_SECRET"))

	handler := protocol.NewServer(protocol.ServerOptions{
		PublicBaseURL: publicBase,
		SigningSecret: signingSecret,
	})

	srv := &http.Server{
		Addr:              ":" + port,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       20 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	go func() {
		log.Printf("[nexuswork-plugin-nacos] listening on :%s (publicBase=%q, hmacSigned=%v)", port, publicBase, signingSecret != "")
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("[nexuswork-plugin-nacos] server failed: %v", err)
		}
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	<-sigCh

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Printf("[nexuswork-plugin-nacos] graceful shutdown warning: %v", err)
	}
}
