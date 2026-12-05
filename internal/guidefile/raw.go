package guidefile

import (
	"encoding/json"
	"math"
	"strconv"
)

// The raw file, decoded the way BookOrbit's reader looks at it: an item of the wrong shape makes no
// sense and is left out, while a list that is not a list fails the whole file. Custom types are
// handed slices of the input, so nothing is copied on the way down.

// optString is a string, or not one.
type optString struct {
	v  string
	ok bool
}

func (s *optString) UnmarshalJSON(b []byte) error {
	*s = optString{}
	if len(b) > 0 && b[0] == '"' {
		s.ok = json.Unmarshal(b, &s.v) == nil
	}
	return nil
}

const maxSafeInteger = 1<<53 - 1

// optInt is a whole number as JavaScript's Number.isInteger sees one, so 3.0 and 3e2 count.
type optInt struct {
	v  int64
	ok bool
}

func (n *optInt) UnmarshalJSON(b []byte) error {
	*n = optInt{}
	if len(b) == 0 || (b[0] != '-' && (b[0] < '0' || b[0] > '9')) {
		return nil
	}
	if v, err := strconv.ParseInt(string(b), 10, 64); err == nil {
		n.v, n.ok = v, v >= -maxSafeInteger && v <= maxSafeInteger
		return nil
	}
	f, err := strconv.ParseFloat(string(b), 64)
	if err != nil || math.IsInf(f, 0) || f != math.Trunc(f) || math.Abs(f) > maxSafeInteger {
		return nil
	}
	n.v, n.ok = int64(f), true
	return nil
}

func (n optInt) in(min, max int64) bool {
	return n.ok && n.v >= min && n.v <= max
}

// optNumber is any JSON number.
type optNumber struct {
	v  float64
	ok bool
}

func (n *optNumber) UnmarshalJSON(b []byte) error {
	*n = optNumber{}
	if len(b) == 0 || (b[0] != '-' && (b[0] < '0' || b[0] > '9')) {
		return nil
	}
	if f, err := strconv.ParseFloat(string(b), 64); err == nil && !math.IsInf(f, 0) {
		n.v, n.ok = f, true
	}
	return nil
}

// obj is an object, or something else that makes no sense where an object is expected.
type obj[T any] struct {
	v  T
	ok bool
}

func (o *obj[T]) UnmarshalJSON(b []byte) error {
	*o = obj[T]{}
	if len(b) == 0 || b[0] != '{' {
		return nil
	}
	o.ok = true
	return json.Unmarshal(b, &o.v)
}

// list is a list, or absent or something else, which the reader treats as a damaged file.
type list[T any] struct {
	items   []T
	ok      bool
	present bool
}

func (l *list[T]) UnmarshalJSON(b []byte) error {
	*l = list[T]{present: true}
	if len(b) == 0 || b[0] != '[' {
		return nil
	}
	l.ok = true
	return json.Unmarshal(b, &l.items)
}

type rawFile struct {
	Format     optString     `json:"format"`
	Version    optInt        `json:"version"`
	MinReader  optInt        `json:"minReader"`
	ExportedOn optString     `json:"exportedOn"`
	App        obj[rawApp]   `json:"app"`
	Book       obj[rawBook]  `json:"book"`
	Guide      obj[rawGuide] `json:"guide"`
	Text       obj[rawText]  `json:"text"`
}

type rawApp struct {
	Name    optString `json:"name"`
	Version optString `json:"version"`
}

type rawBook struct {
	Title    optString       `json:"title"`
	Authors  list[optString] `json:"authors"`
	ISBNs    list[optString] `json:"isbns"`
	Series   obj[rawSeries]  `json:"series"`
	Language optString       `json:"language"`
	Words    optInt          `json:"words"`
	Letters  optInt          `json:"letters"`
}

type rawSeries struct {
	Name  optString `json:"name"`
	Index optString `json:"index"`
}

type rawText struct {
	Fold     optInt                `json:"fold"`
	Sketch   optString             `json:"sketch"`
	Marks    optString             `json:"marks"`
	Spots    optString             `json:"spots"`
	Chapters list[obj[rawChapter]] `json:"chapters"`
}

type rawChapter struct {
	Title optString `json:"title"`
	From  optInt    `json:"from"`
	To    optInt    `json:"to"`
}

type rawModels struct {
	Fast    optString `json:"fast"`
	Careful optString `json:"careful"`
}

type rawGuide struct {
	Pipeline  optString            `json:"pipeline"`
	BuiltOn   optString            `json:"builtOn"`
	Models    obj[rawModels]       `json:"models"`
	Coverage  optNumber            `json:"coverage"`
	Entities  list[obj[rawEntity]] `json:"entities"`
	Ties      list[obj[rawTie]]    `json:"ties"`
	Summaries list[obj[rawLine]]   `json:"summaries"`
}

type rawName struct {
	Text optString `json:"text"`
	At   optInt    `json:"at"`
}

type rawLine struct {
	Through optInt    `json:"through"`
	Text    optString `json:"text"`
}

// rawEntry is what an entity and its joins have in common.
type rawEntry struct {
	Key      optString          `json:"key"`
	Name     optString          `json:"name"`
	Names    list[obj[rawName]] `json:"names"`
	Lines    list[obj[rawLine]] `json:"lines"`
	Profiles list[obj[rawLine]] `json:"profiles"`
}

type rawEntity struct {
	rawEntry
	Kind  optString          `json:"kind"`
	Joins list[obj[rawJoin]] `json:"joins"`
}

// rawJoin has no joins of its own, so a file cannot nest them.
type rawJoin struct {
	rawEntry
	At optInt `json:"at"`
}

type rawTie struct {
	Key    optString    `json:"key"`
	A      optString    `json:"a"`
	Type   optString    `json:"type"`
	B      optString    `json:"b"`
	Label  optString    `json:"label"`
	Quotes list[optInt] `json:"quotes"`
	Count  optInt       `json:"count"`
}
