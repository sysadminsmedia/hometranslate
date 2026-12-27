// Runs before the app in a preview. The preview is a sandboxed frame inside
// HomeTranslate: just the compiled Vue app, with no address, storage, cookies or
// backend of its own, so nothing in it can act as the translator. Apps expect
// those things to exist, so this supplies stand-ins that live in memory.
(() => {
  const dir = location.href.replace(/[?#].*/, "").replace(/[^/]*$/, "");
  document.write('<base href="' + dir.replace(/"/g, "&quot;") + '">');
  // Who may embed the preview is settled by its frame-ancestors header.
  window.__HT__ = { ...window.__HT__, parentOrigin: "*", standalone: true };

  let state = null;
  history.pushState = history.replaceState = s => { state = s; };
  Object.defineProperty(history, "state", { get: () => state });

  for (const name of ["localStorage", "sessionStorage"]) {
    const m = new Map();
    Object.defineProperty(window, name, {
      value: {
        getItem: k => m.get(String(k)) ?? null,
        setItem: (k, v) => void m.set(String(k), String(v)),
        removeItem: k => void m.delete(String(k)),
        clear: () => m.clear(),
        key: i => [...m.keys()][i] ?? null,
        get length() { return m.size; },
      },
    });
  }

  const jar = new Map();
  Object.defineProperty(document, "cookie", {
    get: () => [...jar].map(([k, v]) => k + "=" + v).join("; "),
    set: c => {
      const [pair] = String(c).split(";");
      const i = pair.indexOf("=");
      if (/max-age=0/i.test(c)) jar.delete(pair.slice(0, i));
      else jar.set(pair.slice(0, i), pair.slice(i + 1));
    },
  });
})();
