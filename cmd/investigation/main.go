// investigation captures explicitly requested API investigations and inspects
// exported bundles offline. It has no Kubernetes credentials or write tools.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/aiopensourcedata/cluster-brain/internal/ai"
	"github.com/aiopensourcedata/cluster-brain/internal/evidence"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, out io.Writer) error {
	if len(args) == 0 {
		return errors.New("usage: investigation <capture|inspect|diagnose|report|review-template|case-manifest|run-plan|run-batch> [flags]; see docs/investigations.md, docs/evaluation.md and docs/experiments.md")
	}
	flags := flag.NewFlagSet(args[0], flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	switch args[0] {
	case "run-batch":
		return batchCommand(ctx, args[1:], out)
	case "case-manifest":
		return casesCommand(ctx, args[1:], out)
	case "run-plan":
		return planCommand(ctx, args[1:], out)
	case "report":
		return reportCommand(ctx, args[1:], out)
	case "review-template":
		return reviewTemplateCommand(ctx, args[1:], out)
	case "diagnose":
		return diagnoseCommand(ctx, args[1:], out)
	case "inspect":
		input := flags.String("in", "", "bundle file")
		maxAge := flags.Duration("max-age", evidence.DefaultMaxAge, "maximum collection/observation age")
		assessAt := flags.String("at", "", "assessment time: RFC3339 or now; default is run completion")
		if err := flags.Parse(args[1:]); err != nil {
			return err
		}
		if *input == "" || flags.NArg() != 0 {
			return errors.New("inspect requires -in FILE")
		}
		f, err := os.Open(*input)
		if err != nil {
			return err
		}
		defer f.Close()
		b, err := evidence.Decode(f)
		if err != nil {
			return err
		}
		policy := evidence.AssessmentPolicy{MaxAge: *maxAge}
		if *assessAt == "now" {
			policy.At = time.Now().UTC()
		} else if *assessAt != "" {
			policy.At, err = time.Parse(time.RFC3339Nano, *assessAt)
			if err != nil {
				return errors.New("at must be RFC3339 or now")
			}
		}
		result, err := evidence.InspectWithPolicy(b, policy)
		if err != nil {
			return err
		}
		return json.NewEncoder(out).Encode(result)
	case "capture":
		origin := flags.String("url", "http://127.0.0.1:8081", "Cluster Brain origin")
		requestFile := flags.String("request", "", "explicit investigation JSON")
		tokenFile := flags.String("token-file", "", "operator token file")
		output := flags.String("out", "", "new private bundle file")
		if err := flags.Parse(args[1:]); err != nil {
			return err
		}
		if *requestFile == "" || *tokenFile == "" || *output == "" || flags.NArg() != 0 {
			return errors.New("capture requires -request FILE -token-file FILE -out FILE")
		}
		return capture(ctx, *origin, *requestFile, *tokenFile, *output, out)
	default:
		return errors.New("supported commands: capture, inspect, diagnose, report, review-template, case-manifest, run-plan, run-batch")
	}
}

func boundedFile(path string, limit int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(raw)) > limit {
		return nil, errors.New("input file exceeds size limit")
	}
	return raw, nil
}

func capture(ctx context.Context, origin, requestFile, tokenFile, output string, out io.Writer) error {
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return errors.New("url must be a bare HTTP(S) origin")
	}
	loopback := u.Hostname() == "localhost"
	if ip := net.ParseIP(u.Hostname()); ip != nil {
		loopback = ip.IsLoopback()
	}
	if u.Scheme != "https" && (u.Scheme != "http" || !loopback) {
		return errors.New("use HTTPS or HTTP on a loopback address")
	}
	raw, err := boundedFile(requestFile, 24<<10)
	if err != nil {
		return err
	}
	var request ai.Investigation
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil {
		return errors.New("invalid investigation request JSON")
	}
	if decoder.Decode(new(any)) != io.EOF {
		return errors.New("request must contain exactly one JSON object")
	}
	if err := request.Validate(); err != nil {
		return err
	}
	token, err := boundedFile(tokenFile, 4096)
	if err != nil {
		return err
	}
	credential := strings.TrimSpace(string(token))
	if len(credential) < 32 || strings.ContainsAny(credential, "\r\n") {
		return errors.New("invalid token file")
	}
	// Reserve the output before contacting the server. O_EXCL rejects symlinks and
	// existing files, and prevents accidental model calls when output is occupied.
	f, err := os.OpenFile(output, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	saved := false
	defer func() {
		_ = f.Close()
		if !saved {
			_ = os.Remove(output)
		}
	}()
	ctx, cancel := context.WithTimeout(ctx, 130*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimSuffix(origin, "/")+"/api/v1/ai/chat", bytes.NewReader(raw))
	if err != nil {
		return errors.New("could not construct investigation request")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("Authorization", "Bearer "+credential)
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := client.Do(req)
	if err != nil {
		return errors.New("investigation connection failed or was canceled")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("investigation API returned HTTP %d; no bundle saved", response.StatusCode)
	}
	if !strings.HasPrefix(response.Header.Get("Content-Type"), "text/event-stream") {
		return errors.New("API did not return an investigation stream")
	}
	b, err := evidence.Capture(response.Body)
	if err != nil {
		return err
	}
	encoded, err := json.MarshalIndent(b, "", "  ")
	if err != nil {
		return err
	}
	if len(encoded)+1 > evidence.MaxBundleBytes {
		return errors.New("encoded bundle exceeds size limit")
	}
	// Defense in depth: a credential echoed by a compromised/misconfigured server
	// must never be persisted. Refuse rather than rewriting structural JSON.
	if containsCredential(encoded, credential) {
		return errors.New("server output contains the operator credential; export refused")
	}
	if _, err := f.Write(append(encoded, '\n')); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	saved = true
	fmt.Fprintf(out, "Saved %s investigation to %s\n", b.Outcome, output)
	if b.Outcome == "failed" {
		return errors.New("investigation failed; its partial evidence was saved")
	}
	return nil
}

func containsCredential(raw []byte, credential string) bool {
	var value any
	if json.Unmarshal(raw, &value) != nil {
		return true
	}
	var contains func(any) bool
	contains = func(value any) bool {
		switch v := value.(type) {
		case string:
			return strings.Contains(v, credential)
		case []any:
			for _, item := range v {
				if contains(item) {
					return true
				}
			}
		case map[string]any:
			for key, item := range v {
				if strings.Contains(key, credential) || contains(item) {
					return true
				}
			}
		}
		return false
	}
	return contains(value)
}
