// Package store holds translations in Postgres.
package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed schema.sql
var schema string

var (
	ErrNotFound = errors.New("not found")
	ErrStale    = errors.New("someone else changed this translation")
)

type Store struct{ db *pgxpool.Pool }

func Open(ctx context.Context, url string) (*Store, error) {
	db, err := pgxpool.New(ctx, url)
	if err != nil {
		return nil, err
	}
	err = pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		// One instance at a time, in case two start together.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(7230911)`); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, schema)
		return err
	})
	if err != nil {
		db.Close()
		return nil, err
	}
	return &Store{db}, nil
}

func (s *Store) Close() { s.db.Close() }

func (s *Store) Ping(ctx context.Context) error { return s.db.Ping(ctx) }

// ---- users ----------------------------------------------------------------

type User struct {
	Issuer      string    `json:"-"` // who vouches for the account; "" for GitHub
	ID          int64     `json:"id"`
	Provider    string    `json:"provider"`
	Subject     string    `json:"-"`
	Login       string    `json:"login"`
	Name        string    `json:"name"`
	Avatar      string    `json:"avatar"`
	CommitEmail string    `json:"-"`
	Admin       bool      `json:"admin"`
	Blocked     bool      `json:"blocked"`
	CreatedAt   time.Time `json:"createdAt"`
}

const userCols = `u.id, u.provider, u.subject, u.login, u.name, u.avatar, u.commit_email, u.admin, u.blocked, u.created_at`

func scanUser(r pgx.Row) (*User, error) {
	var u User
	err := r.Scan(&u.ID, &u.Provider, &u.Subject, &u.Login, &u.Name, &u.Avatar, &u.CommitEmail, &u.Admin, &u.Blocked, &u.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	return &u, err
}

// SignIn creates or refreshes a user. setAdmin is nil when the identity provider
// has no say, which leaves an admin's own choice in place.
func (s *Store) SignIn(ctx context.Context, u User, setAdmin *bool) (*User, error) {
	return scanUser(s.db.QueryRow(ctx, `
		INSERT INTO users AS u (provider, subject, login, name, avatar, commit_email, admin, issuer)
		VALUES ($1, $2, $3, $4, $5, $6, coalesce($7, false), $8)
		ON CONFLICT (provider, issuer, subject) DO UPDATE SET
			login = excluded.login, name = excluded.name, avatar = excluded.avatar,
			commit_email = excluded.commit_email, admin = coalesce($7, u.admin)
		RETURNING `+userCols, u.Provider, u.Subject, u.Login, u.Name, u.Avatar, u.CommitEmail, setAdmin, u.Issuer))
}

func (s *Store) Users(ctx context.Context) ([]User, error) {
	rows, err := s.db.Query(ctx, `SELECT `+userCols+` FROM users u WHERE u.provider <> $1 ORDER BY u.created_at DESC`, SetupProvider)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (User, error) {
		u, err := scanUser(r)
		if err != nil {
			return User{}, err
		}
		return *u, nil
	})
}

func (s *Store) UpdateUser(ctx context.Context, id int64, admin, blocked bool) error {
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		t, err := tx.Exec(ctx, `UPDATE users SET admin = $2, blocked = $3 WHERE id = $1`, id, admin, blocked)
		if err == nil && t.RowsAffected() == 0 {
			err = ErrNotFound
		}
		if err == nil && blocked {
			_, err = tx.Exec(ctx, `DELETE FROM sessions WHERE user_id = $1`, id)
		}
		return err
	})
}

func hash(token string) []byte {
	h := sha256.Sum256([]byte(token))
	return h[:]
}

const SessionLife = 30 * 24 * time.Hour

func (s *Store) NewSession(ctx context.Context, userID int64) (string, error) {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	token := base64.RawURLEncoding.EncodeToString(b)
	_, err := s.db.Exec(ctx, `
		WITH old AS (DELETE FROM sessions WHERE expires_at < now())
		INSERT INTO sessions VALUES ($1, $2, $3)`, hash(token), userID, time.Now().Add(SessionLife))
	return token, err
}

func (s *Store) SessionUser(ctx context.Context, token string) (*User, error) {
	return scanUser(s.db.QueryRow(ctx, `SELECT `+userCols+` FROM sessions s JOIN users u ON u.id = s.user_id
		WHERE s.token_hash = $1 AND s.expires_at > now() AND NOT u.blocked`, hash(token)))
}

// EndSetup signs out everyone who came in with a setup code.
func (s *Store) EndSetup(ctx context.Context) error {
	_, err := s.db.Exec(ctx, `DELETE FROM sessions USING users u WHERE u.id = user_id AND u.provider = $1`, SetupProvider)
	return err
}

func (s *Store) EndSession(ctx context.Context, token string) error {
	_, err := s.db.Exec(ctx, `DELETE FROM sessions WHERE token_hash = $1`, hash(token))
	return err
}

// ---- translations -----------------------------------------------------------

// String is one message in one language, with everything the editor needs.
type String struct {
	Key      string     `json:"key"`
	Source   string     `json:"source"`
	Value    *string    `json:"value"`
	Upstream *string    `json:"upstream,omitempty"` // only when it differs from Value
	SourceAt *string    `json:"sourceAt,omitempty"` // only when the source changed since
	Conflict bool       `json:"conflict,omitempty"`
	Version  int64      `json:"version"`
	By       *string    `json:"by,omitempty"`
	At       *time.Time `json:"at,omitempty"`
	// Pending means it differs from the repository, and is not a conflict.
	Pending    bool    `json:"pending,omitempty"`
	ApprovedBy *string `json:"approvedBy,omitempty"`
}

const stringQuery = `
	SELECT src.key, src.value, t.value,
	       CASE WHEN t.value IS DISTINCT FROM t.upstream THEN t.upstream END,
	       CASE WHEN t.value IS NOT NULL AND t.source_at IS DISTINCT FROM src.value THEN t.source_at END,
	       coalesce(t.conflict, false), coalesce(t.version, 0), u.name, t.updated_at,
	       coalesce(t.value IS DISTINCT FROM t.upstream AND NOT t.conflict, false), a.name
	FROM sources src
	LEFT JOIN translations t ON t.project = src.project AND t.key = src.key AND t.locale = $2
	LEFT JOIN users u ON u.id = t.updated_by
	LEFT JOIN users a ON a.id = t.approved_by
	WHERE src.project = $1`

func scanString(r pgx.CollectableRow) (x String, err error) {
	err = r.Scan(&x.Key, &x.Source, &x.Value, &x.Upstream, &x.SourceAt, &x.Conflict, &x.Version, &x.By, &x.At, &x.Pending, &x.ApprovedBy)
	return x, err
}

func (s *Store) Strings(ctx context.Context, project, locale string) ([]String, error) {
	rows, err := s.db.Query(ctx, stringQuery+` ORDER BY src.position`, project, locale)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanString)
}

func (s *Store) String(ctx context.Context, project, locale, key string) (String, error) {
	rows, err := s.db.Query(ctx, stringQuery+` AND src.key = $3`, project, locale, key)
	if err != nil {
		return String{}, err
	}
	x, err := pgx.CollectExactlyOneRow(rows, scanString)
	if errors.Is(err, pgx.ErrNoRows) {
		err = ErrNotFound
	}
	return x, err
}

// Save stores a translation (nil clears it) if it is still at the version the
// translator was looking at, and settles any conflict. Saving the same text again,
// to confirm or approve it, leaves the credit with whoever wrote it. Different
// text needs approving anew.
func (s *Store) Save(ctx context.Context, project, locale, key string, value *string, version, userID int64, approve bool) (String, error) {
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var was *string
		var exists bool
		err := tx.QueryRow(ctx, `SELECT value FROM translations
			WHERE project = $1 AND locale = $2 AND key = $3 AND version = $4 FOR UPDATE`,
			project, locale, key, version).Scan(&was)
		if err == nil {
			exists = true
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return err
		} else if version != 0 {
			return ErrStale
		}
		var t interface{ RowsAffected() int64 }
		if exists {
			t, err = tx.Exec(ctx, `UPDATE translations t SET value = $4, conflict = false, version = version + 1, source_at = src.value,
				updated_by  = CASE WHEN t.value IS NOT DISTINCT FROM $4 THEN t.updated_by ELSE $5 END,
				updated_at  = CASE WHEN t.value IS NOT DISTINCT FROM $4 THEN t.updated_at ELSE now() END,
				approved_by = CASE WHEN $6 THEN $5 WHEN t.value IS NOT DISTINCT FROM $4 THEN t.approved_by END
				FROM sources src WHERE src.project = t.project AND src.key = t.key
				AND t.project = $1 AND t.locale = $2 AND t.key = $3`, project, locale, key, value, userID, approve)
		} else {
			t, err = tx.Exec(ctx, `INSERT INTO translations (project, locale, key, path, value, source_at, updated_by, approved_by)
				SELECT project, $2, key, path, $4, value, $5, CASE WHEN $6 THEN $5::bigint END FROM sources WHERE project = $1 AND key = $3
				ON CONFLICT DO NOTHING`, project, locale, key, value, userID, approve)
		}
		if err != nil {
			return err
		}
		if t.RowsAffected() == 0 {
			return ErrStale
		}
		if exists && equal(was, value) {
			return nil
		}
		_, err = tx.Exec(ctx, `INSERT INTO history (project, locale, key, value, user_id) VALUES ($1, $2, $3, $4, $5)`,
			project, locale, key, value, userID)
		return err
	})
	if err != nil {
		return String{}, err
	}
	return s.String(ctx, project, locale, key)
}

func equal(a, b *string) bool { return a == b || a != nil && b != nil && *a == *b }

type Change struct {
	Value *string   `json:"value"`
	By    *string   `json:"by"`
	At    time.Time `json:"at"`
}

func (s *Store) History(ctx context.Context, project, locale, key string) ([]Change, error) {
	rows, err := s.db.Query(ctx, `SELECT h.value, u.name, h.at FROM history h LEFT JOIN users u ON u.id = h.user_id
		WHERE h.project = $1 AND h.locale = $2 AND h.key = $3 ORDER BY h.id DESC LIMIT 50`, project, locale, key)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Change])
}

// Locale is a language's progress.
type Locale struct {
	Code       string `json:"code"`
	Translated int    `json:"translated"`
	Outdated   int    `json:"outdated"`
	Conflicts  int    `json:"conflicts"`
	Pending    int    `json:"pending"`
	Unapproved int    `json:"unapproved"` // of those pending
}

func (s *Store) Locales(ctx context.Context, project string) ([]Locale, error) {
	rows, err := s.db.Query(ctx, `
		SELECT l.code, count(src.key) FILTER (WHERE t.value IS NOT NULL),
		       count(src.key) FILTER (WHERE t.value IS NOT NULL AND t.source_at IS DISTINCT FROM src.value),
		       count(src.key) FILTER (WHERE t.conflict),
		       count(src.key) FILTER (WHERE t.value IS DISTINCT FROM t.upstream AND NOT t.conflict),
		       count(src.key) FILTER (WHERE t.value IS DISTINCT FROM t.upstream AND NOT t.conflict AND t.approved_by IS NULL)
		FROM locales l
		LEFT JOIN translations t ON t.project = l.project AND t.locale = l.code
		LEFT JOIN sources src ON src.project = t.project AND src.key = t.key
		WHERE l.project = $1 GROUP BY l.code ORDER BY l.code`, project)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Locale])
}

func (s *Store) SourceCount(ctx context.Context, project string) (n int, err error) {
	err = s.db.QueryRow(ctx, `SELECT count(*) FROM sources WHERE project = $1`, project).Scan(&n)
	return n, err
}

func (s *Store) AddLocale(ctx context.Context, project, code string) error {
	_, err := s.db.Exec(ctx, `INSERT INTO locales VALUES ($1, $2) ON CONFLICT DO NOTHING`, project, code)
	return err
}

// ---- reviewers --------------------------------------------------------------

// AllLocales in place of a locale means every language.
const AllLocales = "*"

type Reviewer struct {
	UserID int64  `json:"userId"`
	Name   string `json:"name"`
	Login  string `json:"login"`
	Locale string `json:"locale"`
}

func (s *Store) Reviewers(ctx context.Context, project string) ([]Reviewer, error) {
	rows, err := s.db.Query(ctx, `SELECT u.id, u.name, u.login, r.locale FROM reviewers r JOIN users u ON u.id = r.user_id
		WHERE r.project = $1 ORDER BY r.locale, u.name`, project)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Reviewer])
}

func (s *Store) SetReviewer(ctx context.Context, project, locale string, userID int64, on bool) error {
	if !on {
		_, err := s.db.Exec(ctx, `DELETE FROM reviewers WHERE project = $1 AND locale = $2 AND user_id = $3`, project, locale, userID)
		return err
	}
	var found bool
	err := s.db.QueryRow(ctx, `WITH u AS (SELECT id FROM users WHERE id = $3),
		added AS (INSERT INTO reviewers SELECT $1, $2, id FROM u ON CONFLICT DO NOTHING)
		SELECT EXISTS (SELECT 1 FROM u)`, project, locale, userID).Scan(&found)
	if err == nil && !found {
		err = ErrNotFound
	}
	return err
}

// Reviews lists the languages someone may approve in a project.
func (s *Store) Reviews(ctx context.Context, project string, u *User) ([]string, error) {
	if u == nil {
		return []string{}, nil
	}
	if u.Admin {
		return []string{AllLocales}, nil
	}
	rows, err := s.db.Query(ctx, `SELECT locale FROM reviewers WHERE project = $1 AND user_id = $2`, project, u.ID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// Pair is a source text and its translation, for checking a whole project.
type Pair struct{ Locale, Source, Value string }

func (s *Store) Pairs(ctx context.Context, project string) ([]Pair, error) {
	rows, err := s.db.Query(ctx, `SELECT t.locale, src.value, t.value FROM translations t
		JOIN sources src USING (project, key) WHERE project = $1 AND t.value IS NOT NULL`, project)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Pair])
}

// ---- exchanging with the repository --------------------------------------------

// Message is one message as found in a file.
type Message struct {
	Key, Value string
	Path       []string
}

// Import merges the repository's state into the database, message by message:
//   - unchanged upstream: ours stands
//   - changed upstream only: theirs is taken
//   - changed on both sides, differently: marked as a conflict
//
// It returns the locales whose strings changed; nil means only that nothing did.
func (s *Store) Import(ctx context.Context, project string, source []Message, locales map[string][]Message) (map[string]bool, error) {
	changed := map[string]bool{}
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		// Saves wait for the moment this takes, so none can slip between the
		// comparison and the write.
		if _, err := tx.Exec(ctx, `LOCK TABLE translations IN SHARE ROW EXCLUSIVE MODE`); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `CREATE TEMP TABLE incoming (locale text, key text, path text[], value text, position int) ON COMMIT DROP`); err != nil {
			return err
		}
		var rows [][]any
		for i, m := range source {
			rows = append(rows, []any{nil, m.Key, m.Path, m.Value, i})
		}
		codes := make([]string, 0, len(locales))
		for code, ms := range locales {
			codes = append(codes, code)
			for i, m := range ms {
				rows = append(rows, []any{code, m.Key, m.Path, m.Value, i})
			}
		}
		if _, err := tx.CopyFrom(ctx, pgx.Identifier{"incoming"}, []string{"locale", "key", "path", "value", "position"}, pgx.CopyFromRows(rows)); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `ANALYZE incoming`); err != nil {
			return err
		}

		t, err := tx.Exec(ctx, `DELETE FROM sources s WHERE project = $1
			AND NOT EXISTS (SELECT 1 FROM incoming i WHERE i.locale IS NULL AND i.key = s.key)`, project)
		if err != nil {
			return err
		}
		gone := t.RowsAffected()
		t, err = tx.Exec(ctx, `INSERT INTO sources AS s (project, key, path, value, position)
			SELECT $1, key, path, value, position FROM incoming WHERE locale IS NULL
			ON CONFLICT (project, key) DO UPDATE SET path = excluded.path, value = excluded.value, position = excluded.position
			WHERE (s.path, s.value, s.position) IS DISTINCT FROM (excluded.path, excluded.value, excluded.position)`, project)
		if err != nil {
			return err
		}
		if gone+t.RowsAffected() > 0 {
			changed[""] = true // every language shows the source text
		}
		if _, err := tx.Exec(ctx, `INSERT INTO locales SELECT $1, unnest($2::text[]) ON CONFLICT DO NOTHING`, project, codes); err != nil {
			return err
		}

		// A language whose file disappeared counts as having no messages upstream.
		rs, err := tx.Query(ctx, `
			WITH merged AS (
				SELECT coalesce(i.locale, t.locale) AS locale, coalesce(i.key, t.key) AS key, coalesce(i.path, t.path) AS path,
				       i.value AS theirs, t.value AS ours, t.key IS NULL AS is_new,
				       t.value IS NOT DISTINCT FROM t.upstream AS untouched
				FROM (SELECT * FROM incoming WHERE locale IS NOT NULL) i
				FULL JOIN (SELECT * FROM translations WHERE project = $1) t ON t.locale = i.locale AND t.key = i.key
				WHERE t.key IS NULL OR i.value IS DISTINCT FROM t.upstream
			), written AS (
				INSERT INTO translations AS t (project, locale, key, path, value, upstream, source_at, conflict)
				SELECT $1, m.locale, m.key, m.path,
				       CASE WHEN is_new OR untouched THEN theirs ELSE ours END, theirs, src.value,
				       NOT (is_new OR untouched OR ours IS NOT DISTINCT FROM theirs)
				FROM merged m LEFT JOIN sources src ON src.project = $1 AND src.key = m.key
				ON CONFLICT (project, locale, key) DO UPDATE SET
					path = excluded.path, value = excluded.value, upstream = excluded.upstream, conflict = excluded.conflict,
					version = t.version + 1, approved_by = NULL,
					source_at  = CASE WHEN t.value IS DISTINCT FROM excluded.value THEN excluded.source_at ELSE t.source_at END,
					updated_by = CASE WHEN t.value IS DISTINCT FROM excluded.value THEN NULL ELSE t.updated_by END,
					updated_at = CASE WHEN t.value IS DISTINCT FROM excluded.value THEN now() ELSE t.updated_at END
				RETURNING locale
			), logged AS (
				INSERT INTO history (project, locale, key, value)
				SELECT $1, locale, key, theirs FROM merged
				WHERE NOT is_new AND untouched AND ours IS DISTINCT FROM theirs
			)
			SELECT DISTINCT locale FROM written`, project)
		if err != nil {
			return err
		}
		touched, err := pgx.CollectRows(rs, pgx.RowTo[string])
		for _, l := range touched {
			changed[l] = true
		}
		if err == nil && len(changed) > 0 {
			// Without fresh statistics, queries right after a large import are slow.
			_, err = tx.Exec(ctx, `ANALYZE sources, locales, translations`)
		}
		return err
	})
	return changed, err
}

// Pending is a change waiting to go to the repository. A nil Value removes the
// message.
type Pending struct {
	Locale      string
	Path        []string
	Value       *string
	Author      string
	CommitEmail string
}

func (s *Store) Pending(ctx context.Context, project string, approvedOnly bool) ([]Pending, error) {
	rows, err := s.db.Query(ctx, `
		SELECT t.locale, t.path, t.value, coalesce(u.name, ''), coalesce(u.commit_email, '')
		FROM translations t LEFT JOIN users u ON u.id = t.updated_by
		WHERE t.project = $1 AND t.value IS DISTINCT FROM t.upstream AND NOT t.conflict
		  AND (t.approved_by IS NOT NULL OR NOT $2)
		ORDER BY u.id, t.locale, t.key`, project, approvedOnly)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Pending])
}
