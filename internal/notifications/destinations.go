package notifications

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"
)

// Egress allowances are installation configuration, never writable through the API.
type destinationPolicy struct {
	origins map[string]bool
	private []netip.Prefix
}

func (s *Service) SetEgress(origins, cidrs []string) error {
	p := destinationPolicy{origins: map[string]bool{}}
	for _, raw := range origins {
		u, err := url.Parse(raw)
		if err != nil || !genericURL(raw, true) || u.Path != "" && u.Path != "/" || u.RawQuery != "" {
			return errors.New("invalid notification allowed origin")
		}
		p.origins[u.Scheme+"://"+u.Host] = true
	}
	for _, raw := range cidrs {
		prefix, err := netip.ParsePrefix(raw)
		if err != nil {
			return errors.New("invalid notification private CIDR")
		}
		p.private = append(p.private, prefix)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.egress = p
	s.send = func(ctx context.Context, channel, token, chat, webhook, text string) error {
		return deliverWithPolicy(ctx, p, channel, token, chat, webhook, text)
	}
	return nil
}

func genericURL(raw string, allowHTTP bool) bool {
	if len(raw) == 0 || len(raw) > 4096 {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || u.Fragment != "" || u.Opaque != "" || u.Hostname() == "" {
		return false
	}
	return u.Scheme == "https" || allowHTTP && u.Scheme == "http"
}
func (p destinationPolicy) allows(raw string) bool {
	if !genericURL(raw, true) {
		return false
	}
	u, _ := url.Parse(raw)
	trusted := p.origins[u.Scheme+"://"+u.Host]
	return trusted || u.Scheme == "https" && (u.Port() == "" || u.Port() == "443")
}
func (p destinationPolicy) allowsIP(ip netip.Addr, trusted bool) bool {
	ip = ip.Unmap()
	if publicAddress(ip) {
		return true
	}
	// Even an explicit allowance cannot reach loopback, link-local or metadata addresses.
	if !trusted || !ip.IsPrivate() {
		return false
	}
	for _, prefix := range p.private {
		if prefix.Contains(ip) {
			return true
		}
	}
	return false
}
func deliverWithPolicy(ctx context.Context, p destinationPolicy, channel, token, chat, webhook, text string) error {
	if channel != "custom" && channel != "signal" {
		return deliver(ctx, channel, token, chat, webhook, text)
	}
	if !p.allows(webhook) {
		return errors.New("destination blocked")
	}
	u, _ := url.Parse(webhook)
	trusted := p.origins[u.Scheme+"://"+u.Host]
	dial := func(ctx context.Context, network, address string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(address)
		if err != nil || !strings.EqualFold(host, u.Hostname()) {
			return nil, errors.New("destination blocked")
		}
		expected := u.Port()
		if expected == "" {
			expected = "443"
			if u.Scheme == "http" {
				expected = "80"
			}
		}
		if port != expected {
			return nil, errors.New("destination blocked")
		}
		ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		if err != nil || len(ips) == 0 {
			return nil, errors.New("destination unavailable")
		}
		for _, ip := range ips {
			if !p.allowsIP(ip, trusted) {
				return nil, errors.New("nonpublic destination blocked")
			}
		}
		return (&net.Dialer{Timeout: 3 * time.Second}).DialContext(ctx, network, net.JoinHostPort(ips[0].String(), port))
	}
	transport := &http.Transport{Proxy: nil, DialContext: dial, TLSHandshakeTimeout: 3 * time.Second, ResponseHeaderTimeout: 4 * time.Second, MaxResponseHeaderBytes: 16 << 10, DisableKeepAlives: true}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return deliverWithClient(ctx, client, channel, token, chat, webhook, text)
}

type signalDestination struct {
	Number     string   `json:"number"`
	Recipients []string `json:"recipients"`
}

func validSignal(d signalDestination) bool {
	if !phonePattern.MatchString(d.Number) || len(d.Recipients) == 0 || len(d.Recipients) > 10 {
		return false
	}
	for _, recipient := range d.Recipients {
		if !phonePattern.MatchString(recipient) && !signalGroupPattern.MatchString(recipient) {
			return false
		}
	}
	return true
}
func signalJSON(number string, recipients []string) string {
	raw, _ := json.Marshal(signalDestination{Number: number, Recipients: recipients})
	return string(raw)
}
