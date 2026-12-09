package testhelper

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// Runner rejects all commands without an explicit fixture, including interactive ones.
type Runner struct {
	T        testing.TB
	Fixtures map[string]string
	Calls    []string
}

func (r *Runner) Run(name string, args ...string) ([]byte, error) {
	r.T.Helper()
	key := strings.Join(args, " ")
	r.Calls = append(r.Calls, key)
	fixture, ok := r.Fixtures[key]
	if !ok {
		r.T.Errorf("unexpected command %s %s", name, key)
		return nil, fmt.Errorf("unexpected command %s", key)
	}
	_, file, _, _ := runtime.Caller(0)
	return os.ReadFile(filepath.Join(filepath.Dir(file), "testdata", fixture))
}
func (r *Runner) Interactive(name string, args ...string) error {
	r.T.Helper()
	key := strings.Join(args, " ")
	r.Calls = append(r.Calls, key)
	if _, ok := r.Fixtures[key]; !ok {
		r.T.Errorf("unexpected interactive command %s %s", name, key)
		return fmt.Errorf("unexpected command %s", key)
	}
	return nil
}
