<div align="center">
  <img src="web/public/logo.svg" width="96" alt="">
  <h1>HomeTranslate</h1>
  <p>Translate Vue apps inside the app itself.</p>
  <p>
    <a href="https://github.com/sysadminsmedia/hometranslate/actions/workflows/docker.yaml"><img src="https://github.com/sysadminsmedia/hometranslate/actions/workflows/docker.yaml/badge.svg?branch=main" alt="Docker images"></a>
    <a href="LICENSE"><img src="https://img.shields.io/badge/license-AGPL--3.0-blue" alt="License: AGPL-3.0"></a>
  </p>
</div>

![The editor: German texts on the left, Homebox on the right with the selected text highlighted, and the translation field below it](docs/images/in-the-app.png)

HomeTranslate is a self-hosted translation site for Vue projects that use [vue-i18n](https://vue-i18n.intlify.dev/). Translators see each text where it appears in the real interface, and the interface changes as they type. Finished translations go back to your Git repository as a pull request or a push.

It was made for [Homebox](https://github.com/sysadminsmedia/homebox) and works for any Vue project that keeps its texts in JSON files.

## What it does

- **Shows texts in place.** Your compiled Vue components run in the translator's browser, with the text and its component outlined. Click any text on the screen to translate it. The app's backend is not needed.
- **Understands ICU and vue-i18n messages.** Mistakes that would break the app, such as an unknown placeholder or an unclosed brace, cannot be saved.
- **Stays in step with Git.** Webhooks bring in changes from GitHub, Forgejo or Gitea at once. Translators are the authors of their own commits.
- **Works with your accounts.** Sign in with GitHub or any OpenID Connect provider, such as Authentik, Keycloak or Forgejo.
- **Has optional approvals.** Hold translations back until a reviewer for that language approves them.
- **Hosts many projects.** Projects, sign-in and access are all managed on the site.
- **Makes README images.** Badges and a chart show how far each language is.

There is also a plain list for working through many texts quickly:

![The list view, with one text open for editing](docs/images/list.png)

## Try it

You need Docker with Compose. Download [compose.yaml](compose.yaml) into an empty folder, then create `compose.override.yaml` next to it. It opens the site on your own machine and leaves out the Cloudflare Tunnel:

```yaml
services:
  server:
    ports: ["127.0.0.1:8080:8080"]
  cloudflared:
    profiles: [tunnel]
```

Then start it:

```sh
echo "POSTGRES_PASSWORD=$(openssl rand -hex 32)" > .env
docker compose up -d
docker compose logs server   # shows the setup code
```

Open <http://localhost:8080> and enter the setup code. To run it for others, follow the [hosting guide](docs/hosting.md).

## Add your project

Put a file named `.hometranslate/project.yaml` in your repository:

```yaml
name: My app
files: src/locales/{locale}.json
source: en
syntax: vue-i18n   # or icu
code: [src]
```

Then choose **Admin**, **Projects**, **Add project** on the site and enter the repository's address. That is enough to start translating. The [live preview](docs/preview.md) needs a small build script as well.

## Documentation

| Guide | For |
|---|---|
| [Translating](docs/translating.md) | Translators and reviewers |
| [Hosting](docs/hosting.md) | Running the site: Docker, Cloudflare Tunnel, sign-in, backups |
| [Projects](docs/projects.md) | Admins: repository access, the GitHub App, delivery, approvals, badges |
| [Repository settings](docs/repository.md) | Developers: every setting in `project.yaml` |
| [Live preview](docs/preview.md) | Developers: showing texts in your app |
| [Development](docs/development.md) | Working on HomeTranslate itself |

## Translations

Help translate HomeTranslate into your language at [translate.homebox.software](https://translate.homebox.software/hometranslate).

[![Translation status](https://translate.homebox.software/badge/hometranslate/languages.svg)](https://translate.homebox.software/hometranslate)

## Community

Contributions are welcome. Please read [CONTRIBUTING.md](CONTRIBUTING.md) and the [Code of Conduct](CODE_OF_CONDUCT.md) first. Report vulnerabilities as described in [SECURITY.md](SECURITY.md).

## License

[GNU Affero General Public License v3.0](LICENSE)
