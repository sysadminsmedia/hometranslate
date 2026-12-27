package server

import (
	"bytes"
	"context"
	"crypto"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"hometranslate/internal/config"
	"hometranslate/internal/forge"
	"hometranslate/internal/store"
)

// fakeGitHub answers the way GitHub's documentation describes, for one app that
// is installed on one repository.
func fakeGitHub(t *testing.T, key *rsa.PrivateKey, minted *atomic.Int32) *httptest.Server {
	asApp := func(r *http.Request) bool {
		parts := strings.Split(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "), ".")
		if len(parts) != 3 {
			return false
		}
		sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
		sig, _ := base64.RawURLEncoding.DecodeString(parts[2])
		raw, _ := base64.RawURLEncoding.DecodeString(parts[1])
		var c struct {
			Iat, Exp int64
			Iss      string
		}
		_ = json.Unmarshal(raw, &c)
		now := time.Now().Unix()
		return rsa.VerifyPKCS1v15(&key.PublicKey, crypto.SHA256, sum[:], sig) == nil && c.Iss == "77" && c.Iat <= now && c.Exp > now && c.Exp <= now+600
	}
	mux := http.NewServeMux()
	say := func(w http.ResponseWriter, code int, v any) { w.WriteHeader(code); _ = json.NewEncoder(w).Encode(v) }
	mux.HandleFunc("POST /app-manifests/{code}/conversions", func(w http.ResponseWriter, r *http.Request) {
		if r.PathValue("code") != "good" {
			say(w, 404, map[string]string{"message": "Not Found"})
			return
		}
		say(w, 201, map[string]any{"id": 77, "slug": "ht-test", "name": "HT test", "html_url": "https://github.com/apps/ht-test", "webhook_secret": "hook",
			"pem": string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}))})
	})
	mux.HandleFunc("GET /users/{name}", func(w http.ResponseWriter, r *http.Request) { say(w, 200, map[string]int{"id": 99}) })
	mux.HandleFunc("GET /repos/{owner}/{name}/installation", func(w http.ResponseWriter, r *http.Request) {
		if !asApp(r) {
			say(w, 401, nil)
		} else if r.PathValue("owner")+"/"+r.PathValue("name") != "acme/app" {
			say(w, 404, map[string]string{"message": "Not Found"})
		} else {
			say(w, 200, map[string]int{"id": 5})
		}
	})
	mux.HandleFunc("POST /app/installations/5/access_tokens", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Repositories []string
			Permissions  map[string]string
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		if !asApp(r) || len(in.Repositories) != 1 || in.Repositories[0] != "app" || len(in.Permissions) != 2 {
			say(w, 422, map[string]string{"message": "asked for too much"})
			return
		}
		minted.Add(1)
		say(w, 201, map[string]any{"token": "ghs_x", "expires_at": time.Now().Add(time.Hour)})
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func TestGitHubApp(t *testing.T) {
	dsn := os.Getenv("HT_TEST_DATABASE")
	if dsn == "" {
		t.Skip("HT_TEST_DATABASE is not set")
	}
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:1") // git must not reach the real GitHub
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	var minted atomic.Int32
	old := githubAPI
	githubAPI = fakeGitHub(t, key, &minted).URL
	defer func() { githubAPI = old }()

	ctx, cancel := context.WithCancel(t.Context())
	st, err := store.Open(ctx, schemaOf(t, dsn))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	dir := t.TempDir()
	vault, err := store.OpenVault(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SaveSite(ctx, config.Site{URL: "https://ht.example.com", PublicRead: true}); err != nil {
		t.Fatal(err)
	}
	s, err := New(ctx, config.Env{DataDir: dir, BuildsDir: dir}, st, vault, fstest.MapFS{"index.html": {Data: []byte("x")}})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { cancel(); s.Wait() }()
	web := httptest.NewTLSServer(s.Handler())
	defer web.Close()

	as := func(admin bool) *http.Client {
		login := map[bool]string{true: "boss", false: "guest"}[admin]
		u, err := st.SignIn(ctx, store.User{Provider: "t", Subject: login, Login: login, Name: login, CommitEmail: "x@x"}, &admin)
		if err != nil {
			t.Fatal(err)
		}
		token, err := st.NewSession(ctx, u.ID)
		if err != nil {
			t.Fatal(err)
		}
		jar, _ := cookiejar.New(nil)
		at, _ := url.Parse(web.URL)
		jar.SetCookies(at, []*http.Cookie{{Name: "__Host-ht_session", Value: token, Path: "/", Secure: true}})
		c := *web.Client()
		c.Jar, c.CheckRedirect = jar, func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		return &c
	}
	boss, guest := as(true), as(false)
	do := func(c *http.Client, method, path string, in any) (int, string, string) {
		b, _ := json.Marshal(in)
		req, _ := http.NewRequest(method, web.URL+path, bytes.NewReader(b))
		res, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		out, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(out), res.Header.Get("Location")
	}

	const settings = "/api/settings/github-app"
	if code, _, _ := do(guest, "POST", settings, map[string]string{}); code != 403 {
		t.Fatal("anyone can start creating an app:", code)
	}
	if code, _, _ := do(boss, "POST", settings, map[string]string{"organization": "acme/../x"}); code != 400 {
		t.Fatal("accepted a strange organization:", code)
	}
	code, out, _ := do(boss, "POST", settings, map[string]string{"organization": "acme"})
	var form struct {
		URL      string
		Manifest struct {
			Hook struct{ URL string } `json:"hook_attributes"`
		}
	}
	_ = json.Unmarshal([]byte(out), &form)
	to, _ := url.Parse(form.URL)
	if code != 200 || to.Host != "github.com" || to.Path != "/organizations/acme/settings/apps/new" || form.Manifest.Hook.URL != "https://ht.example.com/webhooks" {
		t.Fatal(code, out)
	}
	back := "/auth/github-app?code=good&state="
	for name, c := range map[string]*http.Client{"a forged state": boss, "someone who is no admin": guest} {
		if _, _, where := do(c, "GET", back+"forged", nil); where != "/admin/github" || s.live().GitHubApp != nil {
			t.Fatalf("%s connected an app", name)
		}
	}
	// The refused attempt used up its state, so start again.
	_, out, _ = do(boss, "POST", settings, map[string]string{})
	_ = json.Unmarshal([]byte(out), &form)
	to, _ = url.Parse(form.URL)
	if _, _, where := do(boss, "GET", back+url.QueryEscape(to.Query().Get("state")), nil); where != "https://github.com/apps/ht-test/installations/new" {
		t.Fatal("not sent on to install the app:", where)
	}
	if _, out, _ := do(boss, "GET", "/api/settings", nil); !strings.Contains(out, "HT test") || strings.Contains(out, "PRIVATE KEY") || strings.Contains(out, `"hook"`) {
		t.Fatal("settings:", out)
	}

	project := func(git string) map[string]any {
		return map[string]any{"git": git, "app": true, "new": true, "deliver": "pull_request", "token": "ghp_leftover", "apiUrl": "https://evil.test"}
	}
	for git, want := range map[string]string{
		"https://github.com/acme/other.git":   "may not use this repository",
		"https://github.com.evil.test/acme/a": "only works with repositories on github.com",
		"http://github.com/acme/app.git":      "only works with repositories on github.com",
	} {
		if code, out, _ := do(boss, "PUT", "/api/settings/projects/app", project(git)); code != 400 || !strings.Contains(out, want) {
			t.Fatal(git, code, out)
		}
	}
	if code, out, _ := do(boss, "PUT", "/api/settings/projects/app", project("https://github.com/acme/app.git")); code != 204 {
		t.Fatal(code, out)
	}
	p := s.live().projects["app"]
	if p.Server.Token != "" || p.Server.APIURL != "" {
		t.Fatal("kept a token or an API address next to the app")
	}
	a := s.live().access(p.Server)
	for range 3 {
		if tok, err := a.Token(ctx); err != nil || tok != "ghs_x" {
			t.Fatal(tok, err)
		}
	}
	if minted.Load() != 1 {
		t.Fatal("asked for a new token each time:", minted.Load())
	}
	if a.Name != "ht-test[bot]" || a.Email != "99+ht-test[bot]@users.noreply.github.com" {
		t.Fatal(a.Name, a.Email)
	}

	push := []byte(`{"ref":"refs/heads/main","repository":{"full_name":"Acme/App"}}`)
	hook := func(secret string) int {
		m := hmac.New(sha256.New, []byte(secret))
		m.Write(push)
		req, _ := http.NewRequest("POST", web.URL+"/webhooks", bytes.NewReader(push))
		req.Header.Set("X-GitHub-Event", "push")
		req.Header.Set("X-Hub-Signature-256", "sha256="+hex.EncodeToString(m.Sum(nil)))
		res, err := web.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	if hook("hook") != 202 || hook("wrong") != 401 {
		t.Fatal("webhook signatures")
	}
	if forge.PushedRepo(push) != "Acme/App" {
		t.Fatal("repository of a push")
	}

	if code, _, _ := do(boss, "DELETE", settings, nil); code != 400 {
		t.Fatal("disconnected an app in use:", code)
	}
	do(boss, "DELETE", "/api/settings/projects/app", nil)
	if code, out, _ := do(boss, "DELETE", settings, nil); code != 204 || s.live().GitHubApp != nil {
		t.Fatal(code, out)
	}
	if hook("hook") != 404 {
		t.Fatal("still listening without an app")
	}
}
