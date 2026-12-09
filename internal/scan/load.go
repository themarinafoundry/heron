package scan

import (
	"encoding/json"
	"fmt"
	"github.com/themarinafoundry/heron/internal/brew"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func Index(state string) ([]Cask, error) {
	p := filepath.Join(state, "cask-index.json")
	var b []byte
	if st, e := os.Stat(p); e == nil && time.Since(st.ModTime()) < 24*time.Hour {
		b, _ = os.ReadFile(p)
	}
	if len(b) == 0 {
		client := http.Client{Timeout: 60 * time.Second}
		resp, e := client.Get("https://formulae.brew.sh/api/cask.json")
		if e != nil {
			return nil, e
		}
		defer resp.Body.Close()
		if resp.StatusCode != 200 {
			return nil, fmt.Errorf("cask index: %s", resp.Status)
		}
		b, e = io.ReadAll(io.LimitReader(resp.Body, 100<<20))
		if e != nil {
			return nil, e
		}
		if e = os.MkdirAll(state, 0755); e != nil {
			return nil, e
		}
		if e = os.WriteFile(p, b, 0644); e != nil {
			return nil, e
		}
	}
	var c []Cask
	err := json.Unmarshal(b, &c)
	return c, err
}
func Apps(r brew.Runner, bin, state string) ([]App, error) {
	idx, e := Index(state)
	if e != nil {
		return nil, e
	}
	data, e := r.Run(bin, "info", "--cask", "--installed", "--json=v2")
	if e != nil {
		return nil, fmt.Errorf("installed casks: %w", e)
	}
	var installed struct {
		Casks []Cask `json:"casks"`
	}
	if e = json.Unmarshal(data, &installed); e != nil {
		return nil, e
	}
	home, e := os.UserHomeDir()
	if e != nil {
		return nil, e
	}
	var out []App
	for _, dir := range []string{"/Applications", filepath.Join(home, "Applications")} {
		items, e := os.ReadDir(dir)
		if os.IsNotExist(e) {
			continue
		}
		if e != nil {
			return nil, e
		}
		for _, item := range items {
			if !strings.HasSuffix(strings.ToLower(item.Name()), ".app") {
				continue
			}
			owned := false
			for _, c := range installed.Casks {
				if Matches(c, item.Name()) {
					owned = true
					break
				}
			}
			if owned {
				continue
			}
			p := filepath.Join(dir, item.Name())
			info, e := r.Run("/usr/bin/plutil", "-convert", "json", "-o", "-", filepath.Join(p, "Contents", "Info.plist"))
			if e != nil {
				continue
			}
			var pl struct {
				ID    string `json:"CFBundleIdentifier"`
				Short string `json:"CFBundleShortVersionString"`
				Build string `json:"CFBundleVersion"`
			}
			if json.Unmarshal(info, &pl) != nil || strings.HasPrefix(pl.ID, "com.apple.") {
				continue
			}
			a := App{Path: p, BundleID: pl.ID, ShortVersion: pl.Short, BundleVersion: pl.Build}
			_, e = os.Stat(filepath.Join(p, "Contents", "_MASReceipt"))
			a.MAS = e == nil
			if !a.MAS {
				a.Cask = Match(idx, item.Name(), a.ShortVersion, a.BundleVersion)
				if a.Cask != nil {
					a.Prediction = Predict(*a.Cask, a.ShortVersion, a.BundleVersion)
				} else {
					a.Prediction = "no cask match"
				}
			} else {
				a.Prediction = "App Store app"
			}
			out = append(out, a)
		}
	}
	return out, nil
}
