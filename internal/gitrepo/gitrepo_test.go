package gitrepo

import (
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
