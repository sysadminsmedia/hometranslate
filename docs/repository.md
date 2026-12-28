# Repository settings

HomeTranslate looks for `.hometranslate/project.yaml` on the project's branch:

```yaml
name: My app
files: src/locales/{locale}.json
source: en
syntax: vue-i18n
code: [src]
preview:
  build: build.sh
  watch: [src, index.html, package.json, pnpm-lock.yaml]
```

Paths start at the top of the repository, except `preview.build`. An unknown setting is reported as an error, so typing mistakes do not go unnoticed.

| Setting | Default | Meaning |
|---|---|---|
| `name` | the short name on the site | What translators see |
| `files` | required | Where the texts are. Must end in `.json` and contain `{locale}` once |
| `source` | `en` | The main language. Its texts come from the code and cannot be edited on the site |
| `syntax` | `vue-i18n` | `vue-i18n` or `icu` |
| `code` | whole repository | Folders to search for keys, to show translators where a text is used |
| `preview.build` | none | Script inside `.hometranslate` that builds the [live preview](preview.md) |
| `preview.watch` | none | Files and folders that need a new preview when they change |
| `preview.url` | none | An existing deployment to use [instead of a build](preview.md#using-an-existing-deployment) |

## Message files

Each language is one JSON file. Keys can be nested or flat:

```json
{
  "home": {
    "title": "Welcome home"
  }
}
```

An empty text counts as missing. Files that are not valid JSON are reported and stop the import, so nothing is lost.

Language codes are taken from the file names. Codes such as `de`, `pt-BR`, `zh_Hant` and `en@pirate` all work.

Not supported: several files per language, formats other than JSON, and `<i18n>` blocks in components.

## Syntax

- **`vue-i18n`** is vue-i18n's own format: `{name}`, plurals with `|`, and links with `@:`.
- **`icu`** is [ICU MessageFormat](https://unicode-org.github.io/icu/userguide/format_parse/messages/): `{count, plural, one {# item} other {# items}}`. Choose it if your app gives vue-i18n a message compiler for ICU, for example one based on `intl-messageformat`.

The setting decides how translations are checked, so it must match what your app uses.
