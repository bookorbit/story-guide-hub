package guidefile

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strings"
)

// Reason says why a file cannot be used. The first five are BookOrbit's own.
type Reason string

const (
	NotAGuide    Reason = "not-a-guide"
	Damaged      Reason = "damaged"
	TooLarge     Reason = "too-large"
	NewerVersion Reason = "newer-version"
	Language     Reason = "language"
	// Padded: the packed parts hold more than the guide points at, which a real export never does.
	Padded Reason = "padded"
	// Implausible: far more than a guide for a book of this size can hold.
	Implausible Reason = "implausible"
)

// Error is why a file was refused. Detail is what a page may name, such as a language code.
type Error struct {
	Reason  Reason
	Message string
	Detail  string
}

func (e *Error) Error() string { return string(e.Reason) + ": " + e.Message }

func fail(reason Reason, format string, args ...any) *Error {
	return &Error{Reason: reason, Message: fmt.Sprintf(format, args...)}
}

type App struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

type Series struct {
	Name  string  `json:"name"`
	Index *string `json:"index"`
}

type Book struct {
	Title    string   `json:"title"`
	Authors  []string `json:"authors"`
	ISBNs    []string `json:"isbns"`
	Series   *Series  `json:"series"`
	Language string   `json:"language"`
	Words    int64    `json:"words"`
	Letters  int64    `json:"letters"`
}

type Models struct {
	Fast    string `json:"fast,omitempty"`
	Careful string `json:"careful,omitempty"`
}

type Name struct {
	Text string `json:"text"`
	At   int    `json:"at"`
}

type Line struct {
	Through int    `json:"through"`
	Text    string `json:"text"`
}

type Join struct {
	Key      string  `json:"key"`
	Name     string  `json:"name"`
	At       int     `json:"at"`
	Names    []Name  `json:"names"`
	Lines    []Line  `json:"lines"`
	Profiles *[]Line `json:"profiles,omitempty"`
}

type Entity struct {
	Key      string  `json:"key"`
	Name     string  `json:"name"`
	Kind     string  `json:"kind"`
	Names    []Name  `json:"names"`
	Lines    []Line  `json:"lines"`
	Profiles *[]Line `json:"profiles,omitempty"`
	Joins    []Join  `json:"joins"`
}

type Tie struct {
	Key    string `json:"key"`
	A      string `json:"a"`
	Type   string `json:"type"`
	B      string `json:"b"`
	Label  string `json:"label"`
	Quotes []int  `json:"quotes"`
	Count  int64  `json:"count"`
}

type Chapter struct {
	Title *string `json:"title"`
	From  int64   `json:"from"`
	To    int64   `json:"to"`
}

// Guide is a file that passed every check, rebuilt field by field. Its spots are only those the
// guide points at, numbered anew.
type Guide struct {
	ExportedOn string
	App        *App
	Book       Book
	Pipeline   string
	BuiltOn    string
	Models     Models
	Coverage   float64
	Entities   []Entity
	Ties       []Tie
	Summaries  *[]Line
	Spots      []Spot
	Marks      []Landmark
	Sketch     []uint64
	Chapters   []Chapter

	// Items that were looked at, and those that made no sense and were left out.
	Items   int
	Dropped int
	// Spots that nothing pointed at, which were left out.
	UnusedSpots int
	// Fixes people made, which the hub never keeps.
	FixesRemoved int
}

// Options are what a hub accepts beyond the format itself.
type Options struct {
	// Languages a guide may be in, as BookOrbit's story guides support them.
	Languages []string
}

var gzipMagic = []byte{0x1f, 0x8b}

func unpack(file []byte) ([]byte, error) {
	if len(file) > MaxFileBytes {
		return nil, fail(TooLarge, "the file has %d bytes", len(file))
	}
	if !bytes.HasPrefix(file, gzipMagic) {
		start := file[:min(len(file), 64)]
		if !bytes.HasPrefix(bytes.TrimLeft(start, " \t\r\n"), []byte("{")) {
			return nil, fail(NotAGuide, "neither gzip nor JSON")
		}
		return file, nil
	}
	zr, err := gzip.NewReader(bytes.NewReader(file))
	if err != nil {
		return nil, fail(Damaged, "the file cannot be unpacked")
	}
	out, err := io.ReadAll(io.LimitReader(zr, MaxUnpackedBytes+1))
	if err != nil {
		return nil, fail(Damaged, "the file cannot be unpacked")
	}
	if len(out) > MaxUnpackedBytes {
		return nil, fail(TooLarge, "too large when unpacked")
	}
	return out, nil
}

// shape walks valid JSON once, without building anything, and refuses it when it nests deeper or
// holds more values than a guide can. Values are counted by the commas between them.
func shape(text []byte) error {
	depth, total := 0, 0
	var items []int
	inString, escaped := false, false
	for _, c := range text {
		if inString {
			switch {
			case escaped:
				escaped = false
			case c == '\\':
				escaped = true
			case c == '"':
				inString = false
			}
			continue
		}
		switch c {
		case '"':
			inString = true
		case '[', '{':
			if depth++; depth > maxDepth {
				return fail(Damaged, "the JSON nests more than %d deep", maxDepth)
			}
			items = append(items, 0)
		case ']', '}':
			depth--
			items = items[:len(items)-1]
		case ',':
			items[len(items)-1]++
			if total++; items[len(items)-1] >= maxContainerItems || total >= maxValues {
				return fail(TooLarge, "the file holds too many values")
			}
		}
	}
	return nil
}

type rawTop struct {
	rawFile
	Fixes json.RawMessage `json:"fixes"`
}

func parse(text []byte) (*rawTop, error) {
	if !json.Valid(text) {
		if bytes.Contains(text, []byte(Format)) {
			return nil, fail(Damaged, "the JSON cannot be read")
		}
		return nil, fail(NotAGuide, "the JSON cannot be read")
	}
	trimmed := bytes.TrimLeft(text, " \t\r\n")
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return nil, fail(NotAGuide, "another kind of file")
	}
	if err := shape(text); err != nil {
		return nil, err
	}
	var file rawTop
	if err := json.Unmarshal(text, &file); err != nil {
		return nil, fail(Damaged, "a part has the wrong shape")
	}
	if !file.Format.ok || file.Format.v != Format {
		return nil, fail(NotAGuide, "another kind of file")
	}
	return &file, nil
}

// Read checks a `.storyguide` file and rebuilds it. It refuses what BookOrbit refuses, and also:
// more than 1% of items that make no sense (BookOrbit allows 5%), spots no item points at,
// more landmarks than the text can have, and a book without a title. Nothing but *Error is
// returned as an error.
func Read(file []byte, options Options) (guide *Guide, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			guide, err = nil, fail(Damaged, "%v", recovered)
		}
	}()
	text, err := unpack(file)
	if err != nil {
		return nil, err
	}
	raw, err := parse(text)
	if err != nil {
		return nil, err
	}
	g := &Guide{}
	if raw.App.ok {
		g.App = &App{}
		g.App.Name, _ = cleanOpt(raw.App.v.Name, 100)
		g.App.Version, _ = cleanOpt(raw.App.v.Version, 40)
	}
	if !raw.Text.ok {
		return nil, fail(Damaged, "text is missing")
	}
	if !raw.Version.in(1, 1_000_000) || !raw.MinReader.in(1, 1_000_000) {
		return nil, fail(Damaged, "no version")
	}
	if raw.MinReader.v > Version || !raw.Text.v.Fold.ok || raw.Text.v.Fold.v != Fold {
		e := fail(NewerVersion, "made for reader %d", raw.MinReader.v)
		if g.App != nil {
			e.Detail = g.App.Version
		}
		return nil, e
	}
	if !raw.Book.ok {
		return nil, fail(Damaged, "book is missing")
	}
	if err := g.readBook(raw.Book.v, options); err != nil {
		return nil, err
	}
	spots, err := g.readText(raw.Text.v)
	if err != nil {
		return nil, err
	}
	if !raw.Guide.ok {
		return nil, fail(Damaged, "guide is missing")
	}
	body := &bodyReader{spots: len(spots), keys: map[string]bool{}}
	if err := body.read(g, raw.Guide.v); err != nil {
		return nil, err
	}
	if err := g.checkFixes(raw.Fixes, body); err != nil {
		return nil, err
	}
	g.Items, g.Dropped = body.items, body.dropped
	if float64(g.Dropped) > float64(g.Items)*maxDroppedShare {
		return nil, fail(Damaged, "%d of %d items make no sense", g.Dropped, g.Items)
	}
	if len(g.Entities) == 0 {
		return nil, fail(Damaged, "the guide is empty")
	}
	if err := g.plausible(); err != nil {
		return nil, err
	}
	pipeline, ok := cleanOpt(raw.Guide.v.Pipeline, 100)
	builtOn := dateOnly(raw.Guide.v.BuiltOn)
	if !ok || builtOn == "" {
		return nil, fail(Damaged, "when or how it was built is missing")
	}
	g.Pipeline, g.BuiltOn = pipeline, builtOn
	if raw.Guide.v.Models.ok {
		g.Models.Fast, _ = cleanOpt(raw.Guide.v.Models.v.Fast, maxModelLength)
		g.Models.Careful, _ = cleanOpt(raw.Guide.v.Models.v.Careful, maxModelLength)
	}
	g.Coverage = 1
	if c := raw.Guide.v.Coverage; c.ok && c.v >= 0 && c.v <= 1 {
		g.Coverage = c.v
	}
	if err := g.keepUsedSpots(spots); err != nil {
		return nil, err
	}
	g.ExportedOn = dateOnly(raw.ExportedOn)
	return g, nil
}

var (
	languagePattern = regexp.MustCompile(`^[a-z]{2,3}$`)
	isbnPattern     = regexp.MustCompile(`^[0-9-]{9,17}[0-9Xx]$`)
)

func texts(values list[optString], max int) []string {
	out := []string{}
	items := values.items
	if len(items) > maxHints {
		items = items[:maxHints]
	}
	for _, value := range items {
		if text, ok := cleanOpt(value, max); ok {
			out = append(out, text)
		}
	}
	return out
}

func (g *Guide) readBook(book rawBook, options Options) error {
	if !book.Words.in(0, maxSafeInteger) || !book.Letters.in(1, maxLetters) {
		return fail(Damaged, "the size of the book is missing")
	}
	language := ""
	if book.Language.ok {
		language = strings.ToLower(book.Language.v)
	}
	if !languagePattern.MatchString(language) {
		return fail(Damaged, "the language of the book is missing")
	}
	allowed := false
	for _, code := range options.Languages {
		allowed = allowed || code == language
	}
	if !allowed {
		e := fail(Language, "the book is in %s", language)
		e.Detail = language
		return e
	}
	title, _ := cleanOpt(book.Title, maxTitleLength)
	g.Book = Book{Title: title, Authors: texts(book.Authors, maxTitleLength), ISBNs: []string{}, Language: language, Words: book.Words.v, Letters: book.Letters.v}
	for _, isbn := range texts(book.ISBNs, 20) {
		if isbnPattern.MatchString(isbn) {
			g.Book.ISBNs = append(g.Book.ISBNs, isbn)
		}
	}
	if book.Series.ok {
		if name, ok := cleanOpt(book.Series.v.Name, maxTitleLength); ok {
			g.Book.Series = &Series{Name: name}
			if index, ok := cleanOpt(book.Series.v.Index, 20); ok {
				g.Book.Series.Index = &index
			}
		}
	}
	return nil
}

func decode64(value optString, what string) ([]byte, error) {
	if !value.ok || strings.ContainsAny(value.v, "\r\n") {
		return nil, fail(Damaged, "%s is not base64", what)
	}
	data, err := base64.StdEncoding.DecodeString(value.v)
	if err != nil {
		return nil, fail(Damaged, "%s is not base64", what)
	}
	return data, nil
}

func packed(err error) error {
	if errors.Is(err, errFormat) {
		return fail(Damaged, "%s", err.Error())
	}
	return err
}

func (g *Guide) readText(text rawText) ([]Spot, error) {
	letters := g.Book.Letters
	g.Marks, g.Sketch, g.Chapters = nil, nil, []Chapter{}
	data, err := decode64(text.Marks, "marks")
	if err != nil {
		return nil, err
	}
	if g.Marks, err = unpackLandmarks(data, letters); err != nil {
		return nil, packed(err)
	}
	if len(g.Marks) < minLandmarks {
		return nil, fail(Damaged, "only %d marks", len(g.Marks))
	}
	if int64(len(g.Marks)) > letters/landmarkStep+2 {
		return nil, fail(Padded, "%d marks for %d letters", len(g.Marks), letters)
	}
	if data, err = decode64(text.Spots, "spots"); err != nil {
		return nil, err
	}
	spots, err := unpackSpots(data, letters)
	if err != nil {
		return nil, packed(err)
	}
	if int64(len(spots)) > letters/spotsPerLetters+spotsFree {
		return nil, fail(Padded, "%d spots for %d letters", len(spots), letters)
	}
	if data, err = decode64(text.Sketch, "the sketch"); err != nil {
		return nil, err
	}
	if g.Sketch, err = unpackSketch(data); err != nil {
		return nil, packed(err)
	}
	if len(g.Sketch) == 0 {
		return nil, fail(Damaged, "the sketch is empty")
	}
	if !sketchFits(g.Sketch, g.Marks) {
		return nil, fail(Damaged, "the sketch does not fit the text")
	}
	if !text.Chapters.ok {
		return nil, fail(Damaged, "chapters is not a list")
	}
	if len(text.Chapters.items) > maxChapters {
		return nil, fail(TooLarge, "chapters has %d items", len(text.Chapters.items))
	}
	var end int64
	for _, item := range text.Chapters.items {
		c := item.v
		if !item.ok || !c.From.in(0, letters) || !c.To.in(c.From.v, letters) {
			return nil, fail(Damaged, "a chapter is outside the text")
		}
		if c.From.v < end {
			return nil, fail(Damaged, "chapters overlap")
		}
		end = c.To.v
		chapter := Chapter{From: c.From.v, To: c.To.v}
		if title, ok := cleanOpt(c.Title, maxTitleLength); ok {
			chapter.Title = &title
		}
		g.Chapters = append(g.Chapters, chapter)
	}
	return spots, nil
}

// plausible refuses a guide that says far more than any guide of a book this size: the room a
// file has for text is not a place to keep a book or anything else in.
func (g *Guide) plausible() error {
	summaries := len(deref(g.Summaries))
	if summaries > len(g.Chapters)*summariesPerChapter+summariesFree {
		return fail(Implausible, "%d summaries for %d chapters", summaries, len(g.Chapters))
	}
	var prose int64
	g.eachText(func(text string) { prose += int64(len(text)) })
	if prose > g.Book.Letters*proseTimesLetters+proseFree {
		return fail(Implausible, "%d characters of text for %d letters", prose, g.Book.Letters)
	}
	return nil
}

// sketchFits says whether the sketch can be the smallest window hashes of the text the landmarks
// are windows of: no landmark may be smaller than the largest of them without being one of them.
// A sketch made up to pass a guide off as one for another book rarely fits.
func sketchFits(sketch []uint64, marks []Landmark) bool {
	top := sketch[len(sketch)-1]
	in := make(map[uint64]bool, len(sketch))
	for _, hash := range sketch {
		in[hash] = true
	}
	for _, mark := range marks {
		if (mark.Hash < top || len(sketch) < SketchSize) && !in[mark.Hash] {
			return false
		}
	}
	return true
}

// keepUsedSpots leaves out the spots nothing points at and numbers the rest anew, in order.
func (g *Guide) keepUsedSpots(spots []Spot) error {
	used := make([]bool, len(spots))
	g.eachSpot(func(spot *int) { used[*spot] = true })
	number := make([]int, len(spots))
	kept := make([]Spot, 0, len(spots))
	for i, spot := range spots {
		if used[i] {
			number[i] = len(kept)
			kept = append(kept, spot)
		}
	}
	g.UnusedSpots = len(spots) - len(kept)
	if g.UnusedSpots > maxUnusedSpotsFree && float64(g.UnusedSpots) > float64(len(spots))*maxUnusedSpotShare {
		return fail(Padded, "%d of %d spots are not used", g.UnusedSpots, len(spots))
	}
	g.eachSpot(func(spot *int) { *spot = number[*spot] })
	g.Spots = kept
	return nil
}

func (g *Guide) eachSpot(visit func(*int)) {
	lines := func(lines []Line) {
		for i := range lines {
			visit(&lines[i].Through)
		}
	}
	optional := func(list *[]Line) {
		if list != nil {
			lines(*list)
		}
	}
	names := func(names []Name) {
		for i := range names {
			visit(&names[i].At)
		}
	}
	for e := range g.Entities {
		entity := &g.Entities[e]
		names(entity.Names)
		lines(entity.Lines)
		optional(entity.Profiles)
		for j := range entity.Joins {
			join := &entity.Joins[j]
			visit(&join.At)
			names(join.Names)
			lines(join.Lines)
			optional(join.Profiles)
		}
	}
	for t := range g.Ties {
		for q := range g.Ties[t].Quotes {
			visit(&g.Ties[t].Quotes[q])
		}
	}
	optional(g.Summaries)
}

// bodyReader reads the items of a guide in the order BookOrbit does, counting each one it looks
// at and each one it leaves out.
type bodyReader struct {
	spots   int
	keys    map[string]bool
	items   int
	dropped int
}

func (r *bodyReader) count(kept bool) bool {
	r.items++
	if !kept {
		r.dropped++
	}
	return kept
}

func (r *bodyReader) spot(value optInt) (int, bool) {
	if !value.in(0, int64(r.spots)-1) {
		return 0, false
	}
	return int(value.v), true
}

func (r *bodyReader) key(value optString) (string, bool) {
	key, ok := cleanOpt(value, maxKeyLength)
	if !ok || key != value.v || strings.Contains(key, "|") {
		return "", false
	}
	return key, true
}

func (r *bodyReader) free(key string, ok bool) bool {
	return ok && !r.keys[key]
}

func tooMany[T any](values list[T], what string, max int) error {
	if !values.ok {
		return fail(Damaged, "%s is not a list", what)
	}
	if len(values.items) > max {
		return fail(TooLarge, "%s has %d items", what, len(values.items))
	}
	return nil
}

func (r *bodyReader) names(values list[obj[rawName]]) ([]Name, error) {
	if err := tooMany(values, "names", maxNames); err != nil {
		return nil, err
	}
	out := []Name{}
	for _, item := range values.items {
		text, okText := cleanOpt(item.v.Text, maxNameLength)
		at, okAt := r.spot(item.v.At)
		if r.count(item.ok && okText && okAt) {
			out = append(out, Name{Text: text, At: at})
		}
	}
	return out, nil
}

// lines are put in reading order, as a reader is shown the last one whose place they passed.
func (r *bodyReader) lines(values list[obj[rawLine]], what string, length, most int) ([]Line, error) {
	if err := tooMany(values, what, most); err != nil {
		return nil, err
	}
	out := []Line{}
	for _, item := range values.items {
		text, okText := cleanProse(item.v.Text, length)
		through, okThrough := r.spot(item.v.Through)
		if r.count(item.ok && okText && okThrough) {
			out = append(out, Line{Through: through, Text: text})
		}
	}
	sort.SliceStable(out, func(a, b int) bool { return out[a].Through < out[b].Through })
	return out, nil
}

type entryLists struct {
	names    []Name
	lines    []Line
	profiles *[]Line
}

func (r *bodyReader) lists(item rawEntry) (entryLists, error) {
	var out entryLists
	var err error
	if out.names, err = r.names(item.Names); err != nil {
		return out, err
	}
	if out.lines, err = r.lines(item.Lines, "lines", maxLineLength, maxLines); err != nil {
		return out, err
	}
	if item.Profiles.present {
		profiles, err := r.lines(item.Profiles, "profiles", maxProfileLength, maxLines)
		if err != nil {
			return out, err
		}
		out.profiles = &profiles
	}
	return out, nil
}

var (
	kindPattern = regexp.MustCompile(`^[a-z][a-z-]*$`)
	typePattern = regexp.MustCompile(`^[a-z][a-z_]*$`)
)

func (r *bodyReader) read(g *Guide, guide rawGuide) error {
	if err := tooMany(guide.Entities, "entities", maxEntities); err != nil {
		return err
	}
	g.Entities = []Entity{}
	for _, item := range guide.Entities.items {
		entity, err := r.entity(item)
		if err != nil {
			return err
		}
		if entity != nil {
			g.Entities = append(g.Entities, *entity)
		}
	}
	if err := tooMany(guide.Ties, "ties", maxTies); err != nil {
		return err
	}
	g.Ties = []Tie{}
	tieKeys := map[string]bool{}
	for _, item := range guide.Ties.items {
		tie, err := r.tie(item, tieKeys)
		if err != nil {
			return err
		}
		if tie != nil {
			g.Ties = append(g.Ties, *tie)
		}
	}
	if guide.Summaries.present {
		summaries, err := r.lines(guide.Summaries, "summaries", maxSummaryLength, maxSummaries)
		if err != nil {
			return err
		}
		g.Summaries = &summaries
	}
	return nil
}

func (r *bodyReader) entity(item obj[rawEntity]) (*Entity, error) {
	raw := item.v
	key, okKey := r.key(raw.Key)
	name, okName := cleanOpt(raw.Name, maxNameLength)
	kind, okKind := raw.Kind.v, raw.Kind.ok && len(raw.Kind.v) <= maxKindLength && kindPattern.MatchString(raw.Kind.v)
	if !r.count(item.ok && r.free(key, okKey) && okName && okKind) {
		return nil, nil
	}
	own, err := r.lists(raw.rawEntry)
	if err != nil {
		return nil, err
	}
	if len(own.names) == 0 {
		r.dropped++
		return nil, nil
	}
	r.keys[key] = true
	if err := tooMany(raw.Joins, "joins", maxJoins); err != nil {
		return nil, err
	}
	entity := &Entity{Key: key, Name: name, Kind: kind, Names: own.names, Lines: own.lines, Profiles: own.profiles, Joins: []Join{}}
	for _, joinItem := range raw.Joins.items {
		join := joinItem.v
		joinKey, okJoinKey := r.key(join.Key)
		joinName, okJoinName := cleanOpt(join.Name, maxNameLength)
		at, okAt := r.spot(join.At)
		if !r.count(joinItem.ok && r.free(joinKey, okJoinKey) && okJoinName && okAt) {
			continue
		}
		joined, err := r.lists(join.rawEntry)
		if err != nil {
			return nil, err
		}
		if len(joined.names) == 0 {
			r.dropped++
			continue
		}
		r.keys[joinKey] = true
		entity.Joins = append(entity.Joins, Join{Key: joinKey, Name: joinName, At: at, Names: joined.names, Lines: joined.lines, Profiles: joined.profiles})
	}
	return entity, nil
}

func (r *bodyReader) tie(item obj[rawTie], tieKeys map[string]bool) (*Tie, error) {
	raw := item.v
	a, b, kind := raw.A.v, raw.B.v, raw.Type.v
	if !item.ok || !raw.A.ok || !raw.B.ok || a == b || !r.keys[a] || !r.keys[b] ||
		!raw.Type.ok || len(kind) > maxKindLength || !typePattern.MatchString(kind) {
		r.count(false)
		return nil, nil
	}
	label, okLabel := cleanOpt(raw.Label, maxNameLength)
	if err := tooMany(raw.Quotes, "quotes", maxQuotes); err != nil {
		return nil, err
	}
	key := a + "|" + kind + "|" + b
	places := make([]int, 0, len(raw.Quotes.items))
	for _, quote := range raw.Quotes.items {
		if place, ok := r.spot(quote); ok {
			places = append(places, place)
		}
	}
	if !r.count(raw.Key.ok && raw.Key.v == key && !tieKeys[key] && okLabel && len(raw.Quotes.items) > 0 && len(places) == len(raw.Quotes.items)) {
		return nil, nil
	}
	sort.Ints(places)
	tieKeys[key] = true
	count := int64(len(places))
	if raw.Count.in(int64(len(places)), 1_000_000) {
		count = raw.Count.v
	}
	return &Tie{Key: key, A: a, Type: kind, B: b, Label: label, Quotes: places, Count: count}, nil
}
