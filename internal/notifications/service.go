// Package notifications delivers opt-in, bounded health-finding digests.
package notifications

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/aiopensourcedata/cluster-brain/internal/findings"
	"github.com/aiopensourcedata/cluster-brain/internal/sanitize"
	"k8s.io/apimachinery/pkg/util/validation"
)

type Settings struct {
	CustomEnabled   bool     `json:"customEnabled"`
	SignalEnabled   bool     `json:"signalEnabled"`
	Enabled         bool     `json:"enabled"`
	ShareMetadata   bool     `json:"shareMetadata"`
	TelegramEnabled bool     `json:"telegramEnabled"`
	SlackEnabled    bool     `json:"slackEnabled"`
	DiscordEnabled  bool     `json:"discordEnabled"`
	TeamsEnabled    bool     `json:"teamsEnabled"`
	ChatID          string   `json:"chatId"`
	MinimumSeverity string   `json:"minimumSeverity"`
	Namespaces      []string `json:"namespaces"`
	RepeatMinutes   int      `json:"repeatMinutes"`
}
type Input struct {
	CustomWebhook    string   `json:"customWebhook"`
	CustomToken      string   `json:"customToken"`
	ClearCustom      bool     `json:"clearCustom"`
	SignalWebhook    string   `json:"signalWebhook"`
	SignalToken      string   `json:"signalToken"`
	SignalNumber     string   `json:"signalNumber"`
	SignalRecipients []string `json:"signalRecipients"`
	ClearSignal      bool     `json:"clearSignal"`
	Settings
	TelegramToken  string `json:"telegramToken"`
	SlackWebhook   string `json:"slackWebhook"`
	DiscordWebhook string `json:"discordWebhook"`
	ClearSlack     bool   `json:"clearSlack"`
	ClearDiscord   bool   `json:"clearDiscord"`
	TeamsWebhook   string `json:"teamsWebhook"`
	ClearTelegram  bool   `json:"clearTelegram"`
	ClearTeams     bool   `json:"clearTeams"`
}
type Delivery struct {
	LastAttempt *time.Time `json:"lastAttempt,omitempty"`
	LastSuccess *time.Time `json:"lastSuccess,omitempty"`
	Status      string     `json:"status"`
}
type Config struct {
	CustomConfigured bool     `json:"customConfigured"`
	SignalConfigured bool     `json:"signalConfigured"`
	CustomDelivery   Delivery `json:"customDelivery"`
	SignalDelivery   Delivery `json:"signalDelivery"`
	Settings
	TelegramConfigured bool     `json:"telegramConfigured"`
	SlackConfigured    bool     `json:"slackConfigured"`
	DiscordConfigured  bool     `json:"discordConfigured"`
	SlackDelivery      Delivery `json:"slackDelivery"`
	DiscordDelivery    Delivery `json:"discordDelivery"`
	TeamsConfigured    bool     `json:"teamsConfigured"`
	TelegramDelivery   Delivery `json:"telegramDelivery"`
	TeamsDelivery      Delivery `json:"teamsDelivery"`
	Notice             string   `json:"notice"`
}
type channel struct {
	seen     map[string]time.Time
	delivery Delivery
}
type Service struct {
	egress                                   destinationPolicy
	customWebhook, customToken               string
	signalWebhook, signalToken, signalNumber string
	signalRecipients                         []string
	mu                                       sync.Mutex
	cfg                                      Settings
	token, webhook                           string
	slackWebhook, discordWebhook             string
	known                                    []string
	channels                                 map[string]*channel
	revision                                 uint64
	ctx                                      context.Context
	cancel                                   context.CancelFunc
	send                                     func(context.Context, string, string, string, string, string) error
	now                                      func() time.Time
}

func New(known ...string) *Service {
	ctx, cancel := context.WithCancel(context.Background())
	s := &Service{cfg: Settings{MinimumSeverity: "critical", RepeatMinutes: 60, Namespaces: []string{}}, known: known, channels: map[string]*channel{}, ctx: ctx, cancel: cancel, now: time.Now}
	s.send = func(ctx context.Context, name, token, chat, webhook, text string) error {
		return deliverWithPolicy(ctx, destinationPolicy{}, name, token, chat, webhook, text)
	}
	return s
}
func (s *Service) Close() { s.mu.Lock(); defer s.mu.Unlock(); s.cancel() }
func (s *Service) Config() Config {
	s.mu.Lock()
	defer s.mu.Unlock()
	cfg := s.cfg
	cfg.Namespaces = append([]string{}, cfg.Namespaces...)
	out := Config{CustomConfigured: s.customWebhook != "", SignalConfigured: s.signalWebhook != "" && validSignal(signalDestination{s.signalNumber, s.signalRecipients}), SlackConfigured: s.slackWebhook != "", DiscordConfigured: s.discordWebhook != "", Settings: cfg, TelegramConfigured: s.token != "", TeamsConfigured: s.webhook != "", Notice: "Opt-in finding codes and resource identities leave the cluster. No logs, event messages, Secret contents or AI output are sent. UI configuration and delivery history are in memory. No recovery messages or durable queue; restarts can repeat alerts."}
	if c := s.channels["telegram"]; c != nil {
		out.TelegramDelivery = c.delivery
	}
	if c := s.channels["teams"]; c != nil {
		out.TeamsDelivery = c.delivery
	}
	if c := s.channels["slack"]; c != nil {
		out.SlackDelivery = c.delivery
	}
	if c := s.channels["discord"]; c != nil {
		out.DiscordDelivery = c.delivery
	}
	if c := s.channels["custom"]; c != nil {
		out.CustomDelivery = c.delivery
	}
	if c := s.channels["signal"]; c != nil {
		out.SignalDelivery = c.delivery
	}
	return out
}
func (s *Service) Configure(in Input) error {
	if in.MinimumSeverity != "critical" && in.MinimumSeverity != "warning" {
		return errors.New("minimumSeverity must be critical or warning")
	}
	if in.RepeatMinutes < 5 || in.RepeatMinutes > 1440 || len(in.Namespaces) > 20 {
		return errors.New("repeatMinutes must be 5–1440; at most 20 namespaces")
	}
	for _, ns := range in.Namespaces {
		if len(validation.IsDNS1123Label(ns)) > 0 {
			return errors.New("invalid namespace filter")
		}
	}
	if in.ClearTelegram && in.TelegramToken != "" || in.ClearTeams && in.TeamsWebhook != "" {
		return errors.New("cannot replace and clear a credential together")
	}
	if in.TelegramToken != "" && !validToken(in.TelegramToken) {
		return errors.New("invalid Telegram bot token")
	}
	if in.TeamsWebhook != "" && !validWebhook(in.TeamsWebhook) {
		return errors.New("use an HTTPS Teams Workflows URL on a supported Microsoft host")
	}
	if in.ChatID != "" && !validChat(in.ChatID) {
		return errors.New("chatId must be a numeric Telegram chat ID or @channel name")
	}
	for _, extra := range []struct {
		name, value string
		clear       bool
	}{{"slack", in.SlackWebhook, in.ClearSlack}, {"discord", in.DiscordWebhook, in.ClearDiscord}} {
		if extra.clear && extra.value != "" {
			return errors.New("cannot replace and clear a credential together")
		}
		if extra.value != "" && !validChannelWebhook(extra.name, extra.value) {
			return fmt.Errorf("invalid %s webhook URL", extra.name)
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if in.ClearCustom && (in.CustomWebhook != "" || in.CustomToken != "") || in.ClearSignal && (in.SignalWebhook != "" || in.SignalToken != "" || in.SignalNumber != "" || len(in.SignalRecipients) > 0) {
		return errors.New("cannot replace and clear a connection together")
	}
	for _, endpoint := range []string{in.CustomWebhook, in.SignalWebhook} {
		if endpoint != "" && !s.egress.allows(endpoint) {
			return errors.New("use HTTPS on port 443 or an installation-allowed origin")
		}
	}
	for _, token := range []string{in.CustomToken, in.SignalToken} {
		if len(token) > 4096 || strings.ContainsAny(token, "\r\n") {
			return errors.New("invalid notification bearer token")
		}
	}
	customWebhook, customToken := s.customWebhook, s.customToken
	signalWebhook, signalToken, signalNumber := s.signalWebhook, s.signalToken, s.signalNumber
	signalRecipients := append([]string{}, s.signalRecipients...)
	if in.ClearCustom {
		customWebhook, customToken = "", ""
	}
	if in.CustomWebhook != "" {
		customWebhook = in.CustomWebhook
	}
	if in.CustomToken != "" {
		customToken = in.CustomToken
	}
	if in.ClearSignal {
		signalWebhook, signalToken, signalNumber = "", "", ""
		signalRecipients = nil
	}
	if in.SignalWebhook != "" {
		signalWebhook = in.SignalWebhook
	}
	if in.SignalToken != "" {
		signalToken = in.SignalToken
	}
	if in.SignalNumber != "" {
		signalNumber = in.SignalNumber
	}
	if len(in.SignalRecipients) > 0 {
		signalRecipients = append([]string{}, in.SignalRecipients...)
	}
	if signalNumber != "" || len(signalRecipients) > 0 {
		if !validSignal(signalDestination{signalNumber, signalRecipients}) {
			return errors.New("Signal needs an E.164 sender and 1–10 E.164 recipients or group IDs")
		}
	}
	if signalWebhook != "" {
		u, _ := url.Parse(signalWebhook)
		if !strings.HasSuffix(u.Path, "/v2/send") {
			return errors.New("Signal bridge endpoint must end in /v2/send")
		}
	}
	if in.Enabled && (in.CustomEnabled && customWebhook == "" || in.SignalEnabled && (signalWebhook == "" || !validSignal(signalDestination{signalNumber, signalRecipients}))) {
		return errors.New("enabled channels require a complete connection")
	}

	slack, discord := s.slackWebhook, s.discordWebhook
	if in.ClearSlack {
		slack = ""
	}
	if in.SlackWebhook != "" {
		slack = in.SlackWebhook
	}
	if in.ClearDiscord {
		discord = ""
	}
	if in.DiscordWebhook != "" {
		discord = in.DiscordWebhook
	}
	token, webhook := s.token, s.webhook
	if in.ClearTelegram {
		token = ""
	}
	if in.TelegramToken != "" {
		token = in.TelegramToken
	}
	if in.ClearTeams {
		webhook = ""
	}
	if in.TeamsWebhook != "" {
		webhook = in.TeamsWebhook
	}
	if in.Enabled && (!in.ShareMetadata || !in.TelegramEnabled && !in.TeamsEnabled && !in.SlackEnabled && !in.DiscordEnabled && !in.CustomEnabled && !in.SignalEnabled) {
		return errors.New("enable a channel and approve sharing resource metadata")
	}
	if in.Enabled && (in.TelegramEnabled && (token == "" || in.ChatID == "") || in.TeamsEnabled && webhook == "" || in.SlackEnabled && slack == "" || in.DiscordEnabled && discord == "") {
		return errors.New("enabled channels require their destination and credentials")
	}
	s.cancel()
	s.ctx, s.cancel = context.WithCancel(context.Background())
	s.cfg = in.Settings
	s.cfg.Namespaces = append([]string{}, in.Namespaces...)
	s.token, s.webhook = token, webhook
	s.slackWebhook, s.discordWebhook = slack, discord
	s.customWebhook, s.customToken = customWebhook, customToken
	s.signalWebhook, s.signalToken, s.signalNumber, s.signalRecipients = signalWebhook, signalToken, signalNumber, signalRecipients
	s.revision++
	// Keep throttling across edits so repeated saves cannot bypass delivery limits.
	for _, name := range []string{"telegram", "teams", "slack", "discord", "custom", "signal"} {
		if s.channels[name] == nil {
			s.channels[name] = &channel{seen: map[string]time.Time{}}
		} else {
			s.channels[name].seen = map[string]time.Time{}
			if s.channels[name].delivery.Status == "sending" {
				s.channels[name].delivery.Status = "cancelled"
			}
		}
	}
	return nil
}

type pending struct {
	name, token, chat, webhook string
	rev                        uint64
	ctx                        context.Context
}

func (s *Service) reserve(name string, expectedRevision uint64) (pending, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if expectedRevision != 0 && expectedRevision != s.revision {
		return pending{}, errors.New("notification settings changed")
	}
	enabled := map[string]bool{"telegram": s.cfg.TelegramEnabled, "teams": s.cfg.TeamsEnabled, "slack": s.cfg.SlackEnabled, "discord": s.cfg.DiscordEnabled, "custom": s.cfg.CustomEnabled, "signal": s.cfg.SignalEnabled}
	if !s.cfg.Enabled || !s.cfg.ShareMetadata || !enabled[name] {
		return pending{}, errors.New("channel is not enabled")
	}

	c := s.channels[name]
	now := s.now().UTC()
	if c.delivery.LastAttempt != nil && now.Sub(*c.delivery.LastAttempt) < 30*time.Second {
		return pending{}, errors.New("delivery is limited to once per channel every 30 seconds")
	}
	c.delivery.LastAttempt = &now
	c.delivery.Status = "sending"
	webhook := s.webhook
	if name == "slack" {
		webhook = s.slackWebhook
	}
	if name == "discord" {
		webhook = s.discordWebhook
	}
	token, chat := s.token, s.cfg.ChatID
	if name == "custom" {
		token, chat, webhook = s.customToken, "", s.customWebhook
	}
	if name == "signal" {
		token, chat, webhook = s.signalToken, signalJSON(s.signalNumber, s.signalRecipients), s.signalWebhook
	}
	return pending{name: name, token: token, chat: chat, webhook: webhook, rev: s.revision, ctx: s.ctx}, nil
}
func (s *Service) transmit(ctx context.Context, p pending, text string) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	stop := context.AfterFunc(p.ctx, cancel)
	defer stop()
	err := s.send(ctx, p.name, p.token, p.chat, p.webhook, text)
	s.mu.Lock()
	defer s.mu.Unlock()
	if p.rev == s.revision {
		c := s.channels[p.name]
		if err != nil {
			c.delivery.Status = "failed"
		} else {
			now := s.now().UTC()
			c.delivery.LastSuccess = &now
			c.delivery.Status = "accepted"
		}
	}
	if err != nil {
		return errors.New("delivery failed; check destination, credentials, service availability and egress")
	}
	return nil
}
func (s *Service) Test(ctx context.Context, name string) error {
	p, err := s.reserve(name, 0)
	if err != nil {
		return err
	}
	return s.transmit(ctx, p, "Cluster Brain test notification. No cluster resource data is included.")
}

// Check sends one digest per enabled channel; failed deliveries remain eligible
// at the next scan. There is no immediate retry or durable delivery guarantee.
func (s *Service) Check(ctx context.Context, items []findings.Finding) {
	s.mu.Lock()
	cfg := s.cfg
	known := append(append([]string{}, s.known...), s.token, s.webhook, s.slackWebhook, s.discordWebhook, s.customWebhook, s.customToken, s.signalWebhook, s.signalToken, s.signalNumber)
	known = append(known, s.signalRecipients...)
	rev := s.revision
	s.mu.Unlock()
	if !cfg.Enabled {
		return
	}
	items = append([]findings.Finding{}, items...)
	sort.Slice(items, func(i, j int) bool { return items[i].ID < items[j].ID })
	for _, name := range []string{"telegram", "teams", "slack", "discord", "custom", "signal"} {
		s.mu.Lock()
		c := s.channels[name]
		if c == nil {
			s.mu.Unlock()
			continue
		}
		selected := []string{}
		lines := []string{}
		now := s.now()
		for _, f := range items {
			if f.Severity != "critical" && f.Severity != "warning" || cfg.MinimumSeverity == "critical" && f.Severity != "critical" {
				continue
			}
			allowed := len(cfg.Namespaces) == 0
			for _, ns := range cfg.Namespaces {
				allowed = allowed || ns == f.Resource.Namespace
			}
			if !allowed {
				continue
			}
			key := fmt.Sprintf("%x", sha256.Sum256([]byte(f.ID+"/"+f.Resource.Created+"/"+f.Severity)))
			if t, ok := c.seen[key]; ok && now.Sub(t) < time.Duration(cfg.RepeatMinutes)*time.Minute {
				continue
			}
			if len(selected) >= 10 {
				break
			}
			selected = append(selected, key)
			line := fmt.Sprintf("%s | %s | %s/%s/%s", f.Severity, f.Code, f.Resource.Kind, f.Resource.Namespace, f.Resource.Name)
			line = sanitize.Text(line, known...)
			if len(line) > 300 {
				line = line[:300]
			}
			lines = append(lines, line)
		}
		s.mu.Unlock()
		if len(selected) == 0 {
			continue
		}
		p, err := s.reserve(name, rev)
		if err != nil || p.rev != rev {
			continue
		}
		text := "Cluster Brain health findings (up to 10 per digest)\n" + strings.Join(lines, "\n")
		if s.transmit(ctx, p, text) == nil {
			s.mu.Lock()
			if rev == s.revision {
				c := s.channels[name]
				if len(c.seen)+len(selected) > 5000 {
					c.seen = map[string]time.Time{}
				}
				for _, key := range selected {
					c.seen[key] = s.now()
				}
			}
			s.mu.Unlock()
		}
	}
}
