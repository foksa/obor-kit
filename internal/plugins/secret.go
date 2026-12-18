package plugins

import (
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
)

// Secret is a setting of type secret. Its value never prints: every format verb and JSON for output write "set"
// or "not set", so a log line or an API answer cannot carry it by accident. Reveal is the one way to read it back. The value sits behind a pointer so even fmt's invalid-verb output cannot read it.
type Secret struct {
	label string
	value *string
}

// NewSecret wraps a secret value; an empty value is not set.
func NewSecret(v string) Secret {
	if v == "" {
		return Secret{label: "not set"}
	}
	return Secret{label: "set", value: &v}
}

// Set reports whether the secret has a value.
func (s Secret) Set() bool { return s.value != nil }

// Reveal returns the secret's value: for writing the settings files, and for taking it out of a plugin's output line.
func (s Secret) Reveal() string {
	if s.value == nil {
		return ""
	}
	return *s.value
}

// String is "set" or "not set".
func (s Secret) String() string {
	if s.value == nil {
		return "not set"
	}
	return "set"
}

// GoString is String as a quoted string, never the value.
func (s Secret) GoString() string { return strconv.Quote(s.String()) }

// Format writes "set" or "not set" for every format verb, so %v, %s, %q, %x and %#v cannot print the value.
func (s Secret) Format(f fmt.State, verb rune) {
	label := s.String()
	if verb == 'q' {
		label = strconv.Quote(label)
	}
	_, _ = io.WriteString(f, label)
}

// MarshalJSON writes "set" or "not set" as JSON.
func (s Secret) MarshalJSON() ([]byte, error) { return json.Marshal(s.String()) }

// MarshalText writes "set" or "not set" as text.
func (s Secret) MarshalText() ([]byte, error) { return []byte(s.String()), nil }

// Values is a plugin's settings, keyed by setting key. A value is a string (string and choice), a float64 (number),
// a bool (boolean) or a Secret (secret). It formats and marshals safely: a Secret never prints its value.
type Values map[string]any

// String is the values with every secret shown as "set" or "not set".
func (v Values) String() string {
	keys := make([]string, 0, len(v))
	for k := range v {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k+"="+valueText(v[k]))
	}
	return "map[" + strings.Join(parts, " ") + "]"
}

// GoString is String as a quoted string, never a secret value.
func (v Values) GoString() string { return strconv.Quote(v.String()) }

// Format writes the safe form for every format verb.
func (v Values) Format(f fmt.State, verb rune) {
	label := v.String()
	if verb == 'q' {
		label = strconv.Quote(label)
	}
	_, _ = io.WriteString(f, label)
}

// valueText is one value's safe text, never a secret's value.
func valueText(v any) string {
	switch x := v.(type) {
	case Secret:
		return x.String()
	case string:
		return x
	default:
		return fmt.Sprintf("%v", x)
	}
}
