package sync

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// Scripts of different projects must not be able to touch each other. Containers
// inside the container would need a privileged one around them, which is a worse
// thing to break out of. So the worker is root with only the few capabilities
// listed in compose.yaml, and gives every project a Linux user of its own:
//
//   - its box is the only place on disk that user can write to and keep, and no
//     other project's user can look inside
//   - builds run one at a time, and afterwards everything that user started is
//     killed and what it left in shared places like /tmp is deleted
//
// Without root, as in development, all scripts run as the worker itself.
type worker struct {
	builds, tools string
	root          *os.Root // builds
	separate      bool
	unsafe        error // set when nothing more may run
	gid           int   // the server's group, which may read the results
}

const (
	firstUser = 20000 // ids below 65536 also exist where containers get a limited range
	lastUser  = 59999 // never given to a project, see killAll
)

// Places every user can write to, besides its box.
var sharedDirs = []string{"/tmp", "/var/tmp", "/dev/shm", "/dev/mqueue"}

// Work is the build worker: it runs jobs found below builds until ctx ends.
func Work(ctx context.Context, builds, tools string) error {
	// A worker holding secrets defeats its purpose, so refuse to be one.
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		for _, bad := range []string{"TOKEN", "SECRET", "PASSWORD", "DATABASE"} {
			if strings.Contains(strings.ToUpper(k), bad) {
				return fmt.Errorf("the build worker runs untrusted scripts and must not be given %s", k)
			}
		}
	}
	w := &worker{separate: os.Geteuid() == 0}
	var err error
	if w.builds, err = filepath.Abs(builds); err != nil {
		return err
	}
	if w.tools, err = filepath.Abs(tools); err != nil {
		return err
	}
	if w.root, err = os.OpenRoot(w.builds); err != nil {
		return err
	}
	defer w.root.Close()
	if err := w.prepare(ctx); err != nil {
		return err
	}
	slog.Info("build worker ready", "builds", w.builds, "separate_users", w.separate)
	for {
		for _, project := range w.projects() {
			w.emptyTrash()
			w.work(ctx, project)
			if w.unsafe != nil {
				// Restarting the container ends whatever could not be ended here.
				return fmt.Errorf("could not clean up after a build: %w", w.unsafe)
			}
		}
		w.emptyTrash()
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(500 * time.Millisecond):
		}
	}
}

func (w *worker) prepare(ctx context.Context) error {
	if !w.separate {
		slog.Warn("the build worker is not root, so projects' build scripts are not kept apart from each other")
		return nil
	}
	st, err := w.root.Stat(".")
	if err != nil {
		return err
	}
	w.gid = int(st.Sys().(*syscall.Stat_t).Gid)
	// Better to stop here than to run anything with less separation than promised.
	probe := exec.CommandContext(ctx, "true")
	probe.Dir, probe.SysProcAttr = "/", as(lastUser)
	if err := probe.Run(); err != nil {
		return fmt.Errorf("the builder cannot switch users (%w); it needs the cap_add list from the current compose.yaml", err)
	}
	// Left by versions in which all projects shared one user.
	_ = w.root.RemoveAll(".pnpm-store")
	for _, project := range w.projects() {
		for _, old := range []string{"out", "work"} {
			_ = w.root.RemoveAll(filepath.Join(project, old))
		}
		if err := w.root.Chmod(project, 0o711); err != nil {
			return err
		}
	}
	return nil
}

func (w *worker) list() []fs.DirEntry {
	list, err := fs.ReadDir(w.root.FS(), ".")
	if err != nil {
		slog.Error("could not look for jobs", "err", err)
	}
	return list
}

func (w *worker) projects() []string {
	var out []string
	for _, e := range w.list() {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			out = append(out, e.Name())
		}
	}
	return out
}

func (w *worker) emptyTrash() {
	for _, e := range w.list() {
		if strings.HasPrefix(e.Name(), trash) {
			if err := w.root.RemoveAll(e.Name()); err != nil {
				slog.Error("could not delete a removed project's preview", "err", err)
			}
		}
	}
}

// work runs a project's job, if there is one.
func (w *worker) work(ctx context.Context, project string) {
	name := filepath.Join(project, jobFile)
	b, err := w.root.ReadFile(name)
	if errors.Is(err, fs.ErrNotExist) {
		return
	}
	_ = w.root.Remove(name)
	var j job
	if err == nil {
		err = json.Unmarshal(b, &j)
	}
	if err == nil && (!filepath.IsLocal(j.Script) || !filepath.IsLocal("src-"+j.ID) || strings.ContainsRune(j.ID, filepath.Separator)) {
		err = errors.New("it names files outside the project")
	}
	if err != nil {
		slog.Error("unreadable job", "project", project, "err", err)
		return
	}
	start := time.Now()
	r := result{ID: j.ID}
	if err := w.build(ctx, project, j); err != nil {
		r.Error = err.Error()
	}
	slog.Info("build finished", "project", project, "took", time.Since(start).Round(time.Millisecond), "err", r.Error)
	name = filepath.Join(project, resultFile)
	if err := putJSON(w.root, name, r); err != nil {
		slog.Error("could not report a result", "err", err)
	}
	w.share(name)
}

// share lets the server, and no script, read a file of the worker's.
func (w *worker) share(name string) {
	if !w.separate {
		return
	}
	if err := errors.Join(w.root.Lchown(name, -1, w.gid), w.root.Chmod(name, 0o640)); err != nil {
		slog.Error("could not hand a file to the server", "err", err)
	}
}

// userOf returns the user who owns a project's box, or 0.
func (w *worker) userOf(project string) int {
	st, err := w.root.Lstat(filepath.Join(project, boxDir))
	if err != nil || !st.IsDir() {
		return 0
	}
	if id := int(st.Sys().(*syscall.Stat_t).Uid); id >= firstUser && id < lastUser {
		return id
	}
	return 0
}

// box makes sure a project has its box, and returns the user it belongs to.
func (w *worker) box(project string) (int, error) {
	box := filepath.Join(project, boxDir)
	if !w.separate {
		return 0, w.root.MkdirAll(box, 0o755)
	}
	if id := w.userOf(project); id != 0 {
		return id, nil
	}
	if err := w.root.RemoveAll(box); err != nil {
		return 0, err
	}
	taken := map[int]bool{}
	for _, other := range w.projects() {
		taken[w.userOf(other)] = true
	}
	id := firstUser
	for taken[id] {
		id++
	}
	if id >= lastUser {
		return 0, errors.New("there are too many projects")
	}
	return id, errors.Join(w.root.Mkdir(box, 0o750), w.root.Chmod(box, 0o750), w.root.Lchown(box, id, w.gid))
}

func as(user int) *syscall.SysProcAttr {
	return &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: uint32(user), Gid: uint32(user)}, Setpgid: true}
}

func (w *worker) build(ctx context.Context, project string, j job) (err error) {
	ctx, cancel := context.WithTimeout(ctx, buildLimit)
	defer cancel()
	if w.separate {
		if err := w.root.Chmod(project, 0o711); err != nil { // others may pass, not look
			return err
		}
	}
	user, err := w.box(project)
	if err != nil {
		return err
	}
	box := filepath.Join(w.builds, project, boxDir)
	src := "src-" + j.ID
	defer func() { err = errors.Join(err, w.root.RemoveAll(filepath.Join(project, boxDir, src))) }()
	if w.separate {
		defer func() { w.unsafe = w.cleanUp(user) }()
	}

	name := filepath.Join(project, "build.log")
	_ = w.root.Remove(name)
	log, err := w.root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer log.Close()
	w.share(name)

	run := func(cmd *exec.Cmd) error {
		cmd.Env = append(os.Environ(), "HOME="+filepath.Join(box, "home"),
			"HT_SRC="+filepath.Join(box, src), "HT_OUT="+filepath.Join(box, "out"), "HT_WORK="+filepath.Join(box, "work"), "HT_TOOLS="+w.tools)
		cmd.Stdout, cmd.Stderr = log, log
		cmd.WaitDelay = 5 * time.Second
		if w.separate {
			cmd.SysProcAttr = as(user)
			cmd.Cancel = func() error { return killAll(user) }
		}
		return cmd.Run()
	}
	archive, err := w.root.Open(filepath.Join(project, src+".tar"))
	if err != nil {
		return err
	}
	defer archive.Close()
	unpack := exec.CommandContext(ctx, "sh", "-c", `mkdir -p "$HOME" "$HT_WORK" && mkdir "$HT_SRC" && tar -xf - -C "$HT_SRC"`)
	unpack.Dir, unpack.Stdin = box, archive
	if err := run(unpack); err != nil {
		return fmt.Errorf("could not unpack the sources (%w); see build.log in the builder", err)
	}

	script := filepath.Join(box, src, j.Script)
	cmd := exec.CommandContext(ctx, script)
	cmd.Dir = filepath.Dir(script)
	if err := run(cmd); err != nil {
		if ctx.Err() != nil {
			return fmt.Errorf("the build took longer than %s", buildLimit)
		}
		return fmt.Errorf("the build script failed (%w); see build.log in the builder", err)
	}
	return nil
}

// cleanUp leaves nothing of a user's behind outside its box, running or stored.
func (w *worker) cleanUp(user int) error {
	if err := killAll(user); err != nil {
		return err
	}
	for _, dir := range sharedDirs {
		root, err := os.OpenRoot(dir)
		if err != nil {
			continue // not every system has them all
		}
		list, _ := fs.ReadDir(root.FS(), ".")
		for _, e := range list {
			if st, err := root.Lstat(e.Name()); err == nil && int(st.Sys().(*syscall.Stat_t).Uid) == user {
				if err := root.RemoveAll(e.Name()); err != nil {
					root.Close()
					return err
				}
			}
		}
		root.Close()
	}
	return nil
}
