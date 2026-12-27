package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"

	"hometranslate/internal/config"
	"hometranslate/internal/forge"
	"hometranslate/internal/store"
	"hometranslate/internal/sync"
)

// live is the settings in force, with everything built from them. It is replaced
// as a whole, so a request sees either the old settings or the new.
type live struct {
	store.Settings
	projects map[string]*sync.Project
	order    []string
	logins   []provider
	app      *forge.App // nil without a GitHub App
	stop     map[string]func()
}

func (s *Server) live() *live { return s.state.Load() }

// reload applies what is in the database. Projects whose settings did not change
// keep running undisturbed. Callers hold s.mu, except before the server is up.
func (s *Server) reload(ctx context.Context) error {
	set, err := s.store.Settings(ctx, s.vault)
	if err != nil {
		return err
	}
	old := s.live()
	next := &live{Settings: set, projects: map[string]*sync.Project{}, stop: map[string]func(){}, logins: s.providers(set.SignIns)}
	next.app = newApp(set.GitHubApp)
	sameApp := reflect.DeepEqual(old.GitHubApp, set.GitHubApp)
	if sameApp && old.app != nil {
		next.app = old.app // it remembers tokens
	}
	var start []*sync.Project
	for _, sp := range set.Projects {
		p := old.projects[sp.Slug]
		if p == nil || p.Server != sp || sp.App && !sameApp {
			was := p
			p = sync.New(sp, next.access(sp), s.store, s.env.DataDir, s.env.BuildsDir, s.env.BundledDir, s.events.Send)
			if was != nil {
				old.stop[sp.Slug]() // two must never work in the same clone
				p.Inherit(was)
			}
			start = append(start, p)
		} else {
			next.stop[sp.Slug] = old.stop[sp.Slug]
		}
		next.projects[sp.Slug] = p
		next.order = append(next.order, sp.Slug)
	}
	for slug, p := range old.projects {
		if next.projects[slug] == nil {
			old.stop[slug]()
			p.Forget()
		}
	}
	for _, p := range start {
		ctx, cancel := context.WithCancel(s.ctx)
		done := make(chan struct{})
		next.stop[p.Server.Slug] = func() { cancel(); <-done }
		s.running.Go(func() { defer close(done); p.Run(ctx) })
	}
	s.state.Store(next)
	return nil
}

// apply runs a change to the settings and puts it into force.
func (s *Server) apply(w http.ResponseWriter, r *http.Request, change func(ctx context.Context) error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	// Someone closing the tab must not leave this half done.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), time.Minute)
	defer cancel()
	err := change(ctx)
	var no refusal
	if errors.As(err, &no) {
		problem(w, http.StatusBadRequest, string(no))
		return
	}
	if err == nil {
		err = s.reload(ctx)
	}
	if err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
	// Open editors reload what they know about the projects.
	for _, slug := range s.live().order {
		s.events.Send("synced", map[string]any{"project": slug, "locales": []string{}, "all": true})
	}
}

// refusal is a reason shown to the admin.
type refusal string

func (r refusal) Error() string { return string(r) }

func refuse(err error) error {
	if err == nil {
		return nil
	}
	return refusal(err.Error())
}

func (s *Server) setup(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Code string `json:"code"`
	}
	if !body(w, r, &in) {
		return
	}
	// The address this page was opened at is the one the site is reached at.
	site := config.Site{URL: r.Header.Get("Origin"), PublicRead: true}
	if err := site.Validate(); err != nil {
		problem(w, http.StatusBadRequest, err.Error())
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	token, err := s.store.UseSetupCode(r.Context(), strings.ToUpper(strings.TrimSpace(in.Code)), site.URL)
	if errors.Is(err, store.ErrNotFound) {
		problem(w, http.StatusForbidden, "That code is wrong or has expired. The newest one is at the end of the server's log.")
		return
	}
	if err == nil {
		err = s.reload(r.Context())
	}
	if err != nil {
		fail(w, err)
		return
	}
	s.setCookie(w, "ht_session", token, store.SessionLife)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) settings(w http.ResponseWriter, _ *http.Request) {
	type signIn struct {
		config.SignIn
		HasSecret bool   `json:"hasSecret"`
		Callback  string `json:"callback"`
	}
	type project struct {
		config.ServerProject
		HasToken bool `json:"hasToken"`
	}
	now := s.live()
	signIns, projects, bundled := []signIn{}, []project{}, []string{}
	for _, x := range now.SignIns {
		signIns = append(signIns, signIn{x, x.ClientSecret != "", s.callback(x.ID)})
	}
	for _, p := range now.Projects {
		projects = append(projects, project{p, p.Token != ""})
	}
	found, _ := filepath.Glob(filepath.Join(s.env.BundledDir, "*", "project.yaml"))
	for _, f := range found {
		bundled = append(bundled, filepath.Base(filepath.Dir(f)))
	}
	var app any
	if a := now.GitHubApp; a != nil {
		app = map[string]string{"name": a.Name, "url": a.URL, "installUrl": a.InstallURL()}
	}
	reply(w, map[string]any{"githubApp": app, "url": now.URL, "publicRead": now.PublicRead, "signIns": signIns, "projects": projects, "bundled": bundled})
}

func (s *Server) saveSite(w http.ResponseWriter, r *http.Request) {
	var in config.Site
	if !body(w, r, &in) {
		return
	}
	s.apply(w, r, func(ctx context.Context) error {
		if err := in.Validate(); err != nil {
			return refuse(err)
		}
		return s.store.SaveSite(ctx, in)
	})
}

func (s *Server) saveSignIn(w http.ResponseWriter, r *http.Request) {
	var in struct {
		config.SignIn
		Secret string `json:"secret"` // "" keeps the saved one
		New    bool   `json:"new"`
	}
	if !body(w, r, &in) {
		return
	}
	s.apply(w, r, func(ctx context.Context) error {
		x := in.SignIn
		x.ID, x.ClientSecret = r.PathValue("id"), in.Secret
		list := s.live().SignIns
		if i := slices.IndexFunc(list, func(o config.SignIn) bool { return o.ID == x.ID }); i >= 0 {
			if in.New {
				return refusal("There is already a sign-in with that short name.")
			}
			if list[i].Issuer != x.Issuer && x.ID == user(r).Provider {
				return refusal("You are signed in with this one. Sign in another way first, so you do not lock yourself out.")
			}
			if x.ClientSecret == "" {
				// A saved secret only ever goes to the provider it was entered for.
				if host(list[i].Issuer) != host(x.Issuer) {
					return refusal("Enter the client secret again, because the issuer changed.")
				}
				x.ClientSecret = list[i].ClientSecret
			}
		}
		if err := x.Validate(); err != nil {
			return refuse(err)
		}
		return s.store.SaveSignIn(ctx, s.vault, x)
	})
}

func (s *Server) deleteSignIn(w http.ResponseWriter, r *http.Request) {
	s.apply(w, r, func(ctx context.Context) error {
		if r.PathValue("id") == user(r).Provider {
			return refusal("You are signed in with this one. Sign in another way first, so you do not lock yourself out.")
		}
		return s.store.DeleteSignIn(ctx, r.PathValue("id"))
	})
}

func (s *Server) saveProject(w http.ResponseWriter, r *http.Request) {
	var in struct {
		config.ServerProject
		Token string `json:"token"` // "" keeps the saved one
		New   bool   `json:"new"`
	}
	if !body(w, r, &in) {
		return
	}
	s.apply(w, r, func(ctx context.Context) error {
		p, now := in.ServerProject, s.live()
		p.Slug, p.Token = r.PathValue("slug"), in.Token
		if old := now.projects[p.Slug]; old != nil {
			if in.New {
				return refusal("There is already a project with that short name.")
			}
			p.WebhookSecret = old.Server.WebhookSecret
			if p.Token == "" {
				if !p.App && old.Server.Token != "" && (host(old.Server.Git) != host(p.Git) || host(old.Server.APIURL) != host(p.APIURL)) {
					return refusal("Enter the access token again, because the repository moved to another server.")
				}
				p.Token = old.Server.Token
			}
		}
		if p.WebhookSecret == "" {
			b := make([]byte, 32)
			_, _ = rand.Read(b)
			p.WebhookSecret = hex.EncodeToString(b)
		}
		if err := p.Validate(s.env.DevLogin && now.Local()); err != nil {
			return refuse(err)
		}
		if p.App {
			if err := s.checkInstalled(ctx, p); err != nil {
				return err
			}
		}
		if p.Bundled != "" {
			if _, err := os.Stat(filepath.Join(s.env.BundledDir, p.Bundled, "project.yaml")); err != nil {
				return refusal("Those bundled settings do not exist.")
			}
		}
		return s.store.SaveProject(ctx, s.vault, p)
	})
}

func (s *Server) deleteProject(w http.ResponseWriter, r *http.Request) {
	s.apply(w, r, func(ctx context.Context) error { return s.store.DeleteProject(ctx, r.PathValue("slug")) })
}

func host(s string) string {
	u, err := url.Parse(s)
	if err != nil {
		return s
	}
	return u.Host
}

// OfferSetup prints a setup code while the site has no admin.
func (s *Server) OfferSetup(ctx context.Context) error {
	if !s.live().NoAdmin {
		return nil
	}
	code, err := s.store.NewSetupCode(ctx)
	if err == nil {
		slog.Info("this site has no admin yet; open it in a browser and enter this setup code", "code", code)
	}
	return err
}
