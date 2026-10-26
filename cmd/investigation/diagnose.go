package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"runtime/debug"
	"strings"

	"github.com/aiopensourcedata/cluster-brain/internal/ai"
	"github.com/aiopensourcedata/cluster-brain/internal/evidence"
)

func diagnoseCommand(ctx context.Context, args []string, out io.Writer) error {
	f := flag.NewFlagSet("diagnose", flag.ContinueOnError)
	f.SetOutput(io.Discard)
	input := f.String("in", "", "complete evidence-only snapshot (not a controller/report file)")
	output := f.String("out", "", "new private diagnosis result file")
	keyFile := f.String("key-file", "", "provider credential file; required for cloud providers")
	share := f.Bool("share-context", false, "consent to send saved resource status/events to the selected provider")
	cfg := ai.Settings{}
	maxOutputTokens := f.Int("max-output-tokens", ai.DefaultSnapshotOutputTokens, "requested output tokens, 256–4096; larger budgets can increase provider cost")
	f.StringVar(&cfg.Provider, "provider", "ollama", "ollama, openrouter, openai or deepseek")
	f.StringVar(&cfg.Endpoint, "endpoint", "", "provider origin; omitted uses the selected provider default")
	f.BoolVar(&cfg.AllowPaidModels, "allow-paid-models", false, "explicitly allow paid inference (required for OpenAI/DeepSeek)")
	f.StringVar(&cfg.Model, "model", "", "explicit model ID available to the selected provider")
	f.IntVar(&cfg.ContextTokens, "context-tokens", 16384, "context size 2048–16384 (byte budget is a heuristic)")
	if err := f.Parse(args); err != nil {
		return err
	}
	if *input == "" || *output == "" || cfg.Model == "" || !*share || f.NArg() != 0 {
		return errors.New("diagnose requires -in FILE -out FILE -model MODEL -share-context; selected provider receives saved cluster evidence")
	}
	if *maxOutputTokens < 256 || *maxOutputTokens > ai.MaxSnapshotOutputTokens {
		return errors.New("max-output-tokens must be 256–4096")
	}
	if cfg.Endpoint == "" {
		cfg.Endpoint = ai.DefaultEndpoint(cfg.Provider)
	}
	file, err := os.Open(*input)
	if err != nil {
		return err
	}
	b, decodeErr := evidence.Decode(file)
	_ = file.Close()
	if decodeErr != nil {
		return decodeErr
	}
	key := ""
	if *keyFile != "" {
		raw, err := boundedFile(*keyFile, 4096)
		if err != nil {
			return err
		}
		key = strings.TrimSpace(string(raw))
		if key == "" {
			return errors.New("provider credential file is empty")
		}
	}
	// Reserve before provider construction/calls, including when the destination
	// is the input file or a symlink. Never alter a saved source capture.
	destination, err := os.OpenFile(*output, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	saved := false
	defer func() {
		_ = destination.Close()
		if !saved {
			_ = os.Remove(*output)
		}
	}()
	result, runErr := ai.DiagnoseSnapshot(ctx, b, cfg, key, *share, ai.SnapshotOptions{MaxOutputTokens: *maxOutputTokens})
	if result.SchemaVersion == "" {
		return runErr
	}
	// Build provenance describes this executable, not the capture's controller.
	record := struct {
		ai.SnapshotResult
		BuildRevision string `json:"buildRevision,omitempty"`
		BuildModified *bool  `json:"buildModified,omitempty"`
	}{SnapshotResult: result}
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, setting := range info.Settings {
			switch setting.Key {
			case "vcs.revision":
				record.BuildRevision = setting.Value
			case "vcs.modified":
				modified := setting.Value == "true"
				record.BuildModified = &modified
			}
		}
	}
	raw, err := json.MarshalIndent(record, "", "  ")
	if err != nil || len(raw)+1 > evidence.MaxBundleBytes {
		return errors.New("could not encode bounded diagnosis result")
	}
	if key != "" && containsCredential(raw, key) {
		return errors.New("result contains the provider credential; export refused")
	}
	if _, err := destination.Write(append(raw, '\n')); err != nil {
		return err
	}
	if err := destination.Close(); err != nil {
		return err
	}
	saved = true
	fmt.Fprintf(out, "Saved %s snapshot diagnosis to %s\n", result.Outcome, *output)
	return runErr
}
