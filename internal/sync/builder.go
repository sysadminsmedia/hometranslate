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
	"time"
)

// Preview build scripts come from the translated repository, so whoever can push
// there can run code. The server therefore never runs them. It leaves a job in a
// folder shared with a separate worker, which runs in its own container without
// credentials, database access or the server's files:
//
//	<builds>/<project>/job.json     written by the server, removed by the worker
//	<builds>/<project>/src-*/       the sources to build
//	<builds>/<project>/result.json  written by the worker
//	<builds>/<project>/out/         the finished preview
//	<builds>/<project>/work/        the script's own cache
//
// Everything the worker writes is treated as hostile when read back.
type job struct {
	ID     string `json:"id"`
	Src    string `json:"src"`    // folder name next to job.json
	Script string `json:"script"` // path inside Src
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

func writeJSON(name string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	tmp := name + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, name)
}

// requestBuild hands a job to the worker and waits for its result.
func requestBuild(ctx context.Context, dir string, j job) error {
	// Remove by name, which acts on a symlink itself and never its target.
	_ = os.Remove(filepath.Join(dir, resultFile))
	if err := writeJSON(filepath.Join(dir, jobFile), j); err != nil {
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
		if b, err := ReadUntrusted(dir, resultFile, 64<<10); err == nil {
			var r result
			if json.Unmarshal(b, &r) == nil && r.ID == j.ID {
				if r.Error != "" {
					return errors.New(r.Error)
				}
				return nil
			}
		}
		waited := time.Since(start)
		if _, err := os.Lstat(filepath.Join(dir, jobFile)); err == nil && waited > time.Minute {
			_ = os.Remove(filepath.Join(dir, jobFile))
			return errors.New("no build worker picked this up; is the builder container running?")
		}
		if waited > buildLimit+time.Minute {
			return errors.New("the build worker never finished")
		}
	}
}

// ReadUntrusted reads a file below dir without ever following a link out of it.
func ReadUntrusted(dir, name string, limit int64) ([]byte, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	st, err := root.Stat(name)
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() || st.Size() > limit {
		return nil, fmt.Errorf("%s is not a file of reasonable size", name)
	}
	return root.ReadFile(name)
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
			if err := writeJSON(filepath.Join(dir, resultFile), r); err != nil {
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
	script := filepath.Join(dir, j.Src, j.Script)
	log, err := os.Create(filepath.Join(dir, "build.log"))
	if err != nil {
		return err
	}
	defer log.Close()
	cmd := exec.CommandContext(ctx, script)
	cmd.Dir = filepath.Dir(script)
	cmd.Env = append(os.Environ(),
		"HT_SRC="+filepath.Join(dir, j.Src), "HT_OUT="+filepath.Join(dir, "out"), "HT_WORK="+filepath.Join(dir, "work"), "HT_TOOLS="+tools)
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
