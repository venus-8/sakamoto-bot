// Command sakamoto-bot accepts a GitHub webhook and routes it to Telegram.
package main

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	"service/internal/config"
	"service/internal/httpserver"
	"service/internal/logging"
	"service/internal/version"
)

func main() {
	cfg, missing := config.FromEnv()
	if missing != "" {
		fmt.Fprintln(os.Stderr, missing)
		os.Exit(1)
	}
	log := logging.New("sakamoto-bot", cfg.Level)
	srv := httpserver.New(cfg, log)
	ln, err := net.Listen("tcp", cfg.ListenAddr)
	if err != nil {
		log.Error("listen", "err", err)
		os.Exit(1)
	}
	// After listen succeeds. No token, chat id, secret, or config body.
	log.Info("starting",
		"version", version.Build,
		"commit", version.Commit,
		"ref", version.Ref,
		"built_at", version.BuiltAt,
		"go", version.GoVersion(),
		"addr", cfg.ListenAddr,
		"routes", len(cfg.Notify.Routes),
	)

	errCh := make(chan error, 1)
	go func() {
		errCh <- srv.Serve(ln)
	}()

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	select {
	case err := <-errCh:
		if err != nil {
			log.Error("serve", "err", err)
			os.Exit(1)
		}
	case <-ctx.Done():
		shutCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutCtx); err != nil {
			log.Error("shutdown", "err", err)
			os.Exit(1)
		}
	}
}
