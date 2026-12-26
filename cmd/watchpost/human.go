package main

import (
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"
	"text/tabwriter"
)

// Human output is plain text and remains legible without color or a terminal.
func human(w io.Writer, v any) {
	b, e := json.Marshal(v)
	if e != nil {
		return
	}
	var m map[string]any
	if e = json.Unmarshal(b, &m); e != nil {
		_, _ = fmt.Fprintln(w, string(b))
		return
	}
	tw := tabwriter.NewWriter(w, 0, 2, 3, ' ', 0)
	defer func() { _ = tw.Flush() }()
	if rows, ok := m["checks"].([]any); ok {
		for _, v := range rows {
			r, _ := v.(map[string]any)
			mark := map[string]string{"pass": "✓", "warn": "!", "fail": "✗"}[fmt.Sprint(r["level"])]
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\n", mark, r["check"], r["message"])
		}
		return
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		if k != "$schema" {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	for _, k := range keys {
		value := m[k]
		switch x := value.(type) {
		case string:
			_, _ = fmt.Fprintf(tw, "%s\t%s\n", k, x)
		case bool:
			mark := "✓"
			if !x {
				mark = "–"
			}
			_, _ = fmt.Fprintf(tw, "%s\t%s %t\n", k, mark, x)
		default:
			raw, _ := json.Marshal(value)
			_, _ = fmt.Fprintf(tw, "%s\t%s\n", k, strings.TrimSpace(string(raw)))
		}
	}
}
