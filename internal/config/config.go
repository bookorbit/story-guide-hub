// Package config reads the hub's settings from the environment. It refuses to start without what
// keeps the hub safe: sign-in, the CAPTCHA and HTTPS. The only way around that is a local
// development mode that works on localhost alone.
package config

import (
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

type Limits struct {
	UploadsPerUserHour   int
	UploadsPerUserDay    int
	UploadsPerIPDay      int
	UploadsSiteDay       int
	DownloadsPerIPMinute int
	DownloadsPerIPDay    int
	PagesPerIPMinute     int
	PostsPerIPMinute     int
	SignInsPerIPHour     int
	ReportsPerUserDay    int
	ConfirmsPerUserDay   int
	RemovesPerUserDay    int
	// StrikesToBlock limits or failed checks within StrikeWindow block an address for BlockFor.
	StrikesToBlock int
	StrikeWindow   time.Duration
	BlockFor       time.Duration
}

type Config struct {
	Addr      string
	DataDir   string
	PublicURL *url.URL
	// Dev is local development: plain HTTP on localhost. It cannot be turned on for any other host.
	Dev bool

	GitHubClientID     string
	GitHubClientSecret string
	GitHubOAuthURL     string
	GitHubAPIURL       string
	MinAccountAge      time.Duration
	SessionTTL         time.Duration

	TurnstileSiteKey   string
	TurnstileSecret    string
	TurnstileVerifyURL string

	// Admins are the GitHub ids of the accounts that may moderate on the website. There are none
	// unless they are named here.
	Admins []int64

	TrustedProxies   []netip.Prefix
	Languages        []string
	MaxStorageBytes  int64
	MinFreeDiskBytes int64
	CheckConcurrency int
	ReportsToHide    int
	MaxGuidesPerBook int
	ContactEmail     string
	Limits           Limits
}

// Host is the only Host header the hub answers to.
func (c *Config) Host() string { return c.PublicURL.Host }

func (c *Config) Secure() bool { return c.PublicURL.Scheme == "https" }

type reader struct {
	get  func(string) string
	errs []error
}

func (r *reader) str(key, fallback string) string {
	if v := strings.TrimSpace(r.get(key)); v != "" {
		return v
	}
	return fallback
}

func (r *reader) integer(key string, fallback int64) int64 {
	v := strings.TrimSpace(r.get(key))
	if v == "" {
		return fallback
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil || n < 0 {
		r.errs = append(r.errs, fmt.Errorf("%s must be a whole number", key))
		return fallback
	}
	return n
}

func (r *reader) count(key string, fallback int) int {
	n := int(r.integer(key, int64(fallback)))
	if n < 1 {
		r.errs = append(r.errs, fmt.Errorf("%s must be at least 1", key))
	}
	return n
}

func (r *reader) required(key string) string {
	v := strings.TrimSpace(r.get(key))
	if v == "" {
		r.errs = append(r.errs, fmt.Errorf("%s is required", key))
	}
	return v
}

const (
	gib = 1 << 30
	day = 24 * time.Hour
)

// Load reads the settings. get is os.Getenv outside tests.
func Load(get func(string) string) (*Config, error) {
	r := &reader{get: get}
	c := &Config{
		Addr:               r.str("HUB_ADDR", ":8080"),
		DataDir:            r.str("HUB_DATA_DIR", "/data"),
		Dev:                r.str("HUB_DEV", "") == "1",
		GitHubClientID:     r.required("HUB_GITHUB_CLIENT_ID"),
		GitHubClientSecret: r.required("HUB_GITHUB_CLIENT_SECRET"),
		GitHubOAuthURL:     r.str("HUB_GITHUB_OAUTH_URL", "https://github.com"),
		GitHubAPIURL:       r.str("HUB_GITHUB_API_URL", "https://api.github.com"),
		MinAccountAge:      time.Duration(r.integer("HUB_MIN_ACCOUNT_AGE_DAYS", 30)) * day,
		SessionTTL:         time.Duration(r.count("HUB_SESSION_DAYS", 30)) * day,
		TurnstileSiteKey:   r.required("HUB_TURNSTILE_SITE_KEY"),
		TurnstileSecret:    r.required("HUB_TURNSTILE_SECRET"),
		TurnstileVerifyURL: r.str("HUB_TURNSTILE_VERIFY_URL", "https://challenges.cloudflare.com/turnstile/v0/siteverify"),
		Languages:          strings.Split(r.str("HUB_LANGUAGES", "en,es"), ","),
		MaxStorageBytes:    r.integer("HUB_MAX_STORAGE_BYTES", 2*gib),
		MinFreeDiskBytes:   r.integer("HUB_MIN_FREE_DISK_BYTES", 3*gib),
		CheckConcurrency:   r.count("HUB_CHECK_CONCURRENCY", 1),
		ReportsToHide:      r.count("HUB_REPORTS_TO_HIDE", 3),
		MaxGuidesPerBook:   r.count("HUB_MAX_GUIDES_PER_BOOK", 10),
		ContactEmail:       r.str("HUB_CONTACT_EMAIL", ""),
		Limits: Limits{
			UploadsPerUserHour:   r.count("HUB_LIMIT_UPLOADS_USER_HOUR", 15),
			UploadsPerUserDay:    r.count("HUB_LIMIT_UPLOADS_USER_DAY", 90),
			UploadsPerIPDay:      r.count("HUB_LIMIT_UPLOADS_IP_DAY", 90),
			UploadsSiteDay:       r.count("HUB_LIMIT_UPLOADS_SITE_DAY", 100),
			DownloadsPerIPMinute: r.count("HUB_LIMIT_DOWNLOADS_IP_MINUTE", 10),
			DownloadsPerIPDay:    r.count("HUB_LIMIT_DOWNLOADS_IP_DAY", 100),
			PagesPerIPMinute:     r.count("HUB_LIMIT_PAGES_IP_MINUTE", 60),
			PostsPerIPMinute:     r.count("HUB_LIMIT_POSTS_IP_MINUTE", 30),
			SignInsPerIPHour:     r.count("HUB_LIMIT_SIGNINS_IP_HOUR", 10),
			ReportsPerUserDay:    r.count("HUB_LIMIT_REPORTS_USER_DAY", 20),
			ConfirmsPerUserDay:   r.count("HUB_LIMIT_CONFIRMS_USER_DAY", 100),
			RemovesPerUserDay:    r.count("HUB_LIMIT_REMOVES_USER_DAY", 60),
			StrikesToBlock:       r.count("HUB_STRIKES_TO_BLOCK", 20),
			StrikeWindow:         time.Duration(r.count("HUB_STRIKE_WINDOW_MINUTES", 10)) * time.Minute,
			BlockFor:             time.Duration(r.count("HUB_BLOCK_MINUTES", 60)) * time.Minute,
		},
	}
	for i, code := range c.Languages {
		c.Languages[i] = strings.ToLower(strings.TrimSpace(code))
	}
	// By id, not login: a login can move to another account on GitHub.
	for _, value := range strings.Split(r.str("HUB_ADMIN_GITHUB_IDS", ""), ",") {
		if value = strings.TrimSpace(value); value == "" {
			continue
		}
		id, err := strconv.ParseInt(value, 10, 64)
		if err != nil || id <= 0 {
			r.errs = append(r.errs, fmt.Errorf("HUB_ADMIN_GITHUB_IDS: %q is not a GitHub id", value))
			continue
		}
		c.Admins = append(c.Admins, id)
	}
	// Only the proxy may say who a visitor is. There is no broad default: anything else that could
	// reach the hub could then claim any address and slip every limit and ban.
	proxies := r.str("HUB_TRUSTED_PROXIES", "")
	if proxies == "" && c.Dev {
		proxies = "127.0.0.1/32,::1/128"
	}
	if proxies == "" {
		r.errs = append(r.errs, errors.New("HUB_TRUSTED_PROXIES is required: the address of the proxy in front of the hub"))
	}
	for _, value := range strings.Split(proxies, ",") {
		if strings.TrimSpace(value) == "" {
			continue
		}
		prefix, err := netip.ParsePrefix(strings.TrimSpace(value))
		if err != nil {
			r.errs = append(r.errs, fmt.Errorf("HUB_TRUSTED_PROXIES: %q is not a CIDR", value))
			continue
		}
		c.TrustedProxies = append(c.TrustedProxies, prefix.Masked())
	}
	public, err := url.Parse(r.required("HUB_PUBLIC_URL"))
	if err != nil || public.Host == "" || public.Path != "" && public.Path != "/" || public.RawQuery != "" {
		r.errs = append(r.errs, errors.New("HUB_PUBLIC_URL must be like https://guides.example.org"))
	} else {
		public.Path = ""
		c.PublicURL = public
		local := public.Hostname() == "localhost" || public.Hostname() == "127.0.0.1"
		switch {
		case c.Dev && (!local || public.Scheme != "http"):
			r.errs = append(r.errs, errors.New("HUB_DEV only works with http://localhost or http://127.0.0.1"))
		case !c.Dev && public.Scheme != "https":
			r.errs = append(r.errs, errors.New("HUB_PUBLIC_URL must use https"))
		}
	}
	if len(r.errs) > 0 {
		return nil, errors.Join(r.errs...)
	}
	return c, nil
}

// FromEnv is Load with the process environment.
func FromEnv() (*Config, error) { return Load(os.Getenv) }
