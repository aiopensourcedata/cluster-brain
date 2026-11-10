// live-compare is an opt-in local comparison runner. It has read-only Kubernetes
// collection, uses the production investigation service and never injects faults.
package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"runtime/debug"
	"strings"
	"syscall"
	"time"

	"github.com/aiopensourcedata/cluster-brain/internal/ai"
	"github.com/aiopensourcedata/cluster-brain/internal/cluster"
	"github.com/aiopensourcedata/cluster-brain/internal/jsoncheck"
	"github.com/aiopensourcedata/cluster-brain/internal/policy"
	"github.com/aiopensourcedata/cluster-brain/internal/livecompare"
	"github.com/aiopensourcedata/cluster-brain/internal/tools"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/tools/clientcmd"
)

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if err := run(ctx, os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
func read(path string, limit int64) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > limit {
		return nil, errors.New("input must be a bounded regular file, not a symlink")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || int64(len(raw)) > limit {
		return nil, errors.New("input exceeds bound")
	}
	return raw, nil
}
func write(path string, value any) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	if err = json.NewEncoder(f).Encode(value); err != nil {
		return err
	}
	return f.Sync()
}
func run(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("live-compare", flag.ContinueOnError)
	kube := flags.String("kubeconfig", "", "explicit read-only Kubernetes credential file")
	source := flags.String("case", "", "private case JSON; labels are withheld from models")
	out := flags.String("out", "", "new private output directory")
	provider := flags.String("provider", "ollama", "configured model provider")
	model := flags.String("model", "", "explicit model identifier")
	endpoint := flags.String("endpoint", "", "bare approved origin; defaults to provider origin")
	keyFile := flags.String("api-key-file", "", "private provider key file; never pass a key as an argument")
	share := flags.Bool("share-context", false, "explicit consent to send current sanitized cluster evidence to this provider")
	paid := flags.Bool("allow-paid-models", false, "explicit consent to possible provider charges")
	development := flags.Bool("allow-development-build", false, "allow unknown or modified builds for development only; never a frozen confirmatory run")
	seed := flags.Int64("seed", 0, "prespecified condition-order randomization seed")
	deadlineSeconds := flags.Int("deadline-seconds", 120, "per-condition provider deadline, 30–3600")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *kube == "" || *source == "" || *out == "" || *model == "" || !*share || flags.NArg() != 0 {
		return errors.New("require -kubeconfig, -case, -out, -model and explicit -share-context consent")
	}
	raw, err := read(*source, 32768)
	if err != nil {
		return err
	}
	var c livecompare.Case
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.DisallowUnknownFields()
	if jsoncheck.Unique(raw, 16) != nil || decoder.Decode(&c) != nil {
		return errors.New("invalid or ambiguous case JSON")
	}
	if err := c.Validate(); err != nil {
		return err
	}
	key := ""
	if *keyFile != "" {
		raw, err := read(*keyFile, 4096)
		if err != nil {
			return err
		}
		key = strings.TrimSpace(string(raw))
	}
	if *endpoint == "" {
		*endpoint = ai.DefaultEndpoint(*provider)
	}
	store := cluster.New()
	registry := &tools.Registry{Store: store}
	service := ai.New(registry, []string{*endpoint})
	defer service.Close()
	settings := ai.Settings{Enabled: true, Provider: *provider, Model: *model, Endpoint: *endpoint, ContextTokens: 16384, AllowPaidModels: *paid}
	if err := service.Configure(policy.Operator(), settings, key); err != nil {
		return err
	}
	if *deadlineSeconds < 30 || *deadlineSeconds > 3600 {
		return errors.New("deadline-seconds must be 30–3600")
	}
	service.SetDeadline(time.Duration(*deadlineSeconds) * time.Second)
	binary, err := os.Executable()
	if err != nil {
		return err
	}
	image, err := os.ReadFile(binary)
	if err != nil {
		return err
	}
	revision := "unknown"
	modified := "unknown"
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, v := range info.Settings {
			if v.Key == "vcs.revision" {
				revision = v.Value
			}
			if v.Key == "vcs.modified" {
				modified = v.Value
			}
		}
	}
	if (revision == "unknown" || modified != "false") && !*development {
		return errors.New("comparison requires a clean versioned build; use -allow-development-build only for development checks")
	}
	if err := os.Mkdir(*out, 0700); err != nil {
		return errors.New("output directory must be new and writable")
	}
	manifest := map[string]interface{}{"schemaVersion": livecompare.Schema, "case": c, "seed": *seed, "order": livecompare.OrderForCase(*seed, c.ID), "settings": settings, "deadlineSeconds": *deadlineSeconds, "revision": revision, "modified": modified, "binarySha256": fmt.Sprintf("%x", sha256.Sum256(image)), "createdAt": time.Now().UTC(), "caseSha256": fmt.Sprintf("%x", sha256.Sum256(raw)), "notice": "Case labels are local evaluator metadata, not independently verified truth. Fixed and deterministic conditions use the same fixed tool list; live condition selects tools through the model. All conditions retain platform authorization and scope limits. No fault injection or cluster mutation occurs."}
	if err := write(*out+"/manifest.json", manifest); err != nil {
		return err
	}
	config, err := clientcmd.BuildConfigFromFlags("", *kube)
	if err != nil {
		return errors.New("could not load explicit Kubernetes credentials")
	}
	client, err := dynamic.NewForConfig(config)
	if err != nil {
		return errors.New("could not construct Kubernetes reader")
	}
	collectionCtx, stop := context.WithCancel(ctx)
	defer stop()
	done := make(chan struct{})
	go func() { defer close(done); store.Run(collectionCtx, client) }()
	defer func() { stop(); <-done }()
	syncCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		ready, _, warnings := store.SyncStatus()
		if ready && len(warnings) == 0 {
			break
		}
		select {
		case <-syncCtx.Done():
			return errors.New("inventory did not synchronize; verify read-only list/watch permissions")
		case <-ticker.C:
		}
	}
	return (livecompare.Runner{Service: service, Registry: registry}).Run(ctx, c, *seed, func(result livecompare.Result) error {
		if err := write(fmt.Sprintf("%s/%02d-%s.json", *out, result.Position, result.Condition), result); err != nil {
			return err
		}
		fmt.Printf("%s: %s; drift=%t\n", result.Condition, result.Outcome, result.StateDrift)
		return nil
	})
}
