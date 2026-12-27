// Package config describes the settings: the few the server needs before it can
// reach the database, those admins edit on the site, and those each repository
// keeps in .hometranslate/project.yaml.
package config

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"hometranslate/internal/message"

	"go.yaml.in/yaml/v3"
)

// Env is where the server runs, from environment variables. Everything else is
// in the database.
type Env struct {
	Database, Listen, DataDir string
	BuildsDir                 string // shared with the build worker and nothing else
	BundledDir                string // ready-made .hometranslate folders
	DevLogin                  bool   // test accounts, on localhost only
}

func FromEnv() (Env, error) {
	get := func(k, v string) string { return cmp.Or(os.Getenv(k), v) }
	e := Env{
		Database: os.Getenv("DATABASE_URL"), Listen: get("LISTEN", ":8080"),
		DataDir: get("DATA_DIR", "data"), BuildsDir: get("BUILDS_DIR", "builds"), BundledDir: get("PROJECTS_DIR", "projects"),
		DevLogin: os.Getenv("DEV_LOGIN") == "1",
	}
	if e.Database == "" {
		return e, errors.New("DATABASE_URL is not set; it looks like postgres://user:password@host:5432/name")
	}
	return e, nil
}

// Site is what admins decide about the whole site.
type Site struct {
	URL        string `json:"url"`
	PublicRead bool   `json:"publicRead"`
}

func (s *Site) Validate() error {
	u, err := url.Parse(s.URL)
	if err != nil || u.Scheme != "http" && u.Scheme != "https" || u.Host == "" {
		return errors.New("The site's address must look like https://translate.example.com.")
	}
	s.URL = u.Scheme + "://" + u.Host
	return nil
}

// Local reports whether the site only runs on the developer's own machine.
func (s Site) Local() bool {
	u, err := url.Parse(s.URL)
	return err == nil && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1")
}

// GitHub is the one sign-in that is not OpenID Connect, which it does not offer.
const GitHub = "github"

// SignIn is a way to sign in: GitHub, or any OpenID Connect provider such as
// Authentik, Keycloak or Forgejo.
type SignIn struct {
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	Issuer        string   `json:"issuer"`
	ClientID      string   `json:"clientId"`
	ClientSecret  string   `json:"-"`
	GroupsClaim   string   `json:"groupsClaim"`
	AllowedGroups []string `json:"allowedGroups"`
	AdminGroups   []string `json:"adminGroups"`
}

func (s *SignIn) Validate() error {
	trim(&s.Name, &s.Issuer, &s.ClientID, &s.ClientSecret, &s.GroupsClaim)
	if !slugRe.MatchString(s.ID) || s.ID == "dev" || s.ID == "setup" {
		return errors.New("Use lowercase letters, digits and dashes for the short name.")
	}
	if s.ID == GitHub {
		s.Name, s.Issuer, s.GroupsClaim, s.AllowedGroups, s.AdminGroups = "GitHub", "", "", nil, nil
	} else if u, err := url.Parse(s.Issuer); err != nil || u.Host == "" || u.Scheme != "https" && u.Scheme != "http" {
		return errors.New("The issuer must be a web address.")
	}
	if s.ClientID == "" || s.ClientSecret == "" {
		return errors.New("The client ID and client secret are both needed.")
	}
	s.Name, s.GroupsClaim = cmp.Or(s.Name, s.ID), cmp.Or(s.GroupsClaim, "groups")
	s.AllowedGroups, s.AdminGroups = tidy(s.AllowedGroups), tidy(s.AdminGroups)
	return nil
}

func trim(ss ...*string) {
	for _, s := range ss {
		*s = strings.TrimSpace(*s)
	}
}

func tidy(ss []string) []string {
	out := []string{}
	for _, s := range ss {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// Delivery is how finished translations get back to the repository.
type Delivery string

const (
	DeliverOff  Delivery = "off"
	DeliverPush Delivery = "push"
	DeliverPR   Delivery = "pull_request"
)

// ServerProject is what admins decide about a project. Anything that needs trust
// (credentials, running build scripts, where commits go) is here and never in
// the repository.
type ServerProject struct {
	Slug           string   `json:"slug"`
	Git            string   `json:"git"`
	Branch         string   `json:"branch"`
	Forge          string   `json:"forge"` // github, forgejo or ""
	APIURL         string   `json:"apiUrl"`
	App            bool     `json:"app"` // use the site's GitHub App rather than a token
	Token          string   `json:"-"`
	WebhookSecret  string   `json:"-"`
	Deliver        Delivery `json:"deliver"`
	DeliverBranch  string   `json:"deliverBranch"`
	DeliverMinutes int      `json:"deliverMinutes"`
	PollMinutes    int      `json:"pollMinutes"`
	CommitName     string   `json:"commitName"`
	CommitEmail    string   `json:"commitEmail"`
	AllowBuild     bool     `json:"allowBuild"` // build and show the live preview
	// Approvals holds translations back until a reviewer has approved them.
	Approvals bool `json:"approvals"`
	// Bundled names a ready-made settings folder that comes with HomeTranslate,
	// used until the repository has its own.
	Bundled string `json:"bundled"`
}

// DefaultEmail signs commits that nobody in particular made.
const DefaultEmail = "hometranslate@localhost"

// Repo is the repository as owner/name, the way GitHub identifies it.
func (p *ServerProject) Repo() string {
	u, err := url.Parse(p.Git)
	if err != nil {
		return ""
	}
	return strings.TrimSuffix(strings.Trim(u.Path, "/"), ".git")
}

// Validate fills in defaults. Repositories on the server's own disk are only for
// development.
func (p *ServerProject) Validate(local bool) error {
	trim(&p.Git, &p.Branch, &p.APIURL, &p.Token, &p.DeliverBranch, &p.CommitName, &p.CommitEmail)
	if !slugRe.MatchString(p.Slug) {
		return errors.New("Use lowercase letters, digits and dashes for the short name.")
	}
	if slices.Contains(reserved, p.Slug) {
		return errors.New("The site uses that short name itself. Choose another.")
	}
	u, err := url.Parse(p.Git)
	web := err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != ""
	if !web && !(local && filepath.IsAbs(p.Git)) {
		return errors.New("The repository must be a web address, like https://github.com/owner/name.git.")
	}
	if web && u.User != nil {
		return errors.New("Leave the user name and password out of the repository address, and use the access token instead.")
	}
	p.Branch, p.Deliver = cmp.Or(p.Branch, "main"), cmp.Or(p.Deliver, DeliverOff)
	p.DeliverBranch = cmp.Or(p.DeliverBranch, "hometranslate")
	p.CommitName, p.CommitEmail = cmp.Or(p.CommitName, "HomeTranslate"), cmp.Or(p.CommitEmail, DefaultEmail)
	p.DeliverMinutes, p.PollMinutes = cmp.Or(p.DeliverMinutes, 15), cmp.Or(p.PollMinutes, 10)
	if web && u.Host == "github.com" {
		p.Forge = "github"
	}
	if p.App {
		if !web || u.Scheme != "https" || u.Host != "github.com" || strings.Count(p.Repo(), "/") != 1 {
			return errors.New("The GitHub App only works with repositories on github.com.")
		}
		p.Token, p.APIURL = "", "" // its access is for github.com and nowhere else
	}
	if min(p.DeliverMinutes, p.PollMinutes) < 1 || max(p.DeliverMinutes, p.PollMinutes) > 7*24*60 {
		return errors.New("Intervals must be between a minute and a week.")
	}
	if strings.ContainsAny(p.CommitName+p.CommitEmail, "<>\n\r\x00") {
		return errors.New("The commit name and email cannot contain < or >.")
	}
	if p.Bundled != "" && !slugRe.MatchString(p.Bundled) || p.Forge != "" && p.Forge != "github" && p.Forge != "forgejo" {
		return errors.New("That choice does not exist.")
	}
	if p.APIURL != "" {
		if a, err := url.Parse(p.APIURL); err != nil || a.Host == "" || a.Scheme != "https" && a.Scheme != "http" {
			return errors.New("The API address must be a web address.")
		}
	}
	for _, b := range []string{p.Branch, p.DeliverBranch} {
		if strings.HasPrefix(b, "-") || strings.ContainsAny(b, " :~^?*[\\\x00") || strings.Contains(b, "..") {
			return fmt.Errorf("%q is not a usable branch name.", b)
		}
	}
	switch p.Deliver {
	case DeliverOff, DeliverPush, DeliverPR:
	default:
		return errors.New("That choice does not exist.")
	}
	if p.Deliver != DeliverOff && p.Token == "" && !p.App && web {
		return errors.New("Sending translations to the repository needs an access token or the GitHub App.")
	}
	if p.Deliver == DeliverPR {
		if p.Forge == "" {
			return errors.New("Choose whether this is GitHub or Forgejo, so pull requests can be opened.")
		}
		if p.DeliverBranch == p.Branch {
			return errors.New("Pull requests need a branch of their own, because it is overwritten each time.")
		}
	}
	return nil
}

func strict(b []byte, v any) error {
	dec := yaml.NewDecoder(bytes.NewReader(b))
	dec.KnownFields(true)
	return dec.Decode(v)
}

// Project is .hometranslate/project.yaml: what the developers decide.
type Project struct {
	Name    string         `yaml:"name"`
	Files   string         `yaml:"files"`
	Source  string         `yaml:"source"`
	Syntax  message.Syntax `yaml:"syntax"`
	Code    []string       `yaml:"code"`
	Preview Preview        `yaml:"preview"`
}

type Preview struct {
	// URL is an existing deployment that loads the bridge itself.
	URL string `yaml:"url"`
	// Build is a script in the same folder that produces a static preview.
	Build string   `yaml:"build"`
	Watch []string `yaml:"watch"`
}

// Dir is where a repository keeps its settings.
const Dir = ".hometranslate"

var (
	// Project names are the first part of the site's addresses, next to these.
	reserved = []string{"admin", "api", "assets", "auth", "badge", "healthz", "preview", "webhooks"}
	slugRe   = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)
	localeRe = regexp.MustCompile(`^[A-Za-z]{2,3}([-_@][A-Za-z0-9]{1,8})*$`)
)

// ValidLocale keeps locale codes, which become file names, harmless.
func ValidLocale(s string) bool { return len(s) <= 35 && localeRe.MatchString(s) }

// ParseProject reads project.yaml.
func ParseProject(b []byte) (*Project, error) {
	p := &Project{Source: "en", Syntax: message.Vue}
	if err := strict(b, p); err != nil {
		return nil, err
	}
	if !p.Syntax.Valid() {
		return nil, fmt.Errorf("syntax must be icu or vue-i18n, not %q", p.Syntax)
	}
	if !ValidLocale(p.Source) {
		return nil, fmt.Errorf("source %q is not a locale code", p.Source)
	}
	if strings.Count(p.Files, "{locale}") != 1 || !strings.HasSuffix(p.Files, ".json") {
		return nil, errors.New("files must be a .json path containing {locale} once, like src/locales/{locale}.json")
	}
	for _, s := range append(append([]string{p.Files}, p.Code...), p.Preview.Watch...) {
		if !filepath.IsLocal(s) {
			return nil, fmt.Errorf("%q must be a path inside the repository", s)
		}
	}
	p.Files = path.Clean(p.Files)
	if p.Preview.Build != "" && !filepath.IsLocal(p.Preview.Build) {
		return nil, errors.New("preview.build must be a script inside " + Dir)
	}
	if p.Preview.URL != "" {
		if u, err := url.Parse(p.Preview.URL); err != nil || u.Host == "" || u.Scheme != "https" && u.Hostname() != "localhost" {
			return nil, errors.New("preview.url must be an https address")
		}
	}
	return p, nil
}

// LocalePath is where a locale's messages live.
func (p *Project) LocalePath(locale string) string {
	return strings.Replace(p.Files, "{locale}", locale, 1)
}

// LocaleOf is the reverse of LocalePath.
func (p *Project) LocaleOf(file string) (string, bool) {
	pre, post, _ := strings.Cut(p.Files, "{locale}")
	if len(file) <= len(pre)+len(post) || !strings.HasPrefix(file, pre) || !strings.HasSuffix(file, post) {
		return "", false
	}
	l := file[len(pre) : len(file)-len(post)]
	return l, ValidLocale(l)
}
