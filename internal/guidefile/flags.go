package guidefile

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Flags are reasons to hold a guide for a person to look at before anyone can find it. None of
// them proves a guide is bad.
type Flags struct {
	// Texts with a web address or an email address in them: guides have no use for either. A bare
	// site name inside the guide is not counted.
	Links int
	// Lines that use a name with a word in it that no name of the guide has used yet, and lines
	// looked at. A guide that was built well has next to none; BookOrbit checks this again against
	// the book itself.
	EarlyLines int
	Lines      int
	// Unchecked: the guide was too large to look through for early names in the time allowed.
	Unchecked bool
	// OddFingerprint: the sketch is far smaller or larger than the length of the text makes likely.
	OddFingerprint bool
}

const (
	earlyShareMax = 0.02
	earlyLinesMin = 3
	// Word comparisons the early-names check may make. A real guide needs a few million at most; a
	// file built to make the check slow runs out and waits for a moderator instead.
	earlyBudget = 30_000_000
	// How far the largest sketch hash may be from what the length of the text predicts. A real text
	// lands within a fraction of it.
	fingerprintSlack = 4.0
)

// Reasons are the flags that hold a guide, as short codes.
func (f Flags) Reasons() []string {
	var reasons []string
	if f.Links > 0 {
		reasons = append(reasons, "links")
	}
	if f.EarlyLines >= earlyLinesMin && float64(f.EarlyLines) > float64(f.Lines)*earlyShareMax {
		reasons = append(reasons, "early-names")
	}
	if f.Unchecked {
		reasons = append(reasons, "unchecked")
	}
	if f.OddFingerprint {
		reasons = append(reasons, "odd-fingerprint")
	}
	return reasons
}

// Dots written so that a link survives filters: [.], (.), {dot}, " dot ", full-width and ideographic.
var disguisedDot = regexp.MustCompile(`(?i)\s*(?:\[\s*(?:\.|dot)\s*\]|\(\s*(?:\.|dot)\s*\)|\{\s*(?:\.|dot)\s*\}|\s+dot\s+)\s*|[\x{FF0E}\x{3002}\x{FE52}]`)

// What can only be an address: a scheme, www. or an email address.
const addresses = `\b(?:https?|ftp)://|\bwww\.|[\p{L}\p{N}._%+-]+@[\p{L}\p{N}-]+\.\p{L}{2,}`

var (
	// linkPattern also takes any two words joined by a dot with letters after it, which prose writes
	// with a space between.
	linkPattern = regexp.MustCompile(`(?i)(?:` + addresses + `|[\p{L}\p{N}][\p{L}\p{N}-]*\.\p{L}{2,})`)
	// addressPattern lets a bare site name pass, since books name sites, but not one with a path.
	addressPattern = regexp.MustCompile(`(?i)(?:` + addresses + `|[\p{L}\p{N}]\.[a-z]{2,}/[\p{L}\p{N}])`)
)

func hasLink(text string) bool { return found(linkPattern, text) }

func hasAddress(text string) bool { return found(addressPattern, text) }

func found(pattern *regexp.Regexp, text string) bool {
	return pattern.MatchString(disguisedDot.ReplaceAllString(text, "."))
}

// Check looks for what should hold a guide.
func (g *Guide) Check() Flags {
	var f Flags
	// The title, authors and series are shown on pages, so there even a bare site name counts.
	shown := append([]string{g.Book.Title}, g.Book.Authors...)
	if g.Book.Series != nil {
		shown = append(shown, g.Book.Series.Name)
	}
	for _, text := range shown {
		if hasLink(text) {
			f.Links++
		}
	}
	g.eachText(func(text string) {
		if hasAddress(text) {
			f.Links++
		}
	})
	f.EarlyLines, f.Lines, f.Unchecked = g.earlyLines()
	f.OddFingerprint = g.oddFingerprint()
	return f
}

// oddFingerprint compares the largest sketch hash with where the 64th smallest of that many
// random 48-bit hashes would lie.
func (g *Guide) oddFingerprint() bool {
	windows := float64(g.Book.Letters - windowLetters + 1)
	if windows < SketchSize || len(g.Sketch) < SketchSize {
		return false
	}
	expected := SketchSize / windows * float64(uint64(1)<<48)
	ratio := float64(g.Sketch[len(g.Sketch)-1]) / expected
	return ratio < 1/fingerprintSlack || ratio > fingerprintSlack
}

func (g *Guide) eachText(visit func(string)) {
	lines := func(lines []Line) {
		for _, line := range lines {
			visit(line.Text)
		}
	}
	for _, entity := range g.Entities {
		visit(entity.Name)
		for _, name := range entity.Names {
			visit(name.Text)
		}
		lines(entity.Lines)
		lines(deref(entity.Profiles))
		for _, join := range entity.Joins {
			visit(join.Name)
			for _, name := range join.Names {
				visit(name.Text)
			}
			lines(join.Lines)
			lines(deref(join.Profiles))
		}
	}
	for _, tie := range g.Ties {
		visit(tie.Label)
	}
	lines(deref(g.Summaries))
}

var wordPattern = regexp.MustCompile(`[\p{L}\p{N}](?:[\p{L}\p{N}\p{M}'’]*[\p{L}\p{N}\p{M}])?`)

func words(text string) []string {
	found := wordPattern.FindAllString(text, -1)
	for i, word := range found {
		word = strings.ReplaceAll(word, "’", "'")
		found[i] = strings.TrimSuffix(word, "'s")
	}
	return found
}

// judged are names that can only be names: several words, or one long word, starting in capitals.
func judged(name []string) bool {
	if len(name) == 0 {
		return false
	}
	first := []rune(name[0])
	if len(first) == 0 || !unicode.IsUpper(first[0]) {
		return false
	}
	return len(name) > 1 || len(first) >= 4
}

// Words that start a name in capitals without being part of what it tells.
var articles = map[string]bool{"the": true, "a": true, "an": true, "el": true, "la": true, "los": true, "las": true, "un": true, "una": true}

// earlyLines counts lines that use a name before the story can be expected to have printed it. A
// guide says where it came to know somebody by a name, which can be long after the book first prints
// the words in it, so a name is early only for a word in it that no name has used by then. It gives
// up, saying so, when the work runs past its budget.
func (g *Guide) earlyLines() (early, total int, unchecked bool) {
	budget := earlyBudget
	// The first spot of each word of any name, whatever its case: "HUTCH" is also "Hutch".
	known := map[string]int{}
	byWord := map[string][][]string{}
	listed := map[string]bool{}
	note := func(names []Name) {
		for _, name := range names {
			budget--
			parts := words(name.Text)
			for _, part := range parts {
				budget--
				word := strings.ToLower(part)
				if at, ok := known[word]; !ok || name.At < at {
					known[word] = name.At
				}
			}
			if key := strings.Join(parts, " "); judged(parts) && !listed[key] {
				listed[key] = true
				byWord[parts[0]] = append(byWord[parts[0]], parts)
			}
		}
	}
	for _, entity := range g.Entities {
		note(entity.Names)
		for _, join := range entity.Joins {
			note(join.Names)
		}
	}
	// A name of one word that the guide also writes in lower case, such as "Chief", is too common to
	// judge by.
	common := map[string]bool{}
	g.eachText(func(text string) {
		for _, word := range words(text) {
			if first, _ := utf8.DecodeRuneInString(word); unicode.IsLower(first) {
				common[word] = true
			}
		}
	})
	news := func(name []string, through int) bool {
		for _, part := range name {
			first, _ := utf8.DecodeRuneInString(part)
			word := strings.ToLower(part)
			if unicode.IsUpper(first) && !articles[word] && known[word] > through && !(len(name) == 1 && common[word]) {
				return true
			}
		}
		return false
	}
	isEarly := func(line Line) bool {
		parts := words(line.Text)
		for i, word := range parts {
			if budget--; budget < 0 {
				return false
			}
			for _, name := range byWord[word] {
				if budget--; budget < 0 {
					return false
				}
				if i+len(name) > len(parts) {
					continue
				}
				match := true
				for j, part := range name {
					if budget--; budget < 0 {
						return false
					}
					if parts[i+j] != part {
						match = false
						break
					}
				}
				if match {
					budget -= len(name)
					if news(name, line.Through) {
						return true
					}
				}
			}
		}
		return false
	}
	check := func(lines []Line) {
		for _, line := range lines {
			if budget < 0 {
				return
			}
			total++
			if isEarly(line) {
				early++
			}
		}
	}
	for _, entity := range g.Entities {
		check(entity.Lines)
		check(deref(entity.Profiles))
		for _, join := range entity.Joins {
			check(join.Lines)
			check(deref(join.Profiles))
		}
	}
	check(deref(g.Summaries))
	return early, total, budget < 0
}
