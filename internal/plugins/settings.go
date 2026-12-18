package plugins

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"

	"obor/internal/config"
	"obor/internal/project"
)

// settingsVersion is the version of settings.json.
const settingsVersion = 1

// settingsDoc is settings.json: each value by its key, a secret as storedSecret and any other as plain JSON. So a value
// the owner typed as a secret is known as one without the manifest.
type settingsDoc struct {
	Version int            `json:"version"`
	Values  map[string]any `json:"values"`
}

// storedSecret is a secret in settings.json.
type storedSecret struct {
	Secret string `json:"secret"`
}

// errOtherForm is a settings.json that is a JSON object, but not a settingsDoc of settingsVersion.
var errOtherForm = errors.New(SettingsFormReason())

// Stored is a plugin's settings.json read value by value, so that one its manifest does not accept hides no other.
type Stored struct {
	Values  Values                     // the values the manifest accepts
	Refused map[string]json.RawMessage // the manifest's settings whose stored value it does not accept
	Unknown []string                   // the stored keys the manifest does not have, sorted
	Rev     string                     // the file's revision, AbsentRev for no file
	// OtherForm is a file in a form this obor does not read. Nothing of it is in the fields above but Rev, so a save on
	// Rev replaces the whole file.
	OtherForm bool
}

// ReadStored reads ~/.obor/plugins/<m.Name>/settings.json against m. Only a file that cannot be read or is no JSON
// object is an error.
func ReadStored(env project.Env, m Manifest) (Stored, error) {
	path, err := SettingsPath(env, m.Name)
	if err != nil {
		return Stored{}, err
	}
	raw, rev, err := readValues(path)
	st := Stored{Values: Values{}, Refused: map[string]json.RawMessage{}, Rev: rev, OtherForm: errors.Is(err, errOtherForm)}
	if err != nil && !st.OtherForm {
		return Stored{}, err
	}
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

// readValues is the settings file at path as its keys and raw values, and its revision: none and AbsentRev for no file.
// Its error never holds a value; errOtherForm comes with the revision.
func readValues(path string) (map[string]json.RawMessage, string, error) {
	b, err := os.ReadFile(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return nil, AbsentRev, nil
	case err != nil:
		return nil, "", fmt.Errorf("obor: cannot read %s: %v", path, err)
	}
	var doc, values map[string]json.RawMessage
	if err := json.Unmarshal(b, &doc); err != nil || doc == nil {
		return nil, "", fmt.Errorf("obor: %s: settings must be a JSON object", path)
	}
	var version int
	if len(doc) != 2 || json.Unmarshal(doc["version"], &version) != nil || version != settingsVersion ||
		json.Unmarshal(doc["values"], &values) != nil || values == nil {
		return nil, config.Rev(b), errOtherForm
	}
	return values, config.Rev(b), nil
}

// DropStaleSettings takes out of name's settings.json every value that m does not accept: a setting it does not have, or
// a value of another type or range. One refused value keeps the plugin from starting. It returns the keys it dropped: none
// for a file in another form, which stays for the owner to enter again.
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
// checking base against the file's fresh revision (ErrConflict) and validating values against m (ErrInvalid). It holds
// the list's lock too and refuses a plugin that is not listed or is being removed, so no file outlives its plugin.
// ApplyDefaults is the caller's step when the manifest's defaults belong in the file. The file is 0600 in a 0700
// directory, temp and rename, and a final symlink is refused. It returns the new file's revision.
func SaveSettings(env project.Env, m Manifest, base string, values Values) (string, error) {
	path, err := SettingsPath(env, m.Name)
	if err != nil {
		return "", err
	}
	listPath, listLock, err := lockList(env)
	if err != nil {
		return "", err
	}
	defer listLock.Unlock()
	l, _, err := readListFile(listPath)
	if err != nil {
		return "", err
	}
	if _, err := l.Lookup(m.Name); err != nil {
		return "", fmt.Errorf("obor: %w", err)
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
	out, err := encodeStored(values)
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

// ParseValue decodes one value of settings.json according to s: {"secret": "<text>"} for a secret, and for nothing else.
// Its error never holds the value.
func ParseValue(s Setting, raw json.RawMessage) (any, error) {
	switch s.Type {
	case TypeString:
		return parseString(raw, "value")
	case TypeSecret:
		var o map[string]json.RawMessage
		var text *string
		if json.Unmarshal(raw, &o) != nil || len(o) != 1 || json.Unmarshal(o["secret"], &text) != nil || text == nil {
			return nil, errors.New(`expected a secret: {"secret": "<text>"}`)
		}
		return NewSecret(*text), nil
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

// encodeStored is values as settings.json holds them, keys sorted.
func encodeStored(values Values) ([]byte, error) {
	out, err := plainValues(values, func(text string) any { return storedSecret{text} })
	if err != nil {
		return nil, err
	}
	return marshalDoc(settingsDoc{Version: settingsVersion, Values: out})
}

// encodeEffective is values as the plain JSON object a plugin reads: secrets revealed, keys sorted.
func encodeEffective(values Values) ([]byte, error) {
	out, err := plainValues(values, func(text string) any { return text })
	if err != nil {
		return nil, err
	}
	return marshalDoc(out)
}

// plainValues is values for JSON, the text of each secret as secret answers it.
func plainValues(values Values, secret func(text string) any) (map[string]any, error) {
	out := make(map[string]any, len(values))
	for key, v := range values {
		switch x := v.(type) {
		case Secret:
			out[key] = secret(x.Reveal())
		case string, bool, float64, float32, int, int64:
			out[key] = x
		default:
			return nil, fmt.Errorf("setting %q: unsupported value type %T", key, v)
		}
	}
	return out, nil
}

// settingsByKey is m's settings by key.
func settingsByKey(m Manifest) map[string]Setting {
	out := make(map[string]Setting, len(m.Settings))
	for _, s := range m.Settings {
		out[s.Key] = s
	}
	return out
}
