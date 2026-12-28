# Hosting

HomeTranslate runs as four containers, described in [compose.yaml](../compose.yaml):

| Service | What it does |
|---|---|
| `server` | The site |
| `db` | Postgres, which holds the translations and all settings |
| `builder` | Runs the preview build scripts of the translated repositories, isolated from everything else |
| `cloudflared` | Connects the site to the internet through a Cloudflare Tunnel |

You need Docker with Compose on an amd64 or arm64 machine. Preview builds need the most resources: the builder may use up to 4 CPUs and 6 GB of memory. You can change that in `compose.yaml`.

## With a Cloudflare Tunnel

No port is opened on your machine.

1. In the Cloudflare dashboard, create a tunnel that uses `cloudflared`, and copy its token.
2. Give the tunnel one public hostname, such as `translate.example.com`, with the service `http://server:8080`.
3. Put `compose.yaml` and [.env.example](../.env.example) in a folder, rename the second to `.env` and fill it in:

   ```sh
   POSTGRES_PASSWORD=   # openssl rand -hex 32
   TUNNEL_TOKEN=        # the tunnel's token
   ```

4. Start it and read the setup code:

   ```sh
   docker compose up -d
   docker compose logs server
   ```

5. Continue with [the first visit](#the-first-visit).

## With another reverse proxy

Create `compose.override.yaml` next to `compose.yaml`. It opens a port for the proxy and leaves the tunnel out:

```yaml
services:
  server:
    ports: ["127.0.0.1:8080:8080"]
  cloudflared:
    profiles: [tunnel]
```

The proxy must serve HTTPS and pass on the original `Host` header. The site sends live updates over a connection that stays open, on `/api/events`, so the proxy must not buffer responses.

## The first visit

Open the site **at the address people will use**, because that address becomes the site's own. Enter the setup code. It proves that you run the server, and is valid for 24 hours. While the site has no admin, each restart prints a new one.

The setup code only signs you in temporarily:

1. Add a way to sign in under **Admin**, **Signing in**.
2. Sign in with your own account. It becomes the admin.

You can change the address later under **Admin**, **Site**. The same page decides whether anyone may look without signing in.

## Signing in

The form shows the redirect address to enter at the provider.

**GitHub.** Create an OAuth app in GitHub's developer settings with the redirect address as its *authorization callback URL*: `https://translate.example.com/auth/callback/github`. Anyone with a GitHub account can then translate. This is separate from the [GitHub App](projects.md#github-app) that reads and writes repositories.

**OpenID Connect**, for Authentik, Keycloak, Forgejo and others. Create a confidential client with the redirect address `https://translate.example.com/auth/callback/<short name>`, and enter its issuer, client ID and secret. You can limit who may translate, and who is an admin, by group. Groups are read from the `groups` claim unless you name another one, and are checked at each sign-in.

Without admin groups, admins are chosen under **Admin**, **People**. People can be blocked there as well.

**Locked out?** Create a new setup code:

```sh
docker compose exec server hometranslate -setup-code
```

## Updating

```sh
docker compose pull
docker compose up -d
```

The database is updated when the server starts. Now and then `compose.yaml` itself changes too, so compare yours with the current one when you update. Without further settings you get the newest state of `main`. To stay on one release, set `HOMETRANSLATE_VERSION` in `.env`, for example to `1.2.3`.

With a copy of this repository, `docker compose up -d --build` builds the images from source.

## Backups

Back up two things:

- **The database.** It has the translations and settings.

  ```sh
  docker compose exec -T db pg_dump -U hometranslate hometranslate > hometranslate.sql
  ```

- **`secret.key` from the `data` volume.** It decrypts the access tokens and client secrets in the database. Keep it apart from the database backup.

  ```sh
  docker compose cp server:/data/secret.key secret.key
  ```

Without `secret.key` the translations are still fine, but tokens and client secrets have to be entered again, and a GitHub App has to be disconnected and created again. Everything else, including the clones and previews, is recreated by itself.

## How preview builds are kept apart

A build script comes from the translated repository, so anyone who can push there can run code in the builder. The builder therefore has no secrets, no access to the database and no network shared with the other containers. It only shares one folder with the server, which treats everything in it as untrusted.

Projects are kept apart from each other as well. The builder runs each project's scripts as a separate Linux user without any privileges, which can only see and change that project's own files. Builds run one at a time. After each one, everything it started is stopped and its temporary files are deleted.

The builder starts as root inside its container so that it can switch between these users. `compose.yaml` gives it only the five capabilities this takes. It does not need Docker's socket or a privileged container, both of which would put your server at risk if a script broke out.

What a script can still do is use the internet, which it needs to install packages, reach other machines on your network, and take up disk space and build time. Turn on the live preview only for repositories you trust to that extent. It is off for each project until an admin allows it.

In the browser, previews run in a sandboxed frame that cannot reach the translator's session. They are served by the site itself, so they need no port or address of their own.

## Environment variables

Everything else is set on the site. `compose.yaml` and the images already set what is needed.

| Variable | Default | Meaning |
|---|---|---|
| `DATABASE_URL` | none, required | Postgres address, `postgres://user:password@host:5432/name` |
| `LISTEN` | `:8080` | Address and port to listen on |
| `DATA_DIR` | `data`, in the image `/data` | Clones and `secret.key` |
| `BUILDS_DIR` | `builds`, in the image `/builds` | Folder shared with the builder |
| `PROJECTS_DIR` | `projects`, in the image `/projects` | Included project settings |
| `DEV_LOGIN` | off | `1` allows test accounts, only while the site's address is `localhost`. For [development](development.md) |

`GET /healthz` answers whether the server is healthy.

## Problems

| What you see | What to do |
|---|---|
| "no build worker picked this up" | Check that the `builder` container is running: `docker compose ps` |
| The builder keeps restarting and says it "cannot switch users" | Your `compose.yaml` is older than the images. Get the current one |
| "the build script failed" | Read the log: `docker compose exec builder cat /builds/<project>/build.log` |
| Signing in fails right after returning from the provider | The redirect address at the provider must match the one in the form, and the site must be opened at the address under **Admin**, **Site** |
| Changes in the repository arrive late | The webhook is missing or failing. The site then only checks every 10 minutes |
