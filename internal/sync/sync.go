// Package sync moves messages between a repository and the database, and keeps
// the live preview built.
package sync

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"hometranslate/internal/config"
	"hometranslate/internal/forge"
	"hometranslate/internal/gitrepo"
	"hometranslate/internal/localefile"
	"hometranslate/internal/store"
)

// Usage is a line of code that mentions a key.
type Usage struct {
	File string `json:"file"`
	Line int    `json:"line"`
}

// Status is what admins see about a project.
type Status struct {
	Commit       string    `json:"commit"`
	SyncedAt     time.Time `json:"syncedAt"`
	SyncError    string    `json:"syncError"`
	Warnings     []string  `json:"warnings"`
	DeliveredAt  time.Time `json:"deliveredAt"`
	DeliverError string    `json:"deliverError"`
	PullURL      string    `json:"pullUrl"`
	PreviewError string    `json:"previewError"`
	Building     bool      `json:"building"`
}

// Project is one repository being translated.
type Project struct {
	Server  config.ServerProject
	store   *store.Store
	repo    *gitrepo.Repo
	data    string
	builds  string // shared with the build worker; its contents are untrusted
	bundled string // where ready-made settings folders are
	notify  func(event string, data any)

	syncNow, deliverNow chan struct{}

	mu     sync.RWMutex
	spec   *config.Project
	status Status
	usages map[string][]Usage

	built string // identifies the sources of the current preview
}

// Access is how a project gets into its repository, and who commits there.
type Access struct {
	Token       func(context.Context) (string, error)
	Name, Email string
}

func New(sp config.ServerProject, access Access, st *store.Store, dataDir, buildsDir, bundledDir string, notify func(string, any)) *Project {
	dir := filepath.Join(dataDir, sp.Slug)
	return &Project{
		Server: sp, store: st, data: dir, builds: buildsDir, bundled: bundledDir, notify: notify,
		repo: &gitrepo.Repo{Dir: filepath.Join(dir, "repo"), URL: sp.Git, Branch: sp.Branch, Token: access.Token,
			Name: access.Name, Email: access.Email},
		syncNow: make(chan struct{}, 1), deliverNow: make(chan struct{}, 1),
		status: Status{Warnings: []string{}},
	}
}

// Inherit carries over what is known, so that changing a setting does not make a
// project disappear until its next sync.
func (p *Project) Inherit(old *Project) {
	if old.Server.Git != p.Server.Git || old.Server.Branch != p.Server.Branch || old.Server.Bundled != p.Server.Bundled {
		return
	}
	old.mu.RLock()
	defer old.mu.RUnlock()
	p.spec, p.usages, p.status = old.spec, old.usages, old.status
	p.status.Building = false
}

// Forget deletes the clone and the preview.
func (p *Project) Forget() {
	_ = os.RemoveAll(p.data)
	// The preview belongs to other users than the server, so the worker deletes it.
	// Renaming moves only this project's part, and a link left in its place rather
	// than what that points to.
	if root, err := os.OpenRoot(p.builds); err == nil {
		_ = root.Rename(p.Server.Slug, trash+rand.Text())
		root.Close()
	}
}

// Spec is the project's own settings, or nil before the first sync.
func (p *Project) Spec() *config.Project {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.spec
}

func (p *Project) Status() Status {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.status
}

func (p *Project) Usages() map[string][]Usage {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.usages
}

func (p *Project) update(f func(*Status)) {
	p.mu.Lock()
	f(&p.status)
	p.mu.Unlock()
	p.notify("status", map[string]string{"project": p.Server.Slug})
}

func poke(c chan struct{}) {
	select {
	case c <- struct{}{}:
	default: // one is already waiting
	}
}

// Sync asks for a sync soon. Calls made while one is waiting are merged.
func (p *Project) Sync() { poke(p.syncNow) }

// Deliver asks for pending translations to be sent now.
func (p *Project) Deliver() { poke(p.deliverNow) }

// Run works until ctx ends. Everything touching the clone happens here, so
// syncing and delivering can never overlap.
func (p *Project) Run(ctx context.Context) {
	poll := time.NewTicker(time.Duration(p.Server.PollMinutes) * time.Minute)
	deliver := time.NewTicker(time.Duration(p.Server.DeliverMinutes) * time.Minute)
	defer poll.Stop()
	defer deliver.Stop()
	builds := make(chan func(), 1)
	var wg sync.WaitGroup
	wg.Go(func() {
		for f := range builds {
			f()
		}
	})
	defer wg.Wait()
	defer close(builds)

	p.pull(ctx, builds)
	for {
		select {
		case <-ctx.Done():
			return
		case <-p.syncNow:
			p.pull(ctx, builds)
		case <-poll.C:
			p.pull(ctx, builds)
		case <-p.deliverNow:
			p.deliver(ctx, builds)
		case <-deliver.C:
			p.deliver(ctx, builds)
		}
	}
}

func (p *Project) pull(ctx context.Context, builds chan func()) bool {
	start := time.Now()
	commit, warnings, err := p.importRepo(ctx)
	if ctx.Err() != nil {
		return false
	}
	p.update(func(s *Status) {
		s.SyncError = ""
		if err != nil {
			s.SyncError = err.Error()
			return
		}
		s.Commit, s.SyncedAt, s.Warnings = commit, time.Now(), warnings
	})
	if err != nil {
		slog.Error("sync failed", "project", p.Server.Slug, "err", err)
		return false
	}
	slog.Info("synced", "project", p.Server.Slug, "commit", commit[:min(12, len(commit))], "took", time.Since(start).Round(time.Millisecond))
	p.queueBuild(ctx, builds)
	return true
}

func (p *Project) readSpec() (*config.Project, string, error) {
	dir := filepath.Join(p.repo.Dir, config.Dir)
	b, err := p.repo.Read(config.Dir + "/project.yaml")
	if errors.Is(err, fs.ErrNotExist) && p.Server.Bundled != "" {
		dir = filepath.Join(p.bundled, p.Server.Bundled)
		b, err = os.ReadFile(filepath.Join(dir, "project.yaml"))
	}
	if errors.Is(err, fs.ErrNotExist) {
		return nil, "", fmt.Errorf("the repository has no %s/project.yaml on %s", config.Dir, p.Server.Branch)
	}
	if err != nil {
		return nil, "", err
	}
	spec, err := config.ParseProject(b)
	if err != nil {
		return nil, "", fmt.Errorf("project.yaml: %w", err)
	}
	if spec.Name == "" {
		spec.Name = p.Server.Slug
	}
	return spec, dir, nil
}

func messages(f *localefile.File) []store.Message {
	es := f.Entries()
	out := make([]store.Message, 0, len(es))
	for _, e := range es {
		if e.Value != "" { // an empty translation is a missing one
			out = append(out, store.Message{Key: e.Key, Value: e.Value, Path: e.Path})
		}
	}
	return out
}

func (p *Project) importRepo(ctx context.Context) (string, []string, error) {
	commit, err := p.repo.Update(ctx)
	if err != nil {
		return "", nil, err
	}
	spec, _, err := p.readSpec()
	if err != nil {
		return "", nil, err
	}
	b, err := p.repo.Read(spec.LocalePath(spec.Source))
	if err != nil {
		return "", nil, fmt.Errorf("source language: %w", err)
	}
	f, err := localefile.Parse(b)
	if err != nil {
		return "", nil, fmt.Errorf("%s: %w", spec.LocalePath(spec.Source), err)
	}
	source := messages(f)
	if len(source) == 0 {
		return "", nil, fmt.Errorf("%s has no messages", spec.LocalePath(spec.Source))
	}

	warnings := []string{}
	locales := map[string][]store.Message{}
	files, err := p.repo.Files(ctx, filepath.ToSlash(filepath.Dir(strings.SplitN(spec.Files, "{locale}", 2)[0]+"x")))
	if err != nil {
		return "", nil, err
	}
	for _, name := range files {
		code, ok := spec.LocaleOf(name)
		if !ok || code == spec.Source {
			continue
		}
		b, err := p.repo.Read(name)
		if err != nil {
			return "", nil, err
		}
		f, err := localefile.Parse(b)
		if err != nil {
			// Reading a damaged file as empty would delete every translation in it.
			return "", nil, fmt.Errorf("%s: %w", name, err)
		}
		locales[code] = messages(f)
	}

	changed, err := p.store.Import(ctx, p.Server.Slug, source, locales)
	if err != nil {
		return "", nil, err
	}
	usages, err := p.scan(ctx, spec, source)
	if err != nil {
		warnings = append(warnings, "Could not search the code for keys: "+err.Error())
	}
	p.mu.Lock()
	p.spec, p.usages = spec, usages
	p.mu.Unlock()
	if len(changed) > 0 {
		list := make([]string, 0, len(changed))
		for l := range changed {
			list = append(list, l)
		}
		p.notify("synced", map[string]any{"project": p.Server.Slug, "locales": list, "all": changed[""]})
	}
	return commit, warnings, nil
}

// scan finds where keys are written out in the code. Keys assembled at run time
// are not found; the preview catches many of those.
func (p *Project) scan(ctx context.Context, spec *config.Project, source []store.Message) (map[string][]Usage, error) {
	keys := make(map[string]bool, len(source))
	for _, m := range source {
		keys[m.Key] = true
	}
	files, err := p.repo.Files(ctx, spec.Code...)
	if err != nil {
		return nil, err
	}
	out := map[string][]Usage{}
	for _, name := range files {
		switch filepath.Ext(name) {
		case ".vue", ".ts", ".js", ".tsx", ".jsx", ".mts", ".mjs":
		default:
			continue
		}
		b, err := p.repo.Read(name)
		if err != nil || len(b) > 2<<20 {
			continue
		}
		n := 0
		for line := range strings.Lines(string(b)) {
			n++
			// Every stretch between two quotes, of whatever kind: in templates
			// they nest, as in :label="$t('a.b')".
			parts := strings.FieldsFunc(line, func(r rune) bool { return r == '"' || r == '\'' || r == '`' })
			for _, k := range parts[min(1, len(parts)):] {
				if keys[k] && len(out[k]) < 20 {
					out[k] = append(out[k], Usage{name, n})
				}
			}
		}
	}
	return out, nil
}

// ---- delivering ------------------------------------------------------------------

func (p *Project) deliver(ctx context.Context, builds chan func()) {
	if p.Server.Deliver == config.DeliverOff {
		return
	}
	// Start from the newest upstream state: that is what settles conflicts.
	if !p.pull(ctx, builds) {
		return
	}
	pull, sent, err := p.send(ctx)
	if _, rerr := p.repo.Reset(ctx); err == nil {
		err = rerr
	}
	p.update(func(s *Status) {
		s.DeliverError = ""
		if err != nil {
			s.DeliverError = err.Error()
			return
		}
		s.PullURL = pull
		if sent > 0 {
			s.DeliveredAt = time.Now()
		}
	})
	if err != nil {
		slog.Error("delivery failed", "project", p.Server.Slug, "err", err)
		return
	}
	if sent > 0 {
		slog.Info("delivered", "project", p.Server.Slug, "changes", sent, "pull", pull)
		if p.Server.Deliver == config.DeliverPush {
			p.pull(ctx, builds) // our own push is now upstream
		}
	}
}

func (p *Project) send(ctx context.Context) (pull string, sent int, err error) {
	spec := p.Spec()
	pending, err := p.store.Pending(ctx, p.Server.Slug, p.Server.Approvals)
	if err != nil || len(pending) == 0 {
		return "", 0, err
	}

	// One commit per translator, so each gets the credit.
	for len(pending) > 0 {
		who := [2]string{pending[0].Author, pending[0].CommitEmail}
		n := slices.IndexFunc(pending, func(x store.Pending) bool { return [2]string{x.Author, x.CommitEmail} != who })
		if n < 0 {
			n = len(pending)
		}
		batch := pending[:n]
		pending = pending[n:]
		if who[0] == "" || who[1] == "" {
			who = [2]string{p.repo.Name, p.repo.Email}
		}
		langs, err := p.apply(spec, batch)
		if err != nil {
			return "", 0, err
		}
		ok, err := p.repo.Commit(ctx, who[0], who[1], fmt.Sprintf("Update translations (%s)", strings.Join(langs, ", ")))
		if err != nil {
			return "", 0, err
		}
		if ok {
			sent += n
		}
	}
	if sent == 0 {
		return "", 0, nil
	}
	if p.Server.Deliver == config.DeliverPush {
		return "", sent, p.repo.Push(ctx, p.Server.Branch, false)
	}
	if err := p.repo.Push(ctx, p.Server.DeliverBranch, true); err != nil {
		return "", 0, err
	}
	token, err := p.repo.Token(ctx)
	if err != nil {
		return "", 0, err
	}
	api, err := forge.NewClient(p.Server.Forge, p.Server.Git, p.Server.APIURL, token)
	if err != nil {
		return "", 0, err
	}
	pull, err = api.EnsurePull(ctx, p.Server.DeliverBranch, p.Server.Branch, "Update translations",
		"Translations from HomeTranslate. This pull request updates itself until it is merged; each translator is the author of their own commit.")
	return pull, sent, err
}

func (p *Project) apply(spec *config.Project, batch []store.Pending) ([]string, error) {
	var langs []string
	for len(batch) > 0 {
		code := batch[0].Locale
		name := spec.LocalePath(code)
		b, err := p.repo.Read(name)
		var f *localefile.File
		if errors.Is(err, fs.ErrNotExist) { // a new language: format it like the source
			src, err := p.repo.Read(spec.LocalePath(spec.Source))
			if err != nil {
				return nil, err
			}
			like, err := localefile.Parse(src)
			if err != nil {
				return nil, err
			}
			f = localefile.NewLike(like)
		} else if err != nil {
			return nil, err
		} else if f, err = localefile.Parse(b); err != nil {
			return nil, err
		}
		for len(batch) > 0 && batch[0].Locale == code {
			if x := batch[0]; x.Value == nil {
				f.Delete(x.Path)
			} else if err := f.Set(x.Path, *x.Value); err != nil {
				return nil, fmt.Errorf("%s: %w", name, err)
			}
			batch = batch[1:]
		}
		if err := p.repo.Write(name, f.Bytes()); err != nil {
			return nil, err
		}
		langs = append(langs, code)
	}
	return langs, nil
}

// ---- preview ------------------------------------------------------------------------

// queueBuild rebuilds the preview if its sources changed. Translations are sent
// to the preview live, so changing only those never needs a build.
func (p *Project) queueBuild(ctx context.Context, builds chan func()) {
	spec, dir, err := p.readSpec()
	if err != nil || spec.Preview.Build == "" {
		return
	}
	if !p.Server.AllowBuild {
		p.update(func(s *Status) {
			s.PreviewError = "The project has a preview build script, but this server does not run it. Allow it in the project's settings."
		})
		return
	}
	watch := slices.Concat(spec.Preview.Watch, []string{config.Dir})
	tree, err := p.repo.TreeID(ctx, watch...)
	if err != nil {
		return
	}
	var id strings.Builder
	id.WriteString("boxed\n") // change this when old previews can no longer be shown
	if dir != filepath.Join(p.repo.Dir, config.Dir) {
		sum := sha256.New()
		err := fs.WalkDir(os.DirFS(dir), ".", func(name string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			b, err := os.ReadFile(filepath.Join(dir, name))
			fmt.Fprintf(sum, "%s %d\n", name, len(b))
			sum.Write(b)
			return err
		})
		if err != nil {
			slog.Error("bundled settings", "project", p.Server.Slug, "err", err)
			return
		}
		fmt.Fprintf(&id, "%x\n", sum.Sum(nil))
	}
	for line := range strings.Lines(tree) {
		if _, name, _ := strings.Cut(strings.TrimSpace(line), "\t"); name != "" {
			if _, isLocale := spec.LocaleOf(name); !isLocale {
				id.WriteString(line)
			}
		}
	}
	if p.built == id.String() {
		return
	}
	if p.built == "" {
		if old, err := os.ReadFile(filepath.Join(p.data, "preview.id")); err == nil && string(old) == id.String() {
			if f, err := p.OpenPreview("index.html"); err == nil {
				f.Close()
				p.built = id.String()
				return
			}
		}
	}

	// Build from a copy, so a later sync cannot change files mid-build.
	src, err := os.MkdirTemp(p.data, "src-")
	if err == nil {
		src = abs(src)
		err = p.repo.CopyTo(ctx, src)
	}
	if err == nil && dir != filepath.Join(p.repo.Dir, config.Dir) {
		// Put the fallback folder where the repository's own would be.
		at := filepath.Join(src, config.Dir)
		if err = os.RemoveAll(at); err == nil {
			err = os.CopyFS(at, os.DirFS(dir))
		}
	}
	if err != nil {
		os.RemoveAll(src)
		slog.Error("preview snapshot failed", "project", p.Server.Slug, "err", err)
		return
	}
	run := func() {
		defer p.Sync() // picks up anything that changed while this was building
		defer os.RemoveAll(src)
		p.update(func(s *Status) { s.Building = true })
		start := time.Now()
		err := requestBuild(ctx, p.builds, p.Server.Slug, src, job{ID: rand.Text(), Script: filepath.Join(config.Dir, spec.Preview.Build)})
		p.update(func(s *Status) {
			s.Building, s.PreviewError = false, ""
			if err != nil {
				s.PreviewError = err.Error()
			}
		})
		if err != nil {
			slog.Error("preview build failed", "project", p.Server.Slug, "err", err)
			return
		}
		_ = os.WriteFile(filepath.Join(p.data, "preview.id"), []byte(id.String()), 0o644)
		slog.Info("preview built", "project", p.Server.Slug, "took", time.Since(start).Round(time.Millisecond))
		p.notify("preview", map[string]string{"project": p.Server.Slug})
	}
	select {
	case builds <- run:
		p.built = id.String()
	default: // one is already waiting; the sync after it will come back here
		os.RemoveAll(src)
	}
}

func abs(s string) string {
	if a, err := filepath.Abs(s); err == nil {
		return a
	}
	return s
}

// CodeURL is a link to a line on the project's forge, or "".
func (p *Project) CodeURL() string {
	u, err := url.Parse(p.Server.Git)
	if err != nil || !strings.HasPrefix(u.Scheme, "http") {
		return ""
	}
	u.User = nil
	base := strings.TrimSuffix(u.String(), ".git")
	if p.Server.Forge == "forgejo" {
		return base + "/src/branch/" + p.Server.Branch + "/"
	}
	return base + "/blob/" + p.Server.Branch + "/"
}
