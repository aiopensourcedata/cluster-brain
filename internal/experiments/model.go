// Package experiments freezes offline case inventories and planned invocations.
// Expected outcomes are evaluator metadata and never model context.
package experiments

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"reflect"
	"regexp"
	"strings"

	"github.com/aiopensourcedata/cluster-brain/internal/evidence"
	"github.com/aiopensourcedata/cluster-brain/internal/jsoncheck"
	"github.com/aiopensourcedata/cluster-brain/internal/sanitize"
)

const CasesSchema = "cluster-brain/case-manifest/v1"
const PlanSchema = "cluster-brain/run-plan/v1"
const MaxCases = 64
const MaxSlots = 512

var Digest = regexp.MustCompile(`^[a-f0-9]{64}$`)

type Case struct {
	ID                string `json:"id"`
	IncidentGroup     string `json:"incidentGroup"`
	Phase             string `json:"phase"`
	Role              string `json:"role"`
	ExpectedState     string `json:"expectedState"`
	BundlePath        string `json:"bundlePath"`
	FileSHA256        string `json:"fileSha256"`
	SourceSHA256      string `json:"sourceSha256"`
	ControllerSHA256  string `json:"controllerSha256"`
	CollectorRevision string `json:"collectorRevision,omitempty"`
	CollectorModified *bool  `json:"collectorModified,omitempty"`
	RuntimeImageID    string `json:"runtimeImageId,omitempty"`
}
type Cases struct {
	SchemaVersion string `json:"schemaVersion"`
	ID            string `json:"id"`
	Cases         []Case `json:"cases"`
}
type BuildPin struct {
	Revision     string `json:"revision"`
	Modified     bool   `json:"modified"`
	BinarySHA256 string `json:"binarySha256"`
}

func HashBytes(raw []byte) string         { return fmt.Sprintf("%x", sha256.Sum256(raw)) }
func hash(v any) string                   { raw, _ := json.Marshal(v); return HashBytes(raw) }
func SourceHash(b evidence.Bundle) string { return hash(b) }

func strict(raw []byte, v any) error {
	if len(raw) > evidence.MaxBundleBytes || jsoncheck.Unique(raw, 32) != nil || !jsoncheck.Fields(raw, reflect.TypeOf(v).Elem()) {
		return errors.New("invalid, ambiguous or oversized manifest JSON")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(v) != nil {
		return errors.New("manifest has invalid or unknown fields")
	}
	return nil
}

func relative(name string) bool {
	return name != "" && !strings.ContainsAny(name, "\\\r\n\x00") && !path.IsAbs(name) && path.Clean(name) == name && name != "." && name != ".." && !strings.HasPrefix(name, "../") && len(name) <= 512
}

func readRoot(root *os.Root, name string) ([]byte, error) {
	if !relative(name) {
		return nil, errors.New("source paths must be clean relative paths inside the root")
	}
	parts := strings.Split(name, "/")
	for i := range parts {
		info, err := root.Lstat(strings.Join(parts[:i+1], "/"))
		if err != nil || info.Mode()&os.ModeSymlink != 0 {
			return nil, errors.New("source path is missing or contains a symlink")
		}
	}
	before, err := root.Lstat(name)
	if err != nil || !before.Mode().IsRegular() {
		return nil, errors.New("source must be a regular file")
	}
	f, err := root.Open(name)
	if err != nil {
		return nil, errors.New("could not open source file")
	}
	defer f.Close()
	after, err := f.Stat()
	if err != nil || !os.SameFile(before, after) || !after.Mode().IsRegular() {
		return nil, errors.New("source file identity changed")
	}
	raw, err := io.ReadAll(io.LimitReader(f, evidence.MaxBundleBytes+1))
	if err != nil || len(raw) > evidence.MaxBundleBytes {
		return nil, errors.New("source is unreadable or exceeds 2 MiB")
	}
	return raw, nil
}

func openRoot(directory string) (*os.Root, error) {
	info, err := os.Lstat(directory)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("source root must be a directory, not a symlink")
	}
	return os.OpenRoot(directory)
}

func DecodeCases(raw []byte) (Cases, error) {
	var c Cases
	if err := strict(raw, &c); err != nil {
		return c, err
	}
	return c, c.Validate()
}

func (c Cases) Validate() error {
	if c.SchemaVersion != CasesSchema || len(c.Cases) == 0 || len(c.Cases) > MaxCases {
		return errors.New("case manifest requires one to 64 verified cases")
	}
	id := c.ID
	c.ID = ""
	if !Digest.MatchString(id) || id != hash(c) {
		return errors.New("case manifest digest mismatch")
	}
	seen, source := map[string]bool{}, map[string]bool{}
	for _, v := range c.Cases {
		if !Digest.MatchString(v.ID) || !Digest.MatchString(v.IncidentGroup) || !Digest.MatchString(v.FileSHA256) || !Digest.MatchString(v.SourceSHA256) || !Digest.MatchString(v.ControllerSHA256) || !relative(v.BundlePath) || seen[v.ID] || source[v.SourceSHA256] {
			return errors.New("invalid or duplicate case identity/source")
		}
		seen[v.ID], source[v.SourceSHA256] = true, true
		if len(v.CollectorRevision) > 64 || len(v.RuntimeImageID) > 300 || sanitize.Text(v.CollectorRevision) != v.CollectorRevision || sanitize.Text(v.RuntimeImageID) != v.RuntimeImageID {
			return errors.New("invalid collector provenance metadata")
		}
		role, state, ok := phaseInfo(v.Phase)
		if !ok || role != v.Role || state != v.ExpectedState || v.ID != hash([]string{v.IncidentGroup, v.Phase, v.SourceSHA256}) {
			return errors.New("invalid scenario phase metadata")
		}
	}
	return nil
}

func phaseInfo(phase string) (string, string, bool) {
	switch phase {
	case "baseline":
		return "baseline", "healthy", true
	case "incident-1":
		return "incident", "readiness_failed", true
	case "recovered-1", "recovered-2":
		return "recovery", "healthy", true
	case "incident-2":
		return "incident", "unschedulable", true
	}
	return "", "", false
}
