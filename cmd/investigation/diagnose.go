package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/aiopensourcedata/cluster-brain/internal/ai"
	"github.com/aiopensourcedata/cluster-brain/internal/evidence"
	"github.com/aiopensourcedata/cluster-brain/internal/experiments"
)

func diagnoseCommand(ctx context.Context, args []string, out io.Writer) error {
	return diagnoseWithPin(ctx, args, out, executablePin)
}

func diagnoseWithPin(ctx context.Context, args []string, out io.Writer, pinExecutable func() (experiments.BuildPin, error)) error {
	f := flag.NewFlagSet("diagnose", flag.ContinueOnError)
	f.SetOutput(io.Discard)
	input := f.String("in", "", "complete evidence-only snapshot (not a controller/report file)")
	output := f.String("out", "", "new private diagnosis result file")
	keyFile := f.String("key-file", "", "provider credential file; required for cloud providers")
	share := f.Bool("share-context", false, "consent to send saved resource status/events to the selected provider")
	planFile := f.String("plan", "", "optional fixed run plan; requires -slot and forbids configuration overrides")
	slotID := f.String("slot", "", "planned invocation slot ID")
	cfg := ai.Settings{}
	maxOutputTokens := f.Int("max-output-tokens", ai.DefaultSnapshotOutputTokens, "requested output tokens, 256–4096; larger budgets can increase provider cost")
	f.StringVar(&cfg.Provider, "provider", "ollama", "ollama, local, openrouter, openai, deepseek, gemini, anthropic or glm")
	f.StringVar(&cfg.Endpoint, "endpoint", "", "provider origin; omitted uses the selected provider default")
	f.BoolVar(&cfg.AllowPaidModels, "allow-paid-models", false, "explicitly allow paid inference (required for direct cloud providers)")
	f.StringVar(&cfg.Model, "model", "", "explicit model ID available to the selected provider")
	f.IntVar(&cfg.ContextTokens, "context-tokens", 16384, "context size 2048–16384 (byte budget is a heuristic)")
	deadlineSeconds := f.Int("deadline-seconds", 120, "provider deadline, 30–3600")
	if err := f.Parse(args); err != nil {
		return err
	}
	if *input == "" || *output == "" || (cfg.Model == "" && *planFile == "") || !*share || f.NArg() != 0 {
		return errors.New("diagnose requires -in FILE -out FILE -model MODEL -share-context; selected provider receives saved cluster evidence")
	}
	var plan experiments.Plan
	var plannedCase experiments.Case
	var pin experiments.BuildPin
	if (*planFile == "") != (*slotID == "") {
		return errors.New("-plan and -slot must be supplied together")
	}
	if *planFile != "" {
		override := false
		f.Visit(func(v *flag.Flag) {
			switch v.Name {
			case "provider", "model", "endpoint", "context-tokens", "max-output-tokens":
				override = true
			}
		})
		if override {
			return errors.New("planned invocations must use the plan configuration without overrides")
		}
		raw, err := boundedFile(*planFile, evidence.MaxBundleBytes)
		if err != nil {
			return err
		}
		plan, err = experiments.DecodePlan(raw)
		if err != nil {
			return err
		}
		if cfg.AllowPaidModels != plan.Settings.AllowPaidModels {
			return errors.New("execution paid-inference consent must match the plan policy")
		}
		pin, err = pinExecutable()
		if err != nil {
			return err
		}
		plannedCase, err = plan.Resolve(*slotID, pin)
		if err != nil {
			return err
		}
		cfg = plan.Settings
		*maxOutputTokens = plan.MaxOutputTokens
	}
	if *maxOutputTokens < 256 || *maxOutputTokens > ai.MaxSnapshotOutputTokens {
		return errors.New("max-output-tokens must be 256–4096")
	}
	if cfg.Endpoint == "" {
		cfg.Endpoint = ai.DefaultEndpoint(cfg.Provider)
	}
	rawInput, err := boundedFile(*input, evidence.MaxBundleBytes)
	if err != nil {
		return err
	}
	var b evidence.Bundle
	if *planFile != "" {
		b, err = experiments.VerifyBundle(plannedCase, rawInput)
	} else {
		b, err = evidence.Decode(bytes.NewReader(rawInput))
	}
	if err != nil {
		return err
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
	var binding *experiments.Plan
	if *planFile != "" {
		binding = &plan
	}
	return saveSnapshot(ctx, b, cfg, key, *share, *maxOutputTokens, *deadlineSeconds, *output, out, binding, *slotID, pin)
}

func saveSnapshot(ctx context.Context, b evidence.Bundle, cfg ai.Settings, key string, share bool, maxOutputTokens, deadlineSeconds int, output string, out io.Writer, plan *experiments.Plan, slotID string, pin experiments.BuildPin) error {
	// Reserve before provider construction/calls, including when the destination
	// is the input file or a symlink. Never alter a saved source capture.
	destination, err := os.OpenFile(output, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	saved := false
	defer func() {
		_ = destination.Close()
		if !saved {
			_ = os.Remove(output)
		}
	}()
	result, runErr := ai.DiagnoseSnapshot(ctx, b, cfg, key, share, ai.SnapshotOptions{MaxOutputTokens: maxOutputTokens, Deadline: time.Duration(deadlineSeconds) * time.Second})
	if result.SchemaVersion == "" {
		return runErr
	}
	// Build provenance describes this executable, not the capture's controller.
	record := struct {
		ai.SnapshotResult
		BuildRevision     string `json:"buildRevision,omitempty"`
		BuildModified     *bool  `json:"buildModified,omitempty"`
		BinarySHA256      string `json:"binarySha256,omitempty"`
		EndpointSHA256    string `json:"endpointSha256,omitempty"`
		PaidModelsAllowed *bool  `json:"paidModelsAllowed,omitempty"`
		PlanID            string `json:"planId,omitempty"`
		SlotID            string `json:"slotId,omitempty"`
	}{SnapshotResult: result}
	record.BuildRevision, record.BuildModified = buildMetadata()
	if plan != nil {
		record.BuildRevision, record.BuildModified = pin.Revision, &pin.Modified
		record.BinarySHA256, record.EndpointSHA256 = pin.BinarySHA256, plan.EndpointHash()
		record.PaidModelsAllowed = &cfg.AllowPaidModels
		record.PlanID, record.SlotID = plan.ID, slotID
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
	fmt.Fprintf(out, "Saved %s snapshot diagnosis to %s\n", result.Outcome, output)
	return runErr
}
