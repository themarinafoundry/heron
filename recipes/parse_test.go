package recipes

import "testing"

func TestUnknownFieldRejected(t *testing.T) {
	_, err := Parse([]byte("schema=1\nname='Test'\ncask='test'\nstatus='verified'\n[[json]]\npath='~/a'\ninclude=['*']\nexlude=['secret']\n"))
	if err == nil {
		t.Fatal("unknown field accepted")
	}
}
