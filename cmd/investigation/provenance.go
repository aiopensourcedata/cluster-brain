package main

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime/debug"

	"github.com/aiopensourcedata/cluster-brain/internal/experiments"
)

func buildMetadata() (string, *bool) {
	var revision string
	var modified *bool
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, s := range info.Settings {
			switch s.Key {
			case "vcs.revision":
				revision = s.Value
			case "vcs.modified":
				v := s.Value == "true"
				modified = &v
			}
		}
	}
	return revision, modified
}

func executablePin() (experiments.BuildPin, error) {
	revision, modified := buildMetadata()
	if revision == "" || modified == nil {
		return experiments.BuildPin{}, errors.New("executable lacks VCS provenance; build the CLI from a Git checkout")
	}
	name, err := os.Executable()
	if err != nil {
		return experiments.BuildPin{}, errors.New("could not identify executable")
	}
	f, err := os.Open(name)
	if err != nil {
		return experiments.BuildPin{}, errors.New("could not read executable")
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(f, (256<<20)+1))
	if err != nil || n > 256<<20 {
		return experiments.BuildPin{}, errors.New("executable is unreadable or exceeds 256 MiB")
	}
	return experiments.BuildPin{Revision: revision, Modified: *modified, BinarySHA256: fmt.Sprintf("%x", h.Sum(nil))}, nil
}
