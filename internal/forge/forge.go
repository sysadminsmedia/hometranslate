// Package forge speaks the parts of GitHub's and Forgejo's APIs that differ from
// plain git: webhooks and pull requests.
package forge

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// VerifyWebhook checks the signature GitHub, Forgejo or Gitea put on a delivery.
func VerifyWebhook(h http.Header, body []byte, secret string) bool {
	if secret == "" {
		return false
	}
	sig := strings.TrimPrefix(h.Get("X-Hub-Signature-256"), "sha256=")
	for _, name := range []string{"X-Forgejo-Signature", "X-Gitea-Signature"} {
		if sig == "" {
			sig = h.Get(name)
		}
	}
	got, err := hex.DecodeString(sig)
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return hmac.Equal(got, mac.Sum(nil))
}

// PushedBranch returns the branch a push delivery is about, or "".
func PushedBranch(h http.Header, body []byte) string {
	event := h.Get("X-GitHub-Event")
	for _, name := range []string{"X-Forgejo-Event", "X-Gitea-Event"} {
		if event == "" {
			event = h.Get(name)
		}
	}
	var p struct {
		Ref string `json:"ref"`
	}
	if event != "push" || json.Unmarshal(body, &p) != nil {
		return ""
	}
	branch, _ := strings.CutPrefix(p.Ref, "refs/heads/")
	return branch
}

// Client opens pull requests. GitHub and Forgejo share these endpoints.
type Client struct {
	api, repo, token string
	github           bool
	http             *http.Client
}

func NewClient(kind, gitURL, apiURL, token string) (*Client, error) {
	u, err := url.Parse(gitURL)
	if err != nil || u.Host == "" {
		return nil, errors.New("pull requests need an http(s) git address")
	}
	repo := strings.TrimSuffix(strings.Trim(u.Path, "/"), ".git")
	c := &Client{repo: repo, token: token, github: kind == "github", http: &http.Client{Timeout: 30 * time.Second}}
	switch {
	case apiURL != "":
		c.api = strings.TrimSuffix(apiURL, "/")
	case c.github && u.Host == "github.com":
		c.api = "https://api.github.com"
	case c.github:
		c.api = u.Scheme + "://" + u.Host + "/api/v3"
	default:
		// Forgejo may live under a path; the repository is always the last two parts.
		parts := strings.Split(repo, "/")
		if len(parts) < 2 {
			return nil, errors.New("git address has no owner/repository")
		}
		c.repo = strings.Join(parts[len(parts)-2:], "/")
		c.api = u.Scheme + "://" + u.Host + "/" + strings.Join(append(parts[:len(parts)-2:len(parts)-2], "api/v1"), "/")
	}
	return c, nil
}

type pull struct {
	URL  string `json:"html_url"`
	Head struct {
		Ref string `json:"ref"`
	} `json:"head"`
	Base struct {
		Ref string `json:"ref"`
	} `json:"base"`
}

func (c *Client) call(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.api+"/repos/"+c.repo+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "token "+c.token)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")
	res, err := c.http.Do(req)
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
		return fmt.Errorf("%s %s: %s %s", method, path, res.Status, e.Message)
	}
	return json.Unmarshal(b, out)
}

// EnsurePull returns the open pull request from head to base, opening it if needed.
func (c *Client) EnsurePull(ctx context.Context, head, base, title, body string) (string, error) {
	q := "?state=open&limit=50&per_page=100"
	if c.github {
		owner, _, _ := strings.Cut(c.repo, "/")
		q += "&head=" + url.QueryEscape(owner+":"+head)
	}
	for page := 1; page <= 20; page++ {
		var open []pull
		if err := c.call(ctx, "GET", fmt.Sprintf("/pulls%s&page=%d", q, page), nil, &open); err != nil {
			return "", err
		}
		for _, p := range open {
			if p.Head.Ref == head && p.Base.Ref == base {
				return p.URL, nil
			}
		}
		if len(open) == 0 {
			break
		}
	}
	var p pull
	err := c.call(ctx, "POST", "/pulls", map[string]string{"title": title, "body": body, "head": head, "base": base}, &p)
	return p.URL, err
}
