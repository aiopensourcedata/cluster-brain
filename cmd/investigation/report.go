package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/aiopensourcedata/cluster-brain/internal/evaluation"
	"github.com/aiopensourcedata/cluster-brain/internal/evidence"
)

func reportCommand(ctx context.Context, args []string, out io.Writer) error {
	f := flag.NewFlagSet("report", flag.ContinueOnError)
	f.SetOutput(io.Discard)
	directory := f.String("dir", "", "explicit directory of saved snapshot diagnoses")
	output := f.String("out", "", "new private JSON report file")
	var reviewFiles reviewPaths
	f.Var(&reviewFiles, "reviews", "explicit claim-review file; repeat for independent reviewers (max eight)")
	if err := f.Parse(args); err != nil {
		return err
	}
	if *directory == "" || *output == "" || f.NArg() != 0 {
		return errors.New("report requires -dir DIRECTORY -out FILE")
	}
	dataset, err := evaluation.Load(ctx, *directory)
	if err != nil {
		return err
	}
	if len(reviewFiles) > 0 {
		documents := []evaluation.ReviewDocument{}
		for _, path := range reviewFiles {
			info, err := os.Lstat(path)
			if err != nil || !info.Mode().IsRegular() {
				return errors.New("review input must be a regular file, not a symlink")
			}
			raw, err := boundedFile(path, evidence.MaxBundleBytes)
			if err != nil {
				return err
			}
			doc, err := evaluation.DecodeReviews(raw)
			if err != nil {
				return err
			}
			documents = append(documents, doc)
		}
		if err := dataset.ApplyReviews(documents); err != nil {
			return err
		}
	}
	if err := writePrivateJSON(*output, dataset.Report); err != nil {
		return err
	}
	c := dataset.Report.Counts
	fmt.Fprintf(out, "Saved report to %s: %d attempts, %d complete, %d failed, %d unique snapshots, %d cohorts; %d rejected files.\n", *output, c.Attempts, c.Complete, c.Failed, c.UniqueSnapshots, len(dataset.Report.Cohorts), len(dataset.Report.Rejected))
	if len(dataset.Report.Rejected) > 0 {
		return errors.New("report saved with rejected artifact files; inspect rejected entries before interpreting counts")
	}
	if c.Attempts == 0 {
		return errors.New("report saved but no valid snapshot-diagnosis artifacts were found")
	}
	return nil
}

func writePrivateJSON(path string, value any) error {
	raw, err := json.MarshalIndent(value, "", "  ")
	if err != nil || len(raw)+1 > evidence.MaxBundleBytes {
		return errors.New("output exceeds 2 MiB or could not be encoded")
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	saved := false
	defer func() {
		f.Close()
		if !saved {
			os.Remove(path)
		}
	}()
	if _, err := f.Write(append(raw, '\n')); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	saved = true
	return nil
}
