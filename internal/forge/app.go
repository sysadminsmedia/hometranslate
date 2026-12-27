package forge

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// App acts as a GitHub App. It has no lasting access of its own: for each
// repository it asks GitHub for a token that works there only, for an hour.
type App struct {
	API string
	ID  int64
	Key string // the private key, as PEM

	mu     sync.Mutex
	tokens map[string]appToken
}

type appToken struct {
	Token   string    `json:"token"`
	Expires time.Time `json:"expires_at"`
}

// ErrNotInstalled means the app may not use a repository.
var ErrNotInstalled = errors.New("the GitHub App is not installed on this repository")

type statusError struct {
	code int
	text string
}

func (e statusError) Error() string { return e.text }

var appHTTP = &http.Client{Timeout: 30 * time.Second}

func githubCall(ctx context.Context, method, address, bearer string, in, out any) error {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, address, body)
	if err != nil {
		return err
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	res, err := appHTTP.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 8<<20))
	if err != nil {
		return err
	}
	if res.StatusCode >= 300 {
		var e struct{ Message string }
		_ = json.Unmarshal(b, &e)
		return statusError{res.StatusCode, strings.TrimSpace("GitHub said " + res.Status + ". " + e.Message)}
	}
	return json.Unmarshal(b, out)
}

// jwt proves to GitHub that this is the app itself.
func (a *App) jwt() (string, error) {
	block, _ := pem.Decode([]byte(a.Key))
	if block == nil {
		return "", errors.New("the GitHub App's private key is missing or damaged")
	}
	key, err := x509.ParsePKCS1PrivateKey(block.Bytes)
	if err != nil {
		k, err8 := x509.ParsePKCS8PrivateKey(block.Bytes)
		rk, ok := k.(*rsa.PrivateKey)
		if err8 != nil || !ok {
			return "", err
		}
		key = rk
	}
	now := time.Now()
	enc := base64.RawURLEncoding
	claims, _ := json.Marshal(map[string]any{"iat": now.Add(-time.Minute).Unix(), "exp": now.Add(8 * time.Minute).Unix(), "iss": fmt.Sprint(a.ID)})
	body := enc.EncodeToString([]byte(`{"alg":"RS256","typ":"JWT"}`)) + "." + enc.EncodeToString(claims)
	sum := sha256.Sum256([]byte(body))
	sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, sum[:])
	return body + "." + enc.EncodeToString(sig), err
}

func (a *App) asApp(ctx context.Context, method, path string, in, out any) error {
	token, err := a.jwt()
	if err != nil {
		return err
	}
	return githubCall(ctx, method, a.API+path, token, in, out)
}

// Token returns access to one repository, given as owner/name.
func (a *App) Token(ctx context.Context, repo string) (string, error) {
	owner, name, ok := strings.Cut(repo, "/")
	if !ok || strings.Contains(name, "/") {
		return "", fmt.Errorf("%q is not owner/name", repo)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if t, ok := a.tokens[repo]; ok && time.Until(t.Expires) > 10*time.Minute {
		return t.Token, nil
	}
	var at struct {
		ID int64 `json:"id"`
	}
	err := a.asApp(ctx, "GET", "/repos/"+url.PathEscape(owner)+"/"+url.PathEscape(name)+"/installation", nil, &at)
	var status statusError
	if errors.As(err, &status) && status.code == http.StatusNotFound {
		return "", ErrNotInstalled
	}
	if err != nil {
		return "", err
	}
	var t appToken
	err = a.asApp(ctx, "POST", fmt.Sprintf("/app/installations/%d/access_tokens", at.ID), map[string]any{
		"repositories": []string{name},
		"permissions":  map[string]string{"contents": "write", "pull_requests": "write"},
	}, &t)
	if err != nil {
		return "", err
	}
	if a.tokens == nil {
		a.tokens = map[string]appToken{}
	}
	a.tokens[repo] = t
	return t.Token, nil
}

// Repository is one the app may use.
type Repository struct {
	Name   string `json:"full_name"`
	URL    string `json:"clone_url"`
	Branch string `json:"default_branch"`
}

// Repositories lists what the app is installed on.
func (a *App) Repositories(ctx context.Context) ([]Repository, error) {
	out := []Repository{}
	var installs []struct {
		ID int64 `json:"id"`
	}
	if err := a.asApp(ctx, "GET", "/app/installations?per_page=100", nil, &installs); err != nil {
		return nil, err
	}
	for _, i := range installs {
		var t appToken
		// Listing needs no more than this.
		if err := a.asApp(ctx, "POST", fmt.Sprintf("/app/installations/%d/access_tokens", i.ID), map[string]any{"permissions": map[string]string{"metadata": "read"}}, &t); err != nil {
			return nil, err
		}
		for page := 1; page <= 20; page++ {
			var got struct {
				Total        int          `json:"total_count"`
				Repositories []Repository `json:"repositories"`
			}
			if err := githubCall(ctx, "GET", fmt.Sprintf("%s/installation/repositories?per_page=100&page=%d", a.API, page), t.Token, nil, &got); err != nil {
				return nil, err
			}
			out = append(out, got.Repositories...)
			if len(got.Repositories) < 100 {
				break
			}
		}
	}
	return out, nil
}

// NewApp is what GitHub hands over once, right after an app was created.
type NewApp struct {
	ID            int64  `json:"id"`
	Slug          string `json:"slug"`
	Name          string `json:"name"`
	URL           string `json:"html_url"`
	Key           string `json:"pem"`
	WebhookSecret string `json:"webhook_secret"`
	BotID         int64  `json:"-"` // of the account its commits belong to
}

// ClaimApp trades the code GitHub sent back for the new app's keys.
func ClaimApp(ctx context.Context, api, code string) (NewApp, error) {
	var out NewApp
	if err := githubCall(ctx, "POST", api+"/app-manifests/"+url.PathEscape(code)+"/conversions", "", nil, &out); err != nil {
		return out, err
	}
	if out.ID == 0 || out.Key == "" || out.Slug == "" {
		return out, errors.New("GitHub's answer has no app in it")
	}
	var bot struct {
		ID int64 `json:"id"`
	}
	// Only so that GitHub shows the app next to its commits.
	if githubCall(ctx, "GET", api+"/users/"+url.PathEscape(out.Slug+"[bot]"), "", nil, &bot) == nil {
		out.BotID = bot.ID
	}
	return out, nil
}

// PushedRepo returns the owner/name a push delivery is about, or "".
func PushedRepo(body []byte) string {
	var p struct {
		Repository struct {
			Name string `json:"full_name"`
		} `json:"repository"`
	}
	_ = json.Unmarshal(body, &p)
	return p.Repository.Name
}
