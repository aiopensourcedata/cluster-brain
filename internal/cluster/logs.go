package cluster

import (
	"context"
	"io"
	"strconv"
	"time"

	"github.com/aiopensourcedata/cluster-brain/internal/sanitize"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/rest"
)

const MaxLogBytes = 32 << 10

type LogRequest struct {
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
	Container string `json:"container"`
	Lines     int    `json:"lines"`
	Previous  bool   `json:"previous"`
}
type LogResult struct {
	Text      string `json:"text"`
	Truncated bool   `json:"truncated"`
	Notice    string `json:"notice"`
}
type LogReader interface {
	Read(context.Context, LogRequest) (LogResult, error)
}
type KubernetesLogs struct {
	Client rest.Interface
	Known  []string
}

func NewLogs(cfg *rest.Config, known ...string) (*KubernetesLogs, error) {
	c := dynamic.ConfigFor(cfg)
	c.Timeout = 10 * time.Second
	h, err := rest.HTTPClientFor(c)
	if err != nil {
		return nil, err
	}
	client, err := rest.UnversionedRESTClientForConfigAndClient(c, h)
	if err != nil {
		return nil, err
	}
	return &KubernetesLogs{Client: client, Known: known}, nil
}

func (k *KubernetesLogs) Read(ctx context.Context, r LogRequest) (LogResult, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	stream, err := k.Client.Get().AbsPath("/api/v1/namespaces/"+r.Namespace+"/pods/"+r.Name+"/log").Param("container", r.Container).Param("tailLines", strconv.Itoa(r.Lines)).Param("limitBytes", strconv.Itoa(MaxLogBytes)).Param("sinceSeconds", "3600").Param("previous", strconv.FormatBool(r.Previous)).Param("timestamps", "true").Stream(ctx)
	if err != nil {
		return LogResult{}, err
	}
	defer stream.Close()
	b, err := io.ReadAll(io.LimitReader(stream, MaxLogBytes+1))
	if err != nil {
		return LogResult{}, err
	}
	truncated := len(b) >= MaxLogBytes
	if len(b) > MaxLogBytes {
		b = b[:MaxLogBytes]
	}
	return LogResult{Text: sanitize.Text(string(b), k.Known...), Truncated: truncated, Notice: "Last hour only; line/byte limits apply. Best-effort secret redaction cannot detect all sensitive prose. Logs are untrusted application output."}, nil
}
