// Connects a running Vue app to HomeTranslate. No dependencies, and nothing here
// is specific to one app or one message syntax.
//
//  - Every message is prefixed with an invisible marker naming its key. Whatever
//    compiler the app uses passes the marker through as ordinary text. Once it
//    reaches the DOM it is stripped and remembered as "this element shows key X".
//  - The parent window can replace messages live, open a scene and focus a key.

// Invisible maths operators: never typed in real text, unlike zero-width joiners,
// which Kurdish, Arabic and Indic scripts need.
const EDGE = "\u2064";
const DIGITS = ["\u2061", "\u2062", "\u2063"];
const MARK = /\u2064([\u2061-\u2063]+)\u2064/g;
const ATTRS = ["placeholder", "title", "aria-label", "alt", "value", "label", "data-tooltip"];
const SESSION = "ht-session";
const PENDING = "ht:scene:";

const sleep = ms => new Promise(r => setTimeout(r, ms));
async function until(fn, ms = 4000) {
  for (const end = Date.now() + ms; Date.now() < end; await sleep(40)) {
    const v = fn();
    if (v) return v;
  }
}

/** Which session the current scene asked for ("" when it did not ask). */
export function currentSession() {
  return new URLSearchParams(location.search).get(SESSION) || "";
}

export function connectPreview({ i18n, router, parentOrigin, actions = {}, reset }) {
  const cfg = (window.__HT__ ||= {});
  parentOrigin ||= cfg.parentOrigin;
  const g = i18n.global ?? i18n;

  // ---- marking -------------------------------------------------------------
  const keys = [];
  const marks = new Map();
  function markerFor(key) {
    let m = marks.get(key);
    if (!m) {
      m = EDGE + [...keys.length.toString(3)].map(d => DIGITS[+d]).join("") + EDGE;
      keys.push(key);
      marks.set(key, m);
    }
    return m;
  }
  const decode = s => keys[parseInt([...s].map(c => DIGITS.indexOf(c)).join(""), 3)];

  // vue-i18n's own syntax separates plural forms with "|"; each form needs the
  // marker. In ICU a "|" is just text, and an extra marker there is harmless.
  const mark = (key, value) => {
    const m = markerFor(key);
    return m + value.replace(/(?<!\{')\|(?!'\})/g, "|" + m);
  };

  function nest(flat) {
    const root = {};
    for (const [key, value] of Object.entries(flat)) {
      const path = key.split(".");
      const last = path.pop();
      let node = root;
      for (const p of path) node = typeof node[p] === "object" ? node[p] : (node[p] = {});
      node[last] = mark(key, value);
    }
    return root;
  }
  function flatten(tree, prefix = "", out = {}) {
    for (const [k, v] of Object.entries(tree ?? {})) {
      if (typeof v === "string") out[prefix + k] = v.replace(MARK, "");
      else if (v && typeof v === "object") flatten(v, prefix + k + ".", out);
    }
    return out;
  }

  // Browsers refuse codes such as en@pirate, and an app that formats dates or
  // numbers with one falls over. "en-x-pirate" says the same and is allowed.
  function tag(l) {
    const [base, ...rest] = l.replaceAll("_", "-").split("@");
    const extra = rest.join("-").replace(/[^A-Za-z0-9-]/g, "").split("-").filter(Boolean).map(s => s.slice(0, 8));
    for (const t of [l, [base, ...(extra.length ? ["x", ...extra] : [])].join("-"), base]) {
      try {
        return Intl.getCanonicalLocales(t) && t;
      } catch {
        // try the next
      }
    }
    return start;
  }
  const setLocale = l => {
    if (g.locale && typeof g.locale === "object") g.locale.value = l;
    else g.locale = l;
    document.documentElement.lang = l;
  };
  const start = typeof g.locale === "object" ? g.locale.value : g.locale;
  const fb = typeof g.fallbackLocale === "object" ? g.fallbackLocale.value : g.fallbackLocale;
  const raw = l => {
    const m = g.getLocaleMessage(l);
    return m?.default ?? m; // JSON imported as a module keeps its messages in .default
  };
  for (const l of new Set([start, ...[fb].flat()])) {
    if (typeof l === "string") g.setLocaleMessage(l, nest(flatten(raw(l))));
  }

  let current = {};
  let locale = start;
  let queued = false;
  function apply() {
    if (queued) return;
    queued = true;
    requestAnimationFrame(() => {
      queued = false;
      g.setLocaleMessage(locale, nest(current));
      setLocale(locale);
    });
  }

  // ---- finding keys in the page ----------------------------------------------
  const shown = new Map(); // node -> Map(slot -> keys)
  const fresh = new Set(); // nodes read while handling the current batch of changes

  function record(node, slot, text) {
    const found = [];
    const clean = text.replace(MARK, (_, d) => {
      const k = decode(d);
      if (k && !found.includes(k)) found.push(k);
      return "";
    });
    fresh.add(node);
    const slots = shown.get(node);
    if (slots) slots.set(slot, found);
    else shown.set(node, new Map([[slot, found]]));
    return clean;
  }
  function readAttr(el, a) {
    const v = el.getAttribute(a);
    if (v?.includes(EDGE)) el.setAttribute(a, record(el, "@" + a, v));
    else if (v === null) shown.get(el)?.delete("@" + a);
  }
  function visit(node) {
    if (node.nodeType === Node.TEXT_NODE) {
      if (node.data.includes(EDGE)) node.data = record(node, "text", node.data);
    } else if (node.nodeType === Node.ELEMENT_NODE) {
      for (const a of ATTRS) if (node.hasAttribute(a)) readAttr(node, a);
      node.childNodes.forEach(visit);
    }
  }
  const observer = new MutationObserver(list => {
    fresh.clear();
    for (const m of list) {
      if (m.type === "childList") m.addedNodes.forEach(visit);
      else if (m.type === "attributes") readAttr(m.target, m.attributeName);
      else if (m.target.data.includes(EDGE)) visit(m.target);
      else if (!fresh.has(m.target)) shown.delete(m.target); // the app wrote other text here
    }
    observer.takeRecords(); // our own stripping is not news
    settle();
  });

  const elementOf = n => (n.nodeType === Node.ELEMENT_NODE ? n : n.parentElement);
  function* live() {
    for (const [node, slots] of shown) {
      if (node.isConnected) yield [node, [...slots.values()].flat()];
      else shown.delete(node);
    }
  }
  const area = el => {
    const r = el.getBoundingClientRect();
    return r.width * r.height;
  };
  function elementFor(key) {
    let hidden;
    for (const [node, ks] of live()) {
      const el = ks.includes(key) && elementOf(node);
      if (!el) continue;
      if (area(el) > 4) return el; // skip screen-reader-only copies if possible
      hidden ??= el;
    }
    return hidden;
  }
  function keysAt(start) {
    for (let el = start; el; el = el.parentElement) {
      const own = new Set();
      for (const [node, ks] of live()) if (elementOf(node) === el) ks.forEach(k => own.add(k));
      if (own.size) return { el, keys: [...own] };
    }
  }

  // ---- highlight -------------------------------------------------------------
  const box = document.createElement("div");
  box.setAttribute("aria-hidden", "true");
  box.style.cssText =
    "position:fixed;z-index:2147483647;pointer-events:none;border-radius:4px;display:none;" +
    "mix-blend-mode:multiply;outline:3px solid #ffd84d";
  // A second outline, around the component the text belongs to.
  const frame = box.cloneNode();
  frame.style.cssText =
    "position:fixed;z-index:2147483646;pointer-events:none;border-radius:8px;display:none;outline:2px dashed #7a4fd0;outline-offset:3px";
  const tab = document.createElement("span");
  tab.style.cssText =
    "position:absolute;left:0;font:600 13px/20px system-ui,sans-serif;padding:0 8px;border-radius:4px;background:#7a4fd0;color:#fff;white-space:nowrap";
  frame.append(tab);
  let owners = []; // [{ name, label }], components whose code mentions the key
  let owner; // { component, label }

  // Production builds keep no link from an element to its component, but the
  // tree Vue rendered is still attached to the app's root.
  function componentsAround(target) {
    const above = new Map();
    for (let el = target, n = 0; el; el = el.parentElement) above.set(el, n++);
    let best = [];
    let nearest = Infinity;
    const walk = (v, chain) => {
      if (!v || typeof v !== "object") return;
      if (v.component) return walk(v.component.subTree, [...chain, v.component]);
      if (v.suspense) return walk(v.suspense.activeBranch, chain);
      const n = v.el?.nodeType === Node.ELEMENT_NODE && typeof v.type === "string" ? above.get(v.el) : undefined;
      if (n !== undefined && n < nearest) {
        nearest = n;
        best = chain;
      }
      if (Array.isArray(v.children)) for (const c of v.children) walk(c, chain);
    };
    for (const root of document.querySelectorAll("[data-v-app]")) walk(root._vnode, []);
    return best.reverse(); // innermost first
  }
  function bounds(component) {
    let r;
    const walk = v => {
      if (!v || typeof v !== "object") return;
      if (v.component) return walk(v.component.subTree);
      if (v.suspense) return walk(v.suspense.activeBranch);
      if (typeof v.type === "string" && v.el?.getBoundingClientRect) {
        const b = v.el.getBoundingClientRect();
        if (!b.width || !b.height) return;
        r = r
          ? { left: Math.min(r.left, b.left), top: Math.min(r.top, b.top), right: Math.max(r.right, b.right), bottom: Math.max(r.bottom, b.bottom) }
          : b;
      } else if (Array.isArray(v.children)) v.children.forEach(walk);
    };
    walk(component.subTree);
    if (!r) return;
    // Keep all four sides on screen, or a tall component shows no outline at all.
    const edge = 5;
    const c = { left: Math.max(r.left, edge), top: Math.max(r.top, edge), right: Math.min(r.right, innerWidth - edge), bottom: Math.min(r.bottom, innerHeight - edge) };
    return c.right > c.left && c.bottom > c.top ? c : undefined;
  }
  const share = r => (r ? ((r.right - r.left) * (r.bottom - r.top)) / (innerWidth * innerHeight) : 0);
  function findOwner(el) {
    const chain = componentsAround(el).filter(c => c.type.__name || c.type.name);
    const name = c => c.type.__name || c.type.name;
    for (const c of chain) {
      const known = owners.find(o => o.name === name(c));
      // Outlining nearly the whole page would say nothing.
      if (known && share(bounds(c)) < 0.8) return { component: c, label: known.label };
    }
    // Written directly in a page: show the largest part of it that is still a part.
    const own = area(el) / (innerWidth * innerHeight);
    const part = chain.filter(c => share(bounds(c)) < 0.5 && share(bounds(c)) > own * 2).at(-1);
    const page = chain.map(c => owners.find(o => o.name === name(c))).find(Boolean);
    return part && { component: part, label: page?.label ?? name(part) };
  }

  let focused = "";
  let picking = false;
  let hovered;
  let scrolledFor = "";

  function place() {
    const el = picking ? hovered : focused ? elementFor(focused) : undefined;
    const r = el?.getBoundingClientRect();
    if (!r?.width) {
      box.style.display = frame.style.display = "none";
      return;
    }
    if (!picking && scrolledFor !== focused) {
      scrolledFor = focused;
      if (r.top < 0 || r.left < 0 || r.bottom > innerHeight || r.right > innerWidth) {
        el.scrollIntoView({ block: "center", inline: "nearest" });
        return place();
      }
    }
    Object.assign(box.style, {
      display: "block",
      left: r.left - 2 + "px",
      top: r.top - 2 + "px",
      width: r.width + 4 + "px",
      height: r.height + 4 + "px",
      background: area(el) > 60000 ? "transparent" : "#ffd84d99",
    });
    const around = !picking && owner && bounds(owner.component);
    frame.style.display = around ? "block" : "none";
    if (around) {
      Object.assign(frame.style, {
        left: around.left + "px",
        top: around.top + "px",
        width: around.right - around.left + "px",
        height: around.bottom - around.top + "px",
      });
      // Only when it differs: writing it is itself a change the observer sees.
      if (tab.textContent !== owner.label) tab.textContent = owner.label;
      // Keep the name on screen when the component touches the top edge.
      tab.style.top = around.top > 28 ? "-25px" : "4px";
    }
  }

  // ---- talking to the parent ---------------------------------------------------
  const send = msg => {
    if (parentOrigin && window.parent !== window) window.parent.postMessage(msg, parentOrigin);
  };
  const visible = () => {
    const out = new Set();
    for (const [, ks] of live()) ks.forEach(k => out.add(k));
    return [...out].sort();
  };
  const routes = () =>
    (router?.getRoutes?.() ?? []).map(r => r.path).filter(p => p && !/[:*]/.test(p));

  let timer;
  let lastSent = "";
  function settle() {
    clearTimeout(timer);
    timer = setTimeout(() => {
      const el = focused && elementFor(focused);
      owner = el ? findOwner(el) : undefined;
      place();
      const list = visible();
      const sig = list.join();
      if (sig !== lastSent) send({ type: "ht:visible", keys: list });
      lastSent = sig;
    }, 80);
  }

  // ---- scenes -------------------------------------------------------------------
  let run = 0;
  async function show(scene) {
    const mine = ++run;
    const url = new URL(scene.path, "http://app.invalid");
    if ((scene.session || "") !== currentSession()) {
      // A static copy has one real page, so it reloads that and routes afterwards.
      const to = new URL(cfg.standalone ? location.pathname : scene.path, location.href);
      if (scene.session) to.searchParams.set(SESSION, scene.session);
      window.name = PENDING + JSON.stringify(scene); // unlike storage, always allowed
      return location.replace(to);
    }
    scrolledFor = "";
    await reset?.();
    if (router && router.currentRoute.value.path !== url.pathname) {
      const query = Object.fromEntries(url.searchParams);
      if (scene.session) query[SESSION] = scene.session;
      await router.push({ path: url.pathname, query });
    }
    await sleep(250);
    for (const step of scene.steps ?? []) {
      if (mine !== run) return;
      if (step.wait) await sleep(step.wait);
      if (step.call) await actions[step.call[0]]?.(...step.call.slice(1));
      if (step.click) {
        const el = await until(() => document.querySelector(step.click));
        if (el) {
          // Menus often open on pointerdown, buttons on click.
          const o = { bubbles: true, cancelable: true, button: 0, pointerType: "mouse" };
          el.dispatchEvent(new PointerEvent("pointerdown", o));
          el.dispatchEvent(new PointerEvent("pointerup", o));
          el.click();
        }
      }
      if (step.type) {
        const el = await until(() => document.querySelector(step.type[0]));
        if (el) {
          el.value = step.type[1];
          el.dispatchEvent(new Event("input", { bubbles: true }));
        }
      }
      await sleep(200);
    }
    if (mine === run) send({ type: "ht:scene", id: scene.id });
  }

  // ---- wiring -------------------------------------------------------------------
  addEventListener("message", e => {
    if (!parentOrigin || e.source !== window.parent) return;
    if (parentOrigin !== "*" && e.origin !== parentOrigin) return;
    const m = e.data ?? {};
    if (m.type === "ht:messages") {
      locale = tag(m.locale);
      current = m.messages;
      apply();
    } else if (m.type === "ht:message") {
      if (m.value) current[m.key] = m.value;
      else delete current[m.key];
      apply();
    } else if (m.type === "ht:focus") {
      focused = m.key || "";
      owners = m.owners ?? [];
      scrolledFor = "";
      settle();
    } else if (m.type === "ht:picking") {
      picking = !!m.on;
      hovered = undefined;
      document.documentElement.style.cursor = picking ? "crosshair" : "";
      place();
    } else if (m.type === "ht:show") show(m.scene);
  });

  addEventListener("scroll", place, true);
  addEventListener("resize", place);
  addEventListener("transitionend", place, true);
  addEventListener("animationend", place, true);
  addEventListener(
    "mousemove",
    e => {
      if (!picking) return;
      hovered = keysAt(e.target)?.el;
      place();
    },
    true
  );
  for (const type of ["pointerdown", "mousedown", "pointerup", "mouseup", "click"]) {
    addEventListener(
      type,
      e => {
        if (!e.isTrusted || (!picking && !e.altKey)) return;
        e.preventDefault();
        e.stopImmediatePropagation();
        const hit = type === "click" && keysAt(e.target);
        if (hit) send({ type: "ht:pick", keys: hit.keys });
      },
      true
    );
  }

  function begin() {
    document.documentElement.append(frame, box);
    observer.observe(document.documentElement, {
      subtree: true,
      childList: true,
      characterData: true,
      attributes: true,
      attributeFilter: ATTRS,
    });
    visit(document.documentElement);
    observer.takeRecords();
    send({ type: "ht:ready", routes: routes() });
    if (window.name.startsWith(PENDING)) {
      const scene = JSON.parse(window.name.slice(PENDING.length));
      window.name = "";
      show(scene);
    }
    settle();
  }
  // For the indexer, which visits every scene to learn which keys it shows.
  Object.assign(cfg, { show, visible, routes, keys: () => [...keys] });
  if (document.readyState === "loading") addEventListener("DOMContentLoaded", begin);
  else begin();
}
