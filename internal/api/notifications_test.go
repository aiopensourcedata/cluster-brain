package api

import (
	"bytes"
	"encoding/json"
	"github.com/aiopensourcedata/cluster-brain/internal/cluster"
	"github.com/aiopensourcedata/cluster-brain/internal/notifications"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestNotificationAuthorizationAndRedaction(t *testing.T) {
	notifier := notifications.New()
	defer notifier.Close()
	s := &Server{Token: strings.Repeat("t", 32), Store: cluster.New(), Notifications: notifier}
	input := map[string]any{"enabled": true, "shareMetadata": true, "telegramEnabled": true, "chatId": "1234", "minimumSeverity": "critical", "repeatMinutes": 60, "telegramToken": "123456:abcdefghijklmnopqrstuvwxyz012345"}
	raw, _ := json.Marshal(input)
	for _, authorized := range []bool{false, true} {
		req := httptest.NewRequest("PUT", "/api/v1/notifications/config", bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		if authorized {
			req.Header.Set("Authorization", "Bearer "+s.Token)
		}
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, req)
		if !authorized && w.Code != 401 || authorized && w.Code != 200 {
			t.Fatal(w.Code, w.Body.String())
		}
		if strings.Contains(w.Body.String(), input["telegramToken"].(string)) {
			t.Fatal("credential disclosure")
		}
	}
	req := httptest.NewRequest("POST", "/api/v1/notifications/test", strings.NewReader(`{"channel":"telegram"}`))
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, req)
	if w.Code != 401 {
		t.Fatal("test delivery unauthenticated")
	}
}
