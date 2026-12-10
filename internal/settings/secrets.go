package settings

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/themarinafoundry/heron/internal/policy"
	"github.com/themarinafoundry/heron/recipes"
)

// SecretLines is the exclusion key that saves a file without its secret lines. It is
// stored as ExclusionID(source, SecretLines) in the app's exclude.txt, which syncs, so the
// choice is made once.
const SecretLines = "[secret lines]"

// secretMark starts the comment that stands in for a line heron left out.
const secretMark = "# heron: secret left out"

// Secret is one line of a settings file that holds a key, token or password.
type Secret struct {
	Source string // ~/.zshrc
	Line   int    // 1-based
	Name   string // ANTHROPIC_API_KEY, or "" when the line has no NAME=value form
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

// secretName is the variable a NAME=value line sets, without "export".
func secretName(line string) string {
	parts := strings.SplitN(line, "=", 2)
	if len(parts) != 2 {
		return ""
	}
	fields := strings.Fields(parts[0])
	if len(fields) == 0 {
		return ""
	}
	return fields[len(fields)-1]
}

func placeholder(line string) string {
	if n := secretName(line); n != "" {
		return secretMark + " (" + n + ")"
	}
	return secretMark
}

func maskLine(line string) string {
	if parts := strings.SplitN(line, "=", 2); len(parts) == 2 {
		return strings.TrimSpace(parts[0]) + "=••••••••"
	}
	return "(line hidden)"
}

// stripSecrets replaces each line that holds a secret with a placeholder comment. ok is
// false when the file would still hold a secret afterwards, such as a key spread over
// several lines, so it must not be saved at all.
func stripSecrets(p *policy.Policy, source string, b []byte) (out []byte, found []Secret, ok bool) {
	lines := strings.Split(string(b), "\n")
	for i, l := range lines {
		if blocked, rule := lineSecret(p, l); blocked {
			found = append(found, Secret{Source: source, Line: i + 1, Name: secretName(l), Rule: strings.TrimPrefix(rule, "policy: "), Masked: maskLine(l)})
			lines[i] = placeholder(l)
		}
	}
	out = []byte(strings.Join(lines, "\n"))
	blocked, _ := fileBlocked(p, out)
	// A key block spans lines that look harmless one by one; never save around it.
	multiLine := strings.Contains(string(b), "-----BEGIN ")
	return out, found, len(found) > 0 && !blocked && !multiLine
}

// restoreSecrets puts this Mac's own secret lines back where the saved file has a
// placeholder, matching by variable name. A placeholder with no local line stays, to show
// where the secret goes.
func restoreSecrets(p *policy.Policy, local, saved []byte) []byte {
	named := map[string][]string{}
	var unnamed []string
	for _, l := range strings.Split(string(local), "\n") {
		if blocked, _ := lineSecret(p, l); blocked {
			if n := secretName(l); n != "" {
				named[n] = append(named[n], l)
			} else {
				unnamed = append(unnamed, l)
			}
		}
	}
	lines := strings.Split(string(saved), "\n")
	for i, l := range lines {
		if !strings.HasPrefix(l, secretMark) {
			continue
		}
		n := strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(l, secretMark), " ("), ")")
		switch {
		case n != "" && len(named[n]) > 0:
			lines[i] = named[n][0]
			named[n] = named[n][1:]
		case n == "" && len(unnamed) > 0:
			lines[i] = unnamed[0]
			unnamed = unnamed[1:]
		}
	}
	return []byte(strings.Join(lines, "\n"))
}

// FileSecrets lists the secret lines that keep r's whole files from being saved, for
// files that would be safe to save without those lines.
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
		if _, found, ok := stripSecrets(e.Policy, it.Source, b); ok {
			out = append(out, found...)
		}
	}
	return out, nil
}

// DiscardSecrets records that these files of r are saved without their secret lines.
func (e *Engine) DiscardSecrets(r recipes.Recipe, sources []string) error {
	path := filepath.Join(e.Config, "settings", filepath.Base(r.Cask), "exclude.txt")
	ex, err := ReadExclusions(path)
	if err != nil {
		return err
	}
	for _, s := range sources {
		ex[ExclusionID(s, SecretLines)] = true
	}
	return WriteExclusions(path, ex)
}
