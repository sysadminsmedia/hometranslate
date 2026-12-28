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
	"os"
	"path/filepath"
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
//	<builds>/<project>/build.log    what the script printed
//	<builds>/<project>/box/         all that the script itself can write to
//	<builds>/<project>/box/out/     the finished preview
//	<builds>/.trash-*               removed projects, deleted by the worker
//
// Projects are kept from each other too: the worker runs each one's scripts as a
// Linux user of its own, see worker.go. A script can put anything in its box at any
// time, links included. So the server only ever goes in through os.Root, which
// cannot be led outside it, and treats whatever it reads there as hostile.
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
	boxDir     = "box"
	trash      = ".trash-"
	buildLimit = 20 * time.Minute
)

// put writes a file below root in one step, never through something already there.
func put(root *os.Root, name string, write func(io.Writer) error) error {
	tmp := name + "." + rand.Text() + ".tmp"
	f, err := root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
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
	if err := root.MkdirAll(project, 0o711); err != nil {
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
		if b, err := readUntrusted(builds, project, resultFile, 64<<10); err == nil {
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

// openUntrusted opens a regular file in a folder below builds, never outside that
// folder. The folder itself is not trusted to be in builds either.
func openUntrusted(builds, folder, name string) (*os.File, error) {
	all, err := os.OpenRoot(builds)
	if err != nil {
		return nil, err
	}
	defer all.Close()
	root, err := all.OpenRoot(folder)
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

func readUntrusted(builds, folder, name string, limit int64) ([]byte, error) {
	f, err := openUntrusted(builds, folder, name)
	if err != nil {
		return nil, err
	}
	return readAll(f, limit)
}

func readAll(f *os.File, limit int64) ([]byte, error) {
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err == nil && int64(len(b)) > limit {
		err = fmt.Errorf("%s is too large", filepath.Base(f.Name()))
	}
	return b, err
}

// OpenPreview opens a file of the built preview.
func (p *Project) OpenPreview(name string) (*os.File, error) {
	name = filepath.FromSlash(name)
	if !filepath.IsLocal(name) {
		return nil, fs.ErrNotExist
	}
	// The box is the root, so that a link in it cannot lead to another project's.
	return openUntrusted(p.builds, filepath.Join(p.Server.Slug, boxDir), filepath.Join("out", name))
}

// ReadPreview reads a file of the built preview, up to a size.
func (p *Project) ReadPreview(name string, limit int64) ([]byte, error) {
	f, err := p.OpenPreview(name)
	if err != nil {
		return nil, err
	}
	return readAll(f, limit)
}
