package settings

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/themarinafoundry/heron/internal/policy"
	"github.com/themarinafoundry/heron/recipes"
)

// Secret is one line of a settings file that holds a key, token or password.
type Secret struct {
	Source string // ~/.zshrc
	Line   int    // 1-based
	Rule   string // the policy rule that matched, such as "Anthropic key"
	Masked string // the line with its value hidden, safe to print
}

func lineSecret(p *policy.Policy, line string) (bool, string) {
	if blocked, rule := p.Check("", line); blocked {
		return true, rule
	}
	if parts := strings.SplitN(line, "=", 2); len(parts) == 2 {
		return p.Check(strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1]))
	}
	return false, ""
}

// fileBlocked reports whether a whole file must not be saved as it is.
func fileBlocked(p *policy.Policy, b []byte) (bool, string) {
	if blocked, rule := p.Check("", string(b)); blocked {
		return true, rule
	}
	for _, line := range strings.Split(string(b), "\n") {
		if parts := strings.SplitN(line, "=", 2); len(parts) == 2 {
			if blocked, rule := p.Check(strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1])); blocked {
				return true, rule
			}
		}
	}
	return false, ""
}

func maskLine(line string) string {
	if parts := strings.SplitN(line, "=", 2); len(parts) == 2 {
		return strings.TrimSpace(parts[0]) + "=••••••••"
	}
	return "(line hidden)"
}

// FileSecrets lists the lines that keep r's whole files from being saved. A file blocked
// by something no single line shows, such as a key spread over several lines, is listed
// once with Line 0.
func (e *Engine) FileSecrets(r recipes.Recipe) ([]Secret, error) {
	items, _, err := e.InspectWithWarnings(r)
	if err != nil {
		return nil, err
	}
	var out []Secret
	for _, it := range items {
		if it.Kind != "file" || it.Key != "[file]" || !it.Blocked || it.Excluded {
			continue
		}
		b, err := os.ReadFile(filepath.Join(e.Home, strings.TrimPrefix(it.Source, "~/")))
		if err != nil {
			return nil, err
		}
		found := 0
		for i, l := range strings.Split(string(b), "\n") {
			if blocked, rule := lineSecret(e.Policy, l); blocked {
				out = append(out, Secret{Source: it.Source, Line: i + 1, Rule: strings.TrimPrefix(rule, "policy: "), Masked: maskLine(l)})
				found++
			}
		}
		if found == 0 {
			out = append(out, Secret{Source: it.Source, Rule: strings.TrimPrefix(it.Rule, "policy: "), Masked: "(whole file)"})
		}
	}
	return out, nil
}

// SecretsError stops a capture: heron never saves a file that holds a secret, and never
// saves part of one either, so the user moves the secret out and captures again.
type SecretsError struct{ Secrets []Secret }

func (e *SecretsError) Error() string {
	var b strings.Builder
	b.WriteString("not captured: these files hold secrets, and heron never syncs secrets:")
	for _, s := range e.Secrets {
		if s.Line > 0 {
			fmt.Fprintf(&b, "\n  %s line %d: %s  (%s)", s.Source, s.Line, s.Masked, s.Rule)
		} else {
			fmt.Fprintf(&b, "\n  %s: %s  (%s)", s.Source, s.Masked, s.Rule)
		}
	}
	b.WriteString("\nMove those lines to a file heron doesn't sync, such as ~/.zshrc.local, and source it from the")
	b.WriteString("\noriginal file. Then capture again. Nothing was saved.")
	return b.String()
}
