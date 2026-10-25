// Package scenarios drives a small disposable workload. It is only imported by
// the standalone test runner; no fault-control client is exposed by the API.
package scenarios

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"

	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes"
)

const SchemaVersion = "cluster-brain/scenarios/v1"
const ownerLabel = "cluster-brain.io/scenario-run"
const appLabel = "app.kubernetes.io/name"
const appName = "app"

type Options struct {
	Context        string
	Image          string
	PullNever      bool
	Output         string
	AllowMutations bool
	PhaseTimeout   time.Duration
}

var pinnedImage = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9./:_-]*@sha256:[a-f0-9]{64}$`)

func (o Options) Validate() error {
	if !o.AllowMutations || !regexp.MustCompile(`^kind-cluster-brain-[a-z0-9-]+$`).MatchString(o.Context) {
		return errors.New("select a dedicated kind-cluster-brain-* context and explicitly allow mutations")
	}
	tagged := regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9./:_-]*:[a-zA-Z0-9_][a-zA-Z0-9_.-]*$`).MatchString(o.Image) && strings.LastIndex(o.Image, ":") > strings.LastIndex(o.Image, "/") && !strings.HasSuffix(o.Image, ":latest")
	if !pinnedImage.MatchString(o.Image) && !tagged {
		return errors.New("image requires a digest or explicit non-latest tag")
	}
	if o.Output == "" || o.PhaseTimeout <= 0 || o.PhaseTimeout > 5*time.Minute {
		return errors.New("a new output directory and phase timeout up to five minutes are required")
	}
	return nil
}

type Phase struct {
	Name        string    `json:"name"`
	Expectation string    `json:"expectation"`
	StartedAt   time.Time `json:"startedAt"`
	FinishedAt  time.Time `json:"finishedAt"`
	Verified    bool      `json:"verified"`
	Bundle      string    `json:"bundle,omitempty"`
	ErrorCode   string    `json:"errorCode,omitempty"`
	ImageID     string    `json:"imageId,omitempty"`
}
type Report struct {
	BuildRevision       string    `json:"buildRevision,omitempty"`
	BuildModified       *bool     `json:"buildModified,omitempty"`
	PhaseTimeoutSeconds float64   `json:"phaseTimeoutSeconds"`
	PollIntervalSeconds float64   `json:"pollIntervalSeconds"`
	SchemaVersion       string    `json:"schemaVersion"`
	RunID               string    `json:"runId"`
	Context             string    `json:"context"`
	Namespace           string    `json:"namespace,omitempty"`
	NamespaceUID        types.UID `json:"namespaceUid,omitempty"`
	Image               string    `json:"image"`
	PullPolicy          string    `json:"pullPolicy"`
	StartedAt           time.Time `json:"startedAt"`
	FinishedAt          time.Time `json:"finishedAt"`
	Outcome             string    `json:"outcome"`
	Cleanup             string    `json:"cleanup"`
	Phases              []Phase   `json:"phases"`
	ErrorCode           string    `json:"errorCode,omitempty"`
}

type ReaderFactory func(context.Context, string) (kubernetes.Interface, error)
type Runner struct {
	Admin        kubernetes.Interface
	Reader       ReaderFactory
	PollInterval time.Duration
}
