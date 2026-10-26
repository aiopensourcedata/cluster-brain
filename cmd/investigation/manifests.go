package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"

	"github.com/aiopensourcedata/cluster-brain/internal/ai"
	"github.com/aiopensourcedata/cluster-brain/internal/evidence"
	"github.com/aiopensourcedata/cluster-brain/internal/experiments"
)

type controllerPaths []string

func (p *controllerPaths) String() string { return "explicit controller reports" }
func (p *controllerPaths) Set(value string) error {
	if value == "" || len(*p) >= 12 {
		return errors.New("supply one to 12 report paths")
	}
	*p = append(*p, value)
	return nil
}

func casesCommand(ctx context.Context, args []string, out io.Writer) error {
	f := flag.NewFlagSet("case-manifest", flag.ContinueOnError)
	f.SetOutput(io.Discard)
	root := f.String("root", "", "explicit root containing scenario captures")
	output := f.String("out", "", "new private case manifest")
	var reports controllerPaths
	f.Var(&reports, "report", "controller report path relative to root; repeat for independent runs")
	if err := f.Parse(args); err != nil {
		return err
	}
	if *root == "" || *output == "" || len(reports) == 0 || f.NArg() != 0 {
		return errors.New("case-manifest requires -root DIRECTORY -report RELATIVE_PATH -out FILE")
	}
	cases, err := experiments.ImportCases(ctx, *root, reports)
	if err != nil {
		return err
	}
	if err := writePrivateJSON(*output, cases); err != nil {
		return err
	}
	fmt.Fprintf(out, "Saved %s: %d verified phase snapshots. Expected outcomes are private evaluator metadata.\n", *output, len(cases.Cases))
	return nil
}

func planCommand(ctx context.Context, args []string, out io.Writer) error {
	pin, err := executablePin()
	if err != nil {
		return err
	}
	return planWithBuild(ctx, args, out, pin)
}

func planWithBuild(ctx context.Context, args []string, out io.Writer, pin experiments.BuildPin) error {
	f := flag.NewFlagSet("run-plan", flag.ContinueOnError)
	f.SetOutput(io.Discard)
	caseFile := f.String("cases", "", "verified case manifest")
	output := f.String("out", "", "new private fixed run plan")
	repetitions := f.Int("repetitions", 3, "model responses per saved case, 1–20 (not new fault injections)")
	modified := f.Bool("allow-modified-build", false, "explicitly accept a modified build; exact executable bytes remain pinned")
	tokens := f.Int("max-output-tokens", 4096, "fixed requested output budget, 256–4096")
	cfg := ai.Settings{}
	f.StringVar(&cfg.Provider, "provider", "", "explicit provider")
	f.StringVar(&cfg.Model, "model", "", "explicit model ID")
	f.StringVar(&cfg.Endpoint, "endpoint", "", "provider origin, omitted uses provider default")
	f.IntVar(&cfg.ContextTokens, "context-tokens", 16384, "fixed context budget")
	f.BoolVar(&cfg.AllowPaidModels, "allow-paid-models", false, "planned paid-model policy; each execution still requires consent")
	if err := f.Parse(args); err != nil {
		return err
	}
	if *caseFile == "" || *output == "" || cfg.Provider == "" || cfg.Model == "" || f.NArg() != 0 {
		return errors.New("run-plan requires -cases FILE -provider PROVIDER -model MODEL -out FILE")
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	raw, err := boundedFile(*caseFile, evidence.MaxBundleBytes)
	if err != nil {
		return err
	}
	cases, err := experiments.DecodeCases(raw)
	if err != nil {
		return err
	}
	plan, err := experiments.NewPlan(cases, cfg, *tokens, *repetitions, pin, *modified)
	if err != nil {
		return err
	}
	if err := writePrivateJSON(*output, plan); err != nil {
		return err
	}
	fmt.Fprintf(out, "Saved %s: %d planned slots. No inference was performed; repetitions reuse saved observations.\n", *output, len(plan.Slots))
	return nil
}
