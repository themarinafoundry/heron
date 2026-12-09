package scan

import (
	"encoding/json"
	"path/filepath"
	"sort"
	"strings"
)

type Cask struct {
	Token       string                       `json:"token"`
	Version     string                       `json:"version"`
	AutoUpdates bool                         `json:"auto_updates"`
	Artifacts   []map[string]json.RawMessage `json:"artifacts"`
}
type App struct {
	Path          string `json:"path"`
	BundleID      string `json:"bundle_id"`
	ShortVersion  string `json:"short_version"`
	BundleVersion string `json:"bundle_version"`
	MAS           bool   `json:"mas"`
	Cask          *Cask  `json:"cask,omitempty"`
	Prediction    string `json:"prediction"`
}

func Matches(c Cask, name string) bool {
	for _, artifact := range c.Artifacts {
		raw, ok := artifact["app"]
		if target, exists := artifact["target"]; exists && ok {
			var dest string
			if json.Unmarshal(target, &dest) == nil && strings.EqualFold(filepath.Base(dest), name) {
				return true
			}
		}
		if !ok {
			continue
		}
		var vals []json.RawMessage
		if json.Unmarshal(raw, &vals) != nil {
			continue
		}
		for _, v := range vals {
			var s string
			if json.Unmarshal(v, &s) == nil {
				if strings.EqualFold(filepath.Base(s), name) {
					return true
				}
				continue
			}
			var o struct {
				Target string `json:"target"`
			}
			if json.Unmarshal(v, &o) == nil && strings.EqualFold(filepath.Base(o.Target), name) {
				return true
			}
		}
	}
	return false
}
func Predict(c Cask, short, build string) string {
	if c.AutoUpdates {
		return "adopt OK (auto-updates)"
	}
	if c.Version == "latest" || c.Version == "" || short == "" {
		return "unknown"
	}
	v := strings.SplitN(c.Version, ",", 2)
	if v[0] != short {
		return "version mismatch"
	}
	if len(v) > 1 && build == "" {
		return "unknown"
	}
	if len(v) > 1 && v[1] != build {
		return "version mismatch"
	}
	if len(v) == 1 {
		return "likely OK (cask has no build number)"
	}
	return "adopt OK"
}
func Match(index []Cask, name, short, build string) *Cask {
	var matches []Cask
	for _, c := range index {
		if Matches(c, name) {
			matches = append(matches, c)
		}
	}
	sort.SliceStable(matches, func(i, j int) bool {
		a, b := strings.Contains(matches[i].Token, "@"), strings.Contains(matches[j].Token, "@")
		if a != b {
			return !a
		}
		return Predict(matches[i], short, build) == "adopt OK" && Predict(matches[j], short, build) != "adopt OK"
	})
	if len(matches) == 0 {
		return nil
	}
	return &matches[0]
}
