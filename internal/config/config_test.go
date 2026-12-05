package config

import (
	"strings"
	"testing"
)

func env(values map[string]string) func(string) string {
	return func(key string) string { return values[key] }
}

func complete() map[string]string {
	return map[string]string{
		"HUB_PUBLIC_URL": "https://guides.example.org", "HUB_GITHUB_CLIENT_ID": "id", "HUB_GITHUB_CLIENT_SECRET": "secret",
		"HUB_TURNSTILE_SITE_KEY": "site", "HUB_TURNSTILE_SECRET": "secret", "HUB_TRUSTED_PROXIES": "172.31.250.2/32",
	}
}

func TestRefusesToStartWithoutWhatKeepsItSafe(t *testing.T) {
	for _, key := range []string{"HUB_PUBLIC_URL", "HUB_GITHUB_CLIENT_ID", "HUB_GITHUB_CLIENT_SECRET", "HUB_TURNSTILE_SITE_KEY", "HUB_TURNSTILE_SECRET", "HUB_TRUSTED_PROXIES"} {
		values := complete()
		delete(values, key)
		if _, err := Load(env(values)); err == nil || !strings.Contains(err.Error(), key) {
			t.Errorf("without %s: %v", key, err)
		}
	}
	values := complete()
	values["HUB_PUBLIC_URL"] = "http://guides.example.org"
	if _, err := Load(env(values)); err == nil {
		t.Error("plain HTTP accepted")
	}
	values["HUB_DEV"] = "1"
	if _, err := Load(env(values)); err == nil {
		t.Error("development mode accepted for a public host")
	}
	values["HUB_PUBLIC_URL"] = "http://localhost:8080"
	delete(values, "HUB_TRUSTED_PROXIES")
	if c, err := Load(env(values)); err != nil || !c.Dev || c.Host() != "localhost:8080" || len(c.TrustedProxies) != 2 {
		t.Errorf("development on localhost: %v", err)
	}
	values = complete()
	values["HUB_LIMIT_UPLOADS_USER_DAY"] = "lots"
	values["HUB_TRUSTED_PROXIES"] = "10.0.0.0/8,nonsense"
	if _, err := Load(env(values)); err == nil || !strings.Contains(err.Error(), "HUB_LIMIT_UPLOADS_USER_DAY") || !strings.Contains(err.Error(), "nonsense") {
		t.Errorf("bad numbers and proxies: %v", err)
	}
}

func TestDefaults(t *testing.T) {
	c, err := Load(env(complete()))
	if err != nil {
		t.Fatal(err)
	}
	l := c.Limits
	if l.UploadsPerUserHour != 15 || l.UploadsPerUserDay != 90 || l.UploadsPerIPDay != 90 || l.UploadsSiteDay != 100 ||
		l.DownloadsPerIPMinute != 10 || l.DownloadsPerIPDay != 100 || c.MaxStorageBytes != 2<<30 || c.MinAccountAge.Hours() != 720 {
		t.Fatalf("defaults %+v", c)
	}
	if c.CheckConcurrency != 1 || len(c.TrustedProxies) != 1 || c.TrustedProxies[0].String() != "172.31.250.2/32" {
		t.Fatalf("checks %d, proxies %v", c.CheckConcurrency, c.TrustedProxies)
	}
	if !c.Secure() || c.Host() != "guides.example.org" {
		t.Fatal("public URL")
	}
}

func TestAdminsAreNamedByGitHubID(t *testing.T) {
	values := complete()
	if c, err := Load(env(values)); err != nil || len(c.Admins) != 0 {
		t.Fatalf("with nobody named: %v", err)
	}
	values["HUB_ADMIN_GITHUB_IDS"] = " 583231, 42,"
	if c, err := Load(env(values)); err != nil || len(c.Admins) != 2 || c.Admins[0] != 583231 || c.Admins[1] != 42 {
		t.Fatalf("two admins: %v", err)
	}
	for _, bad := range []string{"octocat", "-1", "0", "1 2"} {
		values["HUB_ADMIN_GITHUB_IDS"] = bad
		if _, err := Load(env(values)); err == nil || !strings.Contains(err.Error(), "HUB_ADMIN_GITHUB_IDS") {
			t.Errorf("%q accepted: %v", bad, err)
		}
	}
}
