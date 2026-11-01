package api

import (
	"github.com/aiopensourcedata/cluster-brain/internal/notifications"
	"net/http"
)

// Called only after Handler authenticates the installation operator.
func (s *Server) notificationRoutes(w http.ResponseWriter, r *http.Request) bool {
	if r.URL.Path != "/api/v1/notifications/config" && r.URL.Path != "/api/v1/notifications/test" {
		return false
	}
	if s.Notifications == nil {
		fail(w, 503, "notifications_unavailable", "Notification service unavailable")
		return true
	}
	switch r.URL.Path {
	case "/api/v1/notifications/config":
		switch r.Method {
		case http.MethodGet:
			write(w, 200, s.Notifications.Config())
		case http.MethodPut:
			var in notifications.Input
			if !decode(w, r, &in) {
				return true
			}
			if err := s.Notifications.Configure(in); err != nil {
				fail(w, 400, "invalid_configuration", err.Error())
				return true
			}
			write(w, 200, s.Notifications.Config())
		default:
			fail(w, 405, "method_not_allowed", "Use GET or PUT for notification configuration")
		}
	case "/api/v1/notifications/test":
		if r.Method != http.MethodPost {
			fail(w, 405, "method_not_allowed", "Use POST to send a test notification")
			return true
		}
		var in struct {
			Channel string `json:"channel"`
		}
		if !decode(w, r, &in) {
			return true
		}
		if in.Channel != "telegram" && in.Channel != "teams" && in.Channel != "slack" && in.Channel != "discord" && in.Channel != "custom" && in.Channel != "signal" {
			fail(w, 400, "invalid_channel", "Choose telegram, teams, slack, discord, custom or signal")
			return true
		}
		if err := s.Notifications.Test(r.Context(), in.Channel); err != nil {
			fail(w, 400, "notification_failed", err.Error())
			return true
		}
		write(w, 200, s.Notifications.Config())
	}
	return true
}
