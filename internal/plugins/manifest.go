// Package plugins holds the machine-wide plugin files and their rules: the manifest obor-plugin.json, the list
// ~/.obor/plugins.json, the per-plugin state ~/.obor/plugins/state.json, the plugin's settings.json checked against
// its manifest, and the paths under project.StateHome. Supervisor runs the plugins: obor web starts it.
package plugins

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"obor/internal/project"
	"obor/internal/version"
)

// APIVersion is the plugin API this obor speaks.
const APIVersion = 1

// ManifestFile is a plugin's manifest name in its root directory.
const ManifestFile = "obor-plugin.json"

// The manifest's bounds: a manifest is hostile input, so every size and count is capped.
const (
	maxManifestBytes   = 64 << 10
	maxNameLen         = 64
	maxVersionLen      = 64
	maxDescriptionLen  = 512
	maxSettingTitleLen = 200
	maxSettingDescLen  = 1000
	maxSettingKeyLen   = 64
	maxDefaultLen      = 1024
	maxArgs            = 64
	maxArgLen          = 1024
	maxNeedItems       = 64
	maxNeedLen         = 256
	maxSettings        = 64
	maxChoices         = 64
	maxChoiceLen       = 200
	maxPlatforms       = 8
	maxPlatformLen     = 32
	maxTypeLen         = 32
	maxKeys            = 64
	maxKeyNameLen      = 64
)

// SettingType is one of a setting's types: string, secret, number, boolean or choice.
type SettingType string

// A setting's types.
const (
	TypeString  SettingType = "string"
	TypeSecret  SettingType = "secret"
	TypeNumber  SettingType = "number"
	TypeBoolean SettingType = "boolean"
	TypeChoice  SettingType = "choice"
)

// Manifest is a parsed and validated obor-plugin.json. Every string in it was read by exact (a value obor compares,
// runs, stores or hands on: refused when Clean would change it) or by text (a description or a title: cleaned), so
// none holds a control character, an escape sequence or a bidirectional override.
type Manifest struct {
	API         int       `json:"api"`
	Name        string    `json:"name"`
	Version     string    `json:"version"`
	Description string    `json:"description"`
	MinObor     string    `json:"min_obor,omitempty"`
	Platforms   []string  `json:"platforms,omitempty"`
	Run         Run       `json:"run"`
	Needs       Needs     `json:"needs,omitzero"`
	Settings    []Setting `json:"settings,omitempty"`
}

// Run is the background process the plugin asks for: an argv, no shell.
type Run struct {
	Command []string `json:"command"`
}

// CommandLine is the argv as one quoted line, every argument cleaned before quoting.
func (r Run) CommandLine() string {
	parts := make([]string, len(r.Command))
	for i, a := range r.Command {
		parts[i] = project.ShellQuote(Clean(a))
	}
	return strings.Join(parts, " ")
}

// Needs is what the author says the plugin uses: shown, not enforced.
type Needs struct {
	Programs []string `json:"programs,omitempty"`
	Network  []string `json:"network,omitempty"`
	Obor     []string `json:"obor,omitempty"`
}

// Setting is one value the owner gives the plugin.
type Setting struct {
	Key         string      `json:"key"`
	Title       string      `json:"title"`
	Type        SettingType `json:"type"`
	Description string      `json:"description,omitempty"`
	Required    bool        `json:"required,omitempty"`
	Default     any         `json:"default,omitempty"`
	Min         *float64    `json:"min,omitempty"`
	Max         *float64    `json:"max,omitempty"`
	Choices     []Choice    `json:"choices,omitempty"`
}

// Choice is one value of a choice setting.
type Choice struct {
	Value string `json:"value"`
	Title string `json:"title"`
}

// apiError is a manifest whose api this obor does not speak.
type apiError struct{ need int }

func (e apiError) Error() string {
	return fmt.Sprintf("api %d is not supported (this obor speaks api %d)", e.need, APIVersion)
}

// minOborError is a manifest whose min_obor is newer than this obor.
type minOborError struct{ need, have string }

func (e minOborError) Error() string {
	return fmt.Sprintf("min_obor %s is newer than this obor %s", e.need, e.have)
}

// otherNameError is a manifest that names another plugin than the list does.
type otherNameError struct{ manifest, list string }

func (e otherNameError) Error() string { return OtherNameReason(e.manifest, e.list) }

// ManifestPath is the manifest file in a plugin's root directory.
func ManifestPath(root string) string { return filepath.Join(root, ManifestFile) }

// LoadManifest reads and parses the manifest at path against oborVersion.
func LoadManifest(path, oborVersion string) (Manifest, []string, error) {
	f, err := os.Open(path)
	if err != nil {
		return Manifest{}, nil, fmt.Errorf("obor: cannot read %s: %v", path, err)
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxManifestBytes+1))
	if err != nil {
		return Manifest{}, nil, fmt.Errorf("obor: cannot read %s: %v", path, err)
	}
	if len(b) > maxManifestBytes {
		return Manifest{}, nil, fmt.Errorf("obor: %s: manifest is too large (limit %d bytes)", path, maxManifestBytes)
	}
	m, warnings, err := ParseManifest(b, oborVersion)
	if err != nil {
		return Manifest{}, nil, fmt.Errorf("obor: %s: %w", path, err)
	}
	return m, warnings, nil
}

// ParseManifest parses and validates obor-plugin.json's bytes against oborVersion (a release such as "0.63.2", or
// version.Version's "v0.63.2"; a dev build "v0.63.2-dev+<sha>" is compared as the next release it is on the way to,
// and an unparsable build label skips the min_obor comparison). Unknown keys are warnings,
// one line each, sorted; an unknown api or a too new min_obor is an error naming both numbers.
func ParseManifest(data []byte, oborVersion string) (Manifest, []string, error) {
	if len(data) > maxManifestBytes {
		return Manifest{}, nil, fmt.Errorf("manifest is too large (%d bytes, limit %d)", len(data), maxManifestBytes)
	}
	if !json.Valid(data) {
		return Manifest{}, nil, errors.New("manifest is not valid JSON")
	}
	top, err := decodeObject(data, "manifest")
	if err != nil {
		return Manifest{}, nil, err
	}
	var m Manifest
	var warnings []string

	// api and min_obor are checked first, before the count of keys too, so a newer manifest whose shape changed
	// is refused with the numbers it names, not a shape error.
	apiRaw, ok := top["api"]
	if !ok {
		return Manifest{}, nil, errors.New("api is required")
	}
	n, err := parseNumber(apiRaw, "api")
	if err != nil {
		return Manifest{}, nil, err
	}
	if n != math.Trunc(n) || n < math.MinInt32 || n > math.MaxInt32 {
		return Manifest{}, nil, errors.New("api: expected a whole number")
	}
	m.API = int(n)
	if m.API != APIVersion {
		return Manifest{}, nil, apiError{need: m.API}
	}
	if raw, ok := top["min_obor"]; ok && !isNull(raw) {
		s, err := exact(raw, "min_obor", maxVersionLen)
		if err != nil {
			return Manifest{}, nil, err
		}
		if _, ok := version.Older(s, s); !ok {
			return Manifest{}, nil, errors.New("min_obor: not a dotted version")
		}
		m.MinObor = s
		if oborVersion != "" {
			have := strings.TrimPrefix(oborVersion, "v")
			if next, dev := version.NextRelease(have); dev {
				have = next
			}
			if older, ok := version.Older(have, m.MinObor); ok && older {
				return Manifest{}, nil, minOborError{need: m.MinObor, have: oborVersion}
			}
		}
	}

	if err := checkKeyCount(top, "manifest"); err != nil {
		return Manifest{}, nil, err
	}
	var hasName, hasVersion, hasDescription, hasRun bool
	for _, key := range sortedKeys(top) {
		raw := top[key]
		switch key {
		case "api", "min_obor":
		case "name":
			s, err := exact(raw, "name", maxNameLen)
			if err != nil {
				return Manifest{}, nil, err
			}
			m.Name, hasName = s, true
		case "version":
			s, err := exact(raw, "version", maxVersionLen)
			if err != nil {
				return Manifest{}, nil, err
			}
			m.Version, hasVersion = s, true
		case "description":
			s, err := text(raw, "description", maxDescriptionLen)
			if err != nil {
				return Manifest{}, nil, err
			}
			m.Description, hasDescription = s, true
		case "platforms":
			if isNull(raw) {
				continue
			}
			p, err := parsePlatforms(raw)
			if err != nil {
				return Manifest{}, nil, err
			}
			m.Platforms = p
		case "run":
			r, err := parseRun(raw, &warnings)
			if err != nil {
				return Manifest{}, nil, err
			}
			m.Run, hasRun = r, true
		case "needs":
			if isNull(raw) {
				continue
			}
			n, err := parseNeeds(raw, &warnings)
			if err != nil {
				return Manifest{}, nil, err
			}
			m.Needs = n
		case "settings":
			if isNull(raw) {
				continue
			}
			ss, err := parseSettings(raw, &warnings)
			if err != nil {
				return Manifest{}, nil, err
			}
			m.Settings = ss
		default:
			warnings = append(warnings, unknownKey("", key))
		}
	}
	if !hasName {
		return Manifest{}, nil, errors.New("name is required")
	}
	if !ValidName(m.Name) {
		return Manifest{}, nil, fmt.Errorf("name is invalid: must match [a-z0-9][a-z0-9-]* with 1 to %d characters", maxNameLen)
	}
	if !hasVersion || m.Version == "" {
		return Manifest{}, nil, errors.New("version is required")
	}
	if !hasDescription || m.Description == "" {
		return Manifest{}, nil, errors.New("description is required")
	}
	if !hasRun {
		return Manifest{}, nil, errors.New("run is required")
	}
	sort.Strings(warnings)
	return m, warnings, nil
}

// ValidName reports whether name is a plugin name: 1 to 64 characters, each a-z, 0-9 or -, the first no -, so that a
// command does not take it for a flag.
func ValidName(name string) bool {
	if name == "" || len(name) > maxNameLen || name[0] == '-' {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
			return false
		}
	}
	return true
}

// Clean removes what a terminal or a page would act on instead of show: ANSI escape sequences, control characters
// (C0, DEL and C1) and bidirectional overrides. The manifest's two string readers, exact and text, are built on it.
func Clean(s string) string {
	var b strings.Builder
	rs := []rune(s)
	kept, _ := cleanRunes(rs)
	for _, i := range kept {
		b.WriteRune(rs[i])
	}
	return b.String()
}

// cleanRunes is the indexes of the runes of rs that Clean keeps, and the index where the first escape sequence
// begins that rs does not end: len(rs) for none.
func cleanRunes(rs []rune) (kept []int, open int) {
	open = len(rs)
	for i := 0; i < len(rs); i++ {
		r, from, ended := rs[i], i, true
		switch {
		case r == 0x1b:
			i, ended = skipEscape(rs, i)
		case r == 0x9b:
			var end int
			if end, ended = csiEnd(rs, i+1); ended {
				i = end
			}
		case r == 0x9d || r == 0x90 || r == 0x98 || r == 0x9e || r == 0x9f:
			var end int
			if end, ended = stringEnd(rs, i+1); ended {
				i = end
			}
		case unicode.IsControl(r), isBidi(r), r == '\u2028', r == '\u2029':
		default:
			kept = append(kept, i)
		}
		if !ended {
			open = min(open, from)
		}
	}
	return kept, open
}

// skipEscape skips the escape sequence that starts at rs[i] (an ESC) and returns its last index; ok false when rs does
// not end it. An unterminated CSI or string loses only its introducer, so the text after it stays visible.
func skipEscape(rs []rune, i int) (last int, ok bool) {
	if i+1 >= len(rs) {
		return i, false
	}
	var end int
	switch rs[i+1] {
	case '[':
		end, ok = csiEnd(rs, i+2)
	case ']', 'P', 'X', '^', '_':
		end, ok = stringEnd(rs, i+2)
	default:
		return i + 1, true
	}
	if !ok {
		return i + 1, false
	}
	return end, true
}

// csiEnd is the last index of the CSI sequence whose parameters start at start; ok false when the
// sequence has no final byte.
func csiEnd(rs []rune, start int) (int, bool) {
	for j := start; j < len(rs); j++ {
		if rs[j] >= 0x40 && rs[j] <= 0x7e {
			return j, true
		}
	}
	return 0, false
}

// stringEnd is the last index of the OSC, DCS, SOS, PM or APC string whose data starts at start,
// ending at BEL, ST (ESC \) or U+009C; ok false when the string has no terminator.
func stringEnd(rs []rune, start int) (int, bool) {
	for j := start; j < len(rs); j++ {
		switch rs[j] {
		case 0x07, 0x9c:
			return j, true
		case 0x1b:
			if j+1 < len(rs) && rs[j+1] == '\\' {
				return j + 1, true
			}
		}
	}
	return 0, false
}

// isBidi reports whether r is a bidirectional override or mark.
func isBidi(r rune) bool {
	switch r {
	case 0x061c, 0x200e, 0x200f, 0x202a, 0x202b, 0x202c, 0x202d, 0x202e,
		0x2066, 0x2067, 0x2068, 0x2069:
		return true
	}
	return false
}

// parseRun decodes the run object.
func parseRun(raw json.RawMessage, warnings *[]string) (Run, error) {
	top, err := parseObject(raw, "run")
	if err != nil {
		return Run{}, err
	}
	var r Run
	hasCommand := false
	for _, key := range sortedKeys(top) {
		v := top[key]
		switch key {
		case "command":
			args, err := exactList(v, "run.command", maxArgs, maxArgLen)
			if err != nil {
				return Run{}, err
			}
			if len(args) == 0 {
				return Run{}, errors.New("run.command: expected a non-empty argv")
			}
			r.Command, hasCommand = args, true
		default:
			*warnings = append(*warnings, unknownKey("run", key))
		}
	}
	if !hasCommand {
		return Run{}, errors.New("run.command: required")
	}
	return r, nil
}

// parseNeeds decodes the needs object.
func parseNeeds(raw json.RawMessage, warnings *[]string) (Needs, error) {
	top, err := parseObject(raw, "needs")
	if err != nil {
		return Needs{}, err
	}
	var n Needs
	for _, key := range sortedKeys(top) {
		var into *[]string
		switch key {
		case "programs":
			into = &n.Programs
		case "network":
			into = &n.Network
		case "obor":
			into = &n.Obor
		default:
			*warnings = append(*warnings, unknownKey("needs", key))
			continue
		}
		xs, err := exactList(top[key], "needs."+key, maxNeedItems, maxNeedLen)
		if err != nil {
			return Needs{}, err
		}
		*into = xs
	}
	return n, nil
}

// parsePlatforms decodes the platforms list.
func parsePlatforms(raw json.RawMessage) ([]string, error) {
	ps, err := exactList(raw, "platforms", maxPlatforms, maxPlatformLen)
	if err != nil {
		return nil, err
	}
	if len(ps) == 0 {
		return nil, errors.New("platforms: expected a non-empty list")
	}
	seen := map[string]bool{}
	for i, p := range ps {
		if p != "darwin" && p != "linux" {
			return nil, fmt.Errorf("platforms[%d]: not one of darwin, linux", i)
		}
		if seen[p] {
			return nil, fmt.Errorf("platforms[%d]: duplicate platform", i)
		}
		seen[p] = true
	}
	return ps, nil
}

// parseSettings decodes the settings list.
func parseSettings(raw json.RawMessage, warnings *[]string) ([]Setting, error) {
	var items []json.RawMessage
	if err := json.Unmarshal(raw, &items); err != nil || items == nil {
		return nil, errors.New("settings: expected a list")
	}
	if len(items) > maxSettings {
		return nil, fmt.Errorf("settings: too many settings (%d, limit %d)", len(items), maxSettings)
	}
	out := make([]Setting, 0, len(items))
	seen := map[string]bool{}
	for i, item := range items {
		s, err := parseSetting(item, fmt.Sprintf("settings[%d]", i), warnings)
		if err != nil {
			return nil, err
		}
		if seen[s.Key] {
			return nil, fmt.Errorf("settings[%d].key: duplicate key", i)
		}
		seen[s.Key] = true
		out = append(out, s)
	}
	return out, nil
}

// parseSetting decodes one setting object.
func parseSetting(raw json.RawMessage, at string, warnings *[]string) (Setting, error) {
	top, err := parseObject(raw, at)
	if err != nil {
		return Setting{}, err
	}
	var s Setting
	var hasKey, hasTitle, hasType, hasDefault, hasChoices bool
	var defRaw, choicesRaw json.RawMessage
	for _, key := range sortedKeys(top) {
		v := top[key]
		field := at + "." + key
		switch key {
		case "key":
			str, err := exact(v, field, maxSettingKeyLen)
			if err != nil {
				return Setting{}, err
			}
			s.Key, hasKey = str, true
		case "title":
			str, err := text(v, field, maxSettingTitleLen)
			if err != nil {
				return Setting{}, err
			}
			s.Title, hasTitle = str, true
		case "type":
			str, err := exact(v, field, maxTypeLen)
			if err != nil {
				return Setting{}, err
			}
			s.Type, hasType = SettingType(str), true
		case "description":
			str, err := text(v, field, maxSettingDescLen)
			if err != nil {
				return Setting{}, err
			}
			s.Description = str
		case "required":
			b, err := parseBool(v, field)
			if err != nil {
				return Setting{}, err
			}
			s.Required = b
		case "default":
			if !isNull(v) {
				defRaw, hasDefault = v, true
			}
		case "min":
			if isNull(v) {
				continue
			}
			f, err := parseNumber(v, field)
			if err != nil {
				return Setting{}, err
			}
			s.Min = &f
		case "max":
			if isNull(v) {
				continue
			}
			f, err := parseNumber(v, field)
			if err != nil {
				return Setting{}, err
			}
			s.Max = &f
		case "choices":
			if !isNull(v) {
				choicesRaw, hasChoices = v, true
			}
		default:
			*warnings = append(*warnings, unknownKey(at, key))
		}
	}
	if !hasKey {
		return Setting{}, fmt.Errorf("%s.key: required", at)
	}
	if !settingKeyOK(s.Key) {
		return Setting{}, fmt.Errorf("%s.key: expected a key matching [A-Za-z0-9_.-]+ with 1 to %d characters", at, maxSettingKeyLen)
	}
	if !hasTitle || s.Title == "" {
		return Setting{}, fmt.Errorf("%s.title: required", at)
	}
	if !hasType {
		return Setting{}, fmt.Errorf("%s.type: required", at)
	}
	switch s.Type {
	case TypeString, TypeSecret, TypeNumber, TypeBoolean, TypeChoice:
	default:
		return Setting{}, fmt.Errorf("%s.type: not one of string, secret, number, boolean, choice", at)
	}
	if hasChoices {
		if s.Type != TypeChoice {
			return Setting{}, fmt.Errorf("%s.choices: only a choice setting takes choices", at)
		}
		cs, err := parseChoices(choicesRaw, at+".choices", warnings)
		if err != nil {
			return Setting{}, err
		}
		s.Choices = cs
	}
	if s.Type == TypeChoice && len(s.Choices) == 0 {
		return Setting{}, fmt.Errorf("%s.choices: a choice setting requires choices", at)
	}
	if s.Min != nil && s.Type != TypeNumber {
		return Setting{}, fmt.Errorf("%s.min: only a number setting takes min", at)
	}
	if s.Max != nil && s.Type != TypeNumber {
		return Setting{}, fmt.Errorf("%s.max: only a number setting takes max", at)
	}
	if s.Min != nil && s.Max != nil && *s.Min > *s.Max {
		return Setting{}, fmt.Errorf("%s: min %v is greater than max %v", at, *s.Min, *s.Max)
	}
	if hasDefault {
		v, err := parseDefault(s, defRaw, at+".default")
		if err != nil {
			return Setting{}, err
		}
		s.Default = v
	}
	return s, nil
}

// parseChoices decodes a choice setting's choices.
func parseChoices(raw json.RawMessage, at string, warnings *[]string) ([]Choice, error) {
	var items []json.RawMessage
	if err := json.Unmarshal(raw, &items); err != nil || items == nil {
		return nil, fmt.Errorf("%s: expected a list", at)
	}
	if len(items) == 0 {
		return nil, fmt.Errorf("%s: expected a non-empty list", at)
	}
	if len(items) > maxChoices {
		return nil, fmt.Errorf("%s: too many choices (%d, limit %d)", at, len(items), maxChoices)
	}
	out := make([]Choice, 0, len(items))
	seen := map[string]bool{}
	for i, item := range items {
		iat := fmt.Sprintf("%s[%d]", at, i)
		top, err := parseObject(item, iat)
		if err != nil {
			return nil, err
		}
		var c Choice
		var hasValue, hasTitle bool
		for _, key := range sortedKeys(top) {
			v := top[key]
			switch key {
			case "value":
				str, err := exact(v, iat+".value", maxChoiceLen)
				if err != nil {
					return nil, err
				}
				c.Value, hasValue = str, true
			case "title":
				str, err := text(v, iat+".title", maxSettingTitleLen)
				if err != nil {
					return nil, err
				}
				c.Title, hasTitle = str, true
			default:
				*warnings = append(*warnings, unknownKey(iat, key))
			}
		}
		if !hasValue || c.Value == "" {
			return nil, fmt.Errorf("%s.value: required", iat)
		}
		if !hasTitle || c.Title == "" {
			return nil, fmt.Errorf("%s.title: required", iat)
		}
		if seen[c.Value] {
			return nil, fmt.Errorf("%s.value: duplicate value", iat)
		}
		seen[c.Value] = true
		out = append(out, c)
	}
	return out, nil
}

// parseDefault decodes a setting's default according to its type.
func parseDefault(s Setting, raw json.RawMessage, at string) (any, error) {
	switch s.Type {
	case TypeString, TypeSecret, TypeChoice:
		str, err := exact(raw, at, maxDefaultLen)
		if err != nil {
			return nil, err
		}
		if s.Type == TypeSecret {
			return NewSecret(str), nil
		}
		if s.Type == TypeChoice && !choiceOK(s, str) {
			return nil, fmt.Errorf("%s: not one of the choices", at)
		}
		return str, nil
	case TypeNumber:
		f, err := parseNumber(raw, at)
		if err != nil {
			return nil, err
		}
		if err := checkNumber(s, f); err != nil {
			return nil, fmt.Errorf("%s: %v", at, err)
		}
		return f, nil
	case TypeBoolean:
		return parseBool(raw, at)
	}
	return nil, fmt.Errorf("%s: unknown setting type", at)
}

// settingKeyOK reports whether key is a setting key matching [A-Za-z0-9_.-]+ in bounds.
func settingKeyOK(key string) bool {
	if key == "" || len(key) > maxSettingKeyLen {
		return false
	}
	for i := 0; i < len(key); i++ {
		c := key[i]
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-' || c == '.') {
			return false
		}
	}
	return true
}

// choiceOK reports whether value is one of s's choice values.
func choiceOK(s Setting, value string) bool {
	for _, c := range s.Choices {
		if c.Value == value {
			return true
		}
	}
	return false
}

// checkNumber checks n against s's number bounds.
func checkNumber(s Setting, n float64) error {
	if math.IsNaN(n) || math.IsInf(n, 0) {
		return errors.New("expected a finite number")
	}
	if s.Min != nil && n < *s.Min {
		return fmt.Errorf("below min %v", *s.Min)
	}
	if s.Max != nil && n > *s.Max {
		return fmt.Errorf("above max %v", *s.Max)
	}
	return nil
}

// parseObject decodes raw as a JSON object at at, bounded in its count of keys.
func parseObject(raw []byte, at string) (map[string]json.RawMessage, error) {
	m, err := decodeObject(raw, at)
	if err != nil {
		return nil, err
	}
	return m, checkKeyCount(m, at)
}

// decodeObject decodes raw as a JSON object at at, its count of keys unchecked.
func decodeObject(raw []byte, at string) (map[string]json.RawMessage, error) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil || m == nil {
		return nil, fmt.Errorf("%s: expected an object", at)
	}
	return m, nil
}

// checkKeyCount refuses an object at at with more than maxKeys keys.
func checkKeyCount(m map[string]json.RawMessage, at string) error {
	if len(m) > maxKeys {
		return fmt.Errorf("%s: too many keys (%d, limit %d)", at, len(m), maxKeys)
	}
	return nil
}

// exact reads a manifest string that obor compares, runs, stores or hands on unchanged: at most max characters, and
// refused when Clean would change it. The refusal names the key, never the value.
func exact(raw []byte, at string, max int) (string, error) {
	s, err := boundedString(raw, at, max)
	if err != nil {
		return "", err
	}
	if Clean(s) != s || strings.ContainsFunc(s, func(r rune) bool { return unicode.Is(unicode.Cf, r) }) {
		return "", fmt.Errorf("%s: contains a control character, escape sequence or invisible format character", at)
	}
	return s, nil
}

// text reads a manifest string that obor only shows: at most max characters, and cleaned here, so its raw form is
// kept nowhere.
func text(raw []byte, at string, max int) (string, error) {
	s, err := boundedString(raw, at, max)
	if err != nil {
		return "", err
	}
	return Clean(s), nil
}

// boundedString decodes raw as a string of at most max characters. Only exact and text call it: the manifest's
// other code never sees a string it returns.
func boundedString(raw []byte, at string, max int) (string, error) {
	s, err := parseString(raw, at)
	if err != nil {
		return "", err
	}
	if utf8.RuneCountInString(s) > max {
		return "", fmt.Errorf("%s: too long (limit %d characters)", at, max)
	}
	return s, nil
}

// exactList reads a list of non-empty exact strings at at, bounded in count and in each one's length.
func exactList(raw []byte, at string, maxCount, maxLen int) ([]string, error) {
	var items []json.RawMessage
	if err := json.Unmarshal(raw, &items); err != nil || items == nil {
		return nil, fmt.Errorf("%s: expected a list of strings", at)
	}
	if len(items) > maxCount {
		return nil, fmt.Errorf("%s: too many items (%d, limit %d)", at, len(items), maxCount)
	}
	out := make([]string, 0, len(items))
	for i, item := range items {
		iat := fmt.Sprintf("%s[%d]", at, i)
		s, err := exact(item, iat, maxLen)
		if err != nil {
			return nil, err
		}
		if s == "" {
			return nil, fmt.Errorf("%s: expected a non-empty string", iat)
		}
		out = append(out, s)
	}
	return out, nil
}

// parseString decodes raw as a string at at.
func parseString(raw []byte, at string) (string, error) {
	if isNull(raw) {
		return "", fmt.Errorf("%s: expected a string", at)
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return "", fmt.Errorf("%s: expected a string", at)
	}
	return s, nil
}

// parseBool decodes raw as a boolean at at.
func parseBool(raw []byte, at string) (bool, error) {
	if isNull(raw) {
		return false, fmt.Errorf("%s: expected a boolean", at)
	}
	var b bool
	if err := json.Unmarshal(raw, &b); err != nil {
		return false, fmt.Errorf("%s: expected a boolean", at)
	}
	return b, nil
}

// parseNumber decodes raw as a finite JSON number at at.
func parseNumber(raw []byte, at string) (float64, error) {
	if isNull(raw) {
		return 0, fmt.Errorf("%s: expected a number", at)
	}
	var f float64
	if err := json.Unmarshal(raw, &f); err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, fmt.Errorf("%s: expected a number", at)
	}
	return f, nil
}

// isNull reports whether raw is the JSON null value.
func isNull(raw []byte) bool { return string(bytes.TrimSpace(raw)) == "null" }

// sortedKeys is m's keys in order.
func sortedKeys(m map[string]json.RawMessage) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// unknownKey is the warning for a key obor does not know in the object at at ("" for the manifest itself). The key's
// name is shown cleaned; one over maxKeyNameLen characters is not shown.
func unknownKey(at, key string) string {
	if utf8.RuneCountInString(key) > maxKeyNameLen {
		if at == "" {
			at = "manifest"
		}
		return fmt.Sprintf("%s: unknown key with a name over %d characters ignored", at, maxKeyNameLen)
	}
	if at != "" {
		at += "."
	}
	return fmt.Sprintf("unknown key %q ignored", at+Clean(key))
}
