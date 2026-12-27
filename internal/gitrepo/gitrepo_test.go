package gitrepo

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Whatever someone calls themselves, their translations can be committed.
func TestCommitNames(t *testing.T) {
	dir := t.TempDir()
	if out, err := exec.Command("git", "init", "-q", dir).CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	r := &Repo{Dir: dir, Name: "Bot", Email: "bot@x"}
	for name, want := range map[string]string{"Ana": "Ana", "...": "Bot", "<>\n": "Bot", "a\nb <c>": "ab c", "\xff": "Bot", "'": "Bot"} {
		_ = os.WriteFile(filepath.Join(dir, "f"), []byte(name), 0o644)
		if ok, err := r.Commit(t.Context(), name, "a@x", "m"); !ok || err != nil {
			t.Fatalf("%q: %v %v", name, ok, err)
		}
		out, _ := exec.Command("git", "-C", dir, "log", "-1", "--format=%an").Output()
		if got := strings.TrimSpace(string(out)); got != want {
			t.Fatalf("%q became %q, want %q", name, got, want)
		}
	}
}

// A token that changes over time is asked for each time, and goes to git.
func TestToken(t *testing.T) {
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, pass, _ := r.BasicAuth()
		got = append(got, pass)
		http.NotFound(w, r)
	}))
	defer srv.Close()
	n := 0
	r := &Repo{Dir: filepath.Join(t.TempDir(), "x"), URL: srv.URL + "/a/b.git", Branch: "main", Token: func(context.Context) (string, error) {
		n++
		return fmt.Sprint("token", n), nil
	}}
	for range 2 {
		if _, err := r.Update(t.Context()); err == nil || strings.Contains(err.Error(), "token") {
			t.Fatal("unexpected:", err)
		}
	}
	if strings.Join(got, " ") != "token1 token2" {
		t.Fatal(got)
	}
}
