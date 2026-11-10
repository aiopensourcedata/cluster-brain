package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestPrivateArtifactsNeverOverwrite(t *testing.T) {
	p := filepath.Join(t.TempDir(), "result.json")
	if err := write(p, map[string]string{"state": "first"}); err != nil {
		t.Fatal(err)
	}
	if err := write(p, map[string]string{"state": "second"}); err == nil {
		t.Fatal("existing artifact overwritten")
	}
	info, err := os.Stat(p)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal(info, err)
	}
	raw, _ := os.ReadFile(p)
	if string(raw) != "{\"state\":\"first\"}\n" {
		t.Fatal("original artifact changed")
	}
}
func TestStudyRequiresExplicitConsentBeforeReadingInputs(t *testing.T) {
	if run(context.Background(), []string{"-case", "missing", "-kubeconfig", "missing", "-out", "missing", "-model", "model"}) == nil {
		t.Fatal("missing sharing consent accepted")
	}
}
func TestStudyRejectsSymlinkAndOversizedInputs(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "private")
	if err := os.WriteFile(p, []byte("credential"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := read(p, 2); err == nil {
		t.Fatal("oversized input accepted")
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(p, link); err != nil {
		t.Fatal(err)
	}
	if _, err := read(link, 100); err == nil {
		t.Fatal("symlink input accepted")
	}
}
