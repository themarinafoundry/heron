package brew

import (
	"os"
	"testing"
)

func TestConfirmPiped(t *testing.T) {
	r, w, e := os.Pipe()
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	old := os.Stdin
	os.Stdin = r
	defer func() { os.Stdin = old }()
	_, _ = w.WriteString("yes\ny\nno\n")
	w.Close()
	if !Confirm("one") || !Confirm("two") || Confirm("three") {
		t.Fatal("answers were not preserved")
	}
}
