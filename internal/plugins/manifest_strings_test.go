package plugins_test

import (
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"unicode"

	"obor/internal/plugins"
)

// manifestStrings is the rule of every string position of a manifest: exact (refused when Clean would change it or it holds a format character) or
// text (cleaned). A list's positions share one row.
var manifestStrings = map[string]string{
	"name":                       "exact",
	"version":                    "exact",
	"min_obor":                   "exact",
	"platforms[]":                "exact",
	"run.command[]":              "exact",
	"needs.programs[]":           "exact",
	"needs.network[]":            "exact",
	"needs.obor[]":               "exact",
	"settings[].key":             "exact",
	"settings[].type":            "exact",
	"settings[].default":         "exact",
	"settings[].choices[].value": "exact",
	"description":                "text",
	"settings[].title":           "text",
	"settings[].description":     "text",
	"settings[].choices[].title": "text",
}

var listIndex = regexp.MustCompile(`\[\d+\]`)

// rowOf is a position's row in manifestStrings: "settings[3].key" is "settings[].key".
func rowOf(pos string) string { return listIndex.ReplaceAllString(pos, "[]") }

// mapStrings is a copy of the JSON value v with every string in it replaced by fn's answer; pos is the string's
// place, such as "settings[0].key".
func mapStrings(v any, pos string, fn func(pos, s string) string) any {
	switch x := v.(type) {
	case string:
		return fn(pos, x)
	case []any:
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = mapStrings(item, fmt.Sprintf("%s[%d]", pos, i), fn)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, item := range x {
			out[k] = mapStrings(item, strings.TrimPrefix(pos+"."+k, "."), fn)
		}
		return out
	}
	return v
}

// stringsOf is every string in v by its position.
func stringsOf(v any) map[string]string {
	out := map[string]string{}
	mapStrings(v, "", func(pos, s string) string {
		out[pos] = s
		return s
	})
	return out
}

// typeStrings adds to rows every position of t, by its json names, that can hold a string.
func typeStrings(t reflect.Type, pos string, rows map[string]bool) {
	switch t.Kind() {
	case reflect.String, reflect.Interface:
		rows[pos] = true
	case reflect.Pointer:
		typeStrings(t.Elem(), pos, rows)
	case reflect.Slice:
		typeStrings(t.Elem(), pos+"[]", rows)
	case reflect.Struct:
		for i := range t.NumField() {
			name, _, _ := strings.Cut(t.Field(i).Tag.Get("json"), ",")
			typeStrings(t.Field(i).Type, strings.TrimPrefix(pos+"."+name, "."), rows)
		}
	}
}

// rawControl reports whether s holds a control character or a bidirectional override.
func rawControl(s string) bool {
	return strings.ContainsFunc(s, func(r rune) bool {
		return unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r)
	})
}

// TestManifestStringsHaveARow checks the table's rows are the string positions of the full example manifest and those
// of the Manifest type: a new key is in neither until it has a row.
func TestManifestStringsHaveARow(t *testing.T) {
	t.Parallel()
	rows := slices.Sorted(maps.Keys(manifestStrings))
	example, defaults := map[string]bool{}, 0
	for pos := range stringsOf(baseManifest()) {
		example[rowOf(pos)] = true
		if rowOf(pos) == "settings[].default" {
			defaults++
		}
	}
	if got := slices.Sorted(maps.Keys(example)); !slices.Equal(got, rows) {
		t.Errorf("the example manifest's string positions\n%q\nwant the table's rows\n%q", got, rows)
	}
	if defaults != 3 {
		t.Errorf("the example has %d string defaults, want 3: a string, a secret and a choice setting's", defaults)
	}
	typed := map[string]bool{}
	typeStrings(reflect.TypeFor[plugins.Manifest](), "", typed)
	if got := slices.Sorted(maps.Keys(typed)); !slices.Equal(got, rows) {
		t.Errorf("the Manifest type's string positions\n%q\nwant the table's rows\n%q", got, rows)
	}
}

// TestManifestStrings puts each hostile string at every string position of the full example manifest: an exact one is
// refused by a refusal that names the key and not the value, a text one is cleaned, an over-long one is refused
// either way, and no result, warning or error holds a raw control character.
func TestManifestStrings(t *testing.T) {
	t.Parallel()
	const mark = "ZQX" // in no manifest key and no message: an error that holds it printed the value
	positions := stringsOf(baseManifest())
	if len(positions) < len(manifestStrings) {
		t.Fatalf("the example has %d string positions, want at least one per row (%d)", len(positions), len(manifestStrings))
	}
	for _, h := range []struct {
		name, tail, cleaned string
		refused             string // the refusal of a text position; empty: it is cleaned
	}{
		{"escape sequence", "\x1b[31m" + mark, mark, ""},
		{"escape sequence at the end", "\x1b[31m", "", ""},
		{"C1 escape sequence", "\u009b31m" + mark, mark, ""},
		{"unterminated escape sequence", "\x1b]0;" + mark, "0;" + mark, ""},
		{"control character", "\r\x00\x07" + mark, mark, ""},
		{"bidi override", "\u202e" + mark, mark, ""},
		{"zero-width space", "\u200b" + mark, "\u200b" + mark, ""}, // a text may hold one: an emoji is joined with such a character
		{"over-long value", strings.Repeat(mark, 2000), "", "too long"},
	} {
		for pos, value := range positions {
			t.Run(h.name+"/"+pos, func(t *testing.T) {
				t.Parallel()
				rule, ok := manifestStrings[rowOf(pos)]
				if !ok {
					t.Fatalf("%s has no row in manifestStrings", pos)
				}
				doc := mapStrings(baseManifest(), "", func(at, s string) string {
					if at == pos {
						return s + h.tail
					}
					return s
				})
				wantErr := h.refused
				if wantErr == "" && rule == "exact" {
					wantErr = "contains a control character, escape sequence or invisible format character"
				}
				m, warnings, err := plugins.ParseManifest(manifestJSON(t, doc.(map[string]any)), "0.63.2")
				if wantErr != "" {
					if err == nil || !strings.HasPrefix(err.Error(), pos+": "+wantErr) {
						t.Fatalf("error %.200q, want %q", fmt.Sprint(err), pos+": "+wantErr)
					}
					if strings.Contains(err.Error(), mark) || strings.Contains(err.Error(), value) && !strings.Contains(pos+wantErr, value) || rawControl(err.Error()) {
						t.Errorf("error %.200q prints the value", err)
					}
					return
				}
				if err != nil || len(warnings) != 0 {
					t.Fatalf("ParseManifest: warnings %q, error %v", warnings, err)
				}
				b, err := json.Marshal(m)
				if err != nil {
					t.Fatal(err)
				}
				var parsed any
				if err := json.Unmarshal(b, &parsed); err != nil {
					t.Fatal(err)
				}
				got := stringsOf(parsed)
				if got[pos] != value+h.cleaned {
					t.Errorf("%s = %q, want %q", pos, got[pos], value+h.cleaned)
				}
				for at, s := range got {
					if rawControl(s) {
						t.Errorf("%s = %q holds a raw control character", at, s)
					}
				}
			})
		}
	}
}

// TestManifestKeyNames covers the names of unknown keys in every object of the manifest: shown cleaned, not shown when
// over-long, and refused when there are too many.
func TestManifestKeyNames(t *testing.T) {
	t.Parallel()
	for at, object := range map[string]func(map[string]any) map[string]any{
		"":            func(m map[string]any) map[string]any { return m },
		"run":         func(m map[string]any) map[string]any { return m["run"].(map[string]any) },
		"needs":       func(m map[string]any) map[string]any { return m["needs"].(map[string]any) },
		"settings[0]": func(m map[string]any) map[string]any { return settingAt(m, 0) },
		"settings[5].choices[0]": func(m map[string]any) map[string]any {
			return settingAt(m, 5)["choices"].([]any)[0].(map[string]any)
		},
	} {
		name := at
		if name == "" {
			name = "manifest"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			for key, want := range map[string]string{
				"bo\x1b[31mgus\u202e":   fmt.Sprintf("unknown key %q ignored", strings.TrimPrefix(at+".bogus", ".")),
				strings.Repeat("k", 65): name + ": unknown key with a name over 64 characters ignored",
			} {
				m := baseManifest()
				object(m)[key] = 1
				_, warnings, err := plugins.ParseManifest(manifestJSON(t, m), "0.63.2")
				if err != nil || len(warnings) != 1 || warnings[0] != want {
					t.Errorf("warnings %q, error %v; want the one warning %q", warnings, err, want)
				}
			}
			m := baseManifest()
			for i := range 65 {
				object(m)[fmt.Sprintf("k%d", i)] = 1
			}
			_, _, err := plugins.ParseManifest(manifestJSON(t, m), "0.63.2")
			if err == nil || !strings.HasPrefix(err.Error(), name+": too many keys") {
				t.Errorf("65 unknown keys: error %v, want %q", err, name+": too many keys")
			}
		})
	}
}
