# Development

You need Go 1.26, Node.js 24, pnpm 10, Git and Docker.

## Running it

Start a database:

```sh
docker run -d --name ht-postgres -p 127.0.0.1:5432:5432 \
  -e POSTGRES_USER=ht -e POSTGRES_PASSWORD=ht postgres:17-alpine
```

Start the server:

```sh
DATABASE_URL=postgres://ht:ht@127.0.0.1:5432/ht DEV_LOGIN=1 go run .
```

In another terminal, start the web interface:

```sh
cd web
pnpm install
pnpm dev
```

Open <http://localhost:5173>, enter the setup code from the server's log, then visit <http://localhost:5173/auth/dev?name=admin>. That signs you in as a test account named `admin`, which is an admin. Any other name is an ordinary translator.

`go run .` serves the interface from the last `pnpm build`. The one from `pnpm dev` is always current.

On localhost a project's repository can also be a folder on your machine, given as an absolute path.

### Live previews

Previews are built by a separate worker. Run it in its container, because it executes scripts from the repositories:

```sh
docker build --target builder -t ht-builder .
mkdir -p builds
docker run --rm --user "$(id -u):$(id -g)" -v "$PWD/builds:/builds" ht-builder
```

Started like this, under your own account, it does not keep projects apart from each other. That needs root in the container, as in `compose.yaml`.

## Tests

```sh
go vet ./...
HT_TEST_DATABASE=postgres://ht:ht@127.0.0.1:5432/ht go test ./...
cd web && pnpm build
```

`scripts/test-builder.sh` checks in a container that the build scripts of different projects cannot touch each other.

Without `HT_TEST_DATABASE`, the tests that need Postgres are skipped. `pnpm build` also checks the types. GitHub Actions runs all of this for every pull request.

## Where things are

| Folder | Contents |
|---|---|
| `internal/server` | HTTP, signing in, settings, the GitHub App, badges |
| `internal/store` | Postgres: translations, accounts and settings. `schema.sql` runs at every start |
| `internal/sync` | Reading repositories, sending translations, preview builds |
| `internal/gitrepo`, `internal/forge` | Git, and the GitHub and Forgejo APIs |
| `internal/message` | Checking ICU and vue-i18n messages |
| `internal/localefile` | Editing JSON files without disturbing their formatting |
| `internal/config` | Settings and `project.yaml` |
| `web` | The interface, in Vue |
| `bridge` | What runs inside a previewed app |
| `preview` | Records which texts each preview screen shows |
| `projects` | Included settings, currently for Homebox |
| `.hometranslate` | HomeTranslate's own translation settings and preview |

## Texts

HomeTranslate is translated with itself. Every text is an ICU message in `web/src/locales/en.json`.

- In Vue, use `t("group.key", { name })`, or `<Rich>` for texts with markup.
- Sentences the server sends to people are written in English in Go and repeated word for word in the `server` group.

The languages people can choose from are in `web/src/languages.json`. `node scripts/languages.mjs` updates it from the official lists.

A test reports missing and unused texts. When you add a screen, add it to `.hometranslate/scenes.json` too.

## Releases

Push a tag such as `v1.2.3`. GitHub Actions publishes the images as `1.2.3`, `1.2`, `1` and `latest`; for `v0.x` versions there is no `0`.
