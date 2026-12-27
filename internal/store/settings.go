package store

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"hometranslate/internal/config"
	"hometranslate/internal/forge"

	"github.com/jackc/pgx/v5"
)

// Vault encrypts the secrets kept in the database.
type Vault struct{ aead cipher.AEAD }

// OpenVault reads the key from the data folder, creating it the first time.
func OpenVault(dir string) (*Vault, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	name := filepath.Join(dir, "secret.key")
	key, err := os.ReadFile(name)
	if errors.Is(err, os.ErrNotExist) {
		key = make([]byte, 32)
		_, _ = rand.Read(key)
		err = os.WriteFile(name, key, 0o600)
	}
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	aead, err := cipher.NewGCM(block)
	return &Vault{aead}, err
}

// seal ties a secret to where it belongs, so it cannot be moved to another row.
func (v *Vault) seal(secret, place string) []byte {
	if secret == "" {
		return []byte{}
	}
	nonce := make([]byte, v.aead.NonceSize())
	_, _ = rand.Read(nonce)
	return v.aead.Seal(nonce, nonce, []byte(secret), []byte(place))
}

func (v *Vault) open(b []byte, place string) string {
	if len(b) == 0 {
		return ""
	}
	n := v.aead.NonceSize()
	if len(b) > n {
		if out, err := v.aead.Open(nil, b[:n], b[n:], []byte(place)); err == nil {
			return string(out)
		}
	}
	slog.Error("a stored secret cannot be read, because secret.key in the data folder is not the one it was saved with; enter it again on the Admin page", "secret", place)
	return ""
}

// Settings is everything admins edit on the site.
type Settings struct {
	config.Site
	SignIns  []config.SignIn
	Projects []config.ServerProject
	// GitHubApp is nil until one is connected.
	GitHubApp *GitHubApp
	// NoAdmin means nobody can administer the site through a real sign-in.
	NoAdmin bool
}

func (s *Store) Settings(ctx context.Context, v *Vault) (Settings, error) {
	var out Settings
	err := s.db.QueryRow(ctx, `SELECT url, public_read, NOT EXISTS (SELECT 1 FROM users WHERE admin AND NOT blocked AND provider <> $1) FROM site`, SetupProvider).
		Scan(&out.URL, &out.PublicRead, &out.NoAdmin)
	if err != nil {
		return out, err
	}
	rows, err := s.db.Query(ctx, `SELECT id, name, issuer, client_id, client_secret, groups_claim, allowed_groups, admin_groups FROM sign_ins ORDER BY name`)
	if err != nil {
		return out, err
	}
	out.SignIns, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (x config.SignIn, err error) {
		var secret []byte
		err = r.Scan(&x.ID, &x.Name, &x.Issuer, &x.ClientID, &secret, &x.GroupsClaim, &x.AllowedGroups, &x.AdminGroups)
		x.ClientSecret = v.open(secret, "sign-in "+x.ID)
		return x, err
	})
	if err != nil {
		return out, err
	}
	rows, err = s.db.Query(ctx, `SELECT slug, git, branch, forge, api_url, token, webhook_secret, deliver, deliver_branch, deliver_minutes,
		poll_minutes, commit_name, commit_email, allow_build, approvals, bundled, app FROM projects ORDER BY slug`)
	if err != nil {
		return out, err
	}
	out.Projects, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (p config.ServerProject, err error) {
		var token, hook []byte
		err = r.Scan(&p.Slug, &p.Git, &p.Branch, &p.Forge, &p.APIURL, &token, &hook, &p.Deliver, &p.DeliverBranch, &p.DeliverMinutes,
			&p.PollMinutes, &p.CommitName, &p.CommitEmail, &p.AllowBuild, &p.Approvals, &p.Bundled, &p.App)
		p.Token, p.WebhookSecret = v.open(token, "token "+p.Slug), v.open(hook, "webhook "+p.Slug)
		return p, err
	})
	if err != nil {
		return out, err
	}
	var app GitHubApp
	var key, hook []byte
	err = s.db.QueryRow(ctx, `SELECT id, slug, name, url, bot_id, private_key, webhook_secret FROM github_app`).
		Scan(&app.ID, &app.Slug, &app.Name, &app.URL, &app.BotID, &key, &hook)
	if errors.Is(err, pgx.ErrNoRows) {
		return out, nil
	}
	app.Key, app.WebhookSecret = v.open(key, "github app key"), v.open(hook, "github app webhook")
	out.GitHubApp = &app
	return out, err
}

type GitHubApp forge.NewApp

// InstallURL is where its owner chooses the repositories it may use.
func (a GitHubApp) InstallURL() string { return a.URL + "/installations/new" }

// BotIdentity is the name and address GitHub shows as the app itself.
func (a GitHubApp) BotIdentity() (name, email string) {
	return a.Slug + "[bot]", fmt.Sprintf("%d+%s[bot]@users.noreply.github.com", a.BotID, a.Slug)
}

func (s *Store) SaveGitHubApp(ctx context.Context, v *Vault, a GitHubApp) error {
	_, err := s.db.Exec(ctx, `INSERT INTO github_app (id, slug, name, url, bot_id, private_key, webhook_secret) VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		a.ID, a.Slug, a.Name, a.URL, a.BotID, v.seal(a.Key, "github app key"), v.seal(a.WebhookSecret, "github app webhook"))
	return err
}

func (s *Store) DeleteGitHubApp(ctx context.Context) error {
	_, err := s.db.Exec(ctx, `DELETE FROM github_app`)
	return err
}

func (s *Store) SaveSite(ctx context.Context, x config.Site) error {
	_, err := s.db.Exec(ctx, `UPDATE site SET url = $1, public_read = $2`, x.URL, x.PublicRead)
	return err
}

func (s *Store) SaveSignIn(ctx context.Context, v *Vault, x config.SignIn) error {
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		// Another issuer has other accounts; nobody stays signed in from the old one.
		if _, err := tx.Exec(ctx, `DELETE FROM sessions USING users u, sign_ins i
			WHERE u.id = user_id AND u.provider = i.id AND i.id = $1 AND rtrim(i.issuer, '/') <> rtrim($2, '/')`, x.ID, x.Issuer); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO sign_ins (id, name, issuer, client_id, client_secret, groups_claim, allowed_groups, admin_groups)
			VALUES ($1, $2, $3, $4, $5, $6, coalesce($7::text[], '{}'), coalesce($8::text[], '{}'))
			ON CONFLICT (id) DO UPDATE SET name = excluded.name, issuer = excluded.issuer, client_id = excluded.client_id,
				client_secret = excluded.client_secret, groups_claim = excluded.groups_claim,
				allowed_groups = excluded.allowed_groups, admin_groups = excluded.admin_groups`,
			x.ID, x.Name, x.Issuer, x.ClientID, v.seal(x.ClientSecret, "sign-in "+x.ID), x.GroupsClaim, x.AllowedGroups, x.AdminGroups)
		return err
	})
}

// DeleteSignIn also signs out everyone who used it.
func (s *Store) DeleteSignIn(ctx context.Context, id string) error {
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `DELETE FROM sessions USING users u WHERE u.id = user_id AND u.provider = $1`, id)
		if err == nil {
			_, err = tx.Exec(ctx, `DELETE FROM sign_ins WHERE id = $1`, id)
		}
		return err
	})
}

func (s *Store) SaveProject(ctx context.Context, v *Vault, p config.ServerProject) error {
	_, err := s.db.Exec(ctx, `INSERT INTO projects (slug, git, branch, forge, api_url, token, webhook_secret, deliver, deliver_branch,
			deliver_minutes, poll_minutes, commit_name, commit_email, allow_build, approvals, bundled, app)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17)
		ON CONFLICT (slug) DO UPDATE SET git = excluded.git, branch = excluded.branch, forge = excluded.forge, api_url = excluded.api_url,
			token = excluded.token, webhook_secret = excluded.webhook_secret, deliver = excluded.deliver, deliver_branch = excluded.deliver_branch,
			deliver_minutes = excluded.deliver_minutes, poll_minutes = excluded.poll_minutes, commit_name = excluded.commit_name,
			commit_email = excluded.commit_email, allow_build = excluded.allow_build,
			approvals = excluded.approvals, bundled = excluded.bundled, app = excluded.app`,
		p.Slug, p.Git, p.Branch, p.Forge, p.APIURL, v.seal(p.Token, "token "+p.Slug), v.seal(p.WebhookSecret, "webhook "+p.Slug), p.Deliver, p.DeliverBranch,
		p.DeliverMinutes, p.PollMinutes, p.CommitName, p.CommitEmail, p.AllowBuild, p.Approvals, p.Bundled, p.App)
	return err
}

// DeleteProject forgets a project's settings. Its translations stay, so adding
// it again under the same slug picks up where it was.
func (s *Store) DeleteProject(ctx context.Context, slug string) error {
	_, err := s.db.Exec(ctx, `DELETE FROM projects WHERE slug = $1`, slug)
	return err
}

// ---- first run -------------------------------------------------------------------

// SetupProvider marks the account a setup code signs in as. It lasts until a
// real account takes over.
const SetupProvider = "setup"

const setupLife = 24 * time.Hour

// NewSetupCode replaces any earlier code. Whoever has it can become an admin.
func (s *Store) NewSetupCode(ctx context.Context) (string, error) {
	code := rand.Text()
	_, err := s.db.Exec(ctx, `UPDATE site SET setup_hash = $1, setup_expires = $2`, hash(code), time.Now().Add(setupLife))
	return code, err
}

// UseSetupCode spends the code, records the site's address and returns a session.
func (s *Store) UseSetupCode(ctx context.Context, code, url string) (string, error) {
	t, err := s.db.Exec(ctx, `UPDATE site SET setup_hash = NULL, setup_expires = NULL, url = $2
		WHERE setup_hash = $1 AND setup_expires > now()`, hash(code), url)
	if err != nil {
		return "", err
	}
	if t.RowsAffected() == 0 {
		return "", ErrNotFound
	}
	yes := true
	u, err := s.SignIn(ctx, User{Provider: SetupProvider, Subject: "setup", Login: "setup", Name: "Setup", CommitEmail: "setup@localhost"}, &yes)
	if err != nil {
		return "", err
	}
	return s.NewSession(ctx, u.ID)
}
