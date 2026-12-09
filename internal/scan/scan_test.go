package scan

import (
	"encoding/json"
	"testing"
)

func TestMatch(t *testing.T) {
	var c []Cask
	if err := json.Unmarshal([]byte(`[{"token":"rex@snapshot","version":"1,2","artifacts":[{"app":["Rex.app"]}]},{"token":"rex","version":"1,2","artifacts":[{"app":[{"target":"/Applications/Rex.app"}]}]}]`), &c); err != nil {
		t.Fatal(err)
	}
	got := Match(c, "Rex.app", "1", "2")
	if got == nil || got.Token != "rex" {
		t.Fatal(got)
	}
}
func TestPredict(t *testing.T) {
	for _, x := range []struct {
		c                  Cask
		short, build, want string
	}{{Cask{AutoUpdates: true}, "1", "2", "adopt OK (auto-updates)"}, {Cask{Version: "1,2"}, "1", "2", "adopt OK"}, {Cask{Version: "1,2"}, "1", "3", "version mismatch"}, {Cask{Version: "latest"}, "1", "2", "unknown"}, {Cask{Version: "1"}, "1", "2", "likely OK (cask has no build number)"}} {
		if got := Predict(x.c, x.short, x.build); got != x.want {
			t.Errorf("got %s want %s", got, x.want)
		}
	}
}
