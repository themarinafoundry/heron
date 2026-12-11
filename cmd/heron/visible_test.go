package main

import (
	"sort"
	"strings"
	"testing"
)

func TestOnlyMainCommandsAreVisible(t *testing.T) {
	t.Setenv("HERON_CONFIG_DIR", t.TempDir())
	t.Setenv("HERON_STATE_DIR", t.TempDir())
	root, err := root()
	if err != nil {
		t.Fatal(err)
	}
	hideCommands(root)
	var shown []string
	for _, c := range root.Commands() {
		if c.IsAvailableCommand() {
			shown = append(shown, c.Name())
			for _, s := range c.Commands() {
				if s.IsAvailableCommand() {
					shown = append(shown, c.Name()+" "+s.Name())
				}
			}
		}
	}
	sort.Strings(shown)
	if got := strings.Join(shown, ", "); got != "export, import, land, profile, profile create, profile delete, pull, push, scout" {
		t.Fatal(got)
	}
	// Hidden commands still run.
	if c, _, err := root.Find([]string{"doctor"}); err != nil || c.Name() != "doctor" {
		t.Fatal("doctor missing", err)
	}
}
