# Live preview

The preview shows translators your real Vue components. A script in your repository compiles the app to static files once, and the translator's browser runs them. There is no server behind it: the app gets example data, and nothing a translator clicks has an effect.

Without a preview, everything else still works.

## Setting it up

This example is for an app made with Vite, vue-router and pnpm, which exports its `i18n` from `src/i18n.ts` and its `router` from `src/router.ts`. Put these files in `.hometranslate` and adjust them to your app.

### `project.yaml`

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

### `build.sh`

Must be executable: `chmod +x .hometranslate/build.sh`.

```bash
#!/usr/bin/env bash
set -euo pipefail

# Copy the sources to the scratch folder. node_modules stays there between builds.
mkdir -p "$HT_WORK"
find "$HT_WORK" -mindepth 1 -maxdepth 1 ! -name node_modules -exec rm -rf {} +
tar -C "$HT_SRC" --exclude=./node_modules --exclude=./dist --exclude=./.git -cf - . | tar -C "$HT_WORK" -xf -
cd "$HT_WORK"

# Start the app from preview.ts instead of main.ts.
cp .hometranslate/preview.ts src/ht-preview.ts
cp .hometranslate/mock.ts src/ht-mock.ts
cp "$HT_TOOLS/bridge/bridge.js" src/ht-bridge.js
cp "$HT_TOOLS/bridge/bridge.d.ts" src/ht-bridge.d.ts
sed -i 's|/src/main.ts|/src/ht-preview.ts|' index.html

pnpm install --frozen-lockfile --prefer-offline
rm -rf "$HT_OUT.next"
pnpm exec vite build --base ./ --outDir "$HT_OUT.next" --emptyOutDir

# frame.js must run before the app. index.mjs finds out which screen shows which text.
mkdir -p "$HT_OUT.next/__ht"
cp "$HT_TOOLS/bridge/frame.js" "$HT_OUT.next/__ht/frame.js"
sed -i 's|<head>|<head><script src="__ht/frame.js"></script>|' "$HT_OUT.next/index.html"
node "$HT_TOOLS/preview/index.mjs" "$HT_OUT.next" .hometranslate/scenes.json

# Replace the old preview only now that everything worked.
rm -rf "$HT_OUT"
mv "$HT_OUT.next" "$HT_OUT"
```

### `preview.ts`

Starts your app and connects it to HomeTranslate.

```ts
import "./ht-mock"; // first, so it is ready before the app asks for anything
import "./main";
import { connectPreview } from "./ht-bridge";
import { i18n } from "./i18n";
import { router } from "./router";

connectPreview({ i18n, router });
```

### `mock.ts`

```ts
// Example answers for the app's API calls: the preview has no backend.
const answers: Record<string, unknown> = {
  "/api/user": { name: "Alex" },
};

window.fetch = async input => {
  const url = new URL(input instanceof Request ? input.url : String(input), "http://preview");
  const found = url.pathname in answers;
  return Response.json(found ? answers[url.pathname] : { error: "Not in the preview" }, { status: found ? 200 : 404 });
};
```

### `scenes.json`

The screens translators can choose from.

```json
[
  { "id": "home", "title": "Home", "path": "/" },
  { "id": "about", "title": "About", "path": "/about" },
  { "id": "about-details", "title": "About, with details", "path": "/about", "steps": [{ "click": "#more" }] }
]
```

Push this, then turn on **Show texts in the app's real interface** in the project's settings. The project's overview shows when the preview is ready, or what went wrong.

## Real examples

- [HomeTranslate itself](../.hometranslate): Vite, with ICU messages
- [Homebox](../projects/homebox): Nuxt, with recorded API answers and dialogs

## The build script

It runs in the builder container, which has Bash, Git, Node.js 24, pnpm and Chromium. It has internet access, but no secrets, and it runs as an ordinary user that only your project uses. It must finish within 20 minutes.

| Variable | Meaning |
|---|---|
| `HT_SRC` | A copy of your repository, for this build only |
| `HT_OUT` | Where the finished preview goes, with an `index.html` |
| `HT_WORK` | A scratch folder that stays between builds, as does the home folder |
| `HT_TOOLS` | HomeTranslate's own files, see below |

| File | Purpose |
|---|---|
| `$HT_TOOLS/bridge/bridge.js` | `connectPreview`, which links your app to the editor |
| `$HT_TOOLS/bridge/frame.js` | Lets the app run in a sandbox. Copy it to `__ht/frame.js` in the output and load it before anything else |
| `$HT_TOOLS/preview/index.mjs` | Opens every screen once and records which texts it shows |

The preview is served from a longer path, not from `/`, so the app must load its files from relative addresses. In Vite, `--base ./` does that.

A new preview is built when something in `.hometranslate` or `preview.watch` changes. Changed translations never need one.

## `connectPreview`

| Option | Meaning |
|---|---|
| `i18n` | What `createI18n` returned, or its `.global` |
| `router` | Your vue-router instance, used to open screens |
| `actions` | Functions a screen can call, such as opening a dialog |
| `reset` | Runs before each screen, for example to close dialogs |
| `parentOrigin` | The site's address. Only needed with `preview.url` |

HomeTranslate and Homebox both use it with vue-i18n 11.

## Screens

| Field | Meaning |
|---|---|
| `id` | A unique name |
| `title`, `group` | How it appears in the menu |
| `path` | The route to open |
| `steps` | What to do after opening it |
| `session` | Any name for a different state, such as `signed-out`. The app reads it with `currentSession()` from the bridge, for example to choose its example data |
| `match` | A pattern for keys that appear on no other screen, such as error messages. `{key}` in the steps becomes the key |

Each step does one of these:

```json
{ "click": "#open-menu" }
{ "type": ["input[name=email]", "someone@example.com"] }
{ "call": ["openDialog", "create-item"] }
{ "wait": 500 }
```

`call` runs a function from `actions`. Without a `scenes.json`, every route without parameters becomes a screen.

## Using an existing deployment

If you already have a deployment for demos, you can use it in place of a build:

```yaml
preview:
  url: https://demo.example.com
```

Include `bridge.js` in that deployment and call `connectPreview` with `parentOrigin: "https://translate.example.com"`. The site must be allowed to show it in a frame. Its screens are the routes without parameters.

## If something is missing

- **A text is "not on a screen that can be shown here".** Add a screen that shows it, with steps if it needs a click.
- **The build fails.** The full log is in the builder container, at `/builds/<project>/build.log`.
- **The preview stays blank.** Often the app fails on an API answer it did not expect. Look at the browser's console and extend `mock.ts`.
