package main

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/aiopensourcedata/cluster-brain/internal/ai"
	"github.com/aiopensourcedata/cluster-brain/internal/api"
	"github.com/aiopensourcedata/cluster-brain/internal/cluster"
	"github.com/aiopensourcedata/cluster-brain/internal/metrics"
	"github.com/aiopensourcedata/cluster-brain/internal/notifications"
	"github.com/aiopensourcedata/cluster-brain/internal/policy"
	"github.com/aiopensourcedata/cluster-brain/internal/tools"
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
	cfg.UserAgent = "cluster-brain/0.5.0"
	cfg.QPS = 20
	cfg.Burst = 30
	client, err := dynamic.NewForConfig(cfg)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	store := cluster.New()
	if os.Getenv("CB_TLS_CERTIFICATE_TRACKING_ENABLED") == "true" {
		store.EnableTLSCertificateTracking()
	}
	if os.Getenv("CB_CERT_MANAGER_CERTIFICATES_ENABLED") == "true" {
		store.EnableCertManagerCertificateTracking()
	}
	registry := &tools.Registry{Store: store, LogsEnabled: os.Getenv("CB_LOGS_ENABLED") == "true"}
	if registry.LogsEnabled {
		reader, err := cluster.NewLogs(cfg, token, os.Getenv("CB_AI_API_KEY"))
		if err != nil {
			return err
		}
		registry.Logs = reader
	}
	allowed := []string{}
	for _, origin := range strings.Split(os.Getenv("CB_AI_ALLOWED_ENDPOINTS"), ",") {
		if strings.TrimSpace(origin) != "" {
			if _, err := ai.Origin(strings.TrimSpace(origin)); err != nil {
				return errors.New("invalid CB_AI_ALLOWED_ENDPOINTS")
			}
			allowed = append(allowed, strings.TrimSpace(origin))
		}
	}
	intelligence := ai.New(registry, allowed, token)
	defer intelligence.Close()
	if value := os.Getenv("CB_AI_DEADLINE_SECONDS"); value != "" {
		seconds, err := strconv.Atoi(value)
		if err != nil || seconds < 30 || seconds > 3600 {
			return errors.New("CB_AI_DEADLINE_SECONDS must be 30–3600")
		}
		intelligence.SetDeadline(time.Duration(seconds) * time.Second)
	}
	initial := intelligence.Config().Settings
	initial.Enabled = os.Getenv("CB_AI_ENABLED") == "true"
	initial.AllowPaidModels = os.Getenv("CB_AI_ALLOW_PAID_MODELS") == "true"
	initial.Model = os.Getenv("CB_AI_MODEL")
	if provider := os.Getenv("CB_AI_PROVIDER"); provider != "" {
		initial.Provider = provider
		if ai.SupportedProvider(provider) && provider != "ollama" {
			initial.Endpoint = ai.DefaultEndpoint(provider)
			if initial.Model == "" {
				initial.Model = ai.DefaultModel(provider)
			}
		}
	}
	if value := os.Getenv("CB_AI_CONTEXT_TOKENS"); value != "" {
		tokens, err := strconv.Atoi(value)
		if err != nil {
			return errors.New("invalid CB_AI_CONTEXT_TOKENS")
		}
		initial.ContextTokens = tokens
	}
	if endpoint := os.Getenv("CB_AI_ENDPOINT"); endpoint != "" {
		initial.Endpoint = endpoint
	}
	if err := intelligence.Configure(policy.Operator(), initial, os.Getenv("CB_AI_API_KEY")); err != nil {
		return err
	}
	if os.Getenv("CB_AI_DISABLED") == "true" {
		intelligence.Disable()
	}
	notifier := notifications.New(token, os.Getenv("CB_AI_API_KEY"))
	defer notifier.Close()
	splitDestinations := func(raw string) []string {
		return strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || r == '\n' || r == ' ' })
	}
	if err := notifier.SetEgress(splitDestinations(os.Getenv("CB_NOTIFICATIONS_ALLOWED_ORIGINS")), splitDestinations(os.Getenv("CB_NOTIFICATIONS_PRIVATE_CIDRS"))); err != nil {
		return err
	}

	notificationSettings := notifications.Settings{Enabled: os.Getenv("CB_NOTIFICATIONS_ENABLED") == "true", ShareMetadata: os.Getenv("CB_NOTIFICATIONS_SHARE_METADATA") == "true", TelegramEnabled: os.Getenv("CB_TELEGRAM_ENABLED") == "true", TeamsEnabled: os.Getenv("CB_TEAMS_ENABLED") == "true", SlackEnabled: os.Getenv("CB_SLACK_ENABLED") == "true", DiscordEnabled: os.Getenv("CB_DISCORD_ENABLED") == "true", CustomEnabled: os.Getenv("CB_CUSTOM_ENABLED") == "true", SignalEnabled: os.Getenv("CB_SIGNAL_ENABLED") == "true", ChatID: os.Getenv("CB_TELEGRAM_CHAT_ID"), MinimumSeverity: "critical", RepeatMinutes: 60, Namespaces: []string{}}
	if value := os.Getenv("CB_NOTIFICATIONS_MINIMUM_SEVERITY"); value != "" {
		notificationSettings.MinimumSeverity = value
	}
	if value := os.Getenv("CB_NOTIFICATIONS_REPEAT_MINUTES"); value != "" {
		v, err := strconv.Atoi(value)
		if err != nil {
			return errors.New("invalid CB_NOTIFICATIONS_REPEAT_MINUTES")
		}
		notificationSettings.RepeatMinutes = v
	}
	if value := os.Getenv("CB_NOTIFICATIONS_NAMESPACES"); value != "" {
		notificationSettings.Namespaces = strings.Split(value, ",")
	}
	if err := notifier.Configure(notifications.Input{Settings: notificationSettings, TelegramToken: os.Getenv("CB_TELEGRAM_BOT_TOKEN"), TeamsWebhook: os.Getenv("CB_TEAMS_WEBHOOK_URL"), SlackWebhook: os.Getenv("CB_SLACK_WEBHOOK_URL"), DiscordWebhook: os.Getenv("CB_DISCORD_WEBHOOK_URL"), CustomWebhook: os.Getenv("CB_CUSTOM_WEBHOOK_URL"), CustomToken: os.Getenv("CB_CUSTOM_WEBHOOK_TOKEN"), SignalWebhook: os.Getenv("CB_SIGNAL_WEBHOOK_URL"), SignalToken: os.Getenv("CB_SIGNAL_WEBHOOK_TOKEN"), SignalNumber: os.Getenv("CB_SIGNAL_NUMBER"), SignalRecipients: splitDestinations(os.Getenv("CB_SIGNAL_RECIPIENTS"))}); err != nil {
		return err
	}
	var workers sync.WaitGroup
	workers.Add(1)
	go func() { defer workers.Done(); notifier.Run(ctx, store) }()
	workers.Add(1)
	go func() { defer workers.Done(); store.Run(ctx, client) }()
	var resourceMetrics *metrics.Service
	if os.Getenv("CB_METRICS_ENABLED") == "true" {
		resourceMetrics = metrics.New(client, store)
		registry.Metrics = resourceMetrics
		workers.Add(1)
		go func() { defer workers.Done(); resourceMetrics.Run(ctx) }()
	}
	done := make(chan struct{})
	go func() { workers.Wait(); close(done) }()
	addr := os.Getenv("CB_LISTEN")
	if addr == "" {
		addr = "127.0.0.1:8081"
	}
	dir := os.Getenv("CB_WEB_DIR")
	if dir == "" {
		dir = "apps/web/dist"
	}
	srv := &http.Server{Addr: addr, Handler: (&api.Server{Store: store, Token: token, StaticDir: dir, Tools: registry, AI: intelligence, Metrics: resourceMetrics, Notifications: notifier}).Handler(), BaseContext: func(net.Listener) context.Context { return ctx }, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16 << 10}
	errch := make(chan error, 1)
	go func() {
		slog.Info("listening", "address", addr, "aiEnabled", intelligence.Config().Enabled)
		errch <- srv.ListenAndServe()
	}()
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
