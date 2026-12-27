-- Applied in full at every start, so every statement must be repeatable.
CREATE TABLE IF NOT EXISTS users (
    id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    provider     text NOT NULL,
    subject      text NOT NULL,
    login        text NOT NULL,
    name         text NOT NULL,
    avatar       text NOT NULL DEFAULT '',
    commit_email text NOT NULL,
    admin        boolean NOT NULL DEFAULT false,
    blocked      boolean NOT NULL DEFAULT false,
    created_at   timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS sessions (
    token_hash bytea PRIMARY KEY,
    user_id    bigint NOT NULL REFERENCES users ON DELETE CASCADE,
    expires_at timestamptz NOT NULL
);

CREATE TABLE IF NOT EXISTS sources (
    project  text NOT NULL,
    key      text NOT NULL,
    path     text[] NOT NULL,
    value    text NOT NULL,
    position int NOT NULL,
    PRIMARY KEY (project, key)
);

CREATE TABLE IF NOT EXISTS locales (
    project text NOT NULL,
    code    text NOT NULL,
    PRIMARY KEY (project, code)
);

-- value is what translators see; upstream is what the repository last had.
-- They differ while a change waits to be delivered. When the repository changes
-- a message that also changed here, conflict is set and nothing is delivered
-- for it until someone chooses.
CREATE TABLE IF NOT EXISTS translations (
    project    text NOT NULL,
    locale     text NOT NULL,
    key        text NOT NULL,
    path       text[] NOT NULL,
    value      text,
    upstream   text,
    source_at  text,
    conflict   boolean NOT NULL DEFAULT false,
    version    bigint NOT NULL DEFAULT 1,
    updated_by bigint REFERENCES users,
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (project, locale, key)
);
-- Set when a reviewer approved this exact value. Only matters while the value
-- waits to be delivered, in projects that ask for approvals.
ALTER TABLE translations ADD COLUMN IF NOT EXISTS approved_by bigint REFERENCES users;
CREATE INDEX IF NOT EXISTS translations_pending ON translations (project)
    WHERE value IS DISTINCT FROM upstream OR conflict;

-- Who may approve translations. Locale '*' means every language. Admins always may.
CREATE TABLE IF NOT EXISTS reviewers (
    project text NOT NULL,
    locale  text NOT NULL,
    user_id bigint NOT NULL REFERENCES users ON DELETE CASCADE,
    PRIMARY KEY (project, locale, user_id)
);

CREATE TABLE IF NOT EXISTS history (
    id      bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    project text NOT NULL,
    locale  text NOT NULL,
    key     text NOT NULL,
    value   text,
    user_id bigint REFERENCES users, -- null when it came from the repository
    at      timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS history_key ON history (project, locale, key, id DESC);

-- Settings, edited on the site. Secrets are encrypted with a key kept in the data
-- folder, so a copy of the database alone does not reveal them.
CREATE TABLE IF NOT EXISTS site (
    one           boolean PRIMARY KEY DEFAULT true CHECK (one),
    url           text NOT NULL DEFAULT '',
    public_read   boolean NOT NULL DEFAULT true,
    setup_hash    bytea,
    setup_expires timestamptz
);
INSERT INTO site DEFAULT VALUES ON CONFLICT DO NOTHING;

CREATE TABLE IF NOT EXISTS sign_ins (
    id             text PRIMARY KEY,
    name           text NOT NULL,
    issuer         text NOT NULL,
    client_id      text NOT NULL,
    client_secret  bytea NOT NULL,
    groups_claim   text NOT NULL,
    allowed_groups text[] NOT NULL,
    admin_groups   text[] NOT NULL
);

CREATE TABLE IF NOT EXISTS projects (
    slug            text PRIMARY KEY,
    git             text NOT NULL,
    branch          text NOT NULL,
    forge           text NOT NULL,
    api_url         text NOT NULL,
    token           bytea NOT NULL,
    webhook_secret  bytea NOT NULL,
    deliver         text NOT NULL,
    deliver_branch  text NOT NULL,
    deliver_minutes int NOT NULL,
    poll_minutes    int NOT NULL,
    commit_name     text NOT NULL,
    commit_email    text NOT NULL,
    allow_build     boolean NOT NULL,
    approvals       boolean NOT NULL,
    bundled         text NOT NULL
);

-- An account belongs to the issuer that vouched for it, so pointing a sign-in at
-- another one can never hand over the accounts of the first. Accounts from before
-- this was recorded belong to the issuer their sign-in has now.
DO $$ BEGIN
    IF NOT EXISTS (SELECT FROM information_schema.columns
                   WHERE table_schema = current_schema() AND table_name = 'users' AND column_name = 'issuer') THEN
        ALTER TABLE users ADD COLUMN issuer text NOT NULL DEFAULT '';
        UPDATE users u SET issuer = rtrim(i.issuer, '/') FROM sign_ins i WHERE i.id = u.provider;
        ALTER TABLE users DROP CONSTRAINT IF EXISTS users_provider_subject_key;
        CREATE UNIQUE INDEX users_identity ON users (provider, issuer, subject);
    END IF;
END $$;

-- The site's own GitHub App, once an admin has created one.
CREATE TABLE IF NOT EXISTS github_app (
    one            boolean PRIMARY KEY DEFAULT true CHECK (one),
    id             bigint NOT NULL,
    slug           text NOT NULL,
    name           text NOT NULL,
    url            text NOT NULL,
    bot_id         bigint NOT NULL,
    private_key    bytea NOT NULL,
    webhook_secret bytea NOT NULL
);
ALTER TABLE projects ADD COLUMN IF NOT EXISTS app boolean NOT NULL DEFAULT false;
