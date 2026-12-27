// Makes a static, shareable demo: the editor plus a built preview, with real
// strings and no server. Edits stay in the viewer's tab.
//   node scripts/demo.mjs <server url> <project> <built preview dir> <out dir>
// The server must be running with public_read on.
import { cp, mkdir, readdir, readFile, realpath, rm, writeFile } from "node:fs/promises";
import { createRequire } from "node:module";
import { join } from "node:path";
import { pathToFileURL } from "node:url";
import { execFileSync } from "node:child_process";

const [, , server, slug, preview, out] = process.argv;
const root = new URL("..", import.meta.url).pathname;
const get = async p => (await fetch(`${server}/api/projects/${slug}${p}`)).json();

execFileSync("pnpm", ["build:demo"], { cwd: join(root, "web"), stdio: "inherit" });
await rm(out, { recursive: true, force: true });
await cp(join(root, "web/dist-demo"), out, { recursive: true });
await rm(join(out, ".gitkeep"), { force: true });
await mkdir(join(out, "data"), { recursive: true });

const project = { ...(await get("")), preview: "preview/index.html" };
await writeFile(join(out, "data/project.json"), JSON.stringify(project));
await writeFile(join(out, "data/keys.json"), JSON.stringify(await get("/keys")));
await Promise.all(project.locales.map(async l => {
  const list = await get(`/locales/${encodeURIComponent(l.code)}`);
  // Names of people who translated something do not belong in a public copy.
  await writeFile(join(out, `data/${l.code.replace("@", "_at_")}.json`), JSON.stringify(list.map(({ by, at, approvedBy, ...s }) => s)));
}));

const html = (await readFile(join(preview, "index.html"), "utf8")).replace(/<template data-nuxt-prefetch>.*?<\/template>/s, "");
await mkdir(join(out, "preview/__ht"), { recursive: true });
await writeFile(join(out, "preview/index.html"), html);
await cp(join(preview, "_nuxt"), join(out, "preview/_nuxt"), { recursive: true, filter: f => !f.endsWith(".js") });
// One script instead of some 150, so it loads quickly from anywhere.
const entry = html.match(/<script type="module" src="\.\/_nuxt\/([^"]+)"/)[1];
const vite = createRequire(await realpath(join(root, "web/node_modules/vite/package.json")));
const { rolldown } = await import(pathToFileURL(vite.resolve("rolldown")));
const bundle = await rolldown({ input: join(preview, "_nuxt", entry), logLevel: "silent" });
const { output } = await bundle.generate({ format: "es", codeSplitting: false, minify: true });
// Preload lists still name the old files; point them at the one that is loaded.
const old = new Set(await readdir(join(preview, "_nuxt")));
await writeFile(join(out, "preview/_nuxt", entry), output[0].code.replace(/\.\/([\w-]+\.js)/g, (all, f) => (old.has(f) ? "./" + entry : all)));
for (const f of ["__ht/fixtures.json", "__ht/frame.js", "set-theme.js", "favicon.svg", "no-image.jpg"]) await cp(join(preview, f), join(out, "preview", f), { recursive: true });
console.log("demo written to", out);
