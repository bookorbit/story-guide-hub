package web

import (
	"fmt"
	"strings"
	"time"

	"github.com/bookorbit/story-guide-hub/internal/hub"
	"github.com/bookorbit/story-guide-hub/internal/store"
)

// The views below are the whole of what a page is told. They are written into the page as JSON for
// its script to draw, so a store record is never passed on as it is: each field is picked by hand.

type userView struct {
	Login  string `json:"login"`
	Avatar string `json:"avatar,omitempty"`
	Admin  bool   `json:"admin,omitempty"`
}

// model is one model that built a guide, with the slot BookOrbit gave it.
type model struct {
	Name string `json:"name"`
	Role string `json:"role"`
}

type titleView struct {
	Title   string   `json:"title"`
	Authors []string `json:"authors,omitempty"`
	Series  string   `json:"series,omitempty"`
}

type bookCard struct {
	ID string `json:"id"`
	titleView
	Language      string  `json:"language"`
	Models        []model `json:"models,omitempty"`
	Coverage      int     `json:"coverage"`
	Guides        int     `json:"guides"`
	Confirmations int64   `json:"confirmations"`
}

type guideRow struct {
	ID            string  `json:"id"`
	Publisher     string  `json:"publisher"`
	Avatar        string  `json:"avatar,omitempty"`
	Models        []model `json:"models,omitempty"`
	People        int     `json:"people"`
	Places        int     `json:"places"`
	Summaries     int     `json:"summaries"`
	Coverage      int     `json:"coverage"`
	BuiltOn       string  `json:"builtOn"`
	Confirmations int64   `json:"confirmations"`
	Downloads     int64   `json:"downloads"`
}

type guideDetail struct {
	guideRow
	titleView
	BookID        string   `json:"bookId"`
	Status        string   `json:"status"`
	HeldBecause   string   `json:"heldBecause,omitempty"`
	PublishedOn   string   `json:"publishedOn"`
	Groups        int      `json:"groups"`
	Terms         int      `json:"terms"`
	Relationships int      `json:"relationships"`
	Language      string   `json:"language"`
	Chapters      int      `json:"chapters"`
	Words         int64    `json:"words"`
	Pipeline      string   `json:"pipeline"`
	Size          string   `json:"size"`
	ISBNs         []string `json:"isbns,omitempty"`
}

type ownGuide struct {
	ID            string   `json:"id"`
	Title         string   `json:"title"`
	Authors       []string `json:"authors,omitempty"`
	Language      string   `json:"language,omitempty"`
	Status        string   `json:"status"`
	HeldBecause   string   `json:"heldBecause,omitempty"`
	PublishedOn   string   `json:"publishedOn"`
	Confirmations int64    `json:"confirmations"`
	Downloads     int64    `json:"downloads"`
}

type homeView struct {
	Counts     countsView `json:"counts"`
	Recent     []bookCard `json:"recent"`
	Languages  []string   `json:"languages,omitempty"`
	MinAgeDays int        `json:"minAgeDays"`
}

type countsView struct {
	Books  int64 `json:"books"`
	Guides int64 `json:"guides"`
}

type communityView struct {
	Counts        countsView                 `json:"counts"`
	Publishers    int64                      `json:"publishers"`
	Downloads     int64                      `json:"downloads"`
	Confirmations int64                      `json:"confirmations"`
	Confirmed     []communityRank            `json:"confirmed,omitempty"`
	Downloaded    []communityRank            `json:"downloaded,omitempty"`
	Untested      []communityGuideView       `json:"untested,omitempty"`
	Contributors  []communityContributorView `json:"contributors,omitempty"`
	Snapshot      string                     `json:"snapshot"`
}

type communityGuideView struct {
	ID      string   `json:"id"`
	Title   string   `json:"title"`
	Authors []string `json:"authors,omitempty"`
}

type communityRank struct {
	communityGuideView
	Rank  int   `json:"rank"`
	Count int64 `json:"count"`
}

type communityContributorView struct {
	Login         string `json:"login"`
	Guides        int64  `json:"guides"`
	Confirmations int64  `json:"confirmations"`
}

func communityViewOf(data store.Community, now time.Time) communityView {
	out := communityView{
		Counts:     countsView{Books: data.Books, Guides: data.Guides},
		Publishers: data.Publishers, Downloads: data.Downloads, Confirmations: data.Confirmations,
		Confirmed: communityRanks(data.Confirmed), Downloaded: communityRanks(data.Downloaded),
		Snapshot: now.UTC().Format("Jan 2, 2006"),
	}
	for _, guide := range data.Untested {
		out.Untested = append(out.Untested, communityGuideViewOf(guide))
	}
	for _, contributor := range data.Contributors {
		out.Contributors = append(out.Contributors, communityContributorView{
			Login: contributor.Login, Guides: contributor.Guides, Confirmations: contributor.Confirmations,
		})
	}
	return out
}

func communityGuideViewOf(g store.CommunityGuide) communityGuideView {
	return communityGuideView{ID: g.PublicID, Title: g.Title, Authors: g.Authors}
}

func communityRanks(guides []store.CommunityGuide) []communityRank {
	var out []communityRank
	rank := 1
	for i, g := range guides {
		if i > 0 && guides[i-1].Count != g.Count {
			rank = i + 1
		}
		out = append(out, communityRank{communityGuideView: communityGuideViewOf(g), Rank: rank, Count: g.Count})
	}
	return out
}

type searchView struct {
	Query     string     `json:"query"`
	Lang      string     `json:"lang"`
	Sort      string     `json:"sort"`
	Languages []string   `json:"languages"`
	Books     []bookCard `json:"books"`
	Page      int        `json:"page"`
	Prev      string     `json:"prev,omitempty"`
	Next      string     `json:"next,omitempty"`
}

type bookView struct {
	Book       bookHead   `json:"book"`
	ISBNs      []string   `json:"isbns,omitempty"`
	MaxPerBook int        `json:"maxPerBook"`
	Guides     []guideRow `json:"guides"`
}

type bookHead struct {
	ID string `json:"id"`
	titleView
	Language string `json:"language,omitempty"`
	Guides   int    `json:"guides"`
}

type guideView struct {
	Guide     guideDetail    `json:"guide"`
	Own       bool           `json:"own"`
	Confirmed bool           `json:"confirmed"`
	Reported  bool           `json:"reported"`
	Reasons   []reportReason `json:"reasons"`
	// Admin is there only for an admin.
	Admin *adminGuide `json:"admin,omitempty"`
}

type adminView struct {
	Counts  adminCounts     `json:"counts"`
	Waiting []adminRow      `json:"waiting"`
	More    bool            `json:"more"`
	Banned  []bannedAccount `json:"banned"`
}

type adminCounts struct {
	People int64  `json:"people"`
	Books  int64  `json:"books"`
	Public int64  `json:"public"`
	Held   int64  `json:"held"`
	Hidden int64  `json:"hidden"`
	Banned int64  `json:"banned"`
	Stored string `json:"stored"`
}

// adminRow is a guide that waits for an admin: held, hidden or reported.
type adminRow struct {
	ID          string        `json:"id"`
	Title       string        `json:"title"`
	Authors     []string      `json:"authors,omitempty"`
	Language    string        `json:"language,omitempty"`
	Publisher   string        `json:"publisher"`
	Status      string        `json:"status"`
	Why         string        `json:"why,omitempty"`
	PublishedOn string        `json:"publishedOn"`
	Reports     []reportCount `json:"reports,omitempty"`
}

type reportCount struct {
	Label string `json:"label"`
	Count int    `json:"count"`
}

type adminGuide struct {
	Why              string        `json:"why,omitempty"`
	Reports          []reportCount `json:"reports,omitempty"`
	PublisherBanned  bool          `json:"publisherBanned"`
	PublisherIsAdmin bool          `json:"publisherIsAdmin"`
}

type bannedAccount struct {
	// Account is the GitHub id, which an unban names.
	Account int64  `json:"account"`
	Login   string `json:"login"`
	Reason  string `json:"reason"`
}

type uploadView struct {
	Languages []string `json:"languages"`
}

type bookOrbitConnectView struct {
	Pair      string `json:"pair,omitempty"`
	Origin    string `json:"origin,omitempty"`
	Connected bool   `json:"connected,omitempty"`
}

type bookOrbitResultView struct {
	Pair  string `json:"pair,omitempty"`
	Proof string `json:"proof,omitempty"`
	Grant string `json:"grant,omitempty"`
	Login string `json:"login,omitempty"`
	State string `json:"state,omitempty"`
}

type refusedView struct {
	Refused  bool   `json:"refused"`
	Message  string `json:"message"`
	Existing string `json:"existing,omitempty"`
}

type publishedView struct {
	Outcome      string         `json:"outcome"`
	Public       bool           `json:"public,omitempty"`
	UnderReview  bool           `json:"underReview,omitempty"`
	Replaced     bool           `json:"replaced"`
	FixesRemoved int            `json:"fixesRemoved"`
	Dropped      int            `json:"dropped"`
	Guide        publishedGuide `json:"guide"`
}

type publishedGuide struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	HeldBecause string `json:"heldBecause,omitempty"`
}

type mineView struct {
	Guides []ownGuide `json:"guides"`
}

type aboutView struct {
	Languages          []string `json:"languages"`
	Contact            string   `json:"contact,omitempty"`
	MinAgeDays         int      `json:"minAgeDays"`
	MaxPerBook         int      `json:"maxPerBook"`
	ReportsToHide      int      `json:"reportsToHide"`
	UploadsPerIPDay    int      `json:"uploadsPerIPDay"`
	DownloadsPerIPDay  int      `json:"downloadsPerIPDay"`
	UploadsPerUserHour int      `json:"uploadsPerUserHour"`
	UploadsPerUserDay  int      `json:"uploadsPerUserDay"`
}

type signInView struct {
	Return     string `json:"return"`
	MinAgeDays int    `json:"minAgeDays"`
}

func userViewOf(u *store.User) *userView {
	if u == nil {
		return nil
	}
	return &userView{Login: u.Login, Avatar: u.AvatarURL}
}

func titleViewOf(g store.Guide) titleView {
	series := g.SeriesName
	if series != "" && g.SeriesIndex != "" {
		series += " #" + g.SeriesIndex
	}
	return titleView{Title: g.Title, Authors: g.Authors, Series: series}
}

func bookCards(books []store.Book) []bookCard {
	cards := make([]bookCard, 0, len(books))
	for _, b := range books {
		cards = append(cards, bookCard{
			ID: b.PublicID, titleView: titleViewOf(b.Lead), Language: b.Lead.Language,
			Models: modelsOf(b.Lead), Coverage: int(b.Lead.Coverage*100 + 0.5), Guides: b.Guides, Confirmations: b.Confirmations,
		})
	}
	return cards
}

func guideRowOf(g store.Guide) guideRow {
	return guideRow{
		ID: g.PublicID, Publisher: g.Publisher, Avatar: g.PublisherAvatar, Models: modelsOf(g),
		People: g.People, Places: g.Places, Summaries: g.Summaries, Coverage: int(g.Coverage*100 + 0.5),
		BuiltOn: humanDay(g.BuiltOn), Confirmations: g.Confirmations, Downloads: g.Downloads,
	}
}

func guideDetailOf(g store.Guide) guideDetail {
	return guideDetail{
		guideRow: guideRowOf(g), titleView: titleViewOf(g),
		BookID: g.BookPublicID, Status: string(g.Status), HeldBecause: heldBecause(g), PublishedOn: humanDate(g.CreatedAt),
		Groups: g.Groups, Terms: g.Terms, Relationships: g.Ties, Language: g.Language, Chapters: g.Chapters,
		Words: g.Words, Pipeline: g.Pipeline, Size: humanBytes(g.Bytes), ISBNs: g.ISBNs,
	}
}

func ownGuides(guides []store.Guide) []ownGuide {
	out := make([]ownGuide, 0, len(guides))
	for _, g := range guides {
		out = append(out, ownGuide{
			ID: g.PublicID, Title: g.Title, Authors: g.Authors, Language: g.Language, Status: string(g.Status),
			HeldBecause: heldBecause(g), PublishedOn: humanDate(g.CreatedAt), Confirmations: g.Confirmations, Downloads: g.Downloads,
		})
	}
	return out
}

func publishedViewOf(result *hub.Result) publishedView {
	return publishedView{
		Outcome: string(result.Outcome), Public: result.Guide.Status == store.Active, Replaced: result.Replaced != "",
		UnderReview:  result.Guide.Status == store.Held || result.Guide.Status == store.Hidden,
		FixesRemoved: result.FixesRemoved, Dropped: result.Dropped,
		Guide: publishedGuide{ID: result.Guide.PublicID, Title: result.Guide.Title, HeldBecause: heldBecause(*result.Guide)},
	}
}

// modelsOf are the models that built a guide, the careful one first, each once.
func modelsOf(g store.Guide) []model {
	switch {
	case g.ModelCareful != "" && g.ModelCareful == g.ModelFast:
		return []model{{g.ModelCareful, "careful and fast"}}
	case g.ModelCareful != "" && g.ModelFast != "":
		return []model{{g.ModelCareful, "careful"}, {g.ModelFast, "fast"}}
	case g.ModelCareful != "":
		return []model{{g.ModelCareful, "careful"}}
	case g.ModelFast != "":
		return []model{{g.ModelFast, "fast"}}
	}
	return nil
}

var heldText = map[string]string{
	"links":           "it has a web or email address in it",
	"early-names":     "some lines name people before the book introduces them",
	"reports":         "people reported it",
	"unchecked":       "it is too large to check automatically",
	"odd-fingerprint": "the fingerprint of its book's text looks unusual",
}

func heldReasons(reason string) string {
	var out []string
	for _, code := range strings.Split(reason, ",") {
		if text, ok := heldText[code]; ok {
			out = append(out, text)
		} else if code != "" {
			out = append(out, "a moderator is looking at it")
		}
	}
	return strings.Join(out, "; ")
}

// heldBecause says why a guide is not public. A public guide's reason is nobody's business.
func heldBecause(g store.Guide) string {
	if g.Status == store.Active {
		return ""
	}
	return heldReasons(g.StatusReason)
}

// adminWhy is why a guide is not public as an admin reads it: the hub's own codes in words, and a
// reason somebody typed on the command line as it is.
func adminWhy(g store.Guide) string {
	if g.Status == store.Active {
		return ""
	}
	codes := strings.Split(g.StatusReason, ",")
	for i, code := range codes {
		if text, ok := heldText[code]; ok {
			codes[i] = text
		} else if code == adminReason {
			codes[i] = "an admin hid it"
		}
	}
	return strings.Join(codes, "; ")
}

// reportCounts are open reports by reason, in the order the report form lists the reasons.
func reportCounts(byReason map[string]int) []reportCount {
	var out []reportCount
	for _, reason := range reportReasons {
		if n := byReason[reason.Code]; n > 0 {
			out = append(out, reportCount{Label: reason.Label, Count: n})
		}
	}
	return out
}

// adminQueue is everything waiting for an admin, each guide once: held and hidden ones first, then
// public ones with open reports.
func adminQueue(waiting []store.Guide, reports []store.ReportSummary) []adminRow {
	rows := make([]adminRow, 0, len(waiting)+len(reports))
	at := map[string]int{}
	add := func(g store.Guide) int {
		i, ok := at[g.PublicID]
		if !ok {
			i, at[g.PublicID] = len(rows), len(rows)
			rows = append(rows, adminRow{
				ID: g.PublicID, Title: g.Title, Authors: g.Authors, Language: g.Language, Publisher: g.Publisher, Status: string(g.Status),
				Why: adminWhy(g), PublishedOn: humanDate(g.CreatedAt),
			})
		}
		return i
	}
	for _, g := range waiting {
		add(g)
	}
	for _, report := range reports {
		i := add(report.Guide)
		rows[i].Reports = reportCounts(report.Reasons)
	}
	return rows
}

func humanBytes(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%d KB", (n+512)/(1<<10))
	default:
		return fmt.Sprintf("%d bytes", n)
	}
}

func humanDate(t time.Time) string { return t.UTC().Format("2 Jan 2006") }

func humanDay(s string) string {
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		return s
	}
	return t.Format("2 Jan 2006")
}
