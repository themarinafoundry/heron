package tui

import "encoding/json"

func parseServices(b []byte, out map[string]bool) {
	var list []struct {
		Name   string `json:"name"`
		Status string `json:"status"`
	}
	if json.Unmarshal(b, &list) == nil {
		for _, s := range list {
			out[s.Name] = s.Status == "started" || s.Status == "running"
		}
	}
}
