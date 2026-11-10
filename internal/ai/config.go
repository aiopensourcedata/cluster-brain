package ai

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/aiopensourcedata/cluster-brain/internal/policy"
	"github.com/aiopensourcedata/cluster-brain/internal/sanitize"
	"github.com/aiopensourcedata/cluster-brain/internal/tools"
)

type Settings struct {
	Enabled         bool   `json:"enabled"`
	Provider        string `json:"provider"`
	Model           string `json:"model"`
	Endpoint        string `json:"endpoint"`
	ContextTokens   int    `json:"contextTokens"`
	AllowPaidModels bool   `json:"allowPaidModels"`
}
type ConfigView struct {
	Settings
	Available            bool     `json:"available"`
	CredentialConfigured bool     `json:"credentialConfigured"`
	AllowedEndpoints     []string `json:"allowedEndpoints"`
	LogsEnabled          bool     `json:"logsEnabled"`
	Notice               string   `json:"notice"`
}

var ErrDisabled = errors.New("AI is disabled; configure a provider in Settings")
var ErrRateLimited = errors.New("investigation capacity exceeded; try again shortly")

type Service struct {
	mu           sync.Mutex
	settings     Settings
	key          string
	allowed      []string
	known        []string
	factory      Factory
	registry     *tools.Registry
	slots        chan struct{}
	window       time.Time
	requests     int
	available    bool
	configCtx    context.Context
	configCancel context.CancelFunc
	deadline     time.Duration
}

func New(registry *tools.Registry, allowed []string, known ...string) *Service {
	if len(allowed) == 0 {
		allowed = []string{"http://127.0.0.1:11434", "http://localhost:11434", "http://127.0.0.1:8000", "http://localhost:8000", OpenRouterOrigin, OpenAIOrigin, DeepSeekOrigin, GeminiOrigin, AnthropicOrigin, GLMOrigin}
	}
	s := &Service{registry: registry, allowed: []string{}, known: known, factory: NewProvider, slots: make(chan struct{}, 2), available: true, deadline: 120 * time.Second}
	s.configCtx, s.configCancel = context.WithCancel(context.Background())
	for _, endpoint := range allowed {
		if origin, err := Origin(endpoint); err == nil {
			s.allowed = append(s.allowed, origin)
		}
	}
	s.settings = Settings{Provider: "ollama", Endpoint: "http://127.0.0.1:11434", ContextTokens: 4096}
	if len(s.allowed) > 0 {
		s.settings.Endpoint = s.allowed[0]
		for _, provider := range []string{"openrouter", "openai", "deepseek", "gemini", "anthropic", "glm"} {
			if s.settings.Endpoint == DefaultEndpoint(provider) {
				s.settings.Provider, s.settings.Model = provider, DefaultModel(provider)
			}
		}
	}
	return s
}
func Origin(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || (u.Path != "" && u.Path != "/") || (u.Scheme != "http" && u.Scheme != "https") {
		return "", errors.New("endpoint must be a bare HTTP(S) origin")
	}
	return strings.ToLower(u.Scheme + "://" + u.Host), nil
}
func (s *Service) Config() ConfigView {
	s.mu.Lock()
	defer s.mu.Unlock()
	return ConfigView{Settings: s.settings, Available: s.available, CredentialConfigured: s.key != "", AllowedEndpoints: append([]string{}, s.allowed...), LogsEnabled: s.registry.LogsEnabled, Notice: "Configuration is in memory and resets to environment defaults on restart. Context is sent to this endpoint only with per-request consent; the server may route inference elsewhere."}
}
func (s *Service) Disable() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.available = false
	s.configCancel()
	s.settings.Enabled = false
	s.key = ""
}
func (s *Service) Configure(p policy.Principal, cfg Settings, key string) error {
	if !p.Configure || p.Actor == "" {
		return tools.ErrForbidden
	}
	if !SupportedProvider(cfg.Provider) {
		return errors.New("supported providers: ollama, local, openrouter, openai, deepseek, gemini, anthropic, glm")
	}
	origin, err := Origin(cfg.Endpoint)
	if err != nil {
		return err
	}
	cfg.Endpoint = origin
	if cfg.ContextTokens == 0 {
		cfg.ContextTokens = 4096
	}
	if cfg.ContextTokens < 2048 || cfg.ContextTokens > 16384 {
		return errors.New("contextTokens must be 2048–16384")
	}
	approved := false
	for _, endpoint := range s.allowed {
		approved = approved || origin == endpoint
	}
	if !approved {
		return errors.New("endpoint is not in the administrator allowlist")
	}
	if len(cfg.Model) > 200 || strings.ContainsAny(cfg.Model, "\r\n") || (cfg.Enabled && strings.TrimSpace(cfg.Model) == "") {
		return errors.New("a valid model is required when AI is enabled")
	}
	if cfg.Provider == "ollama" && (strings.Contains(cfg.Model, ":cloud") || strings.HasSuffix(cfg.Model, "-cloud")) {
		return errors.New("Ollama cloud aliases are not supported; use a local model or select OpenRouter")
	}
	if cfg.Provider == "openrouter" {
		if origin != OpenRouterOrigin {
			return errors.New("OpenRouter requires https://openrouter.ai")
		}
		if cfg.Model != "" && !cfg.AllowPaidModels && !freeModelID(cfg.Model) {
			return errors.New("choose openrouter/free or a :free model, or explicitly allow paid models")
		}
	}
	for _, provider := range []string{"openrouter", "openai", "deepseek", "gemini", "anthropic", "glm"} {
		if origin == DefaultEndpoint(provider) && cfg.Provider != provider || cfg.Provider == provider && origin != DefaultEndpoint(provider) {
			return errors.New("select the matching provider and its fixed HTTPS origin")
		}
	}
	if cfg.Enabled && RequiresPaidConsent(cfg.Provider) && !cfg.AllowPaidModels {
		return errors.New("direct cloud inference requires explicit paid-model consent")
	}
	if len(key) > 4096 || strings.ContainsAny(key, "\r\n") {
		return errors.New("invalid provider credential")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.available && cfg.Enabled {
		return errors.New("AI is disabled by the installation")
	}
	if key == "" && cfg.Provider == s.settings.Provider && cfg.Endpoint == s.settings.Endpoint {
		key = s.key
	}
	if cfg.Enabled && cfg.Provider != "ollama" && cfg.Provider != "local" && strings.TrimSpace(key) == "" {
		return errors.New("an API key is required for the selected provider")
	}
	if !cfg.Enabled {
		key = ""
	}
	s.settings = cfg
	s.key = key
	s.configCancel()
	s.configCtx, s.configCancel = context.WithCancel(context.Background())
	return nil
}
func (s *Service) Close() { s.mu.Lock(); defer s.mu.Unlock(); s.configCancel() }

// SetDeadline sets the per-investigation provider deadline. Local models can
// legitimately need much longer than the default 120 seconds.
func (s *Service) SetDeadline(d time.Duration) {
	if d < 30*time.Second {
		d = 30 * time.Second
	}
	if d > time.Hour {
		d = time.Hour
	}
	s.mu.Lock()
	s.deadline = d
	s.mu.Unlock()
}

func (s *Service) Deadline() time.Duration {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.deadline <= 0 {
		return 120 * time.Second
	}
	return s.deadline
}
func (s *Service) session() (Settings, string, context.Context) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.settings, s.key, s.configCtx
}
func (s *Service) snapshot() (Settings, string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.settings, s.key
}
func (s *Service) Redact(text string) string {
	_, key := s.snapshot()
	return sanitize.Text(text, append(append([]string{}, s.known...), key)...)
}
func (s *Service) acquire() (func(), error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if time.Since(s.window) >= time.Minute {
		s.window = time.Now()
		s.requests = 0
	}
	if s.requests >= 10 {
		return nil, ErrRateLimited
	}
	select {
	case s.slots <- struct{}{}:
		s.requests++
		return func() { <-s.slots }, nil
	default:
		return nil, ErrRateLimited
	}
}
