# Contributing

## We Develop with GitHub

We use GitHub to host code, to track issues and feature requests, as well as accept pull requests.

## Branch Flow

We use the `main` branch as the development branch. All PRs should be made to the `main` branch from a feature branch. To create a pull request, you can use the following steps:

1. Fork the repository and create a new branch from `main`.
2. If you've added code that should be tested, add tests.
3. If you've changed a setting, `project.yaml`, the preview bridge or anything else people rely on, update the guides in `docs`.
4. Ensure that the checks below pass.
5. Issue your pull request

## AI-Assisted Contributions

**We do not accept AI-only pull requests.** A pull request where an AI tool or agent produced the
change and a human just submitted it — or where an agent opened it on its own — will be closed
without review. Every contribution needs a human author who did the work, understands it, and stands
behind it.

You may use AI assistants as a tool while you do that work, but you are accountable for everything
you submit, however it was produced. Before opening a pull request or issue:

- **Understand every change.** You should be able to explain why each line is there and answer
  review questions about it yourself. "The AI wrote it" is not an answer.
- **Run it.** Build the project, run the checks below, and exercise the change in the
  running app. Do not submit code you have not executed.
- **Check it against `main`.** Confirm the bug still exists and the code you are changing is current.
  Do not submit fixes for problems that were already resolved.
- **Keep it focused.** Submit the change you set out to make, not unrelated refactors, reformatting,
  or rewritten comments the tool added along the way.
- **Write your own description.** Pull request and issue text should describe what you changed and
  how you tested it, in your own words.

Contributions that read as unreviewed tool output — invented APIs, file paths, or function names,
code that does not build or was never run, fixes for issues that do not exist, or large generated
diffs with no explanation — will be closed without review. Repeated submissions of that kind will be
treated as spam.

## How To Get Started

You need Go 1.26, Node.js 24, pnpm 10, Git and Docker. [docs/development.md](docs/development.md) explains how to run HomeTranslate on your own machine and where things are in the code.

### Checks

GitHub Actions runs these for every pull request. Run them yourself first:

```sh
go vet ./...
HT_TEST_DATABASE=postgres://ht:ht@127.0.0.1:5432/ht go test ./...
(cd web && pnpm build)
scripts/test-builder.sh   # if you changed the build worker
```

The tests need a Postgres database for `HT_TEST_DATABASE`. Without it they pass, but skip everything that touches the database.

### Things To Know

- **Keep it fast.** HomeTranslate exists because other tools felt slow. Think about a project with thousands of texts and dozens of languages.
- **Settings belong on the site.** Admins change them there and they are stored in Postgres. Please don't add configuration files or environment variables for them.
- **It is for any Vue project.** Anything specific to one app belongs in that app's `.hometranslate` folder or in `projects`, not in the server, `web` or `bridge`.
- **Treat repositories and translations as untrusted.** Build scripts only ever run in the builder container. Changes to `internal/message`, the build worker in `internal/sync`, signing in or previews need tests for misuse as well.
- **Every text can be translated.** Add new ones to `web/src/locales/en.json` as ICU messages, including sentences the server shows to people. A test finds the ones you missed.
- **Show new screens.** Add them to `.hometranslate/scenes.json`, so translators can see them.

## Translations

HomeTranslate's own texts are in `web/src/locales`, with one file for each language. To add a language, copy `en.json`, name it after the language's code, such as `de.json`, and translate the texts. You can leave out texts you have not translated; they appear in English.

Settings and previews for other apps are welcome in their own repositories, as described in [docs/repository.md](docs/repository.md) and [docs/preview.md](docs/preview.md).

## Security

Do not open a public issue or pull request for a serious vulnerability. [SECURITY.md](SECURITY.md) explains how to report it.

## Publishing Release

Create a new tag in GitHub with the version number vX.X.X. GitHub Actions then runs the tests and publishes the images `ghcr.io/sysadminsmedia/hometranslate` and `ghcr.io/sysadminsmedia/hometranslate-builder` for that version.
