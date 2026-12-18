package plugins

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"obor/internal/config"
	"obor/internal/project"
)

// ParseSettings decodes a settings.json's bytes against m: a JSON object whose keys are m's setting keys, with
// values of their declared types (a secret becomes a Secret). A missing key is allowed (ApplyDefaults supplies its
// default, MissingRequired reports it when required); an unknown key, a wrong type, a number out of min/max or a
// value not among a choice's choices is an error.
func ParseSettings(m Manifest, data []byte) (Values, error) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || trimmed[0] != '{' || !json.Valid(trimmed) {
		return nil, errors.New("settings must be a JSON object")
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &raw); err != nil || raw == nil {
		return nil, errors.New("settings must be a JSON object")
	}
	decl := settingsByKey(m)
	out := Values{}
	keys := make([]string, 0, len(raw))
	for k := range raw {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, key := range keys {
		s, ok := decl[key]
		if !ok {
			return nil, fmt.Errorf("unknown setting %q", key)
		}
		v, err := ParseValue(s, raw[key])
		if err != nil {
			return nil, fmt.Errorf("setting %q: %v", key, err)
		}
		out[key] = v
	}
	return out, nil
}

// ReadSettings reads ~/.obor/plugins/<m.Name>/settings.json and parses it against m: a missing file is empty
// Values and AbsentRev. The returned rev is config.Rev of the very bytes parsed.
func ReadSettings(env project.Env, m Manifest) (Values, string, error) {
	path, err := SettingsPath(env, m.Name)
	if err != nil {
		return nil, "", err
	}
	b, err := os.ReadFile(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return Values{}, AbsentRev, nil
	case err != nil:
		return nil, "", fmt.Errorf("obor: cannot read %s: %v", path, err)
	}
	rev := config.Rev(b)
	v, err := ParseSettings(m, b)
	if err != nil {
		return nil, rev, fmt.Errorf("obor: %s: %v", path, err)
	}
	return v, rev, nil
}

// Stored is a plugin's settings.json read value by value, so that one its manifest does not accept hides no other.
type Stored struct {
	Values  Values                     // the values the manifest accepts
	Refused map[string]json.RawMessage // the manifest's settings whose stored value it does not accept
	Unknown []string                   // the stored keys the manifest does not have, sorted
	Rev     string                     // the file's revision, AbsentRev for no file
}

// ReadStored reads ~/.obor/plugins/<m.Name>/settings.json against m. Only a file that cannot be read or is no JSON
// object is an error.
func ReadStored(env project.Env, m Manifest) (Stored, error) {
	path, err := SettingsPath(env, m.Name)
	if err != nil {
		return Stored{}, err
	}
	raw, rev, err := readRaw(path)
	if err != nil {
		return Stored{}, err
	}
	st := Stored{Values: Values{}, Refused: map[string]json.RawMessage{}, Rev: rev}
	decl := settingsByKey(m)
	for _, key := range sortedKeys(raw) {
		s, ok := decl[key]
		if !ok {
			st.Unknown = append(st.Unknown, key)
		} else if v, err := ParseValue(s, raw[key]); err != nil {
			st.Refused[key] = raw[key]
		} else {
			st.Values[key] = v
		}
	}
	return st, nil
}

// readRaw is the settings file at path as its keys and raw values, and its revision: none and AbsentRev for no file.
func readRaw(path string) (map[string]json.RawMessage, string, error) {
	b, err := os.ReadFile(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return nil, AbsentRev, nil
	case err != nil:
		return nil, "", fmt.Errorf("obor: cannot read %s: %v", path, err)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(b, &raw); err != nil || raw == nil {
		return nil, "", fmt.Errorf("obor: %s: settings must be a JSON object", path)
	}
	return raw, config.Rev(b), nil
}

// DropStaleSettings takes out of name's settings.json every value that m does not accept: a setting it does not have, or
// a value of another type or range. One such value keeps the whole file from being read. It returns the keys it dropped.
func DropStaleSettings(env project.Env, m Manifest) ([]string, error) {
	st, err := ReadStored(env, m)
	if err != nil {
		return nil, err
	}
	dropped := append(sortedKeys(st.Refused), st.Unknown...)
	if len(dropped) == 0 {
		return nil, nil
	}
	sort.Strings(dropped)
	_, err = SaveSettings(env, m, st.Rev, st.Values)
	return dropped, err
}

// SaveSettings writes values, exactly as given, to ~/.obor/plugins/<m.Name>/settings.json under a bounded lock,
// checking base against the file's fresh revision (ErrConflict) and validating values against m (ErrInvalid).
// ApplyDefaults is the caller's step when the manifest's defaults belong in the file. The file is 0600 in a 0700
// directory, temp and rename, and a final symlink is refused. It returns the new file's revision.
func SaveSettings(env project.Env, m Manifest, base string, values Values) (string, error) {
	path, err := SettingsPath(env, m.Name)
	if err != nil {
		return "", err
	}
	if err := ensurePrivateDir(filepath.Dir(path)); err != nil {
		return "", fmt.Errorf("obor: cannot prepare %s: %v", filepath.Dir(path), err)
	}
	lock, err := lockFile(path)
	if err != nil {
		return "", err
	}
	defer lock.Unlock()
	if err := checkBase(path, base); err != nil {
		return "", err
	}
	if err := ValidateSettings(m, values); err != nil {
		return "", fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	out, err := encodeSettingsFile(values)
	if err != nil {
		return "", fmt.Errorf("obor: cannot encode the settings: %v", err)
	}
	if err := refuseSymlink(path); err != nil {
		return "", err
	}
	if err := writePrivate(path, out); err != nil {
		return "", fmt.Errorf("obor: cannot write %s: %v", path, err)
	}
	return config.Rev(out), nil
}

// ApplyDefaults returns values with every missing setting that declares a default filled in.
func ApplyDefaults(m Manifest, values Values) Values {
	out := make(Values, len(values))
	for k, v := range values {
		out[k] = v
	}
	for _, s := range m.Settings {
		if _, ok := out[s.Key]; ok || s.Default == nil {
			continue
		}
		out[s.Key] = s.Default
	}
	return out
}

// MissingRequired is the keys of m's required settings that a start would find empty, in manifest order: the setting's
// value, or its default when it has no value, is absent, an empty string or a secret that is not set.
func MissingRequired(m Manifest, values Values) []string {
	var missing []string
	for _, s := range m.Settings {
		v, ok := values[s.Key]
		if !ok {
			v = s.Default
		}
		if s.Required && emptyValue(v) {
			missing = append(missing, s.Key)
		}
	}
	return missing
}

// emptyValue reports whether v is no value, an empty string or a secret that is not set.
func emptyValue(v any) bool {
	switch x := v.(type) {
	case nil:
		return true
	case string:
		return x == ""
	case Secret:
		return !x.Set()
	}
	return false
}

// ValidateSettings checks values against m: every key is m's, every value has its setting's type, a number is in
// min..max and a choice is one of the choices. It does not require the required settings to be present.
func ValidateSettings(m Manifest, values Values) error {
	decl := settingsByKey(m)
	keys := make([]string, 0, len(values))
	for k := range values {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, key := range keys {
		s, ok := decl[key]
		if !ok {
			return fmt.Errorf("unknown setting %q", key)
		}
		if err := checkValue(s, values[key]); err != nil {
			return fmt.Errorf("setting %q: %v", key, err)
		}
	}
	return nil
}

// CheckSettings is ValidateSettings plus its required settings present (MissingRequired empty).
func CheckSettings(m Manifest, values Values) error {
	if err := ValidateSettings(m, values); err != nil {
		return err
	}
	if missing := MissingRequired(m, values); len(missing) > 0 {
		return fmt.Errorf("%w: missing required settings: %s", ErrInvalid, strings.Join(missing, ", "))
	}
	return nil
}

// ParseValue decodes one raw JSON setting value according to s. Its error never holds the value.
func ParseValue(s Setting, raw json.RawMessage) (any, error) {
	switch s.Type {
	case TypeString:
		return parseString(raw, "value")
	case TypeSecret:
		if isNull(raw) {
			return nil, errors.New("expected a secret string")
		}
		var str string
		if err := json.Unmarshal(raw, &str); err != nil {
			return nil, errors.New("expected a secret string")
		}
		return NewSecret(str), nil
	case TypeNumber:
		f, err := parseNumber(raw, "value")
		if err != nil {
			return nil, err
		}
		if err := checkNumber(s, f); err != nil {
			return nil, err
		}
		return f, nil
	case TypeBoolean:
		return parseBool(raw, "value")
	case TypeChoice:
		str, err := parseString(raw, "value")
		if err != nil {
			return nil, err
		}
		if !choiceOK(s, str) {
			return nil, errors.New("not one of the choices")
		}
		return str, nil
	}
	return nil, fmt.Errorf("unknown setting type %q", s.Type)
}

// checkValue checks one typed value against s.
func checkValue(s Setting, v any) error {
	switch s.Type {
	case TypeString:
		if _, ok := v.(string); !ok {
			return errors.New("expected a string")
		}
	case TypeSecret:
		if _, ok := v.(Secret); !ok {
			return errors.New("expected a secret value")
		}
	case TypeBoolean:
		if _, ok := v.(bool); !ok {
			return errors.New("expected a boolean")
		}
	case TypeNumber:
		f, ok := numberValue(v)
		if !ok {
			return errors.New("expected a number")
		}
		return checkNumber(s, f)
	case TypeChoice:
		str, ok := v.(string)
		if !ok {
			return errors.New("expected a choice string")
		}
		if !choiceOK(s, str) {
			return errors.New("not one of the choices")
		}
	default:
		return fmt.Errorf("unknown setting type %q", s.Type)
	}
	return nil
}

// numberValue is v as a finite number.
func numberValue(v any) (float64, bool) {
	var f float64
	switch x := v.(type) {
	case float64:
		f = x
	case float32:
		f = float64(x)
	case int:
		f = float64(x)
	case int64:
		f = float64(x)
	default:
		return 0, false
	}
	return f, !math.IsNaN(f) && !math.IsInf(f, 0)
}

// encodeSettingsFile is values as the plain JSON object a plugin reads: secrets revealed, keys sorted.
func encodeSettingsFile(values Values) ([]byte, error) {
	out := make(map[string]any, len(values))
	for key, v := range values {
		switch x := v.(type) {
		case Secret:
			out[key] = x.Reveal()
		case string, bool, float64, float32, int, int64:
			out[key] = x
		default:
			return nil, fmt.Errorf("setting %q: unsupported value type %T", key, v)
		}
	}
	return marshalDoc(out)
}

// settingsByKey is m's settings by key.
func settingsByKey(m Manifest) map[string]Setting {
	out := make(map[string]Setting, len(m.Settings))
	for _, s := range m.Settings {
		out[s.Key] = s
	}
	return out
}
