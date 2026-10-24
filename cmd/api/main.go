package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/aiopensourcedata/cluster-brain/internal/api"
	"github.com/aiopensourcedata/cluster-brain/internal/cluster"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
)

func main() {
	if err := run(); err != nil {
		slog.Error("server stopped", "error", err)
		os.Exit(1)
	}
}
func run() error {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	token := strings.TrimSpace(os.Getenv("CB_AUTH_TOKEN"))
	if len(token) < 32 {
		return errors.New("CB_AUTH_TOKEN must contain at least 32 characters")
	}
	cfg, err := rest.InClusterConfig()
	if path := os.Getenv("KUBECONFIG"); path != "" {
		cfg, err = clientcmd.BuildConfigFromFlags("", path)
	}
	if err != nil {
		return errors.New("Kubernetes configuration unavailable; use in-cluster credentials or explicit KUBECONFIG")
	}
	cfg.UserAgent = "cluster-brain/0.1.0"
	cfg.QPS = 20
	cfg.Burst = 30
	client, err := dynamic.NewForConfig(cfg)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	store := cluster.New()
	done := make(chan struct{})
	go func() { defer close(done); store.Run(ctx, client) }()
	addr := os.Getenv("CB_LISTEN")
	if addr == "" {
		addr = "127.0.0.1:8081"
	}
	dir := os.Getenv("CB_WEB_DIR")
	if dir == "" {
		dir = "apps/web/dist"
	}
	srv := &http.Server{Addr: addr, Handler: (&api.Server{Store: store, Token: token, StaticDir: dir}).Handler(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16 << 10}
	errch := make(chan error, 1)
	go func() { slog.Info("listening", "address", addr, "aiEnabled", false); errch <- srv.ListenAndServe() }()
	select {
	case err := <-errch:
		stop()
		<-done
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	case <-ctx.Done():
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	err = srv.Shutdown(shutdown)
	<-done
	return err
}
