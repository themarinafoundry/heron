package brew

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

type Doctor struct {
	Brew     string   `json:"brew,omitempty"`
	Version  string   `json:"version,omitempty"`
	Latest   string   `json:"latest,omitempty"`
	Platform string   `json:"platform"`
	Warnings []string `json:"warnings,omitempty"`
}

var versionRE = regexp.MustCompile(`\d+\.\d+\.\d+`)

func versionLess(a, b string) bool {
	x, y := strings.Split(a, "."), strings.Split(b, ".")
	if len(x) != 3 || len(y) != 3 {
		return false
	}
	for i := range x {
		v, _ := strconv.Atoi(x[i])
		w, _ := strconv.Atoi(y[i])
		if v != w {
			return v < w
		}
	}
	return false
}
func latest(state string) (string, error) {
	p := filepath.Join(state, "homebrew-release.json")
	var b []byte
	if st, e := os.Stat(p); e == nil && time.Since(st.ModTime()) < 24*time.Hour {
		b, _ = os.ReadFile(p)
	}
	if len(b) == 0 {
		client := http.Client{Timeout: 5 * time.Second}
		resp, e := client.Get("https://api.github.com/repos/Homebrew/brew/releases/latest")
		if e != nil {
			return "", e
		}
		defer resp.Body.Close()
		if resp.StatusCode != 200 {
			return "", fmt.Errorf("GitHub: %s", resp.Status)
		}
		var data struct {
			Tag string `json:"tag_name"`
		}
		if e = json.NewDecoder(resp.Body).Decode(&data); e != nil {
			return "", e
		}
		b, _ = json.Marshal(data)
		if os.MkdirAll(state, 0755) == nil {
			_ = os.WriteFile(p, b, 0644)
		}
	}
	var data struct {
		Tag string `json:"tag_name"`
	}
	if e := json.Unmarshal(b, &data); e != nil {
		return "", e
	}
	v := versionRE.FindString(data.Tag)
	if v == "" {
		return "", fmt.Errorf("invalid release tag")
	}
	return v, nil
}
func Inspect(r Runner, state string) Doctor {
	d := Doctor{Platform: runtime.GOOS + "/" + runtime.GOARCH}
	p, e := Find()
	if e != nil {
		d.Warnings = append(d.Warnings, "Homebrew is required")
		return d
	}
	d.Brew = p
	out, e := r.Run(p, "--version")
	if e != nil {
		d.Warnings = append(d.Warnings, "cannot read Homebrew version: "+e.Error())
	} else {
		d.Version = versionRE.FindString(strings.SplitN(string(out), "\n", 2)[0])
	}
	d.Latest, e = latest(state)
	if e != nil {
		d.Warnings = append(d.Warnings, "could not check latest Homebrew release: "+e.Error())
	}
	if runtime.GOOS != "darwin" || runtime.GOARCH != "arm64" {
		d.Warnings = append(d.Warnings, "Homebrew Tier 1 requires Apple Silicon and macOS 15 or later")
	}
	if runtime.GOOS == "darwin" {
		v, e := r.Run("/usr/bin/sw_vers", "-productVersion")
		if e != nil {
			d.Warnings = append(d.Warnings, "cannot determine macOS version")
		} else {
			n, _ := strconv.Atoi(strings.Split(strings.TrimSpace(string(v)), ".")[0])
			if n < 15 {
				d.Warnings = append(d.Warnings, "Homebrew Tier 1 requires macOS 15 or later")
			}
		}
	}
	return d
}

var inputFile *os.File
var inputReader *bufio.Reader

func ReadAnswer(prompt string) string {
	if inputFile != os.Stdin {
		inputFile = os.Stdin
		inputReader = bufio.NewReader(os.Stdin)
	}
	fmt.Print(prompt)
	line, _ := inputReader.ReadString('\n')
	return strings.ToLower(strings.TrimSpace(line))
}
func Confirm(prompt string) bool {
	answer := ReadAnswer(prompt + " [y/N] ")
	return answer == "y" || answer == "yes"
}
func Ensure(r Runner, state string) (Doctor, error) {
	d := Inspect(r, state)
	fmt.Printf("Homebrew: %s %s\nPlatform: %s\n", d.Brew, d.Version, d.Platform)
	for _, w := range d.Warnings {
		fmt.Println("Warning:", w)
	}
	if d.Brew == "" {
		fmt.Println("heron requires Homebrew: https://brew.sh/")
		if !Confirm("Install Homebrew now?") {
			return d, fmt.Errorf("Homebrew is required")
		}
		p, e := Install(r)
		if e != nil {
			return d, e
		}
		d.Brew = p
	}
	if versionLess(d.Version, d.Latest) {
		fmt.Printf("Homebrew %s is available (you have %s).\n", d.Latest, d.Version)
		if Confirm("Run brew update?") {
			if e := r.Interactive(d.Brew, "update"); e != nil {
				return d, e
			}
		}
	}
	return d, nil
}

// Install runs Homebrew's official installer (https://brew.sh), which asks for this Mac's
// password and installs the Command Line Tools if needed, and returns the new brew's path.
func Install(r Runner) (string, error) {
	if e := r.Interactive("/bin/bash", "-c", `/bin/bash -c "$(curl -fsSL https://raw.githubusercontent.com/Homebrew/install/HEAD/install.sh)"`); e != nil {
		return "", fmt.Errorf("Homebrew's installer failed: %w", e)
	}
	p, e := Find()
	if e != nil {
		return "", fmt.Errorf("Homebrew's installer finished, but brew isn't in /opt/homebrew or /usr/local")
	}
	return p, nil
}
