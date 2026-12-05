package web

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/bookorbit/story-guide-hub/internal/store"
)

// GitHub signs people in with GitHub. The hub asks for no scopes, so the token it gets can only
// read public profile details, and it gives the token back as soon as it has read them.
type GitHub struct {
	clientID string
	secret   string
	oauthURL string
	apiURL   string
	client   *http.Client
}

func NewGitHub(clientID, secret, oauthURL, apiURL string) *GitHub {
	return &GitHub{
		clientID: clientID,
		secret:   secret,
		oauthURL: strings.TrimSuffix(oauthURL, "/"),
		apiURL:   strings.TrimSuffix(apiURL, "/"),
		client:   &http.Client{Timeout: 10 * time.Second, CheckRedirect: noRedirects},
	}
}

func (g *GitHub) AuthorizeURL(state, challenge, redirect string) string {
	q := url.Values{
		"client_id":             {g.clientID},
		"redirect_uri":          {redirect},
		"state":                 {state},
		"code_challenge":        {challenge},
		"code_challenge_method": {"S256"},
		"allow_signup":          {"false"},
	}
	return g.oauthURL + "/login/oauth/authorize?" + q.Encode()
}

var errGitHub = errors.New("github")

func (g *GitHub) do(req *http.Request, into any) error {
	resp, err := g.client.Do(req)
	if err != nil {
		return fmt.Errorf("%w: %v", errGitHub, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return fmt.Errorf("%w: %v", errGitHub, err)
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%w: status %d", errGitHub, resp.StatusCode)
	}
	if err := json.Unmarshal(body, into); err != nil {
		return fmt.Errorf("%w: %v", errGitHub, err)
	}
	return nil
}

// Exchange turns the code GitHub sent back into a token, proving with the verifier that this hub
// started the sign-in.
func (g *GitHub) Exchange(ctx context.Context, code, verifier, redirect string) (string, error) {
	form := url.Values{"client_id": {g.clientID}, "client_secret": {g.secret}, "code": {code}, "redirect_uri": {redirect}, "code_verifier": {verifier}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, g.oauthURL+"/login/oauth/access_token", strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	var answer struct {
		AccessToken string `json:"access_token"`
		Error       string `json:"error"`
	}
	if err := g.do(req, &answer); err != nil {
		return "", err
	}
	if answer.AccessToken == "" {
		return "", fmt.Errorf("%w: %s", errGitHub, answer.Error)
	}
	return answer.AccessToken, nil
}

func (g *GitHub) User(ctx context.Context, token string) (store.GitHubAccount, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, g.apiURL+"/user", nil)
	if err != nil {
		return store.GitHubAccount{}, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	var user struct {
		ID        int64  `json:"id"`
		Login     string `json:"login"`
		AvatarURL string `json:"avatar_url"`
		CreatedAt string `json:"created_at"`
	}
	if err := g.do(req, &user); err != nil {
		return store.GitHubAccount{}, err
	}
	created, err := time.Parse(time.RFC3339, user.CreatedAt)
	if err != nil || user.ID <= 0 || !validLogin(user.Login) {
		return store.GitHubAccount{}, fmt.Errorf("%w: unexpected account details", errGitHub)
	}
	avatar := ""
	if strings.HasPrefix(user.AvatarURL, "https://avatars.githubusercontent.com/") && len(user.AvatarURL) < 300 {
		avatar = user.AvatarURL
	}
	return store.GitHubAccount{ID: user.ID, Login: user.Login, AvatarURL: avatar, CreatedAt: created}, nil
}

// Revoke gives a token back to GitHub, so none is left to leak.
func (g *GitHub) Revoke(ctx context.Context, token string) error {
	body, _ := json.Marshal(map[string]string{"access_token": token})
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, g.apiURL+"/applications/"+url.PathEscape(g.clientID)+"/token", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.SetBasicAuth(g.clientID, g.secret)
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := g.client.Do(req)
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		return fmt.Errorf("%w: revoke status %d", errGitHub, resp.StatusCode)
	}
	return nil
}

// validLogin is a GitHub login: letters, digits and single hyphens, at most 39 characters.
func validLogin(login string) bool {
	if login == "" || len(login) > 39 || login[0] == '-' || login[len(login)-1] == '-' {
		return false
	}
	for _, r := range login {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-') {
			return false
		}
	}
	return true
}
