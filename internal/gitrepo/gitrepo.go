// Package gitrepo keeps a local clone in step with a remote, using the git
// command so every transport and forge behaves as it does for developers.
package gitrepo

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unicode"
)

type Repo struct {
	Dir, URL, Branch string
	Name, Email      string // who commits (authors are the translators)
	// Token returns the current access token, or "". It can change over time.
	Token func(context.Context) (string, error)
}

func (r *Repo) run(ctx context.Context, env []string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", args...)
	if _, err := os.Stat(r.Dir); err == nil {
		cmd.Dir = r.Dir
	}
	cmd.Env = append(os.Environ(),
		"GIT_TERMINAL_PROMPT=0", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_COMMITTER_NAME="+r.Name, "GIT_COMMITTER_EMAIL="+r.Email)
	cfg := [][2]string{{"core.hooksPath", "/dev/null"}, {"core.quotePath", "false"}}
	token := ""
	if r.Token != nil && strings.HasPrefix(r.URL, "http") {
		var err error
		if token, err = r.Token(ctx); err != nil {
			return "", err
		}
	}
	if token != "" {
		// Through the environment, so the token never shows in a process list,
		// and limited to this remote, so a redirect or submodule cannot take it.
		auth := base64.StdEncoding.EncodeToString([]byte("x-access-token:" + token))
		cfg = append(cfg, [2]string{"http." + r.URL + ".extraHeader", "Authorization: Basic " + auth})
	}
	cmd.Env = append(cmd.Env, fmt.Sprintf("GIT_CONFIG_COUNT=%d", len(cfg)))
	for i, kv := range cfg {
		cmd.Env = append(cmd.Env, fmt.Sprintf("GIT_CONFIG_KEY_%d=%s", i, kv[0]), fmt.Sprintf("GIT_CONFIG_VALUE_%d=%s", i, kv[1]))
	}
	cmd.Env = append(cmd.Env, env...)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(errb.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("git %s: %s", args[0], msg)
	}
	return strings.TrimSpace(out.String()), nil
}

// Update fetches the branch, resets the working tree to it and returns the commit.
func (r *Repo) Update(ctx context.Context) (string, error) {
	if _, err := os.Stat(filepath.Join(r.Dir, ".git")); errors.Is(err, os.ErrNotExist) {
		if err := os.MkdirAll(filepath.Dir(r.Dir), 0o755); err != nil {
			return "", err
		}
		if _, err := r.run(ctx, nil, "clone", "--quiet", "--single-branch", "--filter=blob:none", "--branch", r.Branch, "--", r.URL, r.Dir); err != nil {
			return "", err
		}
	} else {
		if _, err := r.run(ctx, nil, "remote", "set-url", "origin", r.URL); err != nil {
			return "", err
		}
		ref := "+refs/heads/" + r.Branch + ":refs/remotes/origin/" + r.Branch
		if _, err := r.run(ctx, nil, "fetch", "--quiet", "origin", ref); err != nil {
			return "", err
		}
	}
	return r.Reset(ctx)
}

// Reset drops local commits and edits.
func (r *Repo) Reset(ctx context.Context) (string, error) {
	if _, err := r.run(ctx, nil, "checkout", "--quiet", "--force", "--detach", "refs/remotes/origin/"+r.Branch); err != nil {
		return "", err
	}
	if _, err := r.run(ctx, nil, "clean", "-fdxq"); err != nil {
		return "", err
	}
	return r.run(ctx, nil, "rev-parse", "HEAD")
}

// path refuses symlinks, which could otherwise point outside the clone.
func (r *Repo) path(name string) (string, error) {
	if !filepath.IsLocal(name) {
		return "", fmt.Errorf("%s is outside the repository", name)
	}
	full := r.Dir
	for _, part := range strings.Split(filepath.ToSlash(name), "/") {
		full = filepath.Join(full, part)
		if st, err := os.Lstat(full); err == nil && st.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("%s is a symbolic link", name)
		}
	}
	return full, nil
}

func (r *Repo) Read(name string) ([]byte, error) {
	p, err := r.path(name)
	if err != nil {
		return nil, err
	}
	return os.ReadFile(p)
}

func (r *Repo) Write(name string, b []byte) error {
	p, err := r.path(name)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	return os.WriteFile(p, b, 0o644)
}

// Files lists tracked files under the given paths (all when none are given).
func (r *Repo) Files(ctx context.Context, paths ...string) ([]string, error) {
	out, err := r.run(ctx, []string{"GIT_LITERAL_PATHSPECS=1"}, append([]string{"ls-files", "-z", "--"}, paths...)...)
	if err != nil {
		return nil, err
	}
	return strings.FieldsFunc(out, func(c rune) bool { return c == 0 }), nil
}

// TreeID identifies the contents of some paths, to notice when they change.
func (r *Repo) TreeID(ctx context.Context, paths ...string) (string, error) {
	return r.run(ctx, []string{"GIT_LITERAL_PATHSPECS=1"}, append([]string{"ls-tree", "-r", "HEAD", "--"}, paths...)...)
}

// CopyTo writes the current commit's files to an existing directory.
func (r *Repo) CopyTo(ctx context.Context, dir string) error {
	_, err := r.run(ctx, nil, "checkout-index", "--all", "--prefix="+dir+"/")
	return err
}

// ident drops what git does not accept in a name or address. People choose their
// own names, and an odd one must not hold up everyone's translations.
func ident(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == '<' || r == '>' {
			return -1
		}
		return r
	}, strings.ToValidUTF8(s, ""))
	return strings.Trim(s, " .,:;\"\\'")
}

func first(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// Commit records the working tree. It reports false if nothing changed.
func (r *Repo) Commit(ctx context.Context, author, email, msg string) (bool, error) {
	if _, err := r.run(ctx, nil, "add", "--all"); err != nil {
		return false, err
	}
	if s, err := r.run(ctx, nil, "status", "--porcelain"); err != nil || s == "" {
		return false, err
	}
	if author, email = ident(author), ident(email); author == "" || email == "" {
		author, email = first(ident(r.Name), "HomeTranslate"), first(ident(r.Email), "hometranslate@localhost")
	}
	_, err := r.run(ctx, []string{"GIT_AUTHOR_NAME=" + author, "GIT_AUTHOR_EMAIL=" + email},
		"commit", "--quiet", "--no-gpg-sign", "--message", msg)
	return err == nil, err
}

// Push sends HEAD to a branch. With force it replaces the branch, unless the
// branch already holds exactly these files.
func (r *Repo) Push(ctx context.Context, branch string, force bool) error {
	args := []string{"push", "--quiet", "origin", "HEAD:refs/heads/" + branch}
	if force {
		if _, err := r.run(ctx, nil, "fetch", "--quiet", "origin", "+refs/heads/"+branch+":refs/remotes/origin/"+branch); err == nil {
			ours, err1 := r.run(ctx, nil, "rev-parse", "HEAD^{tree}")
			theirs, err2 := r.run(ctx, nil, "rev-parse", "refs/remotes/origin/"+branch+"^{tree}")
			if err1 == nil && err2 == nil && ours == theirs {
				return nil
			}
		}
		args = append(args, "--force")
	}
	_, err := r.run(ctx, nil, args...)
	return err
}
