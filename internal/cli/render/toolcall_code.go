package render

import (
	"encoding/json"
	"fmt"
	"strings"
)

func changesLabel(args json.RawMessage) string {
	var in struct {
		Changes []json.RawMessage `json:"changes"`
	}
	_ = json.Unmarshal(args, &in)
	switch len(in.Changes) {
	case 0:
		return "transaction"
	case 1:
		return "1 change"
	default:
		return fmt.Sprintf("%d changes", len(in.Changes))
	}
}

func docsLabel(args json.RawMessage) string {
	var in struct {
		Mode string `json:"mode"`
		Path string `json:"path"`
	}
	_ = json.Unmarshal(args, &in)
	mode := strings.TrimSpace(in.Mode)
	if mode == "" {
		mode = "scan"
	}
	label := "docs " + mode
	if path := strings.TrimSpace(in.Path); path != "" {
		label += " " + path
	}
	return Sanitize(label)
}

func checksLabel(args json.RawMessage) string {
	var in struct {
		Which string `json:"which"`
	}
	_ = json.Unmarshal(args, &in)
	which := strings.TrimSpace(in.Which)
	if which == "" || which == "all" {
		return "checks"
	}
	return Sanitize(which)
}
