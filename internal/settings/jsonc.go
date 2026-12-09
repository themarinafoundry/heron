// Package settings contains the settings inspection and synchronisation primitives.
package settings

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path"
	"strings"
)

// ParseJSONC strips comments and trailing commas while preserving string literals.
func ParseJSONC(data []byte) (any, error) {
	clean := append([]byte(nil), data...)
	inString, escaped := false, false
	for i := 0; i < len(clean); i++ {
		c := clean[i]
		if inString {
			if escaped {
				escaped = false
			} else if c == '\\' {
				escaped = true
			} else if c == '"' {
				inString = false
			}
			continue
		}
		if c == '"' {
			inString = true
			continue
		}
		if c == '/' && i+1 < len(clean) && clean[i+1] == '/' {
			clean[i] = ' '
			clean[i+1] = ' '
			i += 2
			for ; i < len(clean) && clean[i] != '\n' && clean[i] != '\r'; i++ {
				clean[i] = ' '
			}
			i--
			continue
		}
		if c == '/' && i+1 < len(clean) && clean[i+1] == '*' {
			clean[i] = ' '
			clean[i+1] = ' '
			i += 2
			closed := false
			for ; i < len(clean); i++ {
				if clean[i] == '*' && i+1 < len(clean) && clean[i+1] == '/' {
					clean[i] = ' '
					clean[i+1] = ' '
					i++
					closed = true
					break
				}
				if clean[i] != '\n' && clean[i] != '\r' {
					clean[i] = ' '
				}
			}
			if !closed {
				return nil, fmt.Errorf("unterminated JSON comment")
			}
			continue
		}
	}
	inString = false
	escaped = false
	for i, c := range clean {
		if inString {
			if escaped {
				escaped = false
			} else if c == '\\' {
				escaped = true
			} else if c == '"' {
				inString = false
			}
			continue
		}
		if c == '"' {
			inString = true
			continue
		}
		if c == ',' {
			j := i + 1
			for j < len(clean) && (clean[j] == ' ' || clean[j] == '\t' || clean[j] == '\n' || clean[j] == '\r') {
				j++
			}
			if j < len(clean) && (clean[j] == '}' || clean[j] == ']') {
				clean[i] = ' '
			}
		}
	}
	var result any
	dec := json.NewDecoder(bytes.NewReader(clean))
	dec.UseNumber()
	if err := dec.Decode(&result); err != nil {
		return nil, err
	}
	var extra any
	if err := dec.Decode(&extra); err == nil {
		return nil, fmt.Errorf("multiple JSON values")
	} else if err.Error() != "EOF" {
		return nil, err
	}
	return result, nil
}

// Matches applies recipe globs to dotted keys. A matched object includes its descendants.
func Matches(key string, include, exclude []string) bool {
	match := func(pattern string) bool {
		ok, _ := path.Match(pattern, key)
		if ok {
			return true
		}
		for i := strings.LastIndex(key, "."); i >= 0; i = strings.LastIndex(key[:i], ".") {
			if ok, _ := path.Match(pattern, key[:i]); ok {
				return true
			}
		}
		return false
	}
	included := false
	for _, p := range include {
		if match(p) {
			included = true
			break
		}
	}
	if !included {
		return false
	}
	for _, p := range exclude {
		if match(p) {
			return false
		}
	}
	return true
}
