package web

import (
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/bookorbit/story-guide-hub/internal/store"
)

const perPage = 20

func (s *Server) home(w http.ResponseWriter, r *http.Request) {
	counts, err := s.store.Counts(r.Context())
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	recent, _, err := s.store.Search(r.Context(), store.SearchQuery{Sort: store.SortNewest, Limit: 12})
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	s.render(w, r, http.StatusOK, "home", pageData{Data: homeView{
		Counts:     countsView{Books: counts.Books, Guides: counts.Guides},
		Recent:     bookCards(recent),
		Languages:  s.cfg.Languages,
		MinAgeDays: int(s.cfg.MinAccountAge.Hours() / 24),
	}})
}

func (s *Server) community(w http.ResponseWriter, r *http.Request) {
	data, err := s.store.Community(r.Context())
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	s.render(w, r, http.StatusOK, "community", pageData{Title: "Community", Data: communityViewOf(data, s.now())})
}

func (s *Server) search(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	text := strings.TrimSpace(q.Get("q"))
	if utf8.RuneCountInString(text) > 200 {
		text = string([]rune(text)[:200])
	}
	language := q.Get("lang")
	if !slices.Contains(s.cfg.Languages, language) {
		language = ""
	}
	sort := q.Get("sort")
	if sort != store.SortConfirmed && sort != store.SortNewest {
		sort = store.SortRelevance
		if text == "" {
			sort = store.SortNewest
		}
	}
	page, err := strconv.Atoi(q.Get("page"))
	if err != nil || page < 1 {
		page = 1
	}
	if page > store.SearchOffsetMax/perPage+1 {
		s.fail(w, r, http.StatusBadRequest, "That page is too far in. Narrow the search instead.")
		return
	}
	books, more, err := s.store.Search(r.Context(), store.SearchQuery{Text: text, Language: language, Sort: sort, Offset: (page - 1) * perPage, Limit: perPage})
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	link := func(p int) string {
		v := url.Values{}
		if text != "" {
			v.Set("q", text)
		}
		if language != "" {
			v.Set("lang", language)
		}
		v.Set("sort", sort)
		v.Set("page", strconv.Itoa(p))
		return "/search?" + v.Encode()
	}
	data := searchView{Query: text, Lang: language, Sort: sort, Books: bookCards(books), Page: page, Languages: s.cfg.Languages}
	if page > 1 {
		data.Prev = link(page - 1)
	}
	if more && page*perPage <= store.SearchOffsetMax {
		data.Next = link(page + 1)
	}
	title := "Browse guides"
	if text != "" {
		title = "Search: " + text
	}
	s.render(w, r, http.StatusOK, "search", pageData{Title: title, Data: data})
}

func (s *Server) book(w http.ResponseWriter, r *http.Request) {
	book, guides, err := s.store.BookByPublicID(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		s.notFound(w, r)
		return
	}
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	data := bookView{
		Book:       bookHead{ID: book.PublicID, titleView: titleViewOf(book.Lead), Language: book.Lead.Language, Guides: book.Guides},
		MaxPerBook: s.cfg.MaxGuidesPerBook,
	}
	for _, g := range guides {
		data.Guides = append(data.Guides, guideRowOf(g))
		for _, code := range g.ISBNs {
			if !slices.Contains(data.ISBNs, code) {
				data.ISBNs = append(data.ISBNs, code)
			}
		}
	}
	s.render(w, r, http.StatusOK, "book", pageData{Title: book.Lead.Title, Data: data})
}

// visibleGuide is a guide somebody may see: an active one, or in any live state their own and,
// for an admin, anybody's. A moderator can also inspect archived metadata on the guide page.
func (s *Server) visibleGuide(w http.ResponseWriter, r *http.Request, archived bool) (*store.Guide, bool) {
	g, err := s.store.GuideByPublicID(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		s.notFound(w, r)
		return nil, false
	}
	if err != nil {
		s.serverError(w, r, err)
		return nil, false
	}
	user := visitOf(r).user
	own := user != nil && user.ID == g.UserID
	switch {
	case g.Status == store.Active, g.Status.Live() && (own || s.isAdmin(user)):
		return g, true
	case archived && s.isAdmin(user) && (g.Status == store.Removed || g.Status == store.Replaced):
		return g, true
	case g.Status == store.Replaced:
		if next, ok := strings.CutPrefix(g.StatusReason, "replaced by "); ok {
			w.Header().Set("Cache-Control", "no-store")
			http.Redirect(w, r, "/guides/"+url.PathEscape(next), http.StatusMovedPermanently)
			return nil, false
		}
	case !g.Status.Live():
		s.fail(w, r, http.StatusGone, "This guide was taken down.")
		return nil, false
	}
	s.notFound(w, r)
	return nil, false
}

func (s *Server) guide(w http.ResponseWriter, r *http.Request) {
	g, ok := s.visibleGuide(w, r, true)
	if !ok {
		return
	}
	user := visitOf(r).user
	data := guideView{Guide: guideDetailOf(*g), Own: g.Status.Live() && user != nil && user.ID == g.UserID, Reasons: reportReasons}
	if user != nil {
		confirmed, reported, err := s.store.Marks(r.Context(), user.ID, []int64{g.ID})
		if err != nil {
			s.serverError(w, r, err)
			return
		}
		data.Confirmed, data.Reported = confirmed[g.ID], reported[g.ID]
	}
	if s.isAdmin(user) {
		admin, err := s.adminGuideOf(r.Context(), g)
		if err != nil {
			s.serverError(w, r, err)
			return
		}
		data.Admin = admin
	}
	// The check is for the download, which only those who may see a guide that is not public get.
	captcha := ""
	if g.Status == store.Active || (g.Status.Live() && data.Admin != nil) {
		captcha = "guide"
	}
	s.render(w, r, http.StatusOK, "guide", pageData{Title: g.Title, Captcha: captcha, Data: data})
}

// downloadPage sends a link to a file to the guide's page, where the human check is.
func (s *Server) downloadPage(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, "/guides/"+url.PathEscape(r.PathValue("id")), http.StatusSeeOther)
}

func (s *Server) uploadPage(w http.ResponseWriter, r *http.Request) {
	captcha := ""
	if visitOf(r).user != nil {
		captcha = "upload"
	}
	s.render(w, r, http.StatusOK, "upload", pageData{Title: "Publish a guide", Captcha: captcha, Data: uploadView{Languages: s.cfg.Languages}})
}

func (s *Server) mine(w http.ResponseWriter, r *http.Request) {
	user := visitOf(r).user
	if user == nil {
		http.Redirect(w, r, "/signin?return=/me", http.StatusSeeOther)
		return
	}
	guides, err := s.store.GuidesOfUser(r.Context(), user.ID, 500)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	s.render(w, r, http.StatusOK, "mine", pageData{Title: "Your guides", Data: mineView{Guides: ownGuides(guides)}})
}

func (s *Server) about(w http.ResponseWriter, r *http.Request) {
	l := s.cfg.Limits
	s.render(w, r, http.StatusOK, "about", pageData{Title: "About", Data: aboutView{
		Languages: s.cfg.Languages, Contact: s.cfg.ContactEmail, MinAgeDays: int(s.cfg.MinAccountAge.Hours() / 24),
		MaxPerBook: s.cfg.MaxGuidesPerBook, ReportsToHide: s.cfg.ReportsToHide,
		UploadsPerIPDay: l.UploadsPerIPDay, DownloadsPerIPDay: l.DownloadsPerIPDay,
		UploadsPerUserHour: l.UploadsPerUserHour, UploadsPerUserDay: l.UploadsPerUserDay,
	}})
}
