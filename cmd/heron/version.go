package main

import "runtime/debug"

// version is set at build time with -ldflags "-X main.version=…" (Makefile, GoReleaser).
// It must stay a plain string variable for -X to work.
var version = ""

func init() {
	if version != "" {
		return
	}
	version = "dev"
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		version = info.Main.Version // go install module@version
	}
}
