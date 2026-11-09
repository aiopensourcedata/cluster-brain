package notifications

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"time"
)

var phonePattern = regexp.MustCompile(`^\+[1-9][0-9]{6,14}$`)
var signalGroupPattern = regexp.MustCompile(`^group\.[A-Za-z0-9+/=_-]{1,200}$`)
var tokenPattern = regexp.MustCompile(`^[0-9]{5,20}:[A-Za-z0-9_-]{20,100}$`)
var chatPattern = regexp.MustCompile(`^(-?[0-9]{1,20}|@[A-Za-z0-9_]{5,64})$`)

func validToken(v string) bool { return tokenPattern.MatchString(v) }
func validChat(v string) bool  { return chatPattern.MatchString(v) }
func validWebhook(raw string) bool {
	if len(raw) > 4096 {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Fragment != "" || u.Opaque != "" || u.Hostname() == "" || u.Port() != "" && u.Port() != "443" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	approved := strings.HasSuffix(host, ".environment.api.powerplatform.com") || strings.HasSuffix(host, ".logic.azure.com")
	// Workflows' signed URL is a credential; arbitrary Microsoft URLs are not accepted.
	return approved && strings.Contains(u.Path, "/workflows/") && strings.HasSuffix(u.Path, "/invoke") && u.Query().Get("sig") != ""
}

// Only provider-owned HTTPS endpoints are accepted, never arbitrary webhook hosts.
func validChannelWebhook(channel, raw string) bool {
	if len(raw) > 4096 {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Fragment != "" || u.RawQuery != "" || u.Opaque != "" || u.Port() != "" && u.Port() != "443" {
		return false
	}
	switch channel {
	case "slack":
		return u.Hostname() == "hooks.slack.com" && regexp.MustCompile(`^/services/[A-Za-z0-9]+/[A-Za-z0-9]+/[A-Za-z0-9]+$`).MatchString(u.Path)
	case "discord":
		return u.Hostname() == "discord.com" && regexp.MustCompile(`^/api(/v10)?/webhooks/[0-9]+/[A-Za-z0-9_-]+$`).MatchString(u.Path)
	}
	return false
}
func publicAddress(ip netip.Addr) bool {
	ip = ip.Unmap()
	for _, block := range []string{
		"0.0.0.0/8", "100.64.0.0/10", "192.0.0.0/24", "198.18.0.0/15",
		"192.88.99.0/24", "240.0.0.0/4",
		"2001:db8::/32", "192.0.2.0/24", "198.51.100.0/24", "203.0.113.0/24",
		// IPv6 transition prefixes can embed or route to IPv4 private,
		// link-local or metadata addresses.
		"64:ff9b::/96", "64:ff9b:1::/48", "2002::/16", "2001::/32",
	} {
		if netip.MustParsePrefix(block).Contains(ip) {
			return false
		}
	}
	return ip.IsGlobalUnicast() && !ip.IsPrivate() && !ip.IsLoopback() && !ip.IsLinkLocalUnicast()
}
func publicDial(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil || port != "443" {
		return nil, errors.New("destination blocked")
	}
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil || len(ips) == 0 {
		return nil, errors.New("destination unavailable")
	}
	// Validate all answers, then dial the validated address directly to prevent DNS rebinding.
	for _, ip := range ips {
		if !publicAddress(ip) {
			return nil, errors.New("nonpublic destination blocked")
		}
	}
	return (&net.Dialer{Timeout: 3 * time.Second}).DialContext(ctx, network, net.JoinHostPort(ips[0].String(), port))
}
func deliver(ctx context.Context, channel, token, chat, webhook, text string) error {
	transport := &http.Transport{Proxy: nil, DialContext: publicDial, TLSHandshakeTimeout: 3 * time.Second, ResponseHeaderTimeout: 4 * time.Second, MaxResponseHeaderBytes: 16 << 10, DisableKeepAlives: true}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return deliverWithClient(ctx, client, channel, token, chat, webhook, text)
}
func deliverWithClient(ctx context.Context, client *http.Client, channel, token, chat, webhook, text string) error {
	var endpoint string
	var body any
	switch channel {
	case "telegram":
		if !validToken(token) || !validChat(chat) {
			return errors.New("invalid destination")
		}
		endpoint = "https://api.telegram.org/bot" + token + "/sendMessage"
		body = map[string]any{"chat_id": chat, "text": text, "disable_notification": false, "link_preview_options": map[string]bool{"is_disabled": true}}
	case "teams":
		if !validWebhook(webhook) {
			return errors.New("invalid destination")
		}
		endpoint = webhook
		// No actions, links, images, mentions or untrusted rich content.
		body = map[string]any{"type": "message", "attachments": []any{map[string]any{"contentType": "application/vnd.microsoft.card.adaptive", "contentUrl": nil, "content": map[string]any{"$schema": "http://adaptivecards.io/schemas/adaptive-card.json", "type": "AdaptiveCard", "version": "1.2", "body": []any{map[string]any{"type": "TextBlock", "text": text, "wrap": true}}}}}}
	case "slack", "discord":
		if !validChannelWebhook(channel, webhook) {
			return errors.New("invalid destination")
		}
		endpoint = webhook
		if channel == "slack" {
			if len([]rune(text)) > 2900 {
				text = string([]rune(text)[:2900]) + "\n[truncated]"
			}
			body = map[string]any{"text": text, "blocks": []any{map[string]any{"type": "section", "text": map[string]any{"type": "plain_text", "text": text}}}, "unfurl_links": false, "unfurl_media": false}
		} else {
			endpoint += "?wait=true"
			// Plain content is bounded below Discord's 2000-character limit, with mentions disabled.
			if len(text) > 1900 {
				text = string([]rune(text)[:min(1800, len([]rune(text)))]) + "\n[truncated]"
			}
			body = map[string]any{"content": text, "allowed_mentions": map[string]any{"parse": []string{}}, "flags": 4}
		}
	case "custom":
		if !genericURL(webhook, true) {
			return errors.New("invalid destination")
		}
		endpoint = webhook
		body = map[string]any{"schemaVersion": "v1", "source": "cluster-brain", "message": text}
	case "signal":
		if !genericURL(webhook, true) {
			return errors.New("invalid destination")
		}
		var destination signalDestination
		if json.Unmarshal([]byte(chat), &destination) != nil || !validSignal(destination) {
			return errors.New("invalid Signal destination")
		}
		endpoint = webhook
		body = map[string]any{"message": text, "number": destination.Number, "recipients": destination.Recipients}

	default:
		return errors.New("unsupported channel")
	}
	raw, err := json.Marshal(body)
	if err != nil || len(raw) > 16<<10 {
		return errors.New("notification too large")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(raw))
	if err != nil {
		return errors.New("invalid notification")
	}
	req.Header.Set("Content-Type", "application/json")
	if (channel == "custom" || channel == "signal") && token != "" {
		if len(token) > 4096 || strings.ContainsAny(token, "\r\n") {
			return errors.New("invalid notification token")
		}
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := client.Do(req)
	if err != nil {
		return errors.New("delivery unavailable")
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return errors.New("delivery rejected")
	}
	if channel == "telegram" {
		var result struct {
			OK bool `json:"ok"`
		}
		if json.NewDecoder(io.LimitReader(resp.Body, 16<<10)).Decode(&result) != nil || !result.OK {
			return errors.New("delivery rejected")
		}
	}
	return nil
}
