// Package guidefile reads, checks and rewrites `.storyguide` files, the open format BookOrbit
// exports story guides in. The reader follows BookOrbit's own (server/src/modules/story-guides/
// sharing/guide-file-reader.ts) and is stricter where a shared hub has more to fear than one
// server: see Read.
package guidefile

const (
	Format    = "bookorbit-story-guide"
	Version   = 1
	MinReader = 1
	Fold      = 1
	Extension = ".storyguide"

	// MaxFileBytes and MaxUnpackedBytes are BookOrbit's own import limits: the hub must take every
	// file BookOrbit takes, and nothing larger.
	MaxFileBytes     = 2 * 1024 * 1024
	MaxUnpackedBytes = 16 * 1024 * 1024

	maxEntities      = 10_000
	maxNames         = 200
	maxJoins         = 100
	maxLines         = 2_000
	maxTies          = 5_000
	maxQuotes        = 10
	maxSummaries     = 2_000
	maxChapters      = 5_000
	maxNameLength    = 200
	maxLineLength    = 500
	maxProfileLength = 3_000
	maxSummaryLength = 4_000
	maxKeyLength     = 400
	maxKindLength    = 40
	maxTitleLength   = 500
	maxHints         = 20
	maxModelLength   = 200

	landmarksMax  = 100_000
	spotsMax      = 200_000
	landmarkStep  = 250
	minLandmarks  = 60
	windowLetters = 60
	spotLetters   = 24
	SketchSize    = 64
	maxLetters    = landmarksMax * landmarkStep

	// BookOrbit refuses a file when more than 5% of its items make no sense. A file its own writer
	// made has none, so the hub allows far fewer.
	maxDroppedShare = 0.01
	// Spots no item points at carry nothing a reader can use, only bytes.
	maxUnusedSpotShare = 0.01
	maxUnusedSpotsFree = 5

	// The shape of the JSON, checked before anything is built from it: how deep it nests, how many
	// values one list or object holds, and how many values there are in all. A real guide stays far
	// below each, and the decoded file then fits in memory on a small server.
	maxDepth          = 16
	maxContainerItems = maxEntities
	maxValues         = 400_000

	// A guide points at a passage every few hundred letters at most: more spots than this are a way
	// of carrying bytes. Summaries cover a chapter or a part of one, and everything a guide says
	// together is never longer than a few times the book.
	spotsPerLetters     = 40
	spotsFree           = 2_000
	summariesPerChapter = 10
	summariesFree       = 20
	proseTimesLetters   = 4
	proseFree           = 200_000
)
