package main

import (
	"errors"
	"strings"
	"testing"
)

// The pick: CONF_AGY_MODEL when set, else the first "-low" slug of agy's list, else its last row; no list is a SKIP
// with the reason.
func TestAgyModel(t *testing.T) {
	list := "Fetching available models...\n" +
		"gemini-4-hydrogen-xhigh\tGemini 4 Hydrogen (XHigh)\n" +
		"gemini-4-hydrogen-low\tGemini 4 Hydrogen (Low)\n" +
		"gemini-4-hydrogen-high\tGemini 4 Hydrogen (High)\n"
	noLow := "gemini-4-hydrogen-xhigh\tGemini 4 Hydrogen (XHigh)\n" +
		"gemini-3.8-flash-high\tGemini 3.8 Flash (High)\n"
	cases := []struct {
		name, env, out, readErr string
		want, wantWhy           string // want: the slug; wantWhy: the SKIP reason's text
	}{
		{"CONF_AGY_MODEL set", "gemini-9-fixed", list, "", "gemini-9-fixed", ""},
		{"a -low slug in the list", "", list, "", "gemini-4-hydrogen-low", ""},
		{"no -low slug: the list's last row", "", noLow, "", "gemini-3.8-flash-high", ""},
		{"an answer with no model", "", "Fetching available models...\n", "", "", "agy models lists no model"},
		{"a failed read", "", "", "exit 1: not signed in", "", "agy models: exit 1: not signed in"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			models := func() ([]byte, error) {
				if c.readErr != "" {
					return nil, errors.New(c.readErr)
				}
				return []byte(c.out), nil
			}
			got, why := agyModel(func(key string) string {
				if key != "CONF_AGY_MODEL" {
					t.Fatalf("agyModel read %q, want CONF_AGY_MODEL", key)
				}
				return c.env
			}, models)
			if got != c.want {
				t.Errorf("model = %q, want %q", got, c.want)
			}
			switch {
			case c.wantWhy == "" && why != "":
				t.Errorf("why = %q, want the row to start %q", why, c.want)
			case c.wantWhy != "" && !strings.Contains(why, c.wantWhy):
				t.Errorf("why = %q, want it to name %q", why, c.wantWhy)
			}
			if c.wantWhy != "" && got != "" {
				t.Errorf("model = %q with a SKIP reason %q, want no model", got, why)
			}
		})
	}
}
