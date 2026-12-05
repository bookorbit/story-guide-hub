package guidefile

import (
	"bytes"
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// Fixes follow BookOrbit's file-reader rules. They are checked, counted and discarded.
const (
	maxFixes    = 2_000
	maxFixNames = 50
	maxFixText  = 200
	maxFixBytes = 4_096
)

var (
	fixIDPattern  = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	tieKeyPattern = regexp.MustCompile(`^[^|]+\|[a-z][a-z_]*\|[^|]+$`)
	fixTabs       = []string{"person", "place", "term"}
	entityKinds   = []string{"character", "place", "group", "event", "object", "idea"}
	tieTypes      = []string{
		"parent_of", "grandparent_of", "aunt_or_uncle_of", "sibling_of", "spouse_of", "betrothed_to",
		"cousin_of", "relative_of", "loves", "bonded_to", "friend_of", "enemy_of", "rival_of", "teaches",
		"works_for", "studies_at", "member_of", "owns", "lives_at",
	}
)

type rawFix struct {
	ID     optString       `json:"id"`
	Kind   optString       `json:"kind"`
	Target obj[fixTarget]  `json:"target"`
	Data   obj[fixFields]  `json:"data"`
	From   json.RawMessage `json:"from"`
}

type fixTarget struct {
	Key   optString       `json:"key"`
	Names list[optString] `json:"names"`
}

type fixFields map[string]json.RawMessage

func (g *Guide) checkFixes(raw json.RawMessage, reader *bodyReader) error {
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return nil
	}
	var fixes list[obj[rawFix]]
	if err := json.Unmarshal(raw, &fixes); err != nil {
		return fail(Damaged, "fixes cannot be read")
	}
	if err := tooMany(fixes, "fixes", maxFixes); err != nil {
		return err
	}
	seen := make(map[string]bool, len(fixes.items))
	for _, item := range fixes.items {
		fix := item.v
		id := strings.ToLower(fix.ID.v)
		ok := item.ok && fix.ID.ok && fixIDPattern.MatchString(id) && !seen[id] && reader.validFix(fix)
		if !ok {
			return fail(Damaged, "a fix makes no sense")
		}
		seen[id] = true
	}
	g.FixesRemoved = len(fixes.items)
	return nil
}

func (r *bodyReader) validFix(fix rawFix) bool {
	target := fix.Target.v
	key, ok := cleanProse(target.Key, maxKeyLength)
	if !fix.Target.ok || !ok || key != target.Key.v || !target.Names.ok || len(target.Names.items) > maxFixNames || !fix.Data.ok {
		return false
	}
	for _, name := range target.Names.items {
		if _, ok := cleanProse(name, maxNameLength); !ok {
			return false
		}
	}
	hasFrom := !bytes.Equal(fix.From, []byte("null"))
	if hasFrom && !r.validFixPlace(fix.From) {
		return false
	}
	d := fix.Data.v
	checked := map[string]any{}
	switch fix.Kind.v {
	case "rename", "split":
		if !fixText(d, checked, "name") {
			return false
		}
	case "kind", "guide-kind":
		kinds := fixTabs
		if fix.Kind.v == "guide-kind" {
			kinds = entityKinds
		}
		var kind string
		if json.Unmarshal(d["kind"], &kind) != nil || !slices.Contains(kinds, kind) {
			return false
		}
		checked["kind"] = kind
	case "merge":
		into, ok := d.target("into")
		if !ok {
			return false
		}
		checked["into"] = into
	case "hide":
	case "line", "line-hide":
		if fix.Kind.v == "line" && !fixText(d, checked, "text") {
			return false
		}
		if through, exists := d["through"]; exists {
			if !r.validFixSpot(through) {
				return false
			}
			// BookOrbit substitutes an end anchor before checking stored data size.
			checked["through"] = map[string]any{"s": 0, "end": true}
		} else if fix.Kind.v == "line-hide" || !hasFrom {
			return false
		}
	case "tie-hide", "tie-type", "tie-add":
		if !checkFixTie(fix.Kind.v, key, d, checked) {
			return false
		}
	default:
		return false
	}
	var encoded bytes.Buffer
	encoder := json.NewEncoder(&encoded)
	encoder.SetEscapeHTML(false)
	return encoder.Encode(checked) == nil && encoded.Len()-1 <= maxFixBytes
}

func (r *bodyReader) validFixPlace(raw json.RawMessage) bool {
	var value optString
	if json.Unmarshal(raw, &value) == nil && value.ok {
		return value.v == "start" || value.v == "end"
	}
	return r.validFixSpot(raw)
}

func (r *bodyReader) validFixSpot(raw json.RawMessage) bool {
	var spot optInt
	return json.Unmarshal(raw, &spot) == nil && spot.in(0, int64(r.spots)-1)
}

func fixText(data fixFields, checked map[string]any, field string) bool {
	var value optString
	if json.Unmarshal(data[field], &value) != nil {
		return false
	}
	text, ok := cleanProse(value, maxFixText)
	checked[field] = text
	return ok
}

func (d fixFields) target(field string) (map[string]any, bool) {
	var target obj[map[string]json.RawMessage]
	if json.Unmarshal(d[field], &target) != nil || !target.ok {
		return nil, false
	}
	key, ok := fixString(target.v["key"], maxKeyLength)
	if !ok {
		return nil, false
	}
	names, ok := fixNames(target.v["names"])
	return map[string]any{"key": key, "names": names}, ok
}

func fixNames(raw json.RawMessage) ([]string, bool) {
	var values list[json.RawMessage]
	if json.Unmarshal(raw, &values) != nil || !values.ok || len(values.items) > maxFixNames {
		return nil, false
	}
	names := make([]string, 0, len(values.items))
	for _, value := range values.items {
		name, ok := fixString(value, maxNameLength)
		if !ok {
			return nil, false
		}
		names = append(names, name)
	}
	return names, true
}

func fixString(raw json.RawMessage, max int) (string, bool) {
	var s optString
	if json.Unmarshal(raw, &s) != nil || !s.ok || s.v == "" || utf16Length(s.v) > max || strings.ContainsRune(s.v, 0) {
		return "", false
	}
	// The legacy decoder replaces invalid surrogates. A JSON string containing a genuine
	// replacement character can still be stored by BookOrbit.
	if strings.ContainsRune(s.v, utf8.RuneError) && !validFixStringEncoding(raw) {
		return "", false
	}
	return s.v, true
}

// Reject unpaired surrogates in strings which BookOrbit stores without cleaning.
func validFixStringEncoding(raw []byte) bool {
	if !utf8.Valid(raw) {
		return false
	}
	for i := 1; i+1 < len(raw); i++ {
		if raw[i] != '\\' {
			continue
		}
		i++
		if raw[i] != 'u' {
			continue
		}
		code := strings.ToLower(string(raw[i+1 : i+5]))
		i += 4
		if code >= "dc00" && code <= "dfff" {
			return false
		}
		if code < "d800" || code > "dbff" {
			continue
		}
		if i+6 >= len(raw) || raw[i+1] != '\\' || raw[i+2] != 'u' {
			return false
		}
		low := strings.ToLower(string(raw[i+3 : i+7]))
		if low < "dc00" || low > "dfff" {
			return false
		}
		i += 6
	}
	return true
}

func checkFixTie(kind, key string, d fixFields, checked map[string]any) bool {
	if kind != "tie-hide" {
		var tie string
		if json.Unmarshal(d["type"], &tie) != nil || !slices.Contains(tieTypes, tie) {
			return false
		}
		checked["type"] = tie
	}
	if kind == "tie-add" {
		target, ok := d.target("b")
		checked["b"] = target
		return ok
	}
	if !tieKeyPattern.MatchString(key) {
		return false
	}
	for _, side := range []string{"a", "b"} {
		if raw, exists := d[side]; exists {
			names, ok := fixNames(raw)
			if !ok {
				return false
			}
			checked[side] = names
		}
	}
	return true
}
