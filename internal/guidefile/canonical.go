package guidefile

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"hash/fnv"
	"strings"
	"unicode"
)

type canonicalGuide struct {
	Pipeline  string   `json:"pipeline"`
	BuiltOn   string   `json:"builtOn"`
	Models    Models   `json:"models"`
	Coverage  float64  `json:"coverage"`
	Entities  []Entity `json:"entities"`
	Ties      []Tie    `json:"ties"`
	Summaries *[]Line  `json:"summaries,omitempty"`
}

type canonicalText struct {
	Fold     int       `json:"fold"`
	Sketch   string    `json:"sketch"`
	Marks    string    `json:"marks"`
	Spots    string    `json:"spots"`
	Chapters []Chapter `json:"chapters"`
}

type canonicalBook struct {
	Book
	Title *string `json:"title"`
}

type canonicalFile struct {
	Format     string         `json:"format"`
	Version    int            `json:"version"`
	MinReader  int            `json:"minReader"`
	ExportedOn *string        `json:"exportedOn"`
	App        *App           `json:"app,omitempty"`
	Book       canonicalBook  `json:"book"`
	Guide      canonicalGuide `json:"guide"`
	Text       canonicalText  `json:"text"`
	Fixes      []struct{}     `json:"fixes"`
}

func (g *Guide) canonicalParts() (canonicalGuide, canonicalText) {
	return canonicalGuide{
			Pipeline: g.Pipeline, BuiltOn: g.BuiltOn, Models: g.Models, Coverage: g.Coverage,
			Entities: g.Entities, Ties: g.Ties, Summaries: g.Summaries,
		}, canonicalText{
			Fold:     Fold,
			Sketch:   base64.StdEncoding.EncodeToString(packSketch(g.Sketch)),
			Marks:    base64.StdEncoding.EncodeToString(packLandmarks(g.Marks)),
			Spots:    base64.StdEncoding.EncodeToString(packSpots(g.Spots)),
			Chapters: g.Chapters,
		}
}

// File is the guide as the hub serves it: only what the hub understood, without fixes, packed the
// same way every time.
func (g *Guide) File() ([]byte, error) {
	guide, text := g.canonicalParts()
	file := canonicalFile{
		Format: Format, Version: Version, MinReader: MinReader, App: g.App, Book: canonicalBook{Book: g.Book},
		Guide: guide, Text: text, Fixes: []struct{}{},
	}
	if g.ExportedOn != "" {
		file.ExportedOn = &g.ExportedOn
	}
	if g.Book.Title != "" {
		file.Book.Title = &g.Book.Title
	}
	var data bytes.Buffer
	encoder := json.NewEncoder(&data)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(file); err != nil {
		return nil, err
	}
	payload := bytes.TrimSuffix(data.Bytes(), []byte{'\n'})
	if len(payload) > MaxUnpackedBytes {
		return nil, fail(TooLarge, "the rewritten guide is too large when unpacked")
	}
	var out bytes.Buffer
	zw, err := gzip.NewWriterLevel(&out, gzip.BestCompression)
	if err != nil {
		return nil, err
	}
	if _, err := zw.Write(payload); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	if out.Len() > MaxFileBytes {
		return nil, fail(TooLarge, "the rewritten file has %d bytes", out.Len())
	}
	return out.Bytes(), nil
}

// ContentHash is the same for two files that hold the same guide for the same text, whatever their
// book details, export day or fixes.
func (g *Guide) ContentHash() string {
	guide, text := g.canonicalParts()
	data, _ := json.Marshal(struct {
		Guide canonicalGuide `json:"guide"`
		Text  canonicalText  `json:"text"`
	}{guide, text})
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// SignatureSize is the number of hashes in a lines signature.
const SignatureSize = 64

// Signature is a MinHash of the runs of three words in everything a guide says, so that a copy is
// found as one even with words changed here and there. Guides that models wrote apart share few
// such runs beyond names.
type Signature [SignatureSize]uint32

// Similarity estimates the share of word runs two guides have in common, 0 to 1.
func (s Signature) Similarity(other Signature) float64 {
	same := 0
	for i := range s {
		if s[i] == other[i] {
			same++
		}
	}
	return float64(same) / SignatureSize
}

func (s Signature) Bytes() []byte {
	out := make([]byte, 0, SignatureSize*4)
	for _, h := range s {
		out = append(out, byte(h>>24), byte(h>>16), byte(h>>8), byte(h))
	}
	return out
}

// bandRows is how many hashes of a signature make one band. Two guides that share any band are
// compared in full: with 32 bands of 2, guides sharing 60% of their lines almost always share one.
const bandRows = 2

// Bands index a signature, so that guides like it can be found among all others without comparing
// each.
func (s Signature) Bands() []int64 {
	bands := make([]int64, 0, SignatureSize/bandRows)
	for i := 0; i < SignatureSize; i += bandRows {
		value := uint64(s[i])<<32 | uint64(s[i+1])
		bands = append(bands, int64(splitmix(value^uint64(i)*0x9e3779b97f4a7c15)>>1))
	}
	return bands
}

func SignatureFrom(data []byte) (Signature, bool) {
	var s Signature
	if len(data) != SignatureSize*4 {
		return s, false
	}
	for i := range s {
		s[i] = uint32(data[i*4])<<24 | uint32(data[i*4+1])<<16 | uint32(data[i*4+2])<<8 | uint32(data[i*4+3])
	}
	return s, true
}

func splitmix(x uint64) uint64 {
	x += 0x9e3779b97f4a7c15
	x = (x ^ (x >> 30)) * 0xbf58476d1ce4e5b9
	x = (x ^ (x >> 27)) * 0x94d049bb133111eb
	return x ^ (x >> 31)
}

// shingleWords is how many words make one run.
const shingleWords = 3

// wordsOf are the words of a text in lower case, with everything else left out.
func wordsOf(text string) []string {
	return strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) })
}

// Lines signs the runs of words in the lines, profiles and summaries of a guide. It also says how
// many different runs there were: a signature of a handful proves nothing.
func (g *Guide) Lines() (Signature, int) {
	var s Signature
	for i := range s {
		s[i] = ^uint32(0)
	}
	seen := map[uint64]bool{}
	addRun := func(run []string) {
		h := fnv.New64a()
		for _, word := range run {
			h.Write([]byte(word))
			h.Write([]byte{0})
		}
		sum := h.Sum64()
		if seen[sum] {
			return
		}
		seen[sum] = true
		for i := range s {
			if v := uint32(splitmix(sum ^ uint64(i)*0x9e3779b97f4a7c15)); v < s[i] {
				s[i] = v
			}
		}
	}
	add := func(lines []Line) {
		for _, line := range lines {
			words := wordsOf(line.Text)
			if len(words) < shingleWords {
				if len(words) > 0 {
					addRun(words)
				}
				continue
			}
			for i := 0; i+shingleWords <= len(words); i++ {
				addRun(words[i : i+shingleWords])
			}
		}
	}
	for _, entity := range g.Entities {
		add(entity.Lines)
		add(deref(entity.Profiles))
		for _, join := range entity.Joins {
			add(join.Lines)
			add(deref(join.Profiles))
		}
	}
	add(deref(g.Summaries))
	return s, len(seen)
}

// Facts are what a page says about a guide without showing any of it.
type Facts struct {
	People    int
	Places    int
	Groups    int
	Terms     int
	Ties      int
	Summaries int
}

func (g *Guide) Facts() Facts {
	f := Facts{Ties: len(g.Ties), Summaries: len(deref(g.Summaries))}
	for _, entity := range g.Entities {
		switch entity.Kind {
		case "character":
			f.People++
		case "place":
			f.Places++
		case "group":
			f.Groups++
		default:
			f.Terms++
		}
	}
	return f
}

func deref(lines *[]Line) []Line {
	if lines == nil {
		return nil
	}
	return *lines
}
