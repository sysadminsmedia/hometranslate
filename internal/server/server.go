// Package server is the web side: the API the editor uses, webhooks, live
// events, and the sandboxed previews.
package server

import (
	"compress/gzip"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
	stdsync "sync"
	"sync/atomic"

	"hometranslate/internal/config"
	"hometranslate/internal/forge"
	"hometranslate/internal/message"
	"hometranslate/internal/store"
	"hometranslate/internal/sync"
)

type Server struct {
	env     config.Env
	store   *store.Store
	vault   *store.Vault
	flowKey []byte
	events  *Hub
	checks  checkCache
	web     fs.FS

	ctx     context.Context // ends when the server stops
	state   atomic.Pointer[live]
	mu      stdsync.Mutex // one change of settings at a time
	running stdsync.WaitGroup
}

// New starts every project in the database. They stop when ctx ends; Wait returns
// once they have.
func New(ctx context.Context, env config.Env, st *store.Store, vault *store.Vault, web fs.FS) (*Server, error) {
	s := &Server{env: env, store: st, vault: vault, events: NewHub(), web: web, flowKey: make([]byte, 32), ctx: ctx}
	_, _ = rand.Read(s.flowKey)
	s.state.Store(&live{})
	return s, s.reload(ctx)
}

func (s *Server) Wait() { s.running.Wait() }

type ctxKey int

const (
	userKey ctxKey = iota
	projectKey
)

func user(r *http.Request) *store.User { u, _ := r.Context().Value(userKey).(*store.User); return u }

func project(r *http.Request) *sync.Project { return r.Context().Value(projectKey).(*sync.Project) }

// Handler serves the main site.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	read := func(h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if user(r) == nil && !s.live().PublicRead {
				problem(w, http.StatusUnauthorized, "Sign in to continue.")
				return
			}
			h(w, r)
		}
	}
	signedIn := func(h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if user(r) == nil {
				problem(w, http.StatusUnauthorized, "Sign in to translate.")
				return
			}
			h(w, r)
		}
	}
	admin := func(h http.HandlerFunc) http.HandlerFunc {
		return signedIn(func(w http.ResponseWriter, r *http.Request) {
			if !user(r).Admin {
				problem(w, http.StatusForbidden, "Only admins can do that.")
				return
			}
			h(w, r)
		})
	}
	in := func(h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			p, ok := s.live().projects[r.PathValue("project")]
			if !ok {
				problem(w, http.StatusNotFound, "No such project.")
				return
			}
			h(w, r.WithContext(context.WithValue(r.Context(), projectKey, p)))
		}
	}

	mux.HandleFunc("GET /healthz", s.health)
	mux.HandleFunc("GET /api/me", s.me)
	mux.HandleFunc("GET /api/projects", read(s.listProjects))
	mux.HandleFunc("GET /api/projects/{project}", read(in(s.getProject)))
	mux.HandleFunc("GET /api/projects/{project}/keys", read(in(s.keys)))
	mux.HandleFunc("POST /api/projects/{project}/locales", signedIn(in(s.addLocale)))
	mux.HandleFunc("GET /api/projects/{project}/locales/{locale}", read(in(s.strings)))
	mux.HandleFunc("PUT /api/projects/{project}/locales/{locale}", signedIn(in(s.save)))
	mux.HandleFunc("GET /api/projects/{project}/locales/{locale}/history", read(in(s.history)))
	mux.HandleFunc("GET /api/events", read(s.events.serve))
	mux.HandleFunc("GET /api/projects/{project}/status", admin(in(s.status)))
	mux.HandleFunc("POST /api/projects/{project}/sync", admin(in(func(w http.ResponseWriter, r *http.Request) {
		project(r).Sync()
		w.WriteHeader(http.StatusAccepted)
	})))
	mux.HandleFunc("POST /api/projects/{project}/deliver", admin(in(func(w http.ResponseWriter, r *http.Request) {
		project(r).Deliver()
		w.WriteHeader(http.StatusAccepted)
	})))
	mux.HandleFunc("PUT /api/projects/{project}/reviewers", admin(in(s.setReviewer)))
	mux.HandleFunc("GET /api/users", admin(s.users))
	mux.HandleFunc("PUT /api/users/{id}", admin(s.updateUser))
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) { problem(w, http.StatusNotFound, "Not found.") })

	mux.HandleFunc("GET /badge/{project}/{file}", read(in(s.badge)))

	mux.HandleFunc("GET /auth/login/{provider}", s.login)
	mux.HandleFunc("GET /auth/callback/{provider}", s.loginDone)
	mux.HandleFunc("POST /auth/logout", s.logout)
	mux.HandleFunc("GET /auth/dev", s.devLogin)
	mux.HandleFunc("POST /api/setup", s.setup)
	mux.HandleFunc("GET /api/settings", admin(s.settings))
	mux.HandleFunc("PUT /api/settings", admin(s.saveSite))
	mux.HandleFunc("PUT /api/settings/sign-ins/{id}", admin(s.saveSignIn))
	mux.HandleFunc("DELETE /api/settings/sign-ins/{id}", admin(s.deleteSignIn))
	mux.HandleFunc("PUT /api/settings/projects/{slug}", admin(s.saveProject))
	mux.HandleFunc("DELETE /api/settings/projects/{slug}", admin(s.deleteProject))
	mux.HandleFunc("POST /api/settings/github-app", admin(s.startGitHubApp))
	mux.HandleFunc("DELETE /api/settings/github-app", admin(s.deleteGitHubApp))
	mux.HandleFunc("GET /api/settings/github-app/repositories", admin(s.githubRepositories))
	mux.HandleFunc("GET /auth/github-app", s.finishGitHubApp)
	mux.HandleFunc("/", s.app)

	// Browsers say where a request came from; writes from other sites are refused.
	guarded := http.NewCrossOriginProtection().Handler(s.withUser(mux))
	root := http.NewServeMux()
	root.HandleFunc("POST /webhooks/{project}", s.webhook) // signed instead
	root.HandleFunc("POST /webhooks", s.appWebhook)
	root.HandleFunc("GET /preview/{project}/{token}/{path...}", s.preview)
	root.Handle("/", guarded)
	return secureHeaders(s.frameSources(), compress(root))
}

func (s *Server) withUser(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if tok := s.cookie(r, "ht_session"); tok != "" && !strings.HasPrefix(r.URL.Path, "/assets/") {
			u, err := s.store.SessionUser(r.Context(), tok)
			if err == nil {
				r = r.WithContext(context.WithValue(r.Context(), userKey, u))
			} else if !errors.Is(err, store.ErrNotFound) {
				fail(w, err)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) frameSources() func() string {
	return func() string {
		out := []string{"'self'"}
		now := s.live()
		for _, slug := range now.order {
			if o := s.previewURL(now.projects[slug]); strings.HasPrefix(o, "http") {
				out = append(out, o)
			}
		}
		return strings.Join(out, " ")
	}
}

func secureHeaders(frames func() string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'self'; script-src "+r.Host+"/assets/; img-src 'self' https: data:; style-src 'self' 'unsafe-inline'; font-src 'self' data:; "+
			"frame-src "+frames()+"; frame-ancestors 'none'; base-uri 'none'; form-action 'self' "+githubSite+"; object-src 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		next.ServeHTTP(w, r)
	})
}

// ---- replies ------------------------------------------------------------------------

func reply(w http.ResponseWriter, v any) { replyStatus(w, http.StatusOK, v) }

func replyStatus(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func problem(w http.ResponseWriter, code int, msg string) {
	replyStatus(w, code, map[string]string{"error": msg})
}

func fail(w http.ResponseWriter, err error) {
	if errors.Is(err, store.ErrNotFound) {
		problem(w, http.StatusNotFound, "Not found.")
		return
	}
	if errors.Is(err, context.Canceled) {
		return
	}
	slog.Error("request failed", "err", err)
	problem(w, http.StatusInternalServerError, "Something went wrong on the server. Try again in a moment.")
}

func body(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		problem(w, http.StatusBadRequest, "The request could not be read.")
		return false
	}
	return true
}

type gzipWriter struct {
	http.ResponseWriter
	gz      *gzip.Writer
	decided bool
}

var gzips = stdsync.Pool{New: func() any { w, _ := gzip.NewWriterLevel(io.Discard, gzip.BestSpeed); return w }}

func (g *gzipWriter) WriteHeader(code int) {
	if !g.decided {
		g.decided = true
		h := g.Header()
		t := h.Get("Content-Type")
		// Not for event streams, and partial content has its own encoding rules.
		if code == http.StatusOK && h.Get("Content-Encoding") == "" && regexpText.MatchString(t) {
			h.Set("Content-Encoding", "gzip")
			h.Del("Content-Length")
			g.gz = gzips.Get().(*gzip.Writer)
			g.gz.Reset(g.ResponseWriter)
		}
	}
	g.ResponseWriter.WriteHeader(code)
}

func (g *gzipWriter) Write(b []byte) (int, error) {
	if !g.decided {
		g.WriteHeader(http.StatusOK)
	}
	if g.gz != nil {
		return g.gz.Write(b)
	}
	return g.ResponseWriter.Write(b)
}

func (g *gzipWriter) Unwrap() http.ResponseWriter { return g.ResponseWriter }

var regexpText = regexp.MustCompile(`^(application/(json|javascript|wasm)|text/(html|css|javascript)|image/svg)`)

func compress(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Add("Vary", "Accept-Encoding")
		if !strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") || r.Header.Get("Range") != "" {
			next.ServeHTTP(w, r)
			return
		}
		g := &gzipWriter{ResponseWriter: w}
		defer func() {
			if g.gz != nil {
				_ = g.gz.Close()
				gzips.Put(g.gz)
			}
		}()
		next.ServeHTTP(g, r)
	})
}

// ---- handlers --------------------------------------------------------------------------

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	if err := s.store.Ping(r.Context()); err != nil {
		problem(w, http.StatusServiceUnavailable, "The database is not reachable.")
		return
	}
	reply(w, map[string]bool{"ok": true})
}

func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	type login struct {
		Name string `json:"name"`
		URL  string `json:"url"`
	}
	logins := []login{}
	for _, p := range s.live().logins {
		logins = append(logins, login{p.name, "/auth/login/" + p.id})
	}
	if s.env.DevLogin && s.live().Local() {
		logins = append(logins, login{"a test account", "/auth/dev?name=dev"}, login{"a test admin", "/auth/dev?name=admin"})
	}
	notice := ""
	if v := s.cookie(r, "ht_notice"); v != "" {
		b, _ := base64.RawURLEncoding.DecodeString(v)
		notice = string(b)
		s.setCookie(w, "ht_notice", "", 0)
	}
	reply(w, map[string]any{"user": user(r), "logins": logins, "publicRead": s.live().PublicRead, "notice": notice, "setup": s.live().NoAdmin})
}

type checkKey struct {
	syn      message.Syntax
	src, val string
}

// checkCache remembers verdicts, since the same strings are checked on every load.
type checkCache struct {
	mu stdsync.RWMutex
	m  map[checkKey][]message.Issue
}

func (c *checkCache) check(syn message.Syntax, src, val string) []message.Issue {
	k := checkKey{syn, src, val}
	c.mu.RLock()
	v, ok := c.m[k]
	c.mu.RUnlock()
	if ok {
		return v
	}
	v = message.Check(syn, src, val)
	c.mu.Lock()
	if c.m == nil || len(c.m) > 500_000 {
		c.m = map[checkKey][]message.Issue{}
	}
	c.m[k] = v
	c.mu.Unlock()
	return v
}

type projectInfo struct {
	Slug    string         `json:"slug"`
	Name    string         `json:"name"`
	Source  string         `json:"source"`
	Syntax  message.Syntax `json:"syntax"`
	Total   int            `json:"total"`
	Locales []localeInfo   `json:"locales"`
	Preview string         `json:"preview"` // address, "" when there is none
	CodeURL string         `json:"codeUrl"`
	// Approvals: translations wait for a reviewer. Reviews is the languages
	// the person asking may approve, "*" for all.
	Approvals bool     `json:"approvals"`
	Reviews   []string `json:"reviews"`
	Ready     bool     `json:"ready"`
}

type localeInfo struct {
	store.Locale
	Broken int `json:"broken"`
}

// previewToken makes a preview's address unguessable. Requests from inside the
// sandbox carry no session, so this is what keeps a private site's previews private.
func previewToken(p *sync.Project) string {
	m := hmac.New(sha256.New, []byte(p.Server.WebhookSecret))
	m.Write([]byte("preview " + p.Server.Slug))
	return hex.EncodeToString(m.Sum(nil)[:12])
}

// previewURL is where the editor finds a project's preview, or "". It is a path on
// this site, unless the project brings its own deployment.
func (s *Server) previewURL(p *sync.Project) string {
	spec := p.Spec()
	if spec == nil {
		return ""
	}
	if spec.Preview.URL != "" {
		u, err := url.Parse(spec.Preview.URL)
		if err != nil || u.Scheme+"://"+u.Host == s.live().URL {
			return ""
		}
		return u.Scheme + "://" + u.Host
	}
	if spec.Preview.Build != "" && p.Server.AllowBuild {
		if _, err := p.ReadPreview("__ht/frame.js", 1<<20); err == nil {
			return "/preview/" + p.Server.Slug + "/" + previewToken(p) + "/"
		}
	}
	return ""
}

// locales lists every language of a project. The main one is always complete.
func (s *Server) locales(ctx context.Context, p *sync.Project, total int) ([]store.Locale, error) {
	list, err := s.store.Locales(ctx, p.Server.Slug)
	if spec := p.Spec(); err == nil && spec != nil {
		list = withMain(list, spec.Source, total)
	}
	return list, err
}

func withMain(list []store.Locale, code string, total int) []store.Locale {
	list = slices.DeleteFunc(list, func(l store.Locale) bool { return l.Code == code })
	i, _ := slices.BinarySearchFunc(list, code, func(l store.Locale, c string) int { return strings.Compare(l.Code, c) })
	return slices.Insert(list, i, store.Locale{Code: code, Translated: total})
}

func (s *Server) info(ctx context.Context, p *sync.Project, u *store.User) (projectInfo, error) {
	out := projectInfo{Slug: p.Server.Slug, Name: p.Server.Slug, Locales: []localeInfo{}, Reviews: []string{}}
	spec := p.Spec()
	if spec == nil {
		return out, nil
	}
	out.Ready, out.Name, out.Source, out.Syntax = true, spec.Name, spec.Source, spec.Syntax
	out.Preview, out.CodeURL = s.previewURL(p), p.CodeURL()
	out.Approvals = p.Server.Approvals
	var err error
	if p.Server.Approvals {
		if out.Reviews, err = s.store.Reviews(ctx, out.Slug, u); err != nil {
			return out, err
		}
	}
	if out.Total, err = s.store.SourceCount(ctx, out.Slug); err != nil {
		return out, err
	}
	locales, err := s.locales(ctx, p, out.Total)
	if err != nil {
		return out, err
	}
	pairs, err := s.store.Pairs(ctx, out.Slug)
	if err != nil {
		return out, err
	}
	broken := map[string]int{}
	for _, x := range pairs {
		if message.HasErrors(s.checks.check(spec.Syntax, x.Source, x.Value)) {
			broken[x.Locale]++
		}
	}
	for _, l := range locales {
		out.Locales = append(out.Locales, localeInfo{l, broken[l.Code]})
	}
	return out, nil
}

func (s *Server) listProjects(w http.ResponseWriter, r *http.Request) {
	out := []projectInfo{}
	now := s.live()
	for _, slug := range now.order {
		i, err := s.info(r.Context(), now.projects[slug], user(r))
		if err != nil {
			fail(w, err)
			return
		}
		out = append(out, i)
	}
	reply(w, out)
}

func (s *Server) getProject(w http.ResponseWriter, r *http.Request) {
	i, err := s.info(r.Context(), project(r), user(r))
	if err != nil {
		fail(w, err)
		return
	}
	reply(w, i)
}

// keys is everything about keys that does not depend on the language: where they
// are used in the code, and which preview scenes show them.
func (s *Server) keys(w http.ResponseWriter, r *http.Request) {
	p := project(r)
	scenes := json.RawMessage(`{"scenes":[],"keys":{}}`)
	if b, err := p.ReadPreview("__ht/scenes.json", 16<<20); err == nil && json.Valid(b) {
		scenes = b
	}
	usages := p.Usages()
	if usages == nil {
		usages = map[string][]sync.Usage{}
	}
	reply(w, map[string]any{"usages": usages, "preview": scenes})
}

type stringInfo struct {
	store.String
	Issues []message.Issue `json:"issues,omitempty"`
}

func (s *Server) withIssues(p *sync.Project, x store.String) stringInfo {
	out := stringInfo{String: x}
	if spec := p.Spec(); spec != nil && x.Value != nil {
		out.Issues = s.checks.check(spec.Syntax, x.Source, *x.Value)
	}
	return out
}

func (s *Server) strings(w http.ResponseWriter, r *http.Request) {
	p := project(r)
	list, err := s.store.Strings(r.Context(), p.Server.Slug, r.PathValue("locale"))
	if err != nil {
		fail(w, err)
		return
	}
	spec := p.Spec()
	out := make([]stringInfo, len(list))
	for i, x := range list {
		if spec != nil && r.PathValue("locale") == spec.Source {
			out[i].String = store.String{Key: x.Key, Source: x.Source, Value: &x.Source}
			continue
		}
		out[i] = s.withIssues(p, x)
	}
	reply(w, out)
}

func (s *Server) save(w http.ResponseWriter, r *http.Request) {
	p, locale := project(r), r.PathValue("locale")
	var in struct {
		Key     string  `json:"key"`
		Value   *string `json:"value"`
		Version int64   `json:"version"`
		Approve bool    `json:"approve"`
	}
	if !body(w, r, &in) {
		return
	}
	spec := p.Spec()
	if spec == nil {
		problem(w, http.StatusServiceUnavailable, "This project has not finished loading.")
		return
	}
	if !config.ValidLocale(locale) || locale == spec.Source {
		problem(w, http.StatusBadRequest, "That language cannot be translated here.")
		return
	}
	if in.Approve {
		reviews, err := s.store.Reviews(r.Context(), p.Server.Slug, user(r))
		if err != nil {
			fail(w, err)
			return
		}
		if !p.Server.Approvals || !slices.Contains(reviews, store.AllLocales) && !slices.Contains(reviews, locale) {
			problem(w, http.StatusForbidden, "You cannot approve translations in this language.")
			return
		}
	}
	cur, err := s.store.String(r.Context(), p.Server.Slug, locale, in.Key)
	if err != nil {
		fail(w, err)
		return
	}
	if in.Value != nil && strings.TrimSpace(*in.Value) == "" {
		in.Value = nil
	}
	if in.Value != nil {
		if len(*in.Value) > 20_000 || strings.ContainsRune(*in.Value, 0) {
			problem(w, http.StatusBadRequest, "That translation is too long or contains characters that cannot be stored.")
			return
		}
		if issues := s.checks.check(spec.Syntax, cur.Source, *in.Value); message.HasErrors(issues) {
			replyStatus(w, http.StatusUnprocessableEntity, map[string]any{"error": issues[0].Text, "issues": issues})
			return
		}
	}
	if err := s.store.AddLocale(r.Context(), p.Server.Slug, locale); err != nil {
		fail(w, err)
		return
	}
	saved, err := s.store.Save(r.Context(), p.Server.Slug, locale, in.Key, in.Value, in.Version, user(r).ID, in.Approve)
	if errors.Is(err, store.ErrStale) {
		now, err := s.store.String(r.Context(), p.Server.Slug, locale, in.Key)
		if err != nil {
			fail(w, err)
			return
		}
		replyStatus(w, http.StatusConflict, map[string]any{"error": "Someone else changed this translation while you were editing.", "current": s.withIssues(p, now)})
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	out := s.withIssues(p, saved)
	s.events.Send("string", map[string]any{"project": p.Server.Slug, "locale": locale, "string": out})
	reply(w, out)
}

func (s *Server) addLocale(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Code string `json:"code"`
	}
	if !body(w, r, &in) {
		return
	}
	spec := project(r).Spec()
	if spec == nil || !config.ValidLocale(in.Code) {
		problem(w, http.StatusBadRequest, "Use a language code such as pt-BR.")
		return
	}
	slug := project(r).Server.Slug
	have, err := s.locales(r.Context(), project(r), 0)
	if err != nil {
		fail(w, err)
		return
	}
	for _, l := range have {
		if strings.EqualFold(l.Code, in.Code) {
			problem(w, http.StatusConflict, "That language is already here.")
			return
		}
	}
	if err := s.store.AddLocale(r.Context(), slug, in.Code); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) history(w http.ResponseWriter, r *http.Request) {
	h, err := s.store.History(r.Context(), project(r).Server.Slug, r.PathValue("locale"), r.URL.Query().Get("key"))
	if err != nil {
		fail(w, err)
		return
	}
	if h == nil {
		h = []store.Change{}
	}
	reply(w, h)
}

func (s *Server) status(w http.ResponseWriter, r *http.Request) {
	p := project(r)
	all, err := s.store.Pending(r.Context(), p.Server.Slug, false)
	if err != nil {
		fail(w, err)
		return
	}
	ready, err := s.store.Pending(r.Context(), p.Server.Slug, p.Server.Approvals)
	if err != nil {
		fail(w, err)
		return
	}
	reviewers, err := s.store.Reviewers(r.Context(), p.Server.Slug)
	if err != nil {
		fail(w, err)
		return
	}
	if reviewers == nil {
		reviewers = []store.Reviewer{}
	}
	reply(w, map[string]any{
		"status": p.Status(), "pending": len(ready), "unapproved": len(all) - len(ready), "reviewers": reviewers, "deliver": p.Server.Deliver, "branch": p.Server.Branch,
		"webhook": map[string]any{"url": s.live().URL + "/webhooks/" + p.Server.Slug, "secret": p.Server.WebhookSecret},
	})
}

func (s *Server) setReviewer(w http.ResponseWriter, r *http.Request) {
	var in struct {
		UserID int64  `json:"userId"`
		Locale string `json:"locale"`
		On     bool   `json:"on"`
	}
	if !body(w, r, &in) {
		return
	}
	if in.Locale != store.AllLocales && !config.ValidLocale(in.Locale) {
		problem(w, http.StatusBadRequest, "Choose a language.")
		return
	}
	if err := s.store.SetReviewer(r.Context(), project(r).Server.Slug, in.Locale, in.UserID, in.On); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) users(w http.ResponseWriter, r *http.Request) {
	list, err := s.store.Users(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	reply(w, list)
}

func (s *Server) updateUser(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Admin   bool `json:"admin"`
		Blocked bool `json:"blocked"`
	}
	var id int64
	if _, err := fmt.Sscan(r.PathValue("id"), &id); err != nil || !body(w, r, &in) {
		return
	}
	if id == user(r).ID {
		problem(w, http.StatusBadRequest, "You cannot change your own access.")
		return
	}
	s.apply(w, r, func(ctx context.Context) error { return s.store.UpdateUser(ctx, id, in.Admin, in.Blocked) })
}

func (s *Server) webhook(w http.ResponseWriter, r *http.Request) {
	p, ok := s.live().projects[r.PathValue("project")]
	if !ok {
		problem(w, http.StatusNotFound, "No such project.")
		return
	}
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 25<<20))
	if err != nil {
		problem(w, http.StatusRequestEntityTooLarge, "Too large.")
		return
	}
	if !forge.VerifyWebhook(r.Header, b, p.Server.WebhookSecret) {
		problem(w, http.StatusUnauthorized, "The signature does not match this project's webhook secret.")
		return
	}
	if forge.PushedBranch(r.Header, b) == p.Server.Branch {
		p.Sync()
	}
	w.WriteHeader(http.StatusAccepted)
}

// app serves the editor. Any path that is not a file is a page inside it.
func (s *Server) app(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
	if st, err := fs.Stat(s.web, name); err != nil || st.IsDir() {
		if strings.HasPrefix(name, "assets/") {
			http.NotFound(w, r)
			return
		}
		name = "index.html"
	}
	if strings.HasPrefix(name, "assets/") {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		w.Header().Set("Cache-Control", "no-cache")
	}
	http.ServeFileFS(w, r, s.web, name)
}

// preview hands out the compiled frontend of a project: static files, run by the
// translator's browser. The code comes from the project's repository, so it only
// ever runs in a sandbox, where it has no access to this site or the session.
func (s *Server) preview(w http.ResponseWriter, r *http.Request) {
	p, ok := s.live().projects[r.PathValue("project")]
	if !ok || !hmac.Equal([]byte(r.PathValue("token")), []byte(previewToken(p))) || s.previewURL(p) == "" {
		http.NotFound(w, r)
		return
	}
	h := w.Header()
	// Also in force when someone opens the address directly, outside our frame.
	h.Set("Content-Security-Policy", "sandbox allow-scripts allow-forms; frame-ancestors 'self'")
	// A sandboxed page counts as another site even for its own files. This lets it
	// read them; requests from it never include the translator's cookies.
	h.Set("Access-Control-Allow-Origin", "*")
	h.Set("Cache-Control", "no-cache")
	name := r.PathValue("path")
	if name == "" {
		name = "index.html"
	} else if strings.HasPrefix(name, "_nuxt/") || strings.HasPrefix(name, "assets/") {
		h.Set("Cache-Control", "public, max-age=31536000, immutable")
	}
	f, err := p.OpenPreview(name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		http.NotFound(w, r)
		return
	}
	http.ServeContent(w, r, name, st.ModTime(), f)
}
