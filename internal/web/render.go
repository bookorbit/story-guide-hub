package web

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html/template"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"sort"
	"strings"
)

// pageData is everything a page is told. It is written into the page for the script to draw, so
// whatever is put here reaches whoever asked: Data holds one of the views in view.go.
type pageData struct {
	Page    string    `json:"page"`
	Title   string    `json:"title,omitempty"`
	Path    string    `json:"path"`
	User    *userView `json:"user,omitempty"`
	CSRF    string    `json:"csrf,omitempty"`
	Captcha string    `json:"captcha,omitempty"`
	SiteKey string    `json:"siteKey,omitempty"`
	Notice  string    `json:"notice,omitempty"`
	Status  int       `json:"status,omitempty"`
	Message string    `json:"message,omitempty"`
	Data    any       `json:"data,omitempty"`
}

// shell is the one HTML document behind every page.
type shell struct {
	Title   string
	Captcha bool
	Message string
	JSON    string
}

func loadShell(version string) (*template.Template, error) {
	funcs := template.FuncMap{"static": func(name string) string { return "/static/" + name + "?v=" + version }}
	return template.New("page.html").Funcs(funcs).ParseFS(templateFiles, "templates/page.html")
}

var notices = map[string]string{
	"confirmed":   "Thanks. Your confirmation helps others pick this guide.",
	"unconfirmed": "Your confirmation was taken back.",
	"reported":    "Thanks. A moderator will look at it.",
	"hidden":      "Thanks. Enough people reported this guide that it is hidden until a moderator looks at it.",
	"removed":     "Your guide was removed.",

	"approved":     "The guide is public.",
	"dismissed":    "The reports are closed.",
	"admin-hidden": "The guide is hidden.",
	"deleted":      "The guide was deleted.",
	"banned":       "The account is banned.",
	"unbanned":     "The account can sign in again.",
}

// render writes a page. The page is built in full first, so an error never sends half of one.
func (s *Server) render(w http.ResponseWriter, r *http.Request, status int, name string, data pageData) {
	data.Page = name
	data.Path = r.URL.Path
	data.User = userViewOf(visitOf(r).user)
	if data.User != nil {
		data.User.Admin = s.isAdmin(visitOf(r).user)
	}
	data.CSRF = s.csrfToken(r)
	if data.Captcha != "" {
		data.SiteKey = s.cfg.TurnstileSiteKey
	}
	if data.Notice == "" {
		data.Notice = notices[r.URL.Query().Get("notice")]
	}
	s.writePage(w, status, data)
}

func (s *Server) writePage(w http.ResponseWriter, status int, data pageData) {
	var buf bytes.Buffer
	encoded, err := json.Marshal(data)
	if err == nil {
		err = s.shell.ExecuteTemplate(&buf, "page", shell{Title: data.Title, Captcha: data.Captcha != "", Message: data.Message, JSON: string(encoded)})
	}
	if err != nil {
		s.log.Error("[http.render] [fail] - page could not be built", "page", data.Page, "errorClass", fmt.Sprintf("%T", err), "error", err.Error())
		http.Error(w, "Something went wrong.", http.StatusInternalServerError)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	w.Write(buf.Bytes())
}

func (s *Server) fail(w http.ResponseWriter, r *http.Request, status int, message string) {
	s.render(w, r, status, "error", pageData{Title: http.StatusText(status), Status: status, Message: message})
}

func (s *Server) serverError(w http.ResponseWriter, r *http.Request, err error) {
	s.log.Error("[http.request] [fail] - request failed", "route", r.Pattern, "errorClass", fmt.Sprintf("%T", err), "error", err.Error())
	s.fail(w, r, http.StatusInternalServerError, "Something went wrong. Try again in a moment.")
}

func (s *Server) notFound(w http.ResponseWriter, r *http.Request) {
	s.fail(w, r, http.StatusNotFound, "There is nothing here.")
}

func staticVersion(files fs.FS) (string, error) {
	h := sha256.New()
	names, err := fs.Glob(files, "*")
	if err != nil {
		return "", err
	}
	sort.Strings(names)
	for _, name := range names {
		data, err := fs.ReadFile(files, name)
		if err != nil {
			return "", err
		}
		h.Write([]byte(name))
		h.Write(data)
	}
	return hex.EncodeToString(h.Sum(nil))[:12], nil
}

// staticHandler serves the hub's own files by name only: no folders, no listings.
func (s *Server) staticHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := r.URL.Path
		if name == "" || strings.Contains(name, "/") || strings.HasPrefix(name, ".") {
			http.NotFound(w, r)
			return
		}
		data, err := fs.ReadFile(s.static, name)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		if kind := staticContentType(path.Ext(name)); kind != "" {
			w.Header().Set("Content-Type", kind)
		}
		if r.URL.Query().Get("v") == s.version {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "public, max-age=300")
		}
		w.Write(data)
	})
}

func staticContentType(ext string) string {
	switch ext {
	case ".woff2":
		return "font/woff2"
	case ".woff":
		return "font/woff"
	default:
		return mime.TypeByExtension(ext)
	}
}
