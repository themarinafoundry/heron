package manifest

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type Entry struct {
	Kind     string   `json:"kind"`
	Name     string   `json:"name"`
	AppName  string   `json:"app_name,omitempty"`
	Settings bool     `json:"settings,omitempty"`
	Service  bool     `json:"service,omitempty"`
	Tags     []string `json:"tags,omitempty"`
}

var kinds = map[string]bool{"tap": true, "brew": true, "cask": true, "mas": true, "vscode": true, "go": true, "cargo": true, "npm": true, "uv": true}

func Parse(r io.Reader, path string) ([]Entry, error) {
	var out []Entry
	s := bufio.NewScanner(r)
	for n := 1; s.Scan(); n++ {
		line := strings.TrimSpace(strings.SplitN(s.Text(), "#", 2)[0])
		if line == "" {
			continue
		}
		e, err := ParseLine(line)
		if err != nil {
			return nil, fmt.Errorf("%s:%d: %w", path, n, err)
		}
		out = append(out, e)
	}
	if err := s.Err(); err != nil {
		return nil, err
	}
	return out, nil
}
func ParseLine(line string) (Entry, error) {
	f := strings.Fields(line)
	if len(f) < 2 {
		return Entry{}, fmt.Errorf("expected kind and name")
	}
	e := Entry{Kind: f[0], Name: f[1]}
	if !kinds[e.Kind] {
		return e, fmt.Errorf("unknown kind %q", e.Kind)
	}
	if e.Kind == "mas" {
		if _, err := strconv.ParseUint(e.Name, 10, 64); err != nil {
			return e, fmt.Errorf("invalid App Store ID %q", e.Name)
		}
	}
	for _, x := range f[2:] {
		switch {
		case x == "+settings":
			e.Settings = true
		case x == "+service":
			if e.Kind != "brew" {
				return e, fmt.Errorf("+service requires brew")
			}
			e.Service = true
		case strings.HasPrefix(x, "@") && len(x) > 1:
			e.Tags = append(e.Tags, x[1:])
		case e.Kind == "mas" && !strings.HasPrefix(x, "+") && !strings.HasPrefix(x, "@"):
			e.AppName = strings.TrimSpace(e.AppName + " " + x)
		default:
			return e, fmt.Errorf("invalid flag %q", x)
		}
	}
	if e.Kind == "mas" && e.AppName == "" {
		return e, fmt.Errorf("mas requires an app name")
	}
	return e, nil
}
func Read(path string, optional bool) ([]Entry, error) {
	f, e := os.Open(path)
	if optional && os.IsNotExist(e) {
		return nil, nil
	}
	if e != nil {
		return nil, e
	}
	defer f.Close()
	return Parse(f, path)
}
func Effective(entries []Entry, tags map[string]bool) []Entry {
	var out []Entry
	for _, e := range entries {
		ok := len(e.Tags) == 0
		for _, t := range e.Tags {
			ok = ok || tags[t]
		}
		if ok {
			out = append(out, e)
		}
	}
	return out
}
func Format(e Entry) string {
	s := e.Kind + " " + e.Name
	if e.AppName != "" {
		s += " " + e.AppName
	}
	if e.Settings {
		s += " +settings"
	}
	if e.Service {
		s += " +service"
	}
	for _, t := range e.Tags {
		s += " @" + t
	}
	return s
}
func Add(path string, e Entry) error {
	b, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	es, err := Parse(strings.NewReader(string(b)), path)
	if err != nil {
		return err
	}
	for _, x := range es {
		if x.Kind == e.Kind && x.Name == e.Name {
			return fmt.Errorf("entry already exists: %s", e.Name)
		}
	}
	if err = os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	if len(b) > 0 && b[len(b)-1] != '\n' {
		b = append(b, '\n')
	}
	b = append(b, []byte(Format(e)+"\n")...)
	return os.WriteFile(path, b, 0644)
}
func Remove(path, name string, kinds ...string) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	entries, err := Parse(strings.NewReader(string(b)), path)
	if err != nil {
		return err
	}
	kind := ""
	if len(kinds) > 0 {
		kind = kinds[0]
	}
	matches := map[string]bool{}
	for _, e := range entries {
		if e.Name == name && (kind == "" || e.Kind == kind) {
			matches[e.Kind] = true
		}
	}
	if len(matches) > 1 {
		return fmt.Errorf("ambiguous name %q; specify a kind", name)
	}
	var out []string
	found := false
	for _, l := range strings.Split(string(b), "\n") {
		line := strings.TrimSpace(strings.SplitN(l, "#", 2)[0])
		if line != "" {
			e, _ := ParseLine(line)
			if e.Name == name && (kind == "" || e.Kind == kind) {
				found = true
				continue
			}
		}
		out = append(out, l)
	}
	if !found {
		return fmt.Errorf("entry not found: %s", name)
	}
	return os.WriteFile(path, []byte(strings.Join(out, "\n")), 0644)
}
