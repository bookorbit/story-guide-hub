package web

import (
	"container/list"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/bookorbit/story-guide-hub/internal/guidefile"
	"github.com/bookorbit/story-guide-hub/internal/hub"
	"github.com/bookorbit/story-guide-hub/internal/store"
)

type reportReason struct {
	Code  string `json:"code"`
	Label string `json:"label"`
}

var reportReasons = []reportReason{
	{"wrong-book", "It is for another book or edition"},
	{"spoilers", "It gives away the story too early"},
	{"broken", "It does not import or shows nonsense"},
	{"offensive", "It has offensive content"},
	{"spam", "It is spam or advertising"},
	{"copyright", "It infringes copyright"},
	{"other", "Something else"},
}

func validReason(code string) bool {
	for _, reason := range reportReasons {
		if reason.Code == code {
			return true
		}
	}
	return false
}

const (
	day        = 24 * time.Hour
	checkWait  = 3 * time.Second
	smallForm  = 8 << 10
	fieldLimit = 4 << 10
)

// readSmallForm reads a form that carries no file.
func (s *Server) readSmallForm(w http.ResponseWriter, r *http.Request) bool {
	r.Body = http.MaxBytesReader(w, r.Body, smallForm)
	if err := r.ParseForm(); err != nil {
		s.fail(w, r, http.StatusBadRequest, "The form could not be read.")
		return false
	}
	return true
}

type uploadForm struct {
	csrf    string
	captcha string
	file    []byte
}

// readUpload reads the upload form part by part, with a limit on each, and nothing but its three fields.
func readUpload(r *http.Request) (*uploadForm, error) {
	reader, err := r.MultipartReader()
	if err != nil {
		return nil, err
	}
	form := &uploadForm{}
	for parts := 0; ; parts++ {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		if parts == 4 {
			return nil, errors.New("too many parts")
		}
		limit := int64(fieldLimit)
		if part.FormName() == "file" {
			limit = guidefile.MaxFileBytes
		}
		data, err := io.ReadAll(io.LimitReader(part, limit+1))
		if err != nil {
			return nil, err
		}
		if int64(len(data)) > limit {
			return nil, errTooLarge
		}
		switch part.FormName() {
		case "csrf":
			form.csrf = string(data)
		case "cf-turnstile-response":
			form.captcha = string(data)
		case "file":
			form.file = data
		default:
			return nil, fmt.Errorf("unexpected field %q", part.FormName())
		}
	}
	return form, nil
}

var errTooLarge = errors.New("too large")

// upload reads a body only for somebody signed in, within their limits and with a check slot
// free, so parallel uploads can never hold more than a few files in memory.
func (s *Server) upload(w http.ResponseWriter, r *http.Request) {
	s.publishUpload(w, r, true)
}

func (s *Server) publishUpload(w http.ResponseWriter, r *http.Request, cookieAuth bool) {
	v := visitOf(r)
	if v.user == nil {
		s.fail(w, r, http.StatusUnauthorized, "Sign in first.")
		return
	}
	l := s.cfg.Limits
	if !s.allow(w, r, v.ipKey, s.rule("upload-ip", l.UploadsPerIPDay, day)) ||
		!s.allow(w, r, strconv.FormatInt(v.user.ID, 10), s.rule("upload-user-hour", l.UploadsPerUserHour, time.Hour), s.rule("upload-user-day", l.UploadsPerUserDay, day)) {
		return
	}
	timer := time.NewTimer(checkWait)
	defer timer.Stop()
	select {
	case s.checks <- struct{}{}:
		defer func() { <-s.checks }()
	case <-timer.C:
		w.Header().Set("Retry-After", "10")
		s.fail(w, r, http.StatusServiceUnavailable, "The hub is checking other guides right now. Try again in a few seconds.")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, guidefile.MaxFileBytes+64<<10)
	form, err := readUpload(r)
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.Is(err, errTooLarge) || errors.As(err, &maxErr) {
			s.render(w, r, http.StatusRequestEntityTooLarge, "uploaded", pageData{Title: "Not published", Data: refusalView(&hub.Refusal{Reason: string(guidefile.TooLarge)})})
			return
		}
		s.fail(w, r, http.StatusBadRequest, "The form could not be read.")
		return
	}
	// The site's own daily budget is only spent by uploads that passed every other check.
	if (cookieAuth && !s.signedIn(w, r, form.csrf)) || !s.captchaPassed(w, r, form.captcha, "upload") ||
		!s.allow(w, r, "site", s.rule("upload-site", l.UploadsSiteDay, day)) {
		return
	}
	if len(form.file) == 0 {
		s.fail(w, r, http.StatusBadRequest, "Choose a .storyguide file to publish.")
		return
	}
	result, err := s.hub.Publish(r.Context(), v.user, form.file)
	var refusal *hub.Refusal
	switch {
	case errors.As(err, &refusal):
		status := http.StatusUnprocessableEntity
		switch refusal.Reason {
		case hub.Duplicate, hub.Copy, hub.UnderReview:
			status = http.StatusConflict
		case hub.PublisherBanned:
			status = http.StatusForbidden
		case hub.StorageFull:
			status = http.StatusInsufficientStorage
		}
		s.render(w, r, status, "uploaded", pageData{Title: "Not published", Data: refusalView(refusal)})
	case err != nil:
		s.serverError(w, r, err)
	default:
		s.render(w, r, http.StatusOK, "uploaded", pageData{Title: "Published", Data: publishedViewOf(result)})
	}
}

// refusalView is a refusal as the page explains it. Only fixed sentences and checked codes reach
// the page; nothing of the file does.
func refusalView(refusal *hub.Refusal) refusedView {
	messages := map[string]string{
		string(guidefile.NotAGuide):    "This is not a .storyguide file. Export a guide from BookOrbit and publish that file.",
		string(guidefile.Damaged):      "The file is damaged or was changed by hand, so the hub cannot trust it.",
		string(guidefile.TooLarge):     "The file is too large. A guide file can be at most 2 MB, and 16 MB unpacked.",
		string(guidefile.NewerVersion): "This file was made by a newer BookOrbit than the hub understands yet.",
		string(guidefile.Language):     "Story guides are not available for books in this language.",
		string(guidefile.Padded):       "The file holds data the guide never uses. Only files exported by BookOrbit are accepted.",
		string(guidefile.Implausible):  "The file holds far more than a guide for a book of this size can. Only files exported by BookOrbit are accepted.",
		hub.Duplicate:                  "This exact guide is already on the hub.",
		hub.Copy:                       "This guide is a copy of one that is already on the hub.",
		hub.Removed:                    "A moderator removed this guide, or one it copies. It cannot be published again.",
		hub.UnderReview:                "Your guide for this book was hidden after reports and is waiting for a moderator. You can publish for this book again once that is settled.",
		hub.BookFull:                   "This book already has as many guides as a book can have.",
		hub.StorageFull:                "The hub has no room for more guides right now. Try again later.",
		hub.PublisherBanned:            "This account cannot publish guides.",
	}
	message, ok := messages[refusal.Reason]
	if !ok {
		message = "The guide could not be published."
	}
	view := refusedView{Refused: true, Message: message}
	if refusal.Existing != "" {
		view.Existing = "/guides/" + url.PathEscape(refusal.Existing)
	}
	return view
}

func (s *Server) download(w http.ResponseWriter, r *http.Request) {
	if !s.readSmallForm(w, r) {
		return
	}
	v := visitOf(r)
	if !s.allow(w, r, v.ipKey, s.rule("download-minute", s.cfg.Limits.DownloadsPerIPMinute, time.Minute), s.rule("download-day", s.cfg.Limits.DownloadsPerIPDay, day)) {
		return
	}
	if !s.captchaPassed(w, r, r.PostForm.Get("cf-turnstile-response"), "guide") {
		return
	}
	g, ok := s.visibleGuide(w, r, false)
	if !ok {
		return
	}
	path, err := s.hub.FilePath(g)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	file, err := os.Open(path)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "application/gzip")
	h.Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, downloadName(g)))
	h.Set("Content-Length", strconv.FormatInt(info.Size(), 10))
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-SHA256", g.FileHash)
	w.WriteHeader(http.StatusOK)
	if _, err := io.Copy(w, file); err == nil && g.Status == store.Active {
		s.downloads.count(g.ID, v.ipKey, s.now().UTC().Format("2006-01-02"))
	}
}

// downloadName is a file name from the title, in characters every system takes.
func downloadName(g *store.Guide) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(g.Title) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
			dash = false
		} else if !dash && b.Len() > 0 {
			b.WriteByte('-')
			dash = true
		}
		if b.Len() >= 60 {
			break
		}
	}
	name := strings.Trim(b.String(), "-")
	if name == "" {
		name = "guide"
	}
	return name + "-" + g.PublicID + guidefile.Extension
}

func (s *Server) guideAction(w http.ResponseWriter, r *http.Request, rule string, limit int, captcha bool) (*store.Guide, bool) {
	if !s.readSmallForm(w, r) || !s.signedIn(w, r, r.PostForm.Get("csrf")) {
		return nil, false
	}
	user := visitOf(r).user
	if !s.allow(w, r, strconv.FormatInt(user.ID, 10), s.rule(rule, limit, day)) {
		return nil, false
	}
	if captcha && !s.captchaPassed(w, r, r.PostForm.Get("cf-turnstile-response"), "guide") {
		return nil, false
	}
	return s.visibleGuide(w, r, false)
}

func (s *Server) backTo(w http.ResponseWriter, r *http.Request, g *store.Guide, notice string) {
	http.Redirect(w, r, "/guides/"+url.PathEscape(g.PublicID)+"?notice="+notice, http.StatusSeeOther)
}

func (s *Server) confirm(w http.ResponseWriter, r *http.Request) {
	g, ok := s.guideAction(w, r, "confirm", s.cfg.Limits.ConfirmsPerUserDay, true)
	if !ok {
		return
	}
	on := r.PostForm.Get("on") != "0"
	if _, err := s.store.Confirm(r.Context(), g.ID, visitOf(r).user.ID, on); errors.Is(err, store.ErrNotAllowed) {
		s.fail(w, r, http.StatusForbidden, "You cannot confirm your own guide, or one that is not public.")
		return
	} else if err != nil {
		s.serverError(w, r, err)
		return
	}
	notice := "confirmed"
	if !on {
		notice = "unconfirmed"
	}
	s.backTo(w, r, g, notice)
}

func (s *Server) report(w http.ResponseWriter, r *http.Request) {
	g, ok := s.guideAction(w, r, "report", s.cfg.Limits.ReportsPerUserDay, true)
	if !ok {
		return
	}
	reason := r.PostForm.Get("reason")
	if !validReason(reason) {
		s.fail(w, r, http.StatusBadRequest, "Choose why you are reporting this guide.")
		return
	}
	hidden, err := s.store.Report(r.Context(), g.ID, visitOf(r).user.ID, reason, s.cfg.ReportsToHide)
	if errors.Is(err, store.ErrNotAllowed) {
		s.fail(w, r, http.StatusForbidden, "You cannot report your own guide.")
		return
	}
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	s.log.Info("[guide.report] [end] - guide reported", "guide", g.PublicID, "reason", reason, "hidden", hidden)
	if hidden {
		http.Redirect(w, r, "/?notice=hidden", http.StatusSeeOther)
		return
	}
	s.backTo(w, r, g, "reported")
}

func (s *Server) remove(w http.ResponseWriter, r *http.Request) {
	g, ok := s.guideAction(w, r, "remove", s.cfg.Limits.RemovesPerUserDay, false)
	if !ok {
		return
	}
	if err := s.hub.RemoveOwn(r.Context(), visitOf(r).user, g); errors.Is(err, store.ErrNotAllowed) {
		s.fail(w, r, http.StatusForbidden, "Only the publisher can remove a guide.")
		return
	} else if err != nil {
		s.serverError(w, r, err)
		return
	}
	http.Redirect(w, r, "/me?notice=removed", http.StatusSeeOther)
}

// downloadCounter counts one download per address, guide and day, and saves the counts in batches.
type downloadCounter struct {
	mu      sync.Mutex
	max     int
	seen    map[string]*list.Element
	order   *list.List
	pending map[int64]int64
}

func newDownloadCounter(max int) *downloadCounter {
	return &downloadCounter{max: max, seen: map[string]*list.Element{}, order: list.New(), pending: map[int64]int64{}}
}

func (d *downloadCounter) count(guideID int64, ipKey, day string) {
	key := fmt.Sprintf("%d|%s|%s", guideID, ipKey, day)
	d.mu.Lock()
	defer d.mu.Unlock()
	if _, ok := d.seen[key]; ok {
		return
	}
	if len(d.pending) >= d.max && d.pending[guideID] == 0 {
		return
	}
	d.seen[key] = d.order.PushFront(key)
	for d.order.Len() > d.max {
		oldest := d.order.Back()
		d.order.Remove(oldest)
		delete(d.seen, oldest.Value.(string))
	}
	d.pending[guideID]++
}

func (d *downloadCounter) snapshot() map[int64]int64 {
	d.mu.Lock()
	defer d.mu.Unlock()
	return maps.Clone(d.pending)
}

func (d *downloadCounter) saved(counts map[int64]int64) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for id, n := range counts {
		d.pending[id] -= n
		if d.pending[id] == 0 {
			delete(d.pending, id)
		}
	}
}
