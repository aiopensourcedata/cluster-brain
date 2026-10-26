package experiments

import (
	"errors"
	"net"
	"net/url"
	"regexp"
	"strings"

	"github.com/aiopensourcedata/cluster-brain/internal/ai"
	"github.com/aiopensourcedata/cluster-brain/internal/policy"
	"github.com/aiopensourcedata/cluster-brain/internal/tools"
)

type Slot struct {
	ID         string `json:"id"`
	CaseID     string `json:"caseId"`
	Repetition int    `json:"repetition"`
}
type Plan struct {
	SchemaVersion      string      `json:"schemaVersion"`
	ID                 string      `json:"id"`
	Cases              Cases       `json:"cases"`
	Settings           ai.Settings `json:"settings"`
	Strategy           string      `json:"strategy"`
	PromptVersion      string      `json:"promptVersion"`
	MaxOutputTokens    int         `json:"maxOutputTokens"`
	Repetitions        int         `json:"repetitions"`
	Build              BuildPin    `json:"build"`
	AllowModifiedBuild bool        `json:"allowModifiedBuild"`
	Slots              []Slot      `json:"slots"`
}

func NewPlan(c Cases, cfg ai.Settings, output, repetitions int, build BuildPin, allowModified bool) (Plan, error) {
	return newPlan(c, cfg, output, repetitions, build, allowModified, ai.SnapshotPromptVersion)
}

func newPlan(c Cases, cfg ai.Settings, output, repetitions int, build BuildPin, allowModified bool, prompt string) (Plan, error) {
	p := Plan{}
	if !regexp.MustCompile(`^snapshot-v[1-9][0-9]*$`).MatchString(prompt) {
		return p, errors.New("invalid snapshot prompt version")
	}
	if err := c.Validate(); err != nil {
		return p, err
	}
	if repetitions < 1 || repetitions > 20 || repetitions*len(c.Cases) > MaxSlots {
		return p, errors.New("repetitions must be 1–20 and total slots at most 512")
	}
	if output < 256 || output > ai.MaxSnapshotOutputTokens || cfg.ContextTokens*2-max(4096, (output+1024)*2) <= 0 {
		return p, errors.New("invalid output budget or insufficient context")
	}
	if !regexp.MustCompile(`^[a-f0-9]{40}([a-f0-9]{24})?$`).MatchString(build.Revision) || !Digest.MatchString(build.BinarySHA256) || build.Modified && !allowModified {
		return p, errors.New("pin a known build revision and binary digest; modified builds require explicit opt-in")
	}
	if strings.TrimSpace(cfg.Model) == "" {
		return p, errors.New("an explicit model is required")
	}
	if cfg.Endpoint == "" {
		cfg.Endpoint = ai.DefaultEndpoint(cfg.Provider)
	}
	origin, err := ai.Origin(cfg.Endpoint)
	if err != nil {
		return p, err
	}
	u, _ := url.Parse(origin)
	ip := net.ParseIP(u.Hostname())
	if u.Scheme != "https" && u.Hostname() != "localhost" && (ip == nil || !ip.IsLoopback()) {
		return p, errors.New("plans require HTTPS or loopback HTTP provider origins")
	}
	if (cfg.Provider == "openai" || cfg.Provider == "deepseek") && !cfg.AllowPaidModels {
		return p, errors.New("direct providers require a planned paid-inference policy; execution still requires consent")
	}
	cfg.Enabled = false
	cfg.Endpoint = origin
	s := ai.New(&tools.Registry{}, []string{origin})
	defer s.Close()
	if err := s.Configure(policy.Operator(), cfg, ""); err != nil {
		return p, err
	}
	cfg = s.Config().Settings
	cfg.Enabled = true
	p = Plan{SchemaVersion: PlanSchema, Cases: c, Settings: cfg, Strategy: "fixed-context-v1", PromptVersion: prompt, MaxOutputTokens: output, Repetitions: repetitions, Build: build, AllowModifiedBuild: allowModified}
	p.ID = hash(p)
	for rep := 1; rep <= repetitions; rep++ {
		for _, v := range c.Cases {
			p.Slots = append(p.Slots, Slot{ID: hash([]any{p.ID, v.ID, rep}), CaseID: v.ID, Repetition: rep})
		}
	}
	return p, nil
}

func (p Plan) Validate() error {
	expected, err := newPlan(p.Cases, p.Settings, p.MaxOutputTokens, p.Repetitions, p.Build, p.AllowModifiedBuild, p.PromptVersion)
	if err != nil {
		return err
	}
	if p.SchemaVersion != PlanSchema || p.ID != expected.ID || hash(p) != hash(expected) {
		return errors.New("run plan changed or has invalid slot/configuration identifiers")
	}
	return nil
}

func DecodePlan(raw []byte) (Plan, error) {
	var p Plan
	if err := strict(raw, &p); err != nil {
		return p, err
	}
	return p, p.Validate()
}

func (p Plan) Resolve(slotID string, build BuildPin) (Case, error) {
	if err := p.Validate(); err != nil {
		return Case{}, err
	}
	if p.PromptVersion != ai.SnapshotPromptVersion {
		return Case{}, errors.New("running CLI does not implement the planned prompt version")
	}
	if p.Build != build {
		return Case{}, errors.New("running executable does not match the plan's pinned revision, modification state and binary digest")
	}
	for _, s := range p.Slots {
		if s.ID == slotID {
			for _, c := range p.Cases.Cases {
				if c.ID == s.CaseID {
					return c, nil
				}
			}
		}
	}
	return Case{}, errors.New("unknown planned slot")
}

func (p Plan) EndpointHash() string { return HashBytes([]byte(p.Settings.Endpoint)) }
