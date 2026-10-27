package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/aiopensourcedata/cluster-brain/internal/scenarios"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/clientcmd"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
func run(ctx context.Context, args []string, out io.Writer) error {
	f := flag.NewFlagSet("scenarios", flag.ContinueOnError)
	f.SetOutput(io.Discard)
	path := f.String("kubeconfig", "", "explicit disposable-cluster kubeconfig")
	o := scenarios.Options{}
	repetitions := f.Int("repetitions", 1, "fresh workload runs, 1–12; values above one create a private series directory")
	f.StringVar(&o.Context, "context", "", "dedicated kind-cluster-brain-* context")
	f.StringVar(&o.Image, "image", "", "scenario-app image digest or explicit tag")
	f.StringVar(&o.Output, "out", "", "new private output directory")
	f.BoolVar(&o.AllowMutations, "allow-mutations", false, "allow isolated test namespace creation and fault injection")
	f.BoolVar(&o.PullNever, "pull-never", false, "use an image already loaded into kind")
	f.DurationVar(&o.PhaseTimeout, "phase-timeout", 2*time.Minute, "bounded timeout per phase")
	if err := f.Parse(args); err != nil {
		return err
	}
	if *path == "" || f.NArg() != 0 {
		return errors.New("explicit -kubeconfig, -context, -image, -out and -allow-mutations are required")
	}
	if err := o.Validate(); err != nil {
		return err
	}
	if *repetitions < 1 || *repetitions > scenarios.MaxRepetitions {
		return errors.New("repetitions must be 1–12")
	}
	loading := &clientcmd.ClientConfigLoadingRules{ExplicitPath: *path}
	cfg, err := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(loading, &clientcmd.ConfigOverrides{CurrentContext: o.Context}).ClientConfig()
	if err != nil {
		return errors.New("could not load the explicit kubeconfig/context")
	}
	endpoint, parseErr := url.Parse(cfg.Host)
	if parseErr != nil || endpoint.Scheme != "https" || endpoint.User != nil || endpoint.RawQuery != "" || endpoint.ForceQuery || endpoint.Fragment != "" || endpoint.Path != "" && endpoint.Path != "/" {
		return errors.New("scenario runner requires a loopback HTTPS kind endpoint")
	}
	ip := net.ParseIP(endpoint.Hostname())
	if endpoint.Hostname() != "localhost" && (ip == nil || !ip.IsLoopback()) {
		return errors.New("scenario runner requires a loopback HTTPS kind endpoint")
	}
	cfg.Timeout, cfg.QPS, cfg.Burst, cfg.UserAgent = 10*time.Second, 10, 20, "cluster-brain-scenario-controller"
	admin, err := kubernetes.NewForConfig(cfg)
	if err != nil {
		return errors.New("could not create scenario controller client")
	}
	runner := scenarios.Runner{Admin: admin, Reader: scenarios.TokenReader(admin, cfg)}
	if *repetitions > 1 {
		report, err := runner.RunSeries(ctx, o, *repetitions)
		if report.SchemaVersion != "" {
			fmt.Fprintf(out, "Scenario series: %s; %d/%d completed runs; results %s/series-report.json\n", report.Outcome, report.CompletedRuns, report.Repetitions, o.Output)
		}
		return err
	}
	report, err := runner.Run(ctx, o)
	if report.RunID != "" {
		fmt.Fprintf(out, "Scenario run %s: %s; cleanup %s; results %s/report.json\n", report.RunID, report.Outcome, report.Cleanup, o.Output)
	}
	return err
}
