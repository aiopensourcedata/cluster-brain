package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/aiopensourcedata/cluster-brain/internal/evaluation"
)

type reviewPaths []string

func (p *reviewPaths) String() string { return strings.Join(*p, ",") }
func (p *reviewPaths) Set(value string) error {
	if strings.TrimSpace(value) == "" || len(*p) >= 8 {
		return errors.New("supply one to eight nonempty review paths")
	}
	*p = append(*p, value)
	return nil
}

func reviewTemplateCommand(ctx context.Context, args []string, out io.Writer) error {
	f := flag.NewFlagSet("review-template", flag.ContinueOnError)
	f.SetOutput(io.Discard)
	directory := f.String("dir", "", "explicit directory of saved diagnoses")
	output := f.String("out", "", "new private claim-review template")
	cohort := f.String("cohort", "", "optional cohort ID to limit review scope")
	if err := f.Parse(args); err != nil {
		return err
	}
	if *directory == "" || *output == "" || f.NArg() != 0 {
		return errors.New("review-template requires -dir DIRECTORY -out FILE")
	}
	dataset, err := evaluation.Load(ctx, *directory)
	if err != nil {
		return err
	}
	doc, err := dataset.Template(*cohort)
	if err != nil {
		return err
	}
	if len(doc.Attempts) == 0 {
		return errors.New("no completed diagnoses are available in the selected review scope")
	}
	if err := writePrivateJSON(*output, doc); err != nil {
		return err
	}
	count := 0
	for _, a := range doc.Attempts {
		count += len(a.Claims)
	}
	fmt.Fprintf(out, "Saved %s: %d attempts, %d claims; all judgments are unreviewed.\n", *output, len(doc.Attempts), count)
	return nil
}
