package sync

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"hometranslate/internal/config"
	"hometranslate/internal/store"
)

// These tests need a throwaway Postgres: HT_TEST_DATABASE=postgres://...
func setup(t *testing.T) (*Project, *store.Store, func(files map[string]string), func(ref, file string) string) {
	url := os.Getenv("HT_TEST_DATABASE")
	if url == "" {
		t.Skip("HT_TEST_DATABASE not set")
	}
	st, err := store.Open(t.Context(), url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	dir := t.TempDir()
	bare, work := filepath.Join(dir, "origin.git"), filepath.Join(dir, "dev")
	git := func(args ...string) string {
		cmd := exec.Command("git", args...)
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_AUTHOR_NAME=Dev", "GIT_AUTHOR_EMAIL=d@x", "GIT_COMMITTER_NAME=Dev", "GIT_COMMITTER_EMAIL=d@x")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %s", args, out)
		}
		return strings.TrimSpace(string(out))
	}
	git("init", "-q", "--bare", "-b", "main", bare)
	git("clone", "-q", bare, work)
	git("-C", work, "checkout", "-q", "-B", "main")
	push := func(files map[string]string) {
		if git("-C", bare, "branch") != "" {
			git("-C", work, "pull", "-q", "--rebase", "origin", "main")
		}
		for n, c := range files {
			_ = os.MkdirAll(filepath.Dir(filepath.Join(work, n)), 0o755)
			if err := os.WriteFile(filepath.Join(work, n), []byte(c), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		git("-C", work, "add", "-A")
		git("-C", work, "commit", "-qm", "dev")
		git("-C", work, "push", "-q", "origin", "main")
	}
	show := func(ref, file string) string { return git("-C", bare, "show", ref+":"+file) }
	p := New(config.ServerProject{Slug: "t" + strings.ToLower(filepath.Base(dir)) + time.Now().Format("150405.000000"), Git: bare, Branch: "main",
		Deliver: config.DeliverPush, CommitName: "Bot", CommitEmail: "bot@x"}, Access{Name: "Bot", Email: "bot@x"}, st, filepath.Join(dir, "data"), filepath.Join(dir, "builds"), "", func(string, any) {})
	return p, st, push, show
}

func ptr(s string) *string { return &s }

func TestRoundTrip(t *testing.T) {
	p, st, push, show := setup(t)
	ctx := context.Background()
	slug := p.Server.Slug
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	pull := func() {
		t.Helper()
		_, _, err := p.importRepo(ctx)
		must(err)
	}
	get := func(locale, key string) store.String {
		t.Helper()
		x, err := st.String(ctx, slug, locale, key)
		must(err)
		return x
	}
	want := func(what string, got *string, value string) {
		t.Helper()
		if (got == nil) != (value == "") || got != nil && *got != value {
			g := "nothing"
			if got != nil {
				g = *got
			}
			t.Fatalf("%s: got %q, want %q", what, g, value)
		}
	}

	push(map[string]string{
		".hometranslate/project.yaml": "files: l/{locale}.json\nsyntax: icu\ncode: [src]\n",
		"src/a.vue":                   "<b>{{ $t('a.save') }}</b>\n<x :label=\"$t('a.quit')\" />\n",
		"l/en.json":                   "{\n    \"a\": {\n        \"save\": \"Save\",\n        \"quit\": \"Quit\"\n    },\n    \"hi\": \"Hi\"\n}\n",
		"l/de.json":                   "{\n    \"a\": {\n        \"save\": \"Sichern\"\n    },\n    \"old\": \"Alt\"\n}\n",
	})
	pull()
	if u := p.Usages()["a.save"]; len(u) != 1 || u[0].Line != 1 {
		t.Fatalf("usages: %v", u)
	}
	if u := p.Usages()["a.quit"]; len(u) != 1 || u[0].Line != 2 {
		t.Fatalf("usages inside an attribute: %v", u)
	}
	want("imported", get("de", "a.save").Value, "Sichern")

	anna, err := st.SignIn(ctx, store.User{Provider: "x", Subject: "anna", Login: "anna", Name: "Anna", CommitEmail: "anna@noreply"}, nil)
	must(err)

	// Saving against an old version is refused.
	x := get("de", "a.save")
	_, err = st.Save(ctx, slug, "de", "a.save", ptr("Speichern"), x.Version, anna.ID, false)
	must(err)
	if _, err = st.Save(ctx, slug, "de", "a.save", ptr("Merken"), x.Version, anna.ID, false); err != store.ErrStale {
		t.Fatalf("stale save: %v", err)
	}
	_, err = st.Save(ctx, slug, "fr", "a.quit", ptr("Quitter"), 0, anna.ID, false)
	must(err)
	must(st.AddLocale(ctx, slug, "fr"))

	// An unrelated upstream change arrives before delivery; both survive.
	push(map[string]string{"l/de.json": "{\n    \"a\": {\n        \"save\": \"Sichern\"\n    },\n    \"hi\": \"Hallo\",\n    \"old\": \"Alt\"\n}\n"})
	pull()
	want("ours kept", get("de", "a.save").Value, "Speichern")
	want("theirs taken", get("de", "hi").Value, "Hallo")

	_, n, err := p.send(ctx)
	must(err)
	if n != 2 {
		t.Fatalf("sent %d", n)
	}
	if got := show("main", "l/de.json"); got != "{\n    \"a\": {\n        \"save\": \"Speichern\"\n    },\n    \"hi\": \"Hallo\",\n    \"old\": \"Alt\"\n}" {
		t.Fatalf("de.json:\n%s", got)
	}
	if got := show("main", "l/fr.json"); got != "{\n    \"a\": {\n        \"quit\": \"Quitter\"\n    }\n}" {
		t.Fatalf("fr.json:\n%s", got)
	}
	pull()
	if left, _ := st.Pending(ctx, slug, false); len(left) != 0 {
		t.Fatalf("still pending: %v", left)
	}

	// Both sides change the same message: nobody's work is lost or sent.
	_, err = st.Save(ctx, slug, "de", "hi", ptr("Servus"), get("de", "hi").Version, anna.ID, false)
	must(err)
	push(map[string]string{"l/de.json": strings.Replace(show("main", "l/de.json"), "Hallo", "Moin", 1) + "\n"})
	pull()
	c := get("de", "hi")
	want("conflict keeps ours", c.Value, "Servus")
	want("conflict shows theirs", c.Upstream, "Moin")
	if left, _ := st.Pending(ctx, slug, false); !c.Conflict || len(left) != 0 {
		t.Fatalf("conflict=%v pending=%v", c.Conflict, left)
	}
	_, err = st.Save(ctx, slug, "de", "hi", ptr("Servus"), c.Version, anna.ID, false)
	must(err)
	if left, _ := st.Pending(ctx, slug, false); len(left) != 1 {
		t.Fatalf("choosing ours should queue it: %v", left)
	}

	// Rewording the source marks translations as outdated until confirmed.
	push(map[string]string{"l/en.json": strings.Replace(show("main", "l/en.json"), "\"Save\"", "\"Save changes\"", 1) + "\n"})
	pull()
	x = get("de", "a.save")
	want("outdated", x.SourceAt, "Save")
	x, err = st.Save(ctx, slug, "de", "a.save", x.Value, x.Version, anna.ID, false)
	must(err)
	want("confirmed", x.SourceAt, "")

	// A damaged file stops the sync instead of wiping the language.
	push(map[string]string{"l/de.json": "{ \"a\": "})
	if _, _, err := p.importRepo(ctx); err == nil {
		t.Fatal("a damaged file was accepted")
	}
	want("kept after damage", get("de", "a.save").Value, "Speichern")
}

func TestApprovals(t *testing.T) {
	p, st, push, show := setup(t)
	p.Server.Approvals = true
	ctx, slug := t.Context(), p.Server.Slug
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	save := func(value string, u *store.User, approve bool) store.String {
		t.Helper()
		x, err := st.String(ctx, slug, "de", "hi")
		must(err)
		x, err = st.Save(ctx, slug, "de", "hi", &value, x.Version, u.ID, approve)
		must(err)
		return x
	}
	send := func(want int) {
		t.Helper()
		_, n, err := p.send(ctx)
		must(err)
		if n != want {
			t.Fatalf("sent %d, want %d", n, want)
		}
	}
	push(map[string]string{
		".hometranslate/project.yaml": "files: l/{locale}.json\n",
		"l/en.json":                   "{\n    \"hi\": \"Hi\"\n}\n",
		"l/de.json":                   "{\n    \"hi\": \"Hallo\"\n}\n",
	})
	_, _, err := p.importRepo(ctx)
	must(err)
	person := func(name string) *store.User {
		u, err := st.SignIn(ctx, store.User{Provider: "x", Subject: name, Login: name, Name: name, CommitEmail: name + "@noreply"}, nil)
		must(err)
		return u
	}
	tom, rita := person("tom"), person("rita")

	if x := save("Servus", tom, false); !x.Pending || x.ApprovedBy != nil {
		t.Fatalf("a translator's text should wait: %+v", x)
	}
	send(0)
	if x := save("Servus", rita, true); x.ApprovedBy == nil || *x.ApprovedBy != "rita" || *x.By != "tom" {
		t.Fatalf("approving should keep the translator's credit: %+v", x)
	}
	if x := save("Servus", tom, false); x.ApprovedBy == nil {
		t.Fatal("saving the same text dropped its approval")
	}
	if x := save("Moin", tom, false); x.ApprovedBy != nil {
		t.Fatal("changed text kept the old approval")
	}
	send(0)
	save("Moin", rita, true)
	send(1)
	if got := show("main", "l/de.json"); !strings.Contains(got, "Moin") {
		t.Fatal(got)
	}
	if who, _ := exec.Command("git", "-C", p.Server.Git, "log", "-1", "--format=%an", "main").Output(); strings.TrimSpace(string(who)) != "tom" {
		t.Fatalf("commit author %q", who)
	}
	_, _, err = p.importRepo(ctx)
	must(err)

	// The repository changing underneath an approved text voids the approval.
	save("Tach", rita, true)
	push(map[string]string{"l/de.json": "{\n    \"hi\": \"Guten Tag\"\n}\n"})
	_, _, err = p.importRepo(ctx)
	must(err)
	if x, _ := st.String(ctx, slug, "de", "hi"); !x.Conflict || x.ApprovedBy != nil {
		t.Fatalf("%+v", x)
	}

	must(st.SetReviewer(ctx, slug, "de", tom.ID, true))
	must(st.SetReviewer(ctx, slug, "de", tom.ID, true))
	if l, err := st.Reviews(ctx, slug, tom); err != nil || len(l) != 1 || l[0] != "de" {
		t.Fatal(l, err)
	}
	must(st.SetReviewer(ctx, slug, "de", tom.ID, false))
	if l, _ := st.Reviews(ctx, slug, tom); len(l) != 0 {
		t.Fatal(l)
	}
	if err := st.SetReviewer(ctx, slug, "de", 1<<40, true); err != store.ErrNotFound {
		t.Fatal(err)
	}
}

func TestWorkerIsolation(t *testing.T) {
	t.Setenv("HT_WEBHOOK_SECRET", "x")
	if err := Work(t.Context(), t.TempDir(), "."); err == nil {
		t.Fatal("the worker accepted a secret")
	}
	builds, outside := t.TempDir(), t.TempDir()
	_ = os.WriteFile(filepath.Join(outside, "secret"), []byte(`{"token":"x"}`), 0o600)
	p := &Project{Server: config.ServerProject{Slug: "app"}, builds: builds}
	src := t.TempDir()
	// A script may swap a file, the output folder or the project's folder for a link.
	for _, at := range []string{"app/box/out/secret", "app/box/out", "app/box", "app"} {
		_ = os.RemoveAll(filepath.Join(builds, "app"))
		_ = os.MkdirAll(filepath.Dir(filepath.Join(builds, at)), 0o755)
		target := outside
		if at == "app/box/out/secret" {
			target = filepath.Join(outside, "secret")
		}
		if err := os.Symlink(target, filepath.Join(builds, at)); err != nil {
			t.Fatal(err)
		}
		if b, err := p.ReadPreview("secret", 1<<20); err == nil {
			t.Fatalf("followed %s out of the build folder: %s", at, b)
		}
	}
	// "app" is still a link: a job must not be written through it either.
	if err := requestBuild(t.Context(), builds, "app", src, job{ID: "1", Script: "x"}); err == nil {
		t.Fatal("wrote a job through a link")
	}
	if left, _ := os.ReadDir(outside); len(left) != 1 {
		t.Fatalf("files appeared outside: %v", left)
	}
	_ = os.Remove(filepath.Join(builds, "app"))
	_ = os.MkdirAll(filepath.Join(builds, "app/box/out"), 0o755)
	if err := syscall.Mkfifo(filepath.Join(builds, "app/box/out/pipe"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := p.ReadPreview("pipe", 1<<20); err == nil {
		t.Fatal("read a pipe")
	}
}

func TestProjectsKeepApart(t *testing.T) {
	builds, data, outside := t.TempDir(), t.TempDir(), t.TempDir()
	write := func(name string) {
		_ = os.MkdirAll(filepath.Dir(name), 0o755)
		if err := os.WriteFile(name, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(builds, "one/box/out/index.html"))
	write(filepath.Join(builds, "two/box/out/index.html"))
	write(filepath.Join(outside, "keep"))
	one := New(config.ServerProject{Slug: "one"}, Access{}, nil, data, builds, "", nil)
	two := New(config.ServerProject{Slug: "two"}, Access{}, nil, data, builds, "", nil)
	if err := os.Symlink("../../../two/box/out", filepath.Join(builds, "one/box/out/link")); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"../../../two/box/out/index.html", "../out/../../../two/box/out/index.html", "link/index.html", "/etc/hosts"} {
		if f, err := one.OpenPreview(name); err == nil {
			t.Fatalf("opened %s", f.Name())
		}
	}
	if err := os.Symlink(outside, filepath.Join(builds, "linked")); err != nil {
		t.Fatal(err)
	}
	one.Forget()
	New(config.ServerProject{Slug: "linked"}, Access{}, nil, data, builds, "", nil).Forget()
	if _, err := os.Stat(filepath.Join(builds, "one")); err == nil {
		t.Fatal("the removed project's build is still there")
	}
	if _, err := two.ReadPreview("index.html", 10); err != nil {
		t.Fatal("removing one project removed another's preview")
	}
	if _, err := os.Stat(filepath.Join(outside, "keep")); err != nil {
		t.Fatal("removing a project followed a link")
	}
}

func TestBuild(t *testing.T) {
	builds, src := t.TempDir(), t.TempDir()
	_ = os.WriteFile(filepath.Join(src, "build.sh"), []byte("#!/bin/sh\nmkdir -p $HT_OUT && cp $HT_SRC/link $HT_OUT/index.html\n"), 0o755)
	_ = os.WriteFile(filepath.Join(src, "page"), []byte("hello"), 0o644)
	_ = os.Symlink("page", filepath.Join(src, "link"))
	for _, kv := range os.Environ() { // the worker refuses to start next to anything secret
		k, _, _ := strings.Cut(kv, "=")
		if k != "PATH" {
			t.Setenv(k, "")
			os.Unsetenv(k)
		}
	}
	ctx, stop := context.WithTimeout(t.Context(), 20*time.Second)
	defer stop()
	go func() {
		if err := Work(ctx, builds, "."); err != nil {
			t.Error(err)
			stop()
		}
	}()
	if err := requestBuild(ctx, builds, "app", src, job{ID: "1", Script: "build.sh"}); err != nil {
		t.Fatal(err)
	}
	p := &Project{Server: config.ServerProject{Slug: "app"}, builds: builds}
	if b, err := p.ReadPreview("index.html", 100); err != nil || string(b) != "hello" {
		t.Fatalf("%q %v", b, err)
	}
	if left, _ := filepath.Glob(filepath.Join(builds, "app/src-*")); len(left) != 0 {
		t.Fatalf("left behind: %v", left)
	}
}
