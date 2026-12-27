import { createServer, request } from "node:http";
import { existsSync } from "node:fs";
import { readFile, stat } from "node:fs/promises";
import { join, extname, normalize } from "node:path";
import { chromium } from "playwright-core";

const TYPES = {
  ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".json": "application/json",
  ".svg": "image/svg+xml", ".png": "image/png", ".jpg": "image/jpeg", ".woff2": "font/woff2", ".wasm": "application/wasm",
};

/** Serves a built preview, optionally passing /api through to a real Homebox. */
export async function serve(dir, { api } = {}) {
  const server = createServer(async (req, res) => {
    const path = new URL(req.url, "http://x").pathname;
    if (api && path.startsWith("/api/")) {
      const up = request(api + req.url, { method: req.method, headers: req.headers }, r => {
        res.writeHead(r.statusCode, r.headers);
        r.pipe(res);
      });
      up.on("error", () => res.writeHead(502).end());
      return req.pipe(up);
    }
    const file = join(dir, normalize(path === "/" ? "/index.html" : path));
    if (!(await stat(file).then(s => s.isFile(), () => false))) return res.writeHead(404).end();
    res.setHeader("Content-Type", TYPES[extname(file)] || "application/octet-stream");
    res.end(await readFile(file));
  });
  await new Promise(r => server.listen(0, "127.0.0.1", r));
  return { url: `http://127.0.0.1:${server.address().port}`, close: () => server.close() };
}

export function launch() {
  const executablePath = [process.env.HT_CHROMIUM, "/usr/bin/chromium", "/usr/bin/chromium-browser", "/usr/bin/google-chrome"]
    .find(p => p && existsSync(p));
  if (!executablePath) throw new Error("No Chromium found. Set HT_CHROMIUM to its path.");
  return chromium.launch({ executablePath, args: [
      "--no-sandbox", // the container is the sandbox, and it has no privileges to make another
      "--disable-dev-shm-usage", // containers get 64 MB of shared memory, too little for several pages
    ] });
}

/** Fills {item}-style placeholders in a scene with recorded ids. */
export function resolve(scene, ids) {
  return JSON.parse(JSON.stringify(scene).replace(/\{(\w+)\}/g, (m, k) => ids[k] ?? m));
}
