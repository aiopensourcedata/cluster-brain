package notifications

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/aiopensourcedata/cluster-brain/internal/findings"
	"github.com/aiopensourcedata/cluster-brain/internal/inventory"
)

const bot = "123456:abcdefghijklmnopqrstuvwxyz012345"
const hook = "https://example.environment.api.powerplatform.com/powerautomate/automations/direct/workflows/id/triggers/manual/paths/invoke?api-version=1&sig=PRIVATE_CANARY"

func configured(t *testing.T) *Service {
	t.Helper()
	s := New("OPERATOR_CANARY")
	t.Cleanup(s.Close)
	if err := s.Configure(Input{Settings: Settings{Enabled: true, ShareMetadata: true, TelegramEnabled: true, TeamsEnabled: true, ChatID: "-10012345", MinimumSeverity: "critical", RepeatMinutes: 60}, TelegramToken: bot, TeamsWebhook: hook}); err != nil {
		t.Fatal(err)
	}
	return s
}
func finding(id, namespace, severity string) findings.Finding {
	return findings.Finding{ID: id, Code: "container_crash_loop", Severity: severity, Resource: inventory.Resource{Kind: "Pod", Name: "app", Namespace: namespace, Created: "2026-01-01"}, Evidence: findings.Evidence{Value: "SECRET_EVENT_CANARY"}}
}
func TestDedupFiltersAndBoundedDigest(t *testing.T) {
	s := configured(t)
	clock := time.Now()
	s.now = func() time.Time { return clock }
	calls := map[string]int{}
	s.send = func(ctx context.Context, name, token, chat, webhook, text string) error {
		calls[name]++
		if strings.Contains(text, "SECRET_EVENT_CANARY") {
			t.Fatal("raw evidence sent")
		}
		if strings.Count(text, "container_crash_loop") > 10 {
			t.Fatal("digest limit")
		}
		return nil
	}
	in := Input{Settings: s.Config().Settings}
	in.Namespaces = []string{"app"}
	if err := s.Configure(in); err != nil {
		t.Fatal(err)
	}
	items := []findings.Finding{finding("ignored-warning", "app", "warning"), finding("ignored-namespace", "other", "critical")}
	s.Check(context.Background(), items)
	if len(calls) != 0 {
		t.Fatal(calls)
	}
	for i := 0; i < 12; i++ {
		items = append(items, finding(string(rune('a'+i)), "app", "critical"))
	}
	s.Check(context.Background(), items)
	s.Check(context.Background(), items)
	if calls["telegram"] != 1 || calls["teams"] != 1 {
		t.Fatal(calls)
	}
	clock = clock.Add(31 * time.Second)
	s.Check(context.Background(), items)
	if calls["telegram"] != 2 {
		t.Fatal("remaining findings not delivered", calls)
	}
	clock = clock.Add(31 * time.Second)
	s.Check(context.Background(), items)
	if calls["telegram"] != 2 {
		t.Fatal("repeat suppressed", calls)
	}
	clock = clock.Add(time.Hour)
	s.Check(context.Background(), items)
	if calls["telegram"] != 3 {
		t.Fatal("repeat interval", calls)
	}
}
func TestCredentialsNeverReturnedAndRetained(t *testing.T) {
	s := configured(t)
	raw, _ := json.Marshal(s.Config())
	for _, secret := range []string{bot, hook, "PRIVATE_CANARY"} {
		if strings.Contains(string(raw), secret) {
			t.Fatal("credential disclosure")
		}
	}
	if err := s.Configure(Input{Settings: s.Config().Settings}); err != nil {
		t.Fatal(err)
	}
	if !s.Config().TelegramConfigured || !s.Config().TeamsConfigured {
		t.Fatal("blank fields erased credentials")
	}
	cfg := s.Config().Settings
	cfg.Enabled = false
	if err := s.Configure(Input{Settings: cfg, ClearTelegram: true, ClearTeams: true}); err != nil {
		t.Fatal(err)
	}
	if s.Config().TelegramConfigured || s.Config().TeamsConfigured {
		t.Fatal("clear failed")
	}
	cfg.Enabled = true
	if s.Configure(Input{Settings: cfg}) == nil {
		t.Fatal("missing credentials accepted")
	}
}
func TestFailedDeliveryRateLimitAndCancellation(t *testing.T) {
	s := configured(t)
	clock := time.Now()
	s.now = func() time.Time { return clock }
	count := 0
	s.send = func(context.Context, string, string, string, string, string) error { count++; return errors.New(hook) }
	err := s.Test(context.Background(), "teams")
	if err == nil || strings.Contains(err.Error(), hook) {
		t.Fatal("unsafe error", err)
	}
	if s.Config().TeamsDelivery.Status != "failed" {
		t.Fatal(s.Config())
	}
	if s.Test(context.Background(), "teams") == nil || count != 1 {
		t.Fatal("not throttled")
	}
	clock = clock.Add(31 * time.Second)
	entered := make(chan struct{})
	exited := make(chan struct{})
	s.send = func(ctx context.Context, _ string, _ string, _ string, _ string, _ string) error {
		close(entered)
		<-ctx.Done()
		close(exited)
		return ctx.Err()
	}
	done := make(chan error, 1)
	go func() { done <- s.Test(context.Background(), "teams") }()
	<-entered
	cfg := s.Config().Settings
	cfg.Enabled = false
	if err := s.Configure(Input{Settings: cfg}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-exited:
	case <-time.After(time.Second):
		t.Fatal("configuration did not cancel delivery")
	}
	<-done
}
func TestConsentValidation(t *testing.T) {
	s := configured(t)
	cfg := s.Config().Settings
	cfg.ShareMetadata = false
	if s.Configure(Input{Settings: cfg}) == nil {
		t.Fatal("missing consent accepted")
	}
	cfg = s.Config().Settings
	cfg.Namespaces = []string{"../bad"}
	if s.Configure(Input{Settings: cfg}) == nil {
		t.Fatal("invalid namespace")
	}
	cfg = s.Config().Settings
	cfg.RepeatMinutes = 0
	if s.Configure(Input{Settings: cfg}) == nil {
		t.Fatal("unbounded repeat")
	}
}

func TestChannelFailureDoesNotBlockOtherChannel(t *testing.T) {
	s := configured(t)
	clock := time.Now()
	s.now = func() time.Time { return clock }
	calls := map[string]int{}
	s.send = func(_ context.Context, name, _, _, _, _ string) error {
		calls[name]++
		if name == "telegram" {
			return errors.New("unavailable")
		}
		return nil
	}
	items := []findings.Finding{finding("a", "app", "critical")}
	s.Check(context.Background(), items)
	clock = clock.Add(31 * time.Second)
	s.Check(context.Background(), items)
	if calls["telegram"] != 2 || calls["teams"] != 1 {
		t.Fatal("failed channel was not retried independently", calls)
	}
	if s.Config().TelegramDelivery.Status != "failed" || s.Config().TeamsDelivery.Status != "accepted" {
		t.Fatal(s.Config())
	}
}
