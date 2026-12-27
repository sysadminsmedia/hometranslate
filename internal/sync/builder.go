package sync

import (
	"archive/tar"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// Preview build scripts come from the translated repository, so whoever can push
// there can run code. The server therefore never runs them. It leaves a job in a
// folder shared with a separate worker, which runs in its own container without
// credentials, database access or the server's files:
//
//	<builds>/<project>/job.json     written by the server, removed by the worker
//	<builds>/<project>/src-*.tar    the sources to build, unpacked by the worker
//	<builds>/<project>/result.json  written by the worker
//	<builds>/<project>/out/         the finished preview
//	<builds>/<project>/work/        the script's own cache
//
// A script can put anything in that folder at any time, links included. So the
// server only ever goes in through os.Root, which cannot be led outside it, and
// treats whatever it reads there as hostile.
type job struct {
	ID     string `json:"id"`     // names the sources: src-<id>.tar
	Script string `json:"script"` // path inside them
}

type result struct {
	ID    string `json:"id"`
	Error string `json:"error"`
}

const (
	jobFile    = "job.json"
	resultFile = "result.json"
	buildLimit = 20 * time.Minute
)

// put writes a file below root in one step, never through something already there.
func put(root *os.Root, name string, write func(io.Writer) error) error {
	tmp := name + "." + rand.Text() + ".tmp"
	f, err := root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	err = write(f)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = root.Rename(tmp, name)
	}
	if err != nil {
		_ = root.Remove(tmp)
	}
	return err
}

func putJSON(root *os.Root, name string, v any) error {
	return put(root, name, func(w io.Writer) error { return json.NewEncoder(w).Encode(v) })
}

// requestBuild hands the sources in src to the worker and waits for its result.
// builds is the shared folder itself, which a script cannot replace, unlike what is in it.
func requestBuild(ctx context.Context, builds, project, src string, j job) error {
	root, err := os.OpenRoot(builds)
	if err != nil {
		return err
	}
	defer root.Close()
	at := func(name string) string { return filepath.Join(project, name) }
	if err := root.MkdirAll(project, 0o775); err != nil {
		return err
	}
	_ = root.Remove(at(resultFile))
	archive := at("src-" + j.ID + ".tar")
	defer root.Remove(archive)
	err = put(root, archive, func(w io.Writer) error {
		t := tar.NewWriter(w)
		if err := t.AddFS(os.DirFS(src)); err != nil {
			return err
		}
		return t.Close()
	})
	if err != nil {
		return err
	}
	if err := putJSON(root, at(jobFile), j); err != nil {
		return err
	}
	start := time.Now()
	tick := time.NewTicker(500 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-tick.C:
		}
		if b, err := readUntrusted(builds, at(resultFile), 64<<10); err == nil {
			var r result
			if json.Unmarshal(b, &r) == nil && r.ID == j.ID {
				if r.Error != "" {
					return errors.New(r.Error)
				}
				return nil
			}
		}
		waited := time.Since(start)
		if _, err := root.Lstat(at(jobFile)); err == nil && waited > time.Minute {
			_ = root.Remove(at(jobFile))
			return errors.New("no build worker picked this up; is the builder container running?")
		}
		if waited > buildLimit+time.Minute {
			return errors.New("the build worker never finished")
		}
	}
}

// openUntrusted opens a regular file below the shared folder, never outside it.
func openUntrusted(builds, name string) (*os.File, error) {
	root, err := os.OpenRoot(builds)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	// Without O_NONBLOCK, a named pipe in place of the file would block us forever.
	f, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	if st, err := f.Stat(); err != nil || !st.Mode().IsRegular() {
		f.Close()
		return nil, fmt.Errorf("%s is not a regular file", name)
	}
	return f, nil
}

func readUntrusted(builds, name string, limit int64) ([]byte, error) {
	f, err := openUntrusted(builds, name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err == nil && int64(len(b)) > limit {
		err = fmt.Errorf("%s is too large", name)
	}
	return b, err
}

// OpenPreview opens a file of the built preview.
func (p *Project) OpenPreview(name string) (*os.File, error) {
	name, err := p.inPreview(name)
	if err != nil {
		return nil, err
	}
	return openUntrusted(p.builds, name)
}

// inPreview keeps a name from climbing into another project's folder.
func (p *Project) inPreview(name string) (string, error) {
	name = filepath.FromSlash(name)
	if !filepath.IsLocal(name) {
		return "", fs.ErrNotExist
	}
	return filepath.Join(p.Server.Slug, "out", name), nil
}

// ReadPreview reads a file of the built preview, up to a size.
func (p *Project) ReadPreview(name string, limit int64) ([]byte, error) {
	name, err := p.inPreview(name)
	if err != nil {
		return nil, err
	}
	return readUntrusted(p.builds, name, limit)
}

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
	builds, err := filepath.Abs(builds)
	if err != nil {
		return err
	}
	if tools, err = filepath.Abs(tools); err != nil {
		return err
	}
	slog.Info("build worker ready", "builds", builds)
	for {
		jobs, _ := filepath.Glob(filepath.Join(builds, "*", jobFile))
		for _, name := range jobs {
			b, err := os.ReadFile(name)
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			_ = os.Remove(name)
			var j job
			if err == nil {
				err = json.Unmarshal(b, &j)
			}
			if err != nil {
				slog.Error("unreadable job", "file", name, "err", err)
				continue
			}
			dir := filepath.Dir(name)
			start := time.Now()
			r := result{ID: j.ID}
			if err := runBuild(ctx, dir, tools, j); err != nil {
				r.Error = err.Error()
			}
			slog.Info("build finished", "project", filepath.Base(dir), "took", time.Since(start).Round(time.Millisecond), "err", r.Error)
			root, err := os.OpenRoot(dir)
			if err == nil {
				err = putJSON(root, resultFile, r)
				root.Close()
			}
			if err != nil {
				slog.Error("could not report a result", "err", err)
			}
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(500 * time.Millisecond):
		}
	}
}

func runBuild(ctx context.Context, dir, tools string, j job) error {
	ctx, cancel := context.WithTimeout(ctx, buildLimit)
	defer cancel()
	src := filepath.Join(dir, "src-"+j.ID)
	defer os.RemoveAll(src)
	if err := os.Mkdir(src, 0o755); err != nil {
		return err
	}
	if out, err := exec.CommandContext(ctx, "tar", "-xf", src+".tar", "-C", src).CombinedOutput(); err != nil {
		return fmt.Errorf("could not unpack the sources: %w: %s", err, out)
	}
	script := filepath.Join(src, j.Script)
	log, err := os.Create(filepath.Join(dir, "build.log"))
	if err != nil {
		return err
	}
	defer log.Close()
	cmd := exec.CommandContext(ctx, script)
	cmd.Dir = filepath.Dir(script)
	cmd.Env = append(os.Environ(),
		"HT_SRC="+src, "HT_OUT="+filepath.Join(dir, "out"), "HT_WORK="+filepath.Join(dir, "work"), "HT_TOOLS="+tools)
	cmd.Stdout, cmd.Stderr = log, log
	cmd.WaitDelay = 5 * time.Second
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return fmt.Errorf("the build took longer than %s", buildLimit)
		}
		return fmt.Errorf("the build script failed (%w); see build.log in the builder", err)
	}
	return nil
}
