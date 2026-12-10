package sync

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/themarinafoundry/heron/internal/brew"
	"github.com/themarinafoundry/heron/internal/config"
)

func fileEngine(t *testing.T, answer string) (*Engine, *bytes.Buffer) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	d := t.TempDir()
	out := &bytes.Buffer{}
	// No Git repository here, so AutoSync is a no-op.
	e, err := New(config.Paths{Config: filepath.Join(d, "config"), State: filepath.Join(d, "state")}, brew.ExecRunner{}, out, strings.NewReader(answer))
	if err != nil {
		t.Fatal(err)
	}
	return e, out
}

func writeTree(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for rel, s := range files {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(s), 0644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestExportImportRoundTrip(t *testing.T) {
	src, _ := fileEngine(t, "")
	files := map[string]string{
		"heron.txt":         "# my apps\ncask zed +settings\nbrew antidote +settings\n",
		"machines/work.txt": "cask slack\n",
		"app-settings.toml": "[[app]]\nname       = \"Raycast\"\ncask       = \"raycast\"\nlocations  = [\n  \"~/.config/raycast/\",\n]\n",
		"settings/zed/home/.config/zed/settings.json":                                      "{\n  // comment kept\n  \"theme\": \"One Dark\"\n}\n",
		"settings/zed/exclude.txt":                                                         "~/.config/zed/settings.json :: telemetry\n",
		"settings/rex-app/defaults/com.superlogical.rex.plist":                             "<?xml version=\"1.0\"?><plist version=\"1.0\"><dict><key>ShowDockIcon</key><true/></dict></plist>\n",
		"settings/yaak/sqlite/Library/Application Support/app.yaak.desktop/db.sqlite.json": "[]\n",
		"settings/vscode/extensions.txt":                                                   "golang.go\n",
	}
	writeTree(t, src.Paths.Config, files)
	writeTree(t, src.Paths.Config, map[string]string{".gitignore": "x\n", "settings/zed/.heron-123": "temp"})
	file := filepath.Join(t.TempDir(), "heron.json")
	if err := src.Export(file); err != nil {
		t.Fatal(err)
	}
	if st, _ := os.Stat(file); st.Mode().Perm() != 0600 {
		t.Fatal("export should be private:", st.Mode())
	}
	var b Bundle
	data, _ := os.ReadFile(file)
	if err := json.Unmarshal(data, &b); err != nil {
		t.Fatal(err)
	}
	if b.Settings["zed"][0].Path != "~/.config/zed/settings.json" || b.Settings["rex-app"][0].Domain != "com.superlogical.rex" || b.CustomApps[0].Name != "Raycast" {
		t.Fatalf("unexpected bundle: %+v", b)
	}

	dst, out := fileEngine(t, "y\n")
	if err := dst.Import(file, false); err != nil {
		t.Fatal(err, out.String())
	}
	got, err := dst.folder()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(files) {
		t.Fatalf("got %d files, want %d", len(got), len(files))
	}
	for rel, want := range files {
		if string(got[rel]) != want {
			t.Errorf("%s:\n%q\nwant\n%q", rel, got[rel], want)
		}
	}
	if !strings.Contains(out.String(), "+ brew antidote +settings") {
		t.Fatal(out.String())
	}
}

func TestExportImportDefaultProfileWithSync(t *testing.T) {
	_, src, _ := setup(t)
	write(t, src, "heron.txt", "cask zed\n")
	write(t, src, "settings/zsh/home/.zshrc", "setopt auto_cd\n")
	file := filepath.Join(t.TempDir(), "heron.json")
	if err := src.ExportProfile("", file); err != nil {
		t.Fatal(err)
	}
	exported, err := decodeBundle(profileReadFile(t, file))
	if err != nil || exported.Exported == "" || exported.Heron != FileVersion {
		t.Fatalf("export format changed: %+v, %v", exported, err)
	}
	bare, dst, _ := setup(t)
	if err := dst.ImportProfile(file, "default", true); err != nil {
		t.Fatal(err)
	}
	imported := profileReadBundle(t, dst, "default")
	exported.Exported = ""
	want, err := encodeBundle(exported)
	if err != nil {
		t.Fatal(err)
	}
	got, err := encodeBundle(imported)
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("default import = %s, %v; want %s", got, err, want)
	}
	if got := gitTest(t, "--git-dir", bare, "ls-tree", "-r", "--name-only", "main"); got != ".gitignore\nprofiles/default.json" {
		t.Fatalf("import synced wrong files:\n%s", got)
	}
	if got := string(profileReadFile(t, filepath.Join(dst.Paths.Config, "heron.txt"))); got != "cask zed\n" {
		t.Fatalf("default import apps = %q", got)
	}
}

func TestImportDeclinedChangesNothing(t *testing.T) {
	src, _ := fileEngine(t, "")
	writeTree(t, src.Paths.Config, map[string]string{"heron.txt": "cask zed\n"})
	file := filepath.Join(t.TempDir(), "heron.json")
	if err := src.Export(file); err != nil {
		t.Fatal(err)
	}
	dst, out := fileEngine(t, "n\n")
	writeTree(t, dst.Paths.Config, map[string]string{"heron.txt": "cask ghostty\n", "settings/ghostty/home/.config/ghostty/config": "a = b\n"})
	if err := dst.Import(file, false); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(dst.Paths.Config, "heron.txt"))
	if string(b) != "cask ghostty\n" || !strings.Contains(out.String(), "Nothing changed") {
		t.Fatal(string(b), out.String())
	}
}

func TestImportRefusesUnsafeFiles(t *testing.T) {
	for name, body := range map[string]string{
		"outside home":  `{"heron":1,"apps":[],"settings":{"x":[{"kind":"file","path":"~/../../etc/hosts","content":""}]}}`,
		"absolute":      `{"heron":1,"apps":[],"settings":{"x":[{"kind":"file","path":"/etc/hosts","content":""}]}}`,
		"never read":    `{"heron":1,"apps":[],"settings":{"x":[{"kind":"file","path":"~/.ssh/config","content":"Host *\n"}]}}`,
		"secret":        `{"heron":1,"apps":[],"settings":{"x":[{"kind":"file","path":"~/.zshrc","content":"export GITHUB_TOKEN=ghp_abcdefghijklmnopqrstuvwxyz0123456789\n"}]}}`,
		"bad app name":  `{"heron":1,"apps":[],"settings":{"../x":[{"kind":"file","path":"~/.zshrc","content":""}]}}`,
		"bad domain":    `{"heron":1,"apps":[],"settings":{"x":[{"kind":"defaults","domain":"../evil","content":""}]}}`,
		"unknown kind":  `{"heron":1,"apps":[],"settings":{"x":[{"kind":"script","path":"~/a","content":""}]}}`,
		"unknown field": `{"heron":1,"apps":[],"run":"rm -rf ~"}`,
		"newer version": `{"heron":2,"apps":[]}`,
		"no apps":       `{"heron":1}`,
		"not json":      `cask zed`,
	} {
		t.Run(name, func(t *testing.T) {
			e, _ := fileEngine(t, "y\n")
			file := filepath.Join(t.TempDir(), "in.json")
			if err := os.WriteFile(file, []byte(body), 0600); err != nil {
				t.Fatal(err)
			}
			if err := e.Import(file, true); err == nil {
				t.Fatal("accepted")
			}
			if _, err := os.Stat(e.Paths.Config); !os.IsNotExist(err) {
				t.Fatal("wrote to the configuration folder")
			}
		})
	}
}

func TestExportRefusesSecrets(t *testing.T) {
	e, _ := fileEngine(t, "")
	writeTree(t, e.Paths.Config, map[string]string{"heron.txt": "cask zed\n", "settings/zsh/home/.zshrc": "export OPENAI_API_KEY=sk-abcdefghijklmnopqrstuvwxyz012345\n"})
	file := filepath.Join(t.TempDir(), "heron.json")
	err := e.Export(file)
	if err == nil || strings.Contains(err.Error(), "sk-abc") {
		t.Fatal("secret exported or printed:", err)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatal("file written")
	}
}
