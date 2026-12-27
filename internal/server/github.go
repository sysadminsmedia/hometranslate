package server

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"hometranslate/internal/config"
	"hometranslate/internal/forge"
	"hometranslate/internal/store"
	"hometranslate/internal/sync"
)

// The site can have a GitHub App of its own. An admin creates it with two clicks:
// this site describes the app it needs, GitHub makes it and hands the keys back.

const (
	githubSite = "https://github.com"
	appFlow    = "github-app"
)

var githubAPI = "https://api.github.com" // replaced in tests

var orgRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,38}$`)

func newApp(a *store.GitHubApp) *forge.App {
	if a == nil {
		return nil
	}
	return &forge.App{API: githubAPI, ID: a.ID, Key: a.Key}
}

// access says how a project gets into its repository.
func (l *live) access(p config.ServerProject) sync.Access {
	if !p.App {
		return sync.Access{Token: func(context.Context) (string, error) { return p.Token, nil }, Name: p.CommitName, Email: p.CommitEmail}
	}
	out := sync.Access{Name: p.CommitName, Email: p.CommitEmail, Token: func(context.Context) (string, error) {
		return "", errors.New("this project uses a GitHub App, but none is connected")
	}}
	if app := l.app; app != nil {
		out.Token = func(ctx context.Context) (string, error) { return app.Token(ctx, p.Repo()) }
		if l.GitHubApp.BotID != 0 && p.CommitEmail == config.DefaultEmail {
			out.Name, out.Email = l.GitHubApp.BotIdentity()
		}
	}
	return out
}

func appReturn(site string) string { return site + "/auth/github-app" }

// startGitHubApp returns the form the admin's browser submits to GitHub.
func (s *Server) startGitHubApp(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Organization string `json:"organization"`
	}
	if !body(w, r, &in) {
		return
	}
	in.Organization = strings.TrimSpace(in.Organization)
	now := s.live()
	if now.GitHubApp != nil {
		problem(w, http.StatusConflict, "A GitHub App is already connected.")
		return
	}
	at := githubSite + "/settings/apps/new"
	if in.Organization != "" {
		if !orgRe.MatchString(in.Organization) {
			problem(w, http.StatusBadRequest, "That is not the name of a GitHub organization.")
			return
		}
		at = githubSite + "/organizations/" + in.Organization + "/settings/apps/new"
	}
	site, _, _ := strings.Cut(host(now.URL), ":")
	name := "HomeTranslate " + site
	manifest := map[string]any{
		"name": name[:min(len(name), 34)], // GitHub's limit
		"url":  now.URL, "description": "Keeps translations and this repository in step.",
		"redirect_url": appReturn(now.URL), "setup_url": now.URL + "/admin/github", "setup_on_update": true, "public": false,
		"default_permissions": map[string]string{"contents": "write", "pull_requests": "write", "metadata": "read"},
	}
	// GitHub refuses addresses it cannot reach. Without deliveries the site still
	// looks for changes at intervals.
	if !now.Local() {
		manifest["hook_attributes"] = map[string]any{"url": now.URL + "/webhooks", "active": true}
		manifest["default_events"] = []string{"push"}
	}
	f := flow{Provider: appFlow, State: rand.Text(), Expires: time.Now().Add(time.Hour).Unix()}
	s.setCookie(w, "ht_app", s.seal(f), time.Hour)
	reply(w, map[string]any{"url": at + "?state=" + url.QueryEscape(f.State), "manifest": manifest})
}

func (s *Server) finishGitHubApp(w http.ResponseWriter, r *http.Request) {
	notice := func(msg string) {
		s.setCookie(w, "ht_notice", base64.RawURLEncoding.EncodeToString([]byte(msg)), time.Minute)
		http.Redirect(w, r, "/admin/github", http.StatusFound)
	}
	f, ok := s.unseal(s.cookie(r, "ht_app"))
	s.setCookie(w, "ht_app", "", 0)
	if u := user(r); u == nil || !u.Admin {
		notice("Only admins can do that.")
		return
	}
	if !ok || f.Provider != appFlow || !hmac.Equal([]byte(f.State), []byte(r.URL.Query().Get("state"))) {
		notice("Creating the GitHub App took too long or was started elsewhere. Please try again.")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), time.Minute)
	defer cancel()
	if s.live().GitHubApp != nil {
		notice("A GitHub App is already connected.")
		return
	}
	made, err := forge.ClaimApp(ctx, githubAPI, r.URL.Query().Get("code"))
	if err == nil {
		err = s.store.SaveGitHubApp(ctx, s.vault, store.GitHubApp(made))
	}
	if err == nil {
		err = s.reload(ctx)
	}
	if err != nil {
		slog.Error("could not connect the GitHub App", "err", err)
		notice("The GitHub App could not be connected. Please try again.")
		return
	}
	http.Redirect(w, r, s.live().GitHubApp.InstallURL(), http.StatusFound)
}

func (s *Server) deleteGitHubApp(w http.ResponseWriter, r *http.Request) {
	s.apply(w, r, func(ctx context.Context) error {
		for _, p := range s.live().Projects {
			if p.App {
				return refusal("A project still uses the GitHub App. Give it an access token first.")
			}
		}
		return s.store.DeleteGitHubApp(ctx)
	})
}

func (s *Server) githubRepositories(w http.ResponseWriter, r *http.Request) {
	app := s.live().app
	if app == nil {
		reply(w, []forge.Repository{})
		return
	}
	list, err := app.Repositories(r.Context())
	if err != nil {
		slog.Error("listing the GitHub App's repositories", "err", err)
		problem(w, http.StatusBadGateway, "GitHub did not say which repositories the app may use. Check that the app still exists there.")
		return
	}
	reply(w, list)
}

// checkInstalled refuses a project whose repository the app cannot use.
func (s *Server) checkInstalled(ctx context.Context, p config.ServerProject) error {
	app := s.live().app
	if app == nil {
		return refusal("No GitHub App is connected.")
	}
	_, err := app.Token(ctx, p.Repo())
	if errors.Is(err, forge.ErrNotInstalled) {
		return refusal("The GitHub App may not use this repository yet. Add the repository to it on GitHub first.")
	}
	if err != nil {
		slog.Error("checking the GitHub App", "project", p.Slug, "err", err)
		return refusal("GitHub did not give the app access to this repository. If the app was installed a while ago, it may be waiting for new permissions to be accepted.")
	}
	return nil
}

// appWebhook takes the deliveries of the site's GitHub App, for all projects.
func (s *Server) appWebhook(w http.ResponseWriter, r *http.Request) {
	now := s.live()
	if now.GitHubApp == nil {
		problem(w, http.StatusNotFound, "Not found.")
		return
	}
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 25<<20))
	if err != nil {
		problem(w, http.StatusRequestEntityTooLarge, "Too large.")
		return
	}
	if !forge.VerifyWebhook(r.Header, b, now.GitHubApp.WebhookSecret) {
		problem(w, http.StatusUnauthorized, "The signature does not match the GitHub App's webhook secret.")
		return
	}
	branch, repo := forge.PushedBranch(r.Header, b), forge.PushedRepo(b)
	for _, p := range now.projects {
		if p.Server.App && branch == p.Server.Branch && strings.EqualFold(repo, p.Server.Repo()) {
			p.Sync()
		}
	}
	w.WriteHeader(http.StatusAccepted)
}
