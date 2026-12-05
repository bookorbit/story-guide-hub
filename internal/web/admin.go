package web

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"

	"github.com/bookorbit/story-guide-hub/internal/store"
)

// Moderation on the website is for the accounts the settings name. To anybody else these pages and
// forms do not exist. Address bans, exemptions and backups stay on the command line.

const (
	adminListMax       = 50
	adminActionsPerDay = 1000
	// adminReason is recorded for what is done here, where nothing is typed.
	adminReason = "moderator"
)

var errBanAdmin = errors.New("an admin cannot be banned")

func (s *Server) isAdmin(user *store.User) bool {
	return user != nil && slices.Contains(s.cfg.Admins, user.GitHubID)
}

func (s *Server) adminPage(w http.ResponseWriter, r *http.Request) {
	if !s.isAdmin(visitOf(r).user) {
		s.notFound(w, r)
		return
	}
	data, err := s.adminViewOf(r.Context())
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	s.render(w, r, http.StatusOK, "admin", pageData{Title: "Admin", Data: data})
}

func (s *Server) adminViewOf(ctx context.Context) (adminView, error) {
	stats, err := s.store.Stats(ctx)
	if err != nil {
		return adminView{}, err
	}
	held, err := s.store.GuidesWithStatus(ctx, store.Held, adminListMax)
	if err != nil {
		return adminView{}, err
	}
	hidden, err := s.store.GuidesWithStatus(ctx, store.Hidden, adminListMax)
	if err != nil {
		return adminView{}, err
	}
	reports, err := s.store.OpenReports(ctx, adminListMax)
	if err != nil {
		return adminView{}, err
	}
	banned, err := s.store.BannedUsers(ctx, adminListMax)
	if err != nil {
		return adminView{}, err
	}
	view := adminView{
		Counts: adminCounts{
			People: stats.Users, Books: stats.Books, Banned: stats.Banned, Stored: humanBytes(stats.StoredBytes),
			Public: stats.ByStatus[store.Active], Held: stats.ByStatus[store.Held], Hidden: stats.ByStatus[store.Hidden],
		},
		Waiting: adminQueue(append(held, hidden...), reports),
		More:    stats.ByStatus[store.Held] > adminListMax || stats.ByStatus[store.Hidden] > adminListMax || stats.OpenReports > adminListMax,
		Banned:  make([]bannedAccount, 0, len(banned)),
	}
	for _, u := range banned {
		view.Banned = append(view.Banned, bannedAccount{Account: u.GitHubID, Login: u.Login, Reason: u.BanReason})
	}
	return view, nil
}

// adminGuideOf is what a guide's page tells an admin besides what everybody sees.
func (s *Server) adminGuideOf(ctx context.Context, g *store.Guide) (*adminGuide, error) {
	reports, err := s.store.OpenReportsOn(ctx, g.ID)
	if err != nil {
		return nil, err
	}
	publisher, err := s.store.UserOfGuide(ctx, g.PublicID)
	if err != nil {
		return nil, err
	}
	return &adminGuide{
		Why: adminWhy(*g), Reports: reportCounts(reports),
		PublisherBanned: publisher.Banned, PublisherIsAdmin: s.isAdmin(publisher),
	}, nil
}

// adminForm reads a form only an admin may send. It answers the request itself when it refuses.
func (s *Server) adminForm(w http.ResponseWriter, r *http.Request) bool {
	user := visitOf(r).user
	if !s.isAdmin(user) {
		s.notFound(w, r)
		return false
	}
	return s.readSmallForm(w, r) && s.signedIn(w, r, r.PostForm.Get("csrf")) &&
		s.allow(w, r, strconv.FormatInt(user.ID, 10), s.rule("admin", adminActionsPerDay, day))
}

// moderate does one thing to a guide, or to whoever published it.
func (s *Server) moderate(w http.ResponseWriter, r *http.Request) {
	if !s.adminForm(w, r) {
		return
	}
	ctx, id, action := r.Context(), r.PathValue("id"), r.PathValue("action")
	var notice string
	var err error
	switch action {
	case "approve":
		notice, err = "approved", s.hub.Approve(ctx, id)
	case "dismiss":
		notice, err = "dismissed", s.store.DismissReports(ctx, id)
	case "hide":
		notice, err = "admin-hidden", s.store.Hide(ctx, id, adminReason)
	case "delete":
		notice, err = "deleted", s.hub.Delete(ctx, id, adminReason)
	case "ban":
		notice, err = "banned", s.banPublisher(ctx, id, r.PostForm.Get("purge") == "1")
	default:
		s.notFound(w, r)
		return
	}
	switch {
	case errors.Is(err, store.ErrNotFound):
		s.notFound(w, r)
	case errors.Is(err, store.ErrNotAllowed):
		s.fail(w, r, http.StatusConflict, "The guide has changed and this can no longer be done to it.")
	case errors.Is(err, errBanAdmin):
		s.fail(w, r, http.StatusForbidden, "An admin cannot be banned.")
	case err != nil:
		s.serverError(w, r, err)
	default:
		s.log.Info("[admin.guide] [end] - guide moderated", "user", visitOf(r).user.ID, "guide", id, "action", action)
		http.Redirect(w, r, "/admin?notice="+notice, http.StatusSeeOther)
	}
}

func (s *Server) banPublisher(ctx context.Context, publicID string, purge bool) error {
	user, err := s.store.UserOfGuide(ctx, publicID)
	if err != nil {
		return err
	}
	if s.isAdmin(user) {
		return errBanAdmin
	}
	_, err = s.hub.Ban(ctx, user, adminReason, purge)
	return err
}

func (s *Server) unban(w http.ResponseWriter, r *http.Request) {
	if !s.adminForm(w, r) {
		return
	}
	githubID, err := strconv.ParseInt(r.PostForm.Get("account"), 10, 64)
	if err != nil {
		s.fail(w, r, http.StatusBadRequest, "The form could not be read.")
		return
	}
	user, err := s.store.UserByGitHubID(r.Context(), githubID)
	if errors.Is(err, store.ErrNotFound) {
		s.notFound(w, r)
		return
	}
	if err == nil {
		err = s.store.SetBanned(r.Context(), user.ID, false, "")
	}
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	s.log.Info("[admin.unban] [end] - account unbanned", "user", visitOf(r).user.ID, "account", user.ID)
	http.Redirect(w, r, "/admin?notice=unbanned", http.StatusSeeOther)
}
