// Command portal serves the developer portal: GitHub sign-in, API keys, and
// usage. It shares the database with the API and never calls the sources.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"github.com/czarist/api_brasileirao/internal/config"
	"github.com/czarist/api_brasileirao/internal/portal"
	"github.com/czarist/api_brasileirao/internal/repository/postgres"
)

func main() {
	config.LoadDotEnv(".env")
	cfg, err := config.Load()
	if err == nil {
		err = cfg.ValidatePortal()
	}
	if err != nil {
		slog.Error("configuration", "error", err.Error())
		os.Exit(1)
	}
	log := config.NewLogger(cfg.LogLevel)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	pool, err := postgres.Open(ctx, cfg.DatabaseURL, cfg.DBMaxConns, "portal")
	if err != nil {
		log.Error("database", "error", err.Error())
		os.Exit(1)
	}
	defer pool.Close()
	handler := portal.New(postgres.New(pool, cfg.StaleAfter), portal.Options{
		PublicURL:      cfg.PortalPublicURL,
		APIURL:         cfg.APIPublicURL,
		ClientID:       cfg.GitHubClientID,
		ClientSecret:   cfg.GitHubClientSecret,
		CookieSecure:   cfg.PortalCookieSecure,
		SessionTTL:     cfg.PortalSessionTTL,
		MaxKeys:        cfg.PortalMaxKeys,
		KeyDailyLimit:  cfg.KeyDailyLimit,
		AnonDailyLimit: cfg.AnonDailyLimit,
		StaticDir:      cfg.PortalStaticDir,
		Log:            log,
	})
	server := &http.Server{
		Addr:              cfg.PortalAddr,
		Handler:           handler,
		ReadHeaderTimeout: cfg.ReadHeaderTimeout,
		ReadTimeout:       cfg.ReadTimeout,
		WriteTimeout:      cfg.WriteTimeout,
		IdleTimeout:       cfg.IdleTimeout,
		MaxHeaderBytes:    1 << 20,
	}
	errCh := make(chan error, 1)
	go func() {
		log.Info("portal listening", "addr", cfg.PortalAddr, "public_url", cfg.PortalPublicURL)
		errCh <- server.ListenAndServe()
	}()
	select {
	case <-ctx.Done():
	case err := <-errCh:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("portal stopped", "error", err.Error())
			os.Exit(1)
		}
		return
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		log.Error("shutdown", "error", err.Error())
		os.Exit(1)
	}
}
