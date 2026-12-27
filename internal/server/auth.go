package server

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/mail"
	"slices"
	"strings"
	"sync"
	"time"

	"hometranslate/internal/config"
	"hometranslate/internal/store"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
	"golang.org/x/oauth2/github"
)

// provider signs people in. identify turns a finished login into a user; admin
// is nil when the provider has no opinion.
type provider struct {
	id, name string
	setup    func(ctx context.Context) (*oauth2.Config, error)
	identify func(ctx context.Context, tok *oauth2.Token, nonce string) (u store.User, admin *bool, err error)
}

// errDenied is shown to the person signing in.
type errDenied string

func (e errDenied) Error() string { return string(e) }

func (s *Server) providers(list []config.SignIn) []provider {
	var out []provider
	for _, c := range list {
		if c.ID == config.GitHub {
			out = append(out, s.githubProvider(c))
		} else {
			out = append(out, s.oidcProvider(c))
		}
	}
	return out
}

func (s *Server) callback(id string) string { return s.live().URL + "/auth/callback/" + id }

func (s *Server) oidcProvider(c config.SignIn) provider {
	var mu sync.Mutex
	var disc *oidc.Provider
	// Looked up on first use, so an identity provider that is down does not stop
	// HomeTranslate from starting.
	discover := func(ctx context.Context) (*oidc.Provider, error) {
		mu.Lock()
		defer mu.Unlock()
		if disc != nil {
			return disc, nil
		}
		// The provider keeps this context for fetching keys later on.
		ctx = oidc.ClientContext(context.WithoutCancel(ctx), &http.Client{Timeout: 15 * time.Second})
		p, err := oidc.NewProvider(ctx, c.Issuer)
		if err != nil {
			// Whether an issuer ends in a slash is easy to get wrong. Trying the
			// other spelling is safe: the provider must still declare exactly it.
			other, cut := strings.CutSuffix(c.Issuer, "/")
			if !cut {
				other += "/"
			}
			if p2, err2 := oidc.NewProvider(ctx, other); err2 == nil {
				p, err = p2, nil
			}
		}
		if err != nil {
			return nil, err
		}
		disc = p
		return p, nil
	}
	setup := func(ctx context.Context) (*oauth2.Config, error) {
		p, err := discover(ctx)
		if err != nil {
			return nil, err
		}
		return &oauth2.Config{ClientID: c.ClientID, ClientSecret: c.ClientSecret, Endpoint: p.Endpoint(),
			RedirectURL: s.callback(c.ID), Scopes: []string{oidc.ScopeOpenID, "profile", "email"}}, nil
	}
	identify := func(ctx context.Context, tok *oauth2.Token, nonce string) (store.User, *bool, error) {
		p, err := discover(ctx)
		if err != nil {
			return store.User{}, nil, err
		}
		raw, ok := tok.Extra("id_token").(string)
		if !ok {
			return store.User{}, nil, errors.New("no id_token in the response")
		}
		id, err := p.Verifier(&oidc.Config{ClientID: c.ClientID}).Verify(ctx, raw)
		if err != nil {
			return store.User{}, nil, err
		}
		if id.Nonce != nonce {
			return store.User{}, nil, errors.New("nonce mismatch")
		}
		claims := map[string]any{}
		if err := id.Claims(&claims); err != nil {
			return store.User{}, nil, err
		}
		// Many providers put profile details only in userinfo.
		if info, err := p.UserInfo(ctx, oauth2.StaticTokenSource(tok)); err == nil && info.Subject == id.Subject {
			extra := map[string]any{}
			if info.Claims(&extra) == nil {
				for k, v := range extra {
					if _, ok := claims[k]; !ok {
						claims[k] = v
					}
				}
			}
		}
		str := func(k string) string { v, _ := claims[k].(string); return v }
		var groups []string
		switch v := claims[c.GroupsClaim].(type) {
		case []any:
			for _, g := range v {
				if g, ok := g.(string); ok {
					groups = append(groups, g)
				}
			}
		case string:
			groups = []string{v}
		}
		in := func(want []string) bool {
			return slices.ContainsFunc(want, func(g string) bool { return slices.Contains(groups, g) })
		}
		if len(c.AllowedGroups) > 0 && !in(c.AllowedGroups) && !in(c.AdminGroups) {
			return store.User{}, nil, errDenied("Your account is not in a group that may translate here.")
		}
		login := first(str("preferred_username"), str("nickname"), id.Subject)
		u := store.User{Provider: c.ID, Issuer: strings.TrimRight(id.Issuer, "/"), Subject: id.Subject, Login: login, Name: first(str("name"), login), Avatar: str("picture")}
		u.CommitEmail = s.noReply(c.ID, id.Subject)
		var admin *bool
		if len(c.AdminGroups) > 0 {
			is := in(c.AdminGroups)
			admin = &is
		}
		return u, admin, nil
	}
	return provider{c.ID, first(c.Name, c.ID), setup, identify}
}

func (s *Server) githubProvider(c config.SignIn) provider {
	setup := func(context.Context) (*oauth2.Config, error) {
		// No scopes: the public profile is all this needs.
		return &oauth2.Config{ClientID: c.ClientID, ClientSecret: c.ClientSecret, Endpoint: github.Endpoint,
			RedirectURL: s.callback("github")}, nil
	}
	identify := func(ctx context.Context, tok *oauth2.Token, _ string) (store.User, *bool, error) {
		client := oauth2.NewClient(ctx, oauth2.StaticTokenSource(tok))
		client.Timeout = 15 * time.Second
		res, err := client.Get("https://api.github.com/user")
		if err != nil {
			return store.User{}, nil, err
		}
		defer res.Body.Close()
		var g struct {
			ID        int64
			Login     string
			Name      string
			AvatarURL string `json:"avatar_url"`
		}
		if res.StatusCode != http.StatusOK {
			return store.User{}, nil, fmt.Errorf("GitHub said %s", res.Status)
		}
		if err := json.NewDecoder(http.MaxBytesReader(nil, res.Body, 1<<20)).Decode(&g); err != nil {
			return store.User{}, nil, err
		}
		if g.ID == 0 {
			return store.User{}, nil, errors.New("GitHub returned no account")
		}
		return store.User{Provider: "github", Subject: fmt.Sprint(g.ID), Login: g.Login, Name: first(g.Name, g.Login), Avatar: g.AvatarURL,
			// GitHub links commits with this address to the profile.
			CommitEmail: fmt.Sprintf("%d+%s@users.noreply.github.com", g.ID, g.Login)}, nil, nil
	}
	return provider{"github", "GitHub", setup, identify}
}

// noReply stands in for a real address: commits are public, and nobody signing in
// to translate has agreed to publish their email.
func (s *Server) noReply(provider, subject string) string {
	h := sha256.Sum256([]byte(provider + "\x00" + subject))
	host := strings.Split(strings.SplitN(s.live().URL, "://", 2)[1], ":")[0]
	addr := fmt.Sprintf("%x@users.noreply.%s", h[:6], host)
	if _, err := mail.ParseAddress(addr); err != nil {
		return "translator@localhost"
	}
	return addr
}

func first(ss ...string) string {
	for _, s := range ss {
		if s = strings.TrimSpace(s); s != "" {
			return s
		}
	}
	return ""
}

// ---- cookies -------------------------------------------------------------------

func (s *Server) secure() bool { return strings.HasPrefix(s.live().URL, "https://") }

func (s *Server) cookieName(n string) string {
	if s.secure() {
		return "__Host-" + n // cannot be planted by a sibling host such as the preview
	}
	return n
}

func (s *Server) setCookie(w http.ResponseWriter, name, value string, life time.Duration) {
	c := &http.Cookie{Name: s.cookieName(name), Value: value, Path: "/", HttpOnly: true, Secure: s.secure(),
		SameSite: http.SameSiteLaxMode, MaxAge: int(life.Seconds())}
	if value == "" {
		c.MaxAge = -1
	}
	http.SetCookie(w, c)
}

func (s *Server) cookie(r *http.Request, name string) string {
	c, err := r.Cookie(s.cookieName(name))
	if err != nil {
		return ""
	}
	return c.Value
}

// flow is what must survive the trip to the identity provider and back.
type flow struct {
	Provider, State, Nonce, Verifier, Next string
	Expires                                int64
}

func (s *Server) seal(f flow) string {
	b, _ := json.Marshal(f)
	body := base64.RawURLEncoding.EncodeToString(b)
	return body + "." + base64.RawURLEncoding.EncodeToString(s.mac(body))
}

func (s *Server) mac(body string) []byte {
	m := hmac.New(sha256.New, s.flowKey)
	m.Write([]byte(body))
	return m.Sum(nil)
}

func (s *Server) unseal(v string) (f flow, ok bool) {
	body, sig, _ := strings.Cut(v, ".")
	got, err := base64.RawURLEncoding.DecodeString(sig)
	if err != nil || !hmac.Equal(got, s.mac(body)) {
		return f, false
	}
	b, err := base64.RawURLEncoding.DecodeString(body)
	return f, err == nil && json.Unmarshal(b, &f) == nil && time.Now().Unix() < f.Expires
}

func (s *Server) provider(id string) (provider, bool) {
	logins := s.live().logins
	i := slices.IndexFunc(logins, func(p provider) bool { return p.id == id })
	if i < 0 {
		return provider{}, false
	}
	return logins[i], true
}

// localPath keeps "next" from sending people to another site after signing in.
func localPath(p string) string {
	if !strings.HasPrefix(p, "/") || strings.HasPrefix(p, "//") || strings.ContainsAny(p, "\\\r\n\t") {
		return "/"
	}
	return p
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	p, ok := s.provider(r.PathValue("provider"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	cfg, err := p.setup(r.Context())
	if err != nil {
		s.loginFailed(w, r, p, err)
		return
	}
	f := flow{Provider: p.id, State: rand.Text(), Nonce: rand.Text(), Verifier: oauth2.GenerateVerifier(),
		Next: localPath(r.URL.Query().Get("next")), Expires: time.Now().Add(10 * time.Minute).Unix()}
	s.setCookie(w, "ht_login", s.seal(f), 10*time.Minute)
	http.Redirect(w, r, cfg.AuthCodeURL(f.State, oidc.Nonce(f.Nonce), oauth2.S256ChallengeOption(f.Verifier)), http.StatusFound)
}

func (s *Server) loginDone(w http.ResponseWriter, r *http.Request) {
	p, ok := s.provider(r.PathValue("provider"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	f, ok := s.unseal(s.cookie(r, "ht_login"))
	s.setCookie(w, "ht_login", "", 0)
	if !ok || f.Provider != p.id || !hmac.Equal([]byte(f.State), []byte(r.URL.Query().Get("state"))) {
		s.loginFailed(w, r, p, errDenied("That sign-in link expired. Please try again."))
		return
	}
	if e := r.URL.Query().Get("error"); e != "" {
		s.loginFailed(w, r, p, fmt.Errorf("provider returned %q", e))
		return
	}
	cfg, err := p.setup(r.Context())
	if err != nil {
		s.loginFailed(w, r, p, err)
		return
	}
	tok, err := cfg.Exchange(r.Context(), r.URL.Query().Get("code"), oauth2.VerifierOption(f.Verifier))
	if err != nil {
		s.loginFailed(w, r, p, err)
		return
	}
	u, admin, err := p.identify(r.Context(), tok, f.Nonce)
	if err != nil {
		s.loginFailed(w, r, p, err)
		return
	}
	s.finishLogin(w, r, p, u, admin, f.Next)
}

func (s *Server) finishLogin(w http.ResponseWriter, r *http.Request, p provider, u store.User, admin *bool, next string) {
	// Whoever holds the setup session and then signs in properly takes over from it.
	setup := user(r) != nil && user(r).Provider == store.SetupProvider
	if setup {
		yes := true
		admin = &yes
	}
	saved, err := s.store.SignIn(r.Context(), u, admin)
	if err == nil && saved.Blocked {
		err = errDenied("This account has been blocked by an admin.")
	}
	if err != nil {
		s.loginFailed(w, r, p, err)
		return
	}
	if saved.Admin {
		// There is an admin now, so every setup session has served its purpose.
		if err := s.store.EndSetup(r.Context()); err != nil {
			s.loginFailed(w, r, p, err)
			return
		}
	}
	token, err := s.store.NewSession(r.Context(), saved.ID)
	if err != nil {
		s.loginFailed(w, r, p, err)
		return
	}
	if setup {
		s.mu.Lock()
		err := s.reload(r.Context())
		s.mu.Unlock()
		if err != nil {
			slog.Error("reload", "err", err)
		}
	}
	s.setCookie(w, "ht_session", token, store.SessionLife)
	http.Redirect(w, r, next, http.StatusFound)
}

func (s *Server) loginFailed(w http.ResponseWriter, r *http.Request, p provider, err error) {
	slog.Warn("sign-in failed", "provider", p.id, "err", err)
	msg := "Signing in with " + p.name + " did not work. Please try again."
	var d errDenied
	if errors.As(err, &d) {
		msg = string(d)
	}
	s.setCookie(w, "ht_notice", base64.RawURLEncoding.EncodeToString([]byte(msg)), time.Minute)
	http.Redirect(w, r, "/", http.StatusFound)
}

// devLogin lets anyone in, so it only works for a site on localhost.
func (s *Server) devLogin(w http.ResponseWriter, r *http.Request) {
	if !s.env.DevLogin || !s.live().Local() {
		http.NotFound(w, r)
		return
	}
	name := first(r.FormValue("name"), "dev")
	admin := name == "admin"
	s.finishLogin(w, r, provider{id: "dev", name: "dev"}, store.User{Provider: "dev", Subject: name, Login: name, Name: name,
		CommitEmail: s.noReply("dev", name)}, &admin, localPath(r.FormValue("next")))
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if err := s.store.EndSession(r.Context(), s.cookie(r, "ht_session")); err != nil {
		fail(w, err)
		return
	}
	s.setCookie(w, "ht_session", "", 0)
	w.WriteHeader(http.StatusNoContent)
}
