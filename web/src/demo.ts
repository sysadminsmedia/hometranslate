// The whole site without a server, for sharing. See scripts/demo.mjs.
import type { Router } from "vue-router";
import { ApiError, useTransport, type Project, type Str } from "./api";
import { check } from "./message";

const file = (n: string) => fetch(new URL(`data/${n}.json`, document.baseURI)).then(r => { if (!r.ok) throw new ApiError("That language could not be loaded.", r.status); return r.json(); });

export async function startDemo(router: Router) {
  const project: Project = await file("project");
  // Approvals are optional; the demo has them on, with the visitor as a reviewer.
  Object.assign(project, { approvals: true, reviews: ["*"] });
  const locales = new Map<string, Promise<Str[]>>();
  const inRepository = new Map<string, string | null>();
  const id = (l: string, key: string) => l + "\n" + key;
  // A few German texts pretend to be waiting for a reviewer.
  const seed = (l: string, list: Str[]) => {
    for (const s of l === "de" ? list.filter(s => s.value && !s.issues && s.sourceAt === undefined).filter((_, i) => i % 97 === 3).slice(0, 8) : []) {
      inRepository.set(id(l, s.key), null);
      Object.assign(s, { pending: true, by: "Example translator", at: new Date(Date.now() - 5 * 3600e3).toISOString() });
    }
    return list;
  };
  const history = new Map<string, unknown[]>();
  const you = { id: 1, provider: "demo", login: "you", name: "You", avatar: "", admin: false, blocked: false, createdAt: new Date().toISOString() };
  const strings = (l: string) => {
    if (!locales.has(l)) {
      const known = project.locales.some(x => x.code === l);
      locales.set(l, known ? file(l.replace("@", "_at_")).then((s: Str[]) => seed(l, s)) : file(project.locales[0]!.code.replace("@", "_at_")).then((s: Str[]) => s.map(x => ({ key: x.key, source: x.source, value: null, version: 0 }))));
    }
    return locales.get(l)!;
  };
  const copy = <T>(v: T): T => JSON.parse(JSON.stringify(v));

  useTransport(async (method, path, body: any) => {
    const u = new URL(path, "http://demo.invalid");
    const m = u.pathname.match(/^\/api\/projects\/[^/]+(?:\/(keys|locales)(?:\/([^/]+))?(\/history)?)?$/);
    const locale = decodeURIComponent(m?.[2] ?? "");
    if (path === "/api/me") return { user: you, logins: [], publicRead: true, notice: "", setup: false };
    if (path === "/api/projects") return [copy(project)];
    if (m && !m[1]) return copy(project);
    if (m?.[1] === "keys") return file("keys");
    if (method === "POST" && m?.[1] === "locales") {
      project.locales.push({ code: body.code, translated: 0, outdated: 0, conflicts: 0, pending: 0, unapproved: 0, broken: 0 });
      locales.set(body.code, (await strings(project.locales[0]!.code)).length ? strings(project.locales[0]!.code).then(s => s.map(x => ({ key: x.key, source: x.source, value: null, version: 0 }))) : Promise.resolve([]));
      return {};
    }
    if (m?.[3]) return history.get(id(locale, u.searchParams.get("key")!)) ?? [];
    if (method === "GET" && locale) return copy(await strings(locale));
    if (method === "PUT") {
      const s = (await strings(locale)).find(x => x.key === body.key)!;
      const issues = body.value ? check(s.source, body.value, project.syntax) : [];
      if (issues.some(i => i.error)) throw new ApiError(issues[0]!.text, 422, { issues });
      const info = project.locales.find(l => l.code === locale);
      if (info) info.translated += Number(!!body.value) - Number(!!s.value);
      const at = id(locale, s.key), now = new Date().toISOString(), same = s.value === body.value;
      if (!inRepository.has(at)) inRepository.set(at, s.upstream ?? s.value);
      const theirs = inRepository.get(at)!, pending = body.value !== theirs;
      Object.assign(s, { value: body.value, version: s.version + 1, conflict: undefined, sourceAt: undefined, issues, pending,
        upstream: pending ? theirs ?? undefined : undefined, approvedBy: body.approve ? "You" : same ? s.approvedBy : undefined });
      if (!same) {
        Object.assign(s, { by: "You", at: now });
        history.set(at, [{ value: body.value, by: "You", at: now }, ...(history.get(at) ?? [])]);
      }
      return copy(s);
    }
    throw new ApiError("Not part of the demo.", 404);
  });

  // Start in the middle of the work, on a text that shows what this is about.
  await router.push(`/${project.slug}/de?key=components.tag.create_modal.tag_description`);
}
