package main

import "github.com/spf13/cobra"

// visible lists the commands shown in help. Everything else keeps working, for scripts
// and for the screens that run them, but is hidden so help stays short.
var visible = map[string]bool{
	"scout":          true,
	"land":           true,
	"push":           true,
	"pull":           true,
	"import":         true,
	"export":         true,
	"profile":        true,
	"profile create": true,
	"profile delete": true,
}

// hideCommands hides every command not in visible, below root.
func hideCommands(root *cobra.Command) {
	root.CompletionOptions.HiddenDefaultCmd = true
	var walk func(c *cobra.Command, prefix string)
	walk = func(c *cobra.Command, prefix string) {
		for _, sub := range c.Commands() {
			name := prefix + sub.Name()
			if sub.Name() != "help" && !visible[name] {
				sub.Hidden = true
			}
			walk(sub, name+" ")
		}
	}
	walk(root, "")
}
