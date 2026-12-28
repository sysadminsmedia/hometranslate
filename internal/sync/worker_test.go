package sync

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"hometranslate/internal/config"
)

// The scripts of one project try everything on another. This needs the builder's
// own privileges: scripts/test-builder.sh runs it in a container that has them.
func TestSeparateUsers(t *testing.T) {
	if os.Getenv("HT_TEST_BUILDER") != "1" {
		t.Skip("HT_TEST_BUILDER is not set")
	}
	builds := t.TempDir()
	for dir := builds; dir != "/tmp"; dir = filepath.Dir(dir) {
		_ = os.Chmod(dir, 0o755)
	}
	if err := os.Chown(builds, 1000, 1000); err != nil {
		t.Fatal(err)
	}
	// Left by a version in which all projects shared one user.
	_ = os.MkdirAll(filepath.Join(builds, "one/work"), 0o775)
	_ = os.MkdirAll(filepath.Join(builds, ".pnpm-store"), 0o775)

	ctx, stop := context.WithTimeout(t.Context(), 50*time.Second)
	defer stop()
	done := make(chan error, 1)
	go func() { done <- Work(ctx, builds, ".") }()
	defer func() {
		stop()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}()
	jobs := 0
	build := func(project, script string) string {
		t.Helper()
		jobs++
		src := t.TempDir()
		_ = os.WriteFile(filepath.Join(src, "private"), []byte("x"), 0o644)
		if err := os.WriteFile(filepath.Join(src, "build.sh"), []byte("#!/bin/sh\nset -e\nmkdir -p $HT_OUT\n"+script), 0o755); err != nil {
			t.Fatal(err)
		}
		err := requestBuild(ctx, builds, project, src, job{ID: strings.Repeat("a", jobs), Script: "build.sh"})
		log, _ := os.ReadFile(filepath.Join(builds, project, "build.log"))
		if err != nil {
			t.Fatalf("%s: %v\n%s", project, err, log)
		}
		return string(log)
	}

	build("one", `
echo secret > $HT_OUT/index.html
echo kept > $HT_WORK/cache
echo x > /tmp/planted; echo x > /dev/shm/planted; mkdir -p /tmp/dir/sub
# Processes that ignore polite requests, leave the group and keep multiplying.
(trap '' TERM HUP; setsid sh -c 'while :; do sleep 100 & sleep 0.01; done') > /dev/null 2>&1 &
`)
	log := build("two", `
one=$(dirname $(dirname $HT_OUT))/../one
no() { if sh -c "$1" 2>/dev/null; then echo "POSSIBLE: $1"; fi; }
no "cat $one/box/out/index.html"
no "ls $one/box"
no "ls $one"
no "cat $one/build.log"
no "cat $one/result.json"
no "echo x > $one/box/out/index.html"
no "echo x > $one/job.json"
no "rm -r $one"
no "mv $one $one.old"
no "echo x > $one/../new"
no "echo x > $one/../two/job.json"
no "mv $HT_OUT/../../box $HT_OUT/../../other"
no "chown 20000 $HT_OUT"
no "kill -0 $PPID"
no "test -e /tmp/planted -o -e /tmp/dir -o -e /dev/shm/planted"
no "ps -o user,args | grep '[s]leep 100'"
no "grep -E 'Cap(Eff|Prm|Amb|Inh):.*[1-9a-f]' /proc/self/status"
echo "user $(id -u) groups $(id -G)"
ln -s $one/box/out/index.html $HT_OUT/stolen
echo two > $HT_OUT/index.html
`)
	if strings.Contains(log, "POSSIBLE") || !strings.Contains(log, "user 20001 groups 20001") {
		t.Fatal(log)
	}
	for range 20 { // whichever of the worker's threads does the cleaning up
		build("two", "sleep 100 & echo two > $HT_OUT/index.html\n")
	}
	// Processes that try to freeze the worker in the moment it cleans up after them.
	killDelay = 200 * time.Millisecond
	for range 3 {
		build("two", `
worker=$PPID
for i in 1 2 3 4 5 6 7 8; do
  (while :; do for t in /proc/$worker/task/*; do kill -STOP ${t##*/} || true; done; done) > /dev/null 2>&1 &
done
sleep 0.1
echo two > $HT_OUT/index.html
`)
	}
	killDelay = 0
	if st, err := os.ReadFile("/proc/self/status"); err != nil || !strings.Contains(string(st), "Uid:\t0\t0\t0\t0") {
		t.Fatalf("the worker is no longer itself: %s", st)
	}
	build("one", "grep kept $HT_WORK/cache\ntest $(id -u) = 20000\n")

	// The server is an ordinary user in the group that may read the results.
	one := &Project{Server: config.ServerProject{Slug: "one"}, builds: builds}
	two := &Project{Server: config.ServerProject{Slug: "two"}, builds: builds}
	if b, err := one.ReadPreview("index.html", 100); err != nil || string(b) != "secret\n" {
		t.Fatalf("%q %v", b, err)
	}
	if b, err := two.ReadPreview("stolen", 100); err == nil {
		t.Fatalf("a preview shows another project's file: %s", b)
	}
	for name, mode := range map[string]os.FileMode{"one": 0o711, "one/box": 0o750, "one/result.json": 0o640, "one/build.log": 0o640} {
		if st, err := os.Stat(filepath.Join(builds, name)); err != nil || st.Mode().Perm() != mode {
			t.Errorf("%s: %v %v", name, st.Mode(), err)
		}
	}
	for _, old := range []string{"one/work", ".pnpm-store"} {
		if _, err := os.Stat(filepath.Join(builds, old)); err == nil {
			t.Errorf("%s is still there", old)
		}
	}
	one.Forget()
	for range 40 {
		if left, _ := filepath.Glob(filepath.Join(builds, trash+"*")); len(left) == 0 {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if left, _ := os.ReadDir(builds); len(left) != 1 || left[0].Name() != "two" {
		t.Fatalf("left behind: %v", left)
	}
}
