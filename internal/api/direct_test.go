package api

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/aiopensourcedata/cluster-brain/internal/ai"
)

func TestDirectProviderConfigurationRequiresAuthorizationKeyAndPaidConsent(t *testing.T) {
	for _, provider := range []string{"openai", "deepseek"} {
		t.Run(provider, func(t *testing.T) {
			s := intelligenceServer(ai.DefaultEndpoint(provider))
			defer s.AI.Close()
			input := map[string]any{"enabled": true, "provider": provider, "endpoint": ai.DefaultEndpoint(provider), "model": ai.DefaultModel(provider), "apiKey": "private-" + provider, "allowPaidModels": true}
			if response := call(s, "PUT", "/api/v1/ai/config", input, false); response.Code != 401 {
				t.Fatal(response.Code)
			}
			if response := call(s, "GET", "/api/v1/ai/models?provider="+provider, nil, false); response.Code != 401 {
				t.Fatal(response.Code)
			}
			input["allowPaidModels"] = false
			if response := call(s, "PUT", "/api/v1/ai/config", input, true); response.Code != 400 {
				t.Fatal("paid consent missing", response.Code)
			}
			input["allowPaidModels"] = true
			input["apiKey"] = ""
			if response := call(s, "PUT", "/api/v1/ai/config", input, true); response.Code != 400 {
				t.Fatal("key missing", response.Code)
			}
			input["apiKey"] = "private-" + provider
			response := call(s, "PUT", "/api/v1/ai/config", input, true)
			if response.Code != 200 || strings.Contains(response.Body.String(), "private-"+provider) {
				t.Fatal(response.Code, response.Body)
			}
			response = call(s, "GET", "/api/v1/ai/config", nil, true)
			var config ai.ConfigView
			if response.Code != 200 || json.Unmarshal(response.Body.Bytes(), &config) != nil || !config.CredentialConfigured || config.Provider != provider || strings.Contains(response.Body.String(), "private-"+provider) {
				t.Fatal(response.Body)
			}
			input["enabled"] = false
			response = call(s, "PUT", "/api/v1/ai/config", input, true)
			if response.Code != 200 || s.AI.Config().CredentialConfigured {
				t.Fatal("disable retained key")
			}
		})
	}
}
