package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"strings"

	"github.com/aiopensourcedata/cluster-brain/internal/ai"
	"github.com/aiopensourcedata/cluster-brain/internal/batch"
	"github.com/aiopensourcedata/cluster-brain/internal/evidence"
	"github.com/aiopensourcedata/cluster-brain/internal/experiments"
)

func batchCommand(ctx context.Context, args []string, out io.Writer) error {
	return batchWithPin(ctx, args, out, executablePin)
}

func batchWithPin(ctx context.Context, args []string, out io.Writer, getPin func() (experiments.BuildPin, error)) error {
	f := flag.NewFlagSet("run-batch", flag.ContinueOnError)
	f.SetOutput(io.Discard)
	planFile := f.String("plan", "", "fixed run plan created by this exact executable")
	root := f.String("root", "", "original root of the planned snapshot files")
	directory := f.String("dir", "", "new or existing private batch directory")
	keyFile := f.String("key-file", "", "private provider credential file")
	share := f.Bool("share-context", false, "consent to send planned saved evidence to the configured provider")
	paid := f.Bool("allow-paid-models", false, "runtime paid-model consent; must match the plan")
	dry := f.Bool("dry-run", false, "validate sources and show progress without calls or disk changes")
	limit := f.Int("max-slots", experiments.MaxSlots, "maximum new sequential slot invocations in this command, 1–512")
	deadlineSeconds := f.Int("deadline-seconds", 120, "provider deadline, 30–3600")
	if err := f.Parse(args); err != nil {
		return err
	}
	if *planFile == "" || *root == "" || *directory == "" || f.NArg() != 0 {
		return errors.New("run-batch requires -plan FILE -root DIRECTORY -dir DIRECTORY")
	}
	if *deadlineSeconds < 30 || *deadlineSeconds > 3600 {
		return errors.New("deadline-seconds must be 30–3600")
	}
	if !*dry && !*share {
		return errors.New("execution requires -share-context consent; use -dry-run for local inspection")
	}
	raw, err := boundedFile(*planFile, evidence.MaxBundleBytes)
	if err != nil {
		return err
	}
	p, err := experiments.DecodePlan(raw)
	if err != nil {
		return err
	}
	pin, err := getPin()
	if err != nil {
		return err
	}
	if _, err := p.Resolve(p.Slots[0].ID, pin); err != nil {
		return err
	}
	if !*dry && *paid != p.Settings.AllowPaidModels {
		return errors.New("execution paid-inference consent must match the plan policy")
	}
	key := ""
	if !*dry && *keyFile != "" {
		raw, err := boundedFile(*keyFile, 4096)
		if err != nil {
			return err
		}
		key = strings.TrimSpace(string(raw))
		if key == "" {
			return errors.New("provider credential file is empty")
		}
	}
	var check batch.Check
	if !*dry {
		check = func(raw []byte) error {
			b, err := evidence.Decode(bytes.NewReader(raw))
			if err != nil {
				return err
			}
			return ai.ValidateSnapshot(b, p.Settings, key, ai.SnapshotOptions{MaxOutputTokens: p.MaxOutputTokens})
		}
	}
	invoke := func(ctx context.Context, raw []byte, slot experiments.Slot, path string) error {
		b, err := evidence.Decode(bytes.NewReader(raw))
		if err != nil {
			return err
		}
		return saveSnapshot(ctx, b, p.Settings, key, true, p.MaxOutputTokens, *deadlineSeconds, path, io.Discard, &p, slot.ID, pin)
	}
	r, runErr := batch.Run(ctx, batch.Options{Plan: p, Build: pin, SourceRoot: *root, Directory: *directory, MaxSlots: *limit, DryRun: *dry}, check, invoke)
	if err := json.NewEncoder(out).Encode(r); err != nil {
		return err
	}
	if runErr != nil {
		return runErr
	}
	if !*dry && (r.Failed > 0 || r.Uncertain > 0 || r.Unrecorded > 0) {
		return errors.New("batch has failed, uncertain or unrecorded slots; results are preserved and will not be retried automatically")
	}
	return nil
}
