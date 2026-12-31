// Command deplo runs the DEPLO control panel and application proxy.
package main

import (
	"context"
	"errors"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/UNES97/DEPLO/internal/api"
	"github.com/UNES97/DEPLO/internal/db"
	"github.com/UNES97/DEPLO/internal/deploy"
	"github.com/UNES97/DEPLO/internal/secret"
	"github.com/UNES97/DEPLO/web"
)

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	box, err := secret.NewBox(os.Getenv("DEPLO_SECRET_KEY"))
	if err != nil {
		log.Fatalf("DEPLO_SECRET_KEY: %v", err)
	}
	pool, err := db.Open(ctx, env("DATABASE_URL", "postgres://deplo:deplo@localhost:5432/deplo?sslmode=disable"))
	if err != nil {
		log.Fatalf("database: %v", err)
	}
	defer pool.Close()

	engine := deploy.NewEngine(pool, box, os.Getenv("DEPLO_DOCKER_NETWORK"))
	if err := engine.Recover(ctx); err != nil {
		log.Fatalf("recovering deployments: %v", err)
	}
	go engine.Run(ctx)

	dist, err := fs.Sub(web.Dist, "dist")
	if err != nil {
		log.Fatal(err)
	}
	addr := env("DEPLO_ADDR", "127.0.0.1:8080")
	proxyAddr := env("DEPLO_PROXY_ADDR", "127.0.0.1:8081")
	domain := env("DEPLO_BASE_DOMAIN", "localhost")
	_, proxyPort, err := net.SplitHostPort(proxyAddr)
	if err != nil {
		log.Fatalf("DEPLO_PROXY_ADDR: %v", err)
	}
	s := &api.Server{
		DB: pool, Engine: engine, Web: dist, BaseDomain: domain,
		AppURL:     env("DEPLO_APP_URL", "http://{slug}."+domain+":"+proxyPort),
		SetupToken: env("DEPLO_SETUP_TOKEN", secret.Token()),
	}

	var exists bool
	if err := pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM admin)`).Scan(&exists); err != nil {
		log.Fatal(err)
	}
	if !exists {
		log.Printf("First run. Setup token: %s", s.SetupToken)
	}

	// No write timeout: log streams stay open for as long as the client watches.
	servers := []*http.Server{
		{Addr: addr, Handler: s.Handler(), ReadHeaderTimeout: 10 * time.Second},
		{Addr: proxyAddr, Handler: s.Proxy(), ReadHeaderTimeout: 10 * time.Second},
	}
	for _, server := range servers {
		go func() {
			if err := server.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
				log.Fatal(err)
			}
		}()
	}
	log.Printf("DEPLO is listening on %s (applications on %s)", addr, proxyAddr)

	<-ctx.Done()
	shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for _, server := range servers {
		_ = server.Shutdown(shutdown)
	}
}
