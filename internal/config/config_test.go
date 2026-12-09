package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestManifestMigration(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HERON_CONFIG_DIR", dir)
	t.Setenv("HERON_STATE_DIR", t.TempDir())
	if err := os.WriteFile(filepath.Join(dir, "baton.txt"), []byte("cask zed\n"), 0644); err != nil {
		t.Fatal(err)
	}
	p, err := Get()
	if err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(p.Manifest()); err != nil || string(b) != "cask zed\n" {
		t.Fatalf("heron.txt = %q, %v", b, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "baton.txt")); !os.IsNotExist(err) {
		t.Fatal("baton.txt still present")
	}
	// An existing heron.txt is never overwritten.
	os.WriteFile(filepath.Join(dir, "apps.txt"), []byte("cask old\n"), 0644)
	if _, err = Get(); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(p.Manifest()); string(b) != "cask zed\n" {
		t.Fatalf("heron.txt overwritten: %q", b)
	}
}
