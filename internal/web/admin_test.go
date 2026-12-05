package web

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/bookorbit/story-guide-hub/internal/config"
)

// grown is an account old enough to sign in.
const grown = 400 * 24 * time.Hour

func adminSite(t *testing.T, admins ...string) *site {
	return newSite(t, func(c *config.Config) {
		for _, login := range admins {
			c.Admins = append(c.Admins, githubID(login))
		}
	})
}

func TestAdminPagesDoNotExistForOthers(t *testing.T) {
	s := adminSite(t, "boss")
	s.signIn("ann", grown)
	id := s.publish(t)
	csrf := s.csrf("/guides/" + id)
	nobody := newVisitor(s)
	expect(t, nobody.get("/admin"), http.StatusNotFound)
	expect(t, nobody.post("/admin/guides/"+id+"/delete", url.Values{}), http.StatusNotFound)
	expect(t, s.get("/admin"), http.StatusNotFound)
	for _, action := range []string{"approve", "dismiss", "hide", "delete", "ban"} {
		expect(t, s.post("/admin/guides/"+id+"/"+action, url.Values{"csrf": {csrf}}), http.StatusNotFound)
	}
	expect(t, s.post("/admin/unban", url.Values{"csrf": {csrf}, "account": {"1"}}), http.StatusNotFound)
	if page := told(s.get("/guides/" + id).Body.String()); strings.Contains(page, `"admin"`) {
		t.Fatalf("somebody else is told of moderation: %s", page)
	}
	expect(t, s.get("/guides/"+id), http.StatusOK, `"status":"active"`)
}

func TestAdminModerates(t *testing.T) {
	s := adminSite(t, "boss")
	ctx := context.Background()
	s.signIn("ann", grown)
	id := s.publish(t)

	bob := newVisitor(s)
	bob.signIn("bob", grown)
	expect(t, bob.post("/guides/"+id+"/report", url.Values{"csrf": {bob.csrf("/guides/" + id)}, "cf-turnstile-response": {bob.captcha("guide")}, "reason": {"spoilers"}}), http.StatusSeeOther)

	boss := newVisitor(s)
	boss.tokens = 100
	boss.signIn("boss", grown)
	expect(t, boss.get("/admin"), http.StatusOK, `"page":"admin"`, `"admin":true`, "A Study in Scarlet", `{"label":"It gives away the story too early","count":1}`)
	expect(t, boss.get("/guides/"+id), http.StatusOK, `"admin":{`, `"publisherBanned":false`)
	csrf := boss.csrf("/guides/" + id)
	act := func(action string, form url.Values, status int, location string) {
		t.Helper()
		if form == nil {
			form = url.Values{}
		}
		form.Set("csrf", csrf)
		rec := boss.post("/admin/guides/"+id+"/"+action, form)
		expect(t, rec, status)
		if got := rec.Header().Get("Location"); got != location {
			t.Fatalf("%s goes to %q, want %q", action, got, location)
		}
	}

	expect(t, boss.post("/admin/guides/"+id+"/delete", url.Values{}), http.StatusForbidden, "expired")
	rec := boss.do(http.MethodPost, "/admin/guides/"+id+"/delete", strings.NewReader("csrf="+csrf), "application/x-www-form-urlencoded", map[string]string{"Sec-Fetch-Site": "cross-site"})
	expect(t, rec, http.StatusForbidden, "not sent from this site")

	act("dismiss", nil, http.StatusSeeOther, "/admin?notice=dismissed")
	if page := told(boss.get("/admin").Body.String()); strings.Contains(page, "Scarlet") {
		t.Fatalf("a settled guide still waits: %s", page)
	}

	act("hide", nil, http.StatusSeeOther, "/admin?notice=admin-hidden")
	expect(t, bob.get("/guides/"+id), http.StatusNotFound)
	expect(t, boss.get("/guides/"+id), http.StatusOK, `"status":"hidden"`, `"why":"an admin hid it"`, `"captcha":"guide"`)
	expect(t, boss.post("/guides/"+id+"/download", url.Values{"cf-turnstile-response": {boss.captcha("guide")}}), http.StatusOK)
	expect(t, boss.post("/guides/"+id+"/remove", url.Values{"csrf": {csrf}}), http.StatusForbidden, "Only the publisher")

	act("approve", nil, http.StatusSeeOther, "/admin?notice=approved")
	expect(t, bob.get("/guides/"+id), http.StatusOK, `"status":"active"`)

	act("ban", nil, http.StatusSeeOther, "/admin?notice=banned")
	expect(t, s.get("/me"), http.StatusSeeOther)
	expect(t, boss.get("/admin"), http.StatusOK, `"login":"ann"`)
	ann, err := s.store.UserByLogin(ctx, "ann")
	if err != nil || !ann.Banned {
		t.Fatalf("ann %v %v", ann, err)
	}
	expect(t, boss.post("/admin/unban", url.Values{"csrf": {csrf}, "account": {strconv.FormatInt(githubID("ann"), 10)}}), http.StatusSeeOther)
	if ann, _ = s.store.UserByLogin(ctx, "ann"); ann.Banned {
		t.Fatal("still banned")
	}

	act("nonsense", nil, http.StatusNotFound, "")
	act("ban", url.Values{"purge": {"1"}}, http.StatusSeeOther, "/admin?notice=banned")
	expect(t, bob.get("/guides/"+id), http.StatusGone)
	act("delete", nil, http.StatusConflict, "")
	expect(t, boss.get("/admin"), http.StatusOK, `"waiting":[]`)
}

func TestAdminsCannotBeBanned(t *testing.T) {
	s := adminSite(t, "boss", "ann")
	s.signIn("ann", grown)
	id := s.publish(t)
	boss := newVisitor(s)
	boss.tokens = 100
	boss.signIn("boss", grown)
	csrf := boss.csrf("/guides/" + id)
	expect(t, boss.post("/admin/guides/"+id+"/ban", url.Values{"csrf": {csrf}, "purge": {"1"}}), http.StatusForbidden, "cannot be banned")
	expect(t, boss.post("/admin/guides/"+id+"/delete", url.Values{"csrf": {csrf}}), http.StatusSeeOther)
	expect(t, boss.get("/guides/"+id), http.StatusGone)
}

func TestAdminCanResolveReportsOnWithdrawnGuide(t *testing.T) {
	s := adminSite(t, "boss")
	s.signIn("ann", grown)
	id := s.publish(t)
	path := "/guides/" + id
	reader := newVisitor(s)
	reader.signIn("reader", grown)
	expect(t, reader.post(path+"/report", url.Values{
		"csrf": {reader.csrf(path)}, "cf-turnstile-response": {reader.captcha("guide")}, "reason": {"wrong-book"},
	}), http.StatusSeeOther)
	expect(t, s.post(path+"/remove", url.Values{"csrf": {s.csrf(path)}}), http.StatusSeeOther)
	expect(t, reader.get(path), http.StatusGone)

	boss := newVisitor(s)
	boss.tokens = 100
	boss.signIn("boss", grown)
	expect(t, boss.get("/admin"), http.StatusOK, id, `"status":"removed"`)
	expect(t, boss.get(path), http.StatusOK, `"status":"removed"`, `"count":1`)
	expect(t, boss.post("/admin/guides/"+id+"/dismiss", url.Values{"csrf": {boss.csrf(path)}}), http.StatusSeeOther)
	expect(t, boss.get("/admin"), http.StatusOK, `"waiting":[]`)
}
