// Package policydata embeds Heron's sensitive-data policy.
package policydata

import _ "embed"

//go:embed sensitive.toml
var Sensitive []byte
