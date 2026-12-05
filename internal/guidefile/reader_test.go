package guidefile

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"
	"os"
	"strings"
	"testing"
)

var options = Options{Languages: []string{"en", "es"}}

func fixture(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile("testdata/a-study-in-scarlet-v1.storyguide")
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// fixtureJSON is the sample file as a value to change, numbers kept as written.
func fixtureJSON(t *testing.T) map[string]any {
	t.Helper()
	zr, err := gzip.NewReader(bytes.NewReader(fixture(t)))
	if err != nil {
		t.Fatal(err)
	}
	decoder := json.NewDecoder(zr)
	decoder.UseNumber()
	var value map[string]any
	if err := decoder.Decode(&value); err != nil {
		t.Fatal(err)
	}
	return value
}

func pack(t *testing.T, value any) []byte {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	zw := gzip.NewWriter(&out)
	zw.Write(data)
	zw.Close()
	return out.Bytes()
}

func refused(t *testing.T, file []byte, reason Reason) *Error {
	t.Helper()
	_, err := Read(file, options)
	var e *Error
	if !errors.As(err, &e) {
		t.Fatalf("want %s, got %v", reason, err)
	}
	if e.Reason != reason {
		t.Fatalf("want %s, got %s (%s)", reason, e.Reason, e.Message)
	}
	return e
}

func guide(m map[string]any) map[string]any { return m["guide"].(map[string]any) }
func entities(m map[string]any) []any       { return guide(m)["entities"].([]any) }

func TestReadsTheSampleFile(t *testing.T) {
	g, err := Read(fixture(t), options)
	if err != nil {
		t.Fatal(err)
	}
	if g.Book.Title != "A Study in Scarlet" || g.Book.Authors[0] != "Arthur Conan Doyle" || g.Book.Language != "en" {
		t.Fatalf("book: %+v", g.Book)
	}
	if g.Book.Series == nil || g.Book.Series.Name != "Sherlock Holmes" || *g.Book.Series.Index != "1" {
		t.Fatalf("series: %+v", g.Book.Series)
	}
	if len(g.Entities) != 245 || len(g.Ties) != 3 || len(*g.Summaries) != 14 {
		t.Fatalf("body: %d %d %d", len(g.Entities), len(g.Ties), len(*g.Summaries))
	}
	if g.Dropped != 0 || g.UnusedSpots != 0 || g.FixesRemoved != 2 {
		t.Fatalf("dropped %d unused %d fixes %d", g.Dropped, g.UnusedSpots, g.FixesRemoved)
	}
	if reasons := g.Check().Reasons(); len(reasons) != 0 {
		t.Fatalf("flags: %v", reasons)
	}
	facts := g.Facts()
	if facts.People != 72 || facts.Places != 95 || facts.Groups != 45 || facts.Terms != 33 {
		t.Fatalf("facts: %+v", facts)
	}
}

func TestTheHubFileIsTheSameGuideWithoutFixes(t *testing.T) {
	g, err := Read(fixture(t), options)
	if err != nil {
		t.Fatal(err)
	}
	first, err := g.File()
	if err != nil {
		t.Fatal(err)
	}
	second, _ := g.File()
	if !bytes.Equal(first, second) {
		t.Fatal("the same guide packed twice differs")
	}
	again, err := Read(first, options)
	if err != nil {
		t.Fatal(err)
	}
	if again.ContentHash() != g.ContentHash() || again.FixesRemoved != 0 {
		t.Fatalf("read back differs: fixes %d", again.FixesRemoved)
	}
	third, _ := again.File()
	if !bytes.Equal(first, third) {
		t.Fatal("rewriting the hub's own file changed it")
	}
}

func TestContentHashIgnoresBookDetailsAndExportDay(t *testing.T) {
	g, _ := Read(fixture(t), options)
	m := fixtureJSON(t)
	m["exportedOn"] = "2027-01-01"
	m["book"].(map[string]any)["title"] = "A Study In Scarlet (Annotated)"
	m["fixes"] = []any{}
	other, err := Read(pack(t, m), options)
	if err != nil {
		t.Fatal(err)
	}
	if other.ContentHash() != g.ContentHash() {
		t.Fatal("same guide, other hash")
	}
	entities(m)[0].(map[string]any)["name"] = "Doctor of Medicine, retired"
	changed, _ := Read(pack(t, m), options)
	if changed.ContentHash() == g.ContentHash() {
		t.Fatal("other guide, same hash")
	}
}

func TestPackingMatchesBookOrbitVectors(t *testing.T) {
	var vectors struct {
		Packed struct {
			Letters   int64 `json:"letters"`
			Landmarks struct {
				Base64 string `json:"base64"`
			} `json:"landmarks"`
			Spots struct {
				Base64 string `json:"base64"`
			} `json:"spots"`
			Sketch struct {
				Values []uint64 `json:"values"`
				Base64 string   `json:"base64"`
			} `json:"sketch"`
		} `json:"packed"`
	}
	data, _ := os.ReadFile("testdata/print-vectors.json")
	if err := json.Unmarshal(data, &vectors); err != nil {
		t.Fatal(err)
	}
	p := vectors.Packed
	marksBytes, _ := base64.StdEncoding.DecodeString(p.Landmarks.Base64)
	marks, err := unpackLandmarks(marksBytes, p.Letters)
	if err != nil || len(marks) != 3 || marks[1].At != 250 || marks[0].Hash != 76822672987075 {
		t.Fatalf("landmarks: %v %+v", err, marks)
	}
	if got := base64.StdEncoding.EncodeToString(packLandmarks(marks)); got != p.Landmarks.Base64 {
		t.Fatalf("landmarks packed as %s", got)
	}
	spotBytes, _ := base64.StdEncoding.DecodeString(p.Spots.Base64)
	spots, err := unpackSpots(spotBytes, p.Letters)
	if err != nil || len(spots) != 3 || spots[0].After != 658188 || spots[2].Before != 1193046 || spots[2].Flags&1 != 1 {
		t.Fatalf("spots: %v %+v", err, spots)
	}
	if got := base64.StdEncoding.EncodeToString(packSpots(spots)); got != p.Spots.Base64 {
		t.Fatalf("spots packed as %s", got)
	}
	if got := base64.StdEncoding.EncodeToString(packSketch(p.Sketch.Values)); got != p.Sketch.Base64 {
		t.Fatalf("sketch packed as %s", got)
	}
}

func TestPlainJSONIsAGuideToo(t *testing.T) {
	data, _ := json.Marshal(fixtureJSON(t))
	if _, err := Read(data, options); err != nil {
		t.Fatal(err)
	}
}

func TestRefusesWhatIsNotAGuide(t *testing.T) {
	refused(t, []byte("PK\x03\x04 a zip"), NotAGuide)
	refused(t, []byte(`{"format":"something-else"}`), NotAGuide)
	refused(t, []byte(`{"format":"bookorbit-story-guide", `), Damaged)
	refused(t, []byte(`[1,2,3]`), NotAGuide)
}

func TestRefusesFilesThatAreTooLarge(t *testing.T) {
	refused(t, bytes.Repeat([]byte(" "), MaxFileBytes+1), TooLarge)
	var bomb bytes.Buffer
	zw, _ := gzip.NewWriterLevel(&bomb, gzip.BestCompression)
	zw.Write([]byte(`{"format":"bookorbit-story-guide","x":"`))
	zw.Write(bytes.Repeat([]byte("a"), MaxUnpackedBytes))
	zw.Write([]byte(`"}`))
	zw.Close()
	refused(t, bomb.Bytes(), TooLarge)

	m := fixtureJSON(t)
	many := make([]any, maxQuotes+1)
	for i := range many {
		many[i] = 1
	}
	tie := guide(m)["ties"].([]any)[0].(map[string]any)
	tie["quotes"] = many
	refused(t, pack(t, m), TooLarge)
}

func TestRefusesNewerFilesAndOtherLanguages(t *testing.T) {
	m := fixtureJSON(t)
	m["minReader"] = 2
	if e := refused(t, pack(t, m), NewerVersion); e.Detail != "3.13.0" {
		t.Fatalf("detail %q", e.Detail)
	}
	m = fixtureJSON(t)
	m["text"].(map[string]any)["fold"] = 2
	refused(t, pack(t, m), NewerVersion)
	m = fixtureJSON(t)
	m["version"] = 7
	if _, err := Read(pack(t, m), options); err != nil {
		t.Fatalf("a later version that this reader still understands: %v", err)
	}
	m = fixtureJSON(t)
	m["book"].(map[string]any)["language"] = "FR"
	if e := refused(t, pack(t, m), Language); e.Detail != "fr" {
		t.Fatalf("detail %q", e.Detail)
	}
}

func TestReadsBookOrbitExportWithoutATitle(t *testing.T) {
	m := fixtureJSON(t)
	m["book"].(map[string]any)["title"] = nil
	g, err := Read(pack(t, m), options)
	if err != nil || g.Book.Title != "" {
		t.Fatalf("untitled guide: %v, %v", g, err)
	}
	file, err := g.File()
	if err != nil {
		t.Fatal(err)
	}
	data, err := unpack(file)
	if err != nil || !bytes.Contains(data, []byte(`"title":null`)) {
		t.Fatal("the rewritten guide should preserve the missing title")
	}
	again, err := Read(file, options)
	if err != nil || again.ContentHash() != g.ContentHash() {
		t.Fatalf("rewritten guide differs: %v", err)
	}
}

func TestRefusesDamagedParts(t *testing.T) {
	cases := map[string]func(m map[string]any){
		"no text":           func(m map[string]any) { delete(m, "text") },
		"null summaries":    func(m map[string]any) { guide(m)["summaries"] = nil },
		"null profiles":     func(m map[string]any) { entities(m)[0].(map[string]any)["profiles"] = nil },
		"entities not list": func(m map[string]any) { guide(m)["entities"] = "many" },
		"joins missing":     func(m map[string]any) { delete(entities(m)[0].(map[string]any), "joins") },
		"marks not base64":  func(m map[string]any) { m["text"].(map[string]any)["marks"] = "%%%" },
		"spots cut short":   func(m map[string]any) { m["text"].(map[string]any)["spots"] = "AAE=" },
		"chapters overlap": func(m map[string]any) {
			m["text"].(map[string]any)["chapters"].([]any)[1].(map[string]any)["from"] = 100
		},
		"chapter past text": func(m map[string]any) {
			m["text"].(map[string]any)["chapters"].([]any)[0].(map[string]any)["to"] = 10_000_000
		},
		"no pipeline":        func(m map[string]any) { delete(guide(m), "pipeline") },
		"built on no day":    func(m map[string]any) { guide(m)["builtOn"] = "2026-02-30" },
		"no entities":        func(m map[string]any) { guide(m)["entities"] = []any{}; guide(m)["ties"] = []any{} },
		"letters out of all": func(m map[string]any) { m["book"].(map[string]any)["letters"] = 0 },
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			m := fixtureJSON(t)
			change(m)
			refused(t, pack(t, m), Damaged)
		})
	}
}

func TestRefusesMoreThanAFewItemsThatMakeNoSense(t *testing.T) {
	m := fixtureJSON(t)
	for i := 0; i < 3; i++ {
		entities(m)[i].(map[string]any)["kind"] = "Not A Kind"
	}
	g, err := Read(pack(t, m), options)
	if err != nil {
		t.Fatalf("a few: %v", err)
	}
	if g.Dropped < 3 || len(g.Entities) != 242 {
		t.Fatalf("dropped %d, entities %d", g.Dropped, len(g.Entities))
	}
	m = fixtureJSON(t)
	for _, entity := range entities(m)[:120] {
		entity.(map[string]any)["key"] = "has|bar"
	}
	refused(t, pack(t, m), Damaged)
}

func TestRefusesPaddedParts(t *testing.T) {
	m := fixtureJSON(t)
	text := m["text"].(map[string]any)
	spots, _ := base64.StdEncoding.DecodeString(text["spots"].(string))
	var extra packWriter
	for i := 0; i < 50; i++ {
		extra.varint(0)
		extra.varint(0)
		extra.uint(0xabcdef, 3)
		extra.uint(0x123456, 3)
		extra.uint(0, 1)
	}
	text["spots"] = base64.StdEncoding.EncodeToString(append(spots, extra.data...))
	refused(t, pack(t, m), Padded)

	m = fixtureJSON(t)
	var marks []Landmark
	for i := 0; i < 900; i++ {
		marks = append(marks, Landmark{At: int64(i), Hash: uint64(i + 1)})
	}
	m["text"].(map[string]any)["marks"] = base64.StdEncoding.EncodeToString(packLandmarks(marks))
	refused(t, pack(t, m), Padded)
}

func TestLeavesOutAFewUnusedSpots(t *testing.T) {
	m := fixtureJSON(t)
	text := m["text"].(map[string]any)
	spots, _ := base64.StdEncoding.DecodeString(text["spots"].(string))
	var extra packWriter
	extra.varint(1)
	extra.varint(0)
	extra.uint(0, 3)
	extra.uint(0, 3)
	extra.uint(0, 1)
	text["spots"] = base64.StdEncoding.EncodeToString(append(spots, extra.data...))
	g, err := Read(pack(t, m), options)
	if err != nil {
		t.Fatal(err)
	}
	original, _ := Read(fixture(t), options)
	if g.UnusedSpots != 1 || g.ContentHash() != original.ContentHash() {
		t.Fatalf("unused %d", g.UnusedSpots)
	}
}

func TestCleansText(t *testing.T) {
	m := fixtureJSON(t)
	entity := entities(m)[0].(map[string]any)
	entity["name"] = "\u202eDoctor\u0007 of\u200f Medicine\ufeff"
	g, err := Read(pack(t, m), options)
	if err != nil {
		t.Fatal(err)
	}
	if name := g.Entities[0].Name; name != "Doctor  of  Medicine" {
		t.Fatalf("name %q", name)
	}
	if strings.ContainsAny(g.Entities[0].Name, "\u202e\u200f\ufeff\u0007") {
		t.Fatal("unwanted characters kept")
	}
}

func TestFlagsLinksAndEarlyNames(t *testing.T) {
	m := fixtureJSON(t)
	lines := entities(m)[0].(map[string]any)["lines"].([]any)
	lines[0].(map[string]any)["text"] = "Read more at www.cheap-pills.example"
	g, _ := Read(pack(t, m), options)
	if reasons := g.Check().Reasons(); len(reasons) != 1 || reasons[0] != "links" {
		t.Fatalf("reasons %v", reasons)
	}

	m = fixtureJSON(t)
	var late map[string]any
	var lateAt int64
	for _, e := range entities(m) {
		entity := e.(map[string]any)
		name := entity["names"].([]any)[0].(map[string]any)
		at, _ := name["at"].(json.Number).Int64()
		if entity["kind"] == "character" && strings.Contains(name["text"].(string), " ") && at > lateAt {
			late, lateAt = name, at
		}
	}
	// A name made of words no other name has.
	late["text"] = "Obadiah Blackwood"
	early := 0
	for _, e := range entities(m) {
		for _, l := range e.(map[string]any)["lines"].([]any) {
			line := l.(map[string]any)
			if through, _ := line["through"].(json.Number).Int64(); through < lateAt && early < 10 {
				line["text"] = "Later revealed as " + late["text"].(string)
				early++
			}
		}
	}
	g, _ = Read(pack(t, m), options)
	if reasons := g.Check().Reasons(); len(reasons) != 1 || reasons[0] != "early-names" {
		t.Fatalf("reasons %v, flags %+v", reasons, g.Check())
	}
}

func TestANameIsEarlyOnlyForAWordNotYetUsed(t *testing.T) {
	line := func(text string) Line { return Line{Through: 100, Text: text} }
	g := &Guide{Entities: []Entity{
		{Names: []Name{{Text: "RULER", At: 4}, {Text: "Callidus", At: 40}, {Text: "1611 Ericius", At: 41}}},
		{Names: []Name{{Text: "The Ruler", At: 600}, {Text: "Callidus Ericius", At: 800}, {Text: "Chief", At: 800}, {Text: "Obadiah Ericius", At: 800}}},
		{Lines: []Line{line("The Ruler sleeps."), line("Callidus Ericius arrives."), line("Chief of staff, and a chief cook.")}},
	}}
	if early, total, _ := g.earlyLines(); early != 0 || total != 3 {
		t.Fatalf("%d of %d lines early", early, total)
	}
	g.Entities[2].Lines = []Line{line("Obadiah Ericius arrives.")}
	if early, _, _ := g.earlyLines(); early != 1 {
		t.Fatalf("%d lines early", early)
	}
}

func TestLinesSignatureFindsEditedCopies(t *testing.T) {
	g, _ := Read(fixture(t), options)
	sig, count := g.Lines()
	if count < 50 {
		t.Fatalf("only %d word runs", count)
	}
	m := fixtureJSON(t)
	changed := 0
	for _, e := range entities(m) {
		if lines := e.(map[string]any)["lines"].([]any); len(lines) > 0 && changed < 5 {
			lines[0].(map[string]any)["text"] = "Something else entirely, written by hand"
			changed++
		}
	}
	edited, _ := Read(pack(t, m), options)
	editedSig, _ := edited.Lines()
	if similarity := sig.Similarity(editedSig); similarity < 0.8 {
		t.Fatalf("edited copy similarity %.2f", similarity)
	}
	m = fixtureJSON(t)
	n := 0
	rewrite := func(value any) {
		list, _ := value.([]any)
		for _, l := range list {
			n++
			l.(map[string]any)["text"] = fmt.Sprintf("Written apart, line %d", n)
		}
	}
	for _, e := range entities(m) {
		entity := e.(map[string]any)
		rewrite(entity["lines"])
		rewrite(entity["profiles"])
		for _, j := range entity["joins"].([]any) {
			rewrite(j.(map[string]any)["lines"])
			rewrite(j.(map[string]any)["profiles"])
		}
	}
	rewrite(guide(m)["summaries"])
	other, _ := Read(pack(t, m), options)
	otherSig, _ := other.Lines()
	if similarity := sig.Similarity(otherSig); similarity > 0.2 {
		t.Fatalf("different guide similarity %.2f", similarity)
	}
	back, ok := SignatureFrom(sig.Bytes())
	if !ok || back != sig {
		t.Fatal("signature bytes do not round trip")
	}
}

func TestNothingButErrorIsReturned(t *testing.T) {
	inputs := [][]byte{nil, {}, {0x1f, 0x8b}, []byte("{"), []byte(`{"format":"bookorbit-story-guide","version":1,"minReader":1,"text":{"fold":1},"book":{}}`)}
	for _, input := range inputs {
		_, err := Read(input, options)
		var e *Error
		if !errors.As(err, &e) {
			t.Fatalf("%q: %v", input, err)
		}
	}
}

func FuzzRead(f *testing.F) {
	data, _ := os.ReadFile("testdata/a-study-in-scarlet-v1.storyguide")
	f.Add(data)
	f.Add([]byte(`{"format":"bookorbit-story-guide"}`))
	f.Fuzz(func(t *testing.T, input []byte) {
		g, err := Read(input, options)
		if err != nil {
			var e *Error
			if !errors.As(err, &e) {
				t.Fatalf("not an *Error: %v", err)
			}
			return
		}
		file, err := g.File()
		if err != nil {
			var e *Error
			if errors.As(err, &e) && e.Reason == TooLarge {
				return
			}
			t.Fatal(err)
		}
		if _, err := Read(file, options); err != nil {
			t.Fatalf("the hub's own file is refused: %v", err)
		}
	})
}

func TestTheSketchMustFitTheText(t *testing.T) {
	m := fixtureJSON(t)
	text := m["text"].(map[string]any)
	marks, _ := base64.StdEncoding.DecodeString(text["marks"].(string))
	landmarks, _ := unpackLandmarks(marks, 201844)
	sketch, _ := base64.StdEncoding.DecodeString(text["sketch"].(string))
	values, _ := unpackSketch(sketch)
	values[len(values)-1] = landmarks[0].Hash + 1
	if values[len(values)-1] <= values[len(values)-2] {
		t.Skip("the first landmark is too small to build this case")
	}
	text["sketch"] = base64.StdEncoding.EncodeToString(packSketch(values))
	refused(t, pack(t, m), Damaged)
}

func TestAnUnlikelySketchIsHeld(t *testing.T) {
	m := fixtureJSON(t)
	var tiny []uint64
	for i := uint64(1); i <= SketchSize; i++ {
		tiny = append(tiny, i)
	}
	m["text"].(map[string]any)["sketch"] = base64.StdEncoding.EncodeToString(packSketch(tiny))
	g, err := Read(pack(t, m), options)
	if err != nil {
		t.Fatal(err)
	}
	if reasons := g.Check().Reasons(); len(reasons) != 1 || reasons[0] != "odd-fingerprint" {
		t.Fatalf("reasons %v", reasons)
	}
}

func TestANameInsideAnEarlierNameIsNotEarly(t *testing.T) {
	g := &Guide{Entities: []Entity{
		{Names: []Name{{Text: "Elizabeth Bennet", At: 10}}, Lines: []Line{
			{Through: 20, Text: "Elizabeth Bennet walks to town."},
			{Through: 20, Text: "Bennet is tired."},
			{Through: 20, Text: "Darcy is not."},
			{Through: 5, Text: "Elizabeth Bennet has not been named yet."},
			{Through: 5, Text: "Nor has Bennet."},
		}},
		{Names: []Name{{Text: "Bennet", At: 500}}},
		{Names: []Name{{Text: "Darcy", At: 500}}},
	}}
	if early, total, unchecked := g.earlyLines(); early != 3 || total != 5 || unchecked {
		t.Fatalf("early %d of %d, unchecked %v", early, total, unchecked)
	}
}

func TestTheEarlyNamesCheckHasABudget(t *testing.T) {
	g := &Guide{}
	name := []Name{}
	for i := 0; i < 200; i++ {
		name = append(name, Name{Text: "The " + strings.Repeat("The ", 30) + fmt.Sprint(i), At: 1})
	}
	line := Line{Through: 0, Text: strings.Repeat("The ", 120)}
	for i := 0; i < 500; i++ {
		g.Entities = append(g.Entities, Entity{Names: name, Lines: []Line{line, line, line, line}})
	}
	if _, _, unchecked := g.earlyLines(); !unchecked {
		t.Fatal("no budget")
	}
}

func TestTheShapeIsCheckedBeforeAnythingIsBuilt(t *testing.T) {
	deep := `{"format":"bookorbit-story-guide","x":` + strings.Repeat("[", 20) + strings.Repeat("]", 20) + `}`
	refused(t, []byte(deep), Damaged)
	wide := `{"format":"bookorbit-story-guide","guide":{"entities":[` + strings.Repeat("1,", maxContainerItems) + `1]}}`
	refused(t, []byte(wide), TooLarge)
	m := fixtureJSON(t)
	many := make([]any, 0, maxContainerItems-1)
	for len(many) < cap(many) {
		member := map[string]any{}
		for k := 0; k < 45; k++ {
			member[fmt.Sprint(k)] = k
		}
		many = append(many, member)
	}
	m["padding"] = many
	refused(t, pack(t, m), TooLarge)
}

func TestNamesStayOnOneLine(t *testing.T) {
	m := fixtureJSON(t)
	entity := entities(m)[0].(map[string]any)
	entity["name"] = "Doctor\nof Medicine"
	entity["lines"].([]any)[0].(map[string]any)["text"] = "First line\nSecond line"
	m["book"].(map[string]any)["title"] = "A Study\nin Scarlet"
	g, err := Read(pack(t, m), options)
	if err != nil {
		t.Fatal(err)
	}
	if g.Entities[0].Name != "Doctor of Medicine" || g.Book.Title != "A Study in Scarlet" {
		t.Fatalf("name %q title %q", g.Entities[0].Name, g.Book.Title)
	}
	if !strings.Contains(g.Entities[0].Lines[0].Text, "\n") {
		t.Fatal("prose lost its line break")
	}
}

func TestDisguisedLinksAreFound(t *testing.T) {
	for _, text := range []string{"piratebooks.to", "evil[.]com", "evil (dot) net", "see evil dot org", "mail me at a@b.co", "пример.рф", "WWW.EXAMPLE.ORG", "evil．com"} {
		if !hasLink(text) {
			t.Errorf("%q not found", text)
		}
	}
	for _, text := range []string{"Holmes met Watson. Then they left.", "It was 3.14 miles away", "Mr. Sherlock Holmes", "e.g. the doctor"} {
		if hasLink(text) {
			t.Errorf("%q taken for a link", text)
		}
	}
}

func TestOnlyFullAddressesCountInsideAGuide(t *testing.T) {
	for _, text := range []string{"see https://example.org", "WWW.EXAMPLE.ORG", "mail me at a@b.co", "bit.ly/3xYz", "evil[.]com/deal", "www dot evil dot org"} {
		if !hasAddress(text) {
			t.Errorf("%q not found", text)
		}
	}
	for _, text := range []string{"Backstage.com", "She reads Backstage.com daily.", "a red dot on the map", "他走了。然后", "at 5 p.m./6 p.m."} {
		if hasAddress(text) {
			t.Errorf("%q taken for an address", text)
		}
	}
}

func TestASiteNameHoldsAGuideOnlyWherePagesShowIt(t *testing.T) {
	m := fixtureJSON(t)
	entities(m)[0].(map[string]any)["name"] = "Backstage.com"
	g, err := Read(pack(t, m), options)
	if err != nil {
		t.Fatal(err)
	}
	if reasons := g.Check().Reasons(); len(reasons) != 0 {
		t.Fatalf("reasons %v", reasons)
	}
	m = fixtureJSON(t)
	m["book"].(map[string]any)["title"] = "Free at piratebooks.to"
	if g, err = Read(pack(t, m), options); err != nil {
		t.Fatal(err)
	}
	if reasons := g.Check().Reasons(); len(reasons) != 1 || reasons[0] != "links" {
		t.Fatalf("reasons %v", reasons)
	}
}

func TestTooMuchTextIsRefused(t *testing.T) {
	m := fixtureJSON(t)
	var summaries []any
	for i := 0; i < 200; i++ {
		summaries = append(summaries, map[string]any{"through": 0, "text": fmt.Sprintf("Summary %d", i)})
	}
	guide(m)["summaries"] = summaries
	refused(t, pack(t, m), Implausible)

	m = fixtureJSON(t)
	m["book"].(map[string]any)["letters"] = 16_000
	m["book"].(map[string]any)["words"] = 3_000
	if _, err := Read(pack(t, m), options); err == nil {
		t.Fatal("a guide longer than its book was taken")
	}
}

func TestChecksFixesBeforeDiscardingThem(t *testing.T) {
	cases := []struct {
		name   string
		change func(map[string]any)
		reason Reason
	}{
		{"fixes must be a list", func(m map[string]any) { m["fixes"] = "none" }, Damaged},
		{"fix count", func(m map[string]any) { m["fixes"] = make([]any, maxFixes+1) }, TooLarge},
		{"rename needs a name", func(m map[string]any) {
			m["fixes"].([]any)[0].(map[string]any)["data"] = map[string]any{}
		}, Damaged},
		{"line needs a starting place", func(m map[string]any) {
			m["fixes"].([]any)[1].(map[string]any)["from"] = nil
		}, Damaged},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := fixtureJSON(t)
			tc.change(m)
			refused(t, pack(t, m), tc.reason)
		})
	}
}

func TestCanonicalFileChecksUnpackedSize(t *testing.T) {
	g := &Guide{Book: Book{Title: strings.Repeat("a", MaxUnpackedBytes)}}
	_, err := g.File()
	var fileErr *Error
	if !errors.As(err, &fileErr) || fileErr.Reason != TooLarge {
		t.Fatalf("expected unpacked size refusal, got %v", err)
	}
}

func TestCanonicalFileChecksCompressedSize(t *testing.T) {
	input := make([]byte, MaxFileBytes+256*1024)
	rand.New(rand.NewSource(1)).Read(input)
	g := &Guide{Book: Book{Title: base64.StdEncoding.EncodeToString(input)}}
	_, err := g.File()
	var fileErr *Error
	if !errors.As(err, &fileErr) || fileErr.Reason != TooLarge || !strings.HasPrefix(fileErr.Message, "the rewritten file has") {
		t.Fatalf("expected compressed size refusal, got %v", err)
	}
}
