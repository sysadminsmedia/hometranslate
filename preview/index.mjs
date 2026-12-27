// Opens every scene in a built preview and writes __ht/scenes.json: the scene
// list plus which message keys each one shows.
//   node index.mjs <preview dir> [scenes.json]
// Without a scene file, every route that takes no parameters becomes a scene.
import { readFile, writeFile } from "node:fs/promises";
import { join } from "node:path";
import { launch, resolve, serve } from "./lib.mjs";

const [, , dir, sceneFile] = process.argv;
const { ids = {} } = JSON.parse(await readFile(join(dir, "__ht/fixtures.json"), "utf8").catch(() => "{}"));

const server = await serve(dir);
const browser = await launch();
const ready = page => page.waitForFunction(() => window.__HT__?.show, null, { timeout: 15000, polling: 100 });

async function routesAsScenes() {
  const page = await browser.newPage();
  await page.goto(server.url);
  await ready(page);
  const routes = await page.evaluate(() => window.__HT__.routes());
  await page.close();
  return routes.map(path => ({ id: path, title: path, group: "Pages", path }));
}
const scenes = sceneFile
  ? JSON.parse(await readFile(sceneFile, "utf8")).map(s => resolve(s, ids))
  : await routesAsScenes();
const found = new Map();
const empty = [];

// A scene with `match` can show any single message whose key matches, for
// example in a toast. It is filled in when opened, so there is nothing to visit.
const onDemand = scenes.filter(s => s.match);
const queue = scenes.filter(s => !s.match);
let allKeys = [];
await Promise.all(
  Array.from({ length: 6 }, async () => {
    for (let scene; (scene = queue.shift()); ) {
      const ctx = await browser.newContext({ viewport: { width: 1280, height: 900 }, locale: "en-US" });
      const page = await ctx.newPage();
      try {
        const u = new URL(server.url);
        if (scene.session) u.searchParams.set("ht-session", scene.session);
        await page.goto(u.href, { waitUntil: "networkidle" });
        await ready(page);
        await page.evaluate(s => window.__HT__.show(s), scene);
        await page.waitForTimeout(500);
        const keys = await page.evaluate(() => window.__HT__.visible());
        if (!allKeys.length) allKeys = await page.evaluate(() => window.__HT__.keys());
        if (process.env.HT_SHOTS) await page.screenshot({ path: join(process.env.HT_SHOTS, scene.id + ".png") });
        if (!keys.length) empty.push(scene.id);
        found.set(scene.id, keys);
      } catch (e) {
        empty.push(scene.id);
        console.warn(`scene ${scene.id}: ${e.message.split("\n")[0]}`);
      }
      await ctx.close();
    }
  })
);
await browser.close();
server.close();

// Shell strings appear everywhere, so list the most specific scene first.
const keys = {};
for (const s of scenes) for (const k of found.get(s.id) ?? []) (keys[k] ??= []).push(s.id);
const size = id => found.get(id).length;
for (const list of Object.values(keys)) list.sort((a, b) => size(a) - size(b));

for (const k of allKeys) {
  const s = !keys[k] && onDemand.find(s => new RegExp(s.match).test(k));
  if (s) keys[k] = [s.id];
}

await writeFile(join(dir, "__ht/scenes.json"), JSON.stringify({ scenes: scenes.filter(s => !empty.includes(s.id)), keys }));
console.log(`indexed ${Object.keys(keys).length} keys in ${scenes.length - empty.length} scenes` + (empty.length ? `; nothing shown in: ${empty}` : ""));
