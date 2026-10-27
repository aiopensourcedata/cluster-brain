package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"k8s.io/client-go/tools/clientcmd"
	clientcmdapi "k8s.io/client-go/tools/clientcmd/api"
)

func TestRunnerRequiresExplicitContextKubeconfigAndMutationConsent(t *testing.T) {
	t.Setenv("KUBECONFIG", "/not-used/default-credentials")
	for _, args := range [][]string{
		{},
		{"-kubeconfig", "/nonexistent", "-context", "production", "-image", "app:test", "-out", "not-created", "-allow-mutations"},
		{"-kubeconfig", "/nonexistent", "-context", "kind-cluster-brain-test", "-image", "app:test", "-out", "not-created"},
		{"-kubeconfig", "/nonexistent", "-context", "kind-cluster-brain-test", "-image", "app:test", "-out", "not-created", "-allow-mutations", "-repetitions", "0"},
		{"-kubeconfig", "/nonexistent", "-context", "kind-cluster-brain-test", "-image", "app:test", "-out", "not-created", "-allow-mutations", "-repetitions", "13"},
	} {
		if err := run(context.Background(), args, &bytes.Buffer{}); err == nil {
			t.Fatal("unsafe CLI accepted", args)
		}
	}
}
func TestRunnerRejectsRemoteAndCredentialBearingServerURLs(t *testing.T) {
	for _, host := range []string{"https://example.com", "http://127.0.0.1", "https://user:private@127.0.0.1", "https://127.0.0.1?token=private"} {
		dir := t.TempDir()
		path := filepath.Join(dir, "kubeconfig")
		output := filepath.Join(dir, "output")
		cfg := clientcmdapi.NewConfig()
		cfg.Clusters["test"] = &clientcmdapi.Cluster{Server: host, InsecureSkipTLSVerify: true}
		cfg.AuthInfos["admin"] = &clientcmdapi.AuthInfo{Token: "private-admin-token"}
		cfg.Contexts["kind-cluster-brain-test"] = &clientcmdapi.Context{Cluster: "test", AuthInfo: "admin"}
		if err := clientcmd.WriteToFile(*cfg, path); err != nil {
			t.Fatal(err)
		}
		err := run(context.Background(), []string{"-kubeconfig", path, "-context", "kind-cluster-brain-test", "-image", "app:test", "-out", output, "-allow-mutations"}, &bytes.Buffer{})
		if err == nil || strings.Contains(err.Error(), "private") {
			t.Fatal(err)
		}
		if _, err := os.Stat(output); !os.IsNotExist(err) {
			t.Fatal("rejected endpoint started output/mutations")
		}
	}
}
