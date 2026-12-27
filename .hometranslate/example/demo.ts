// Takes the place of src/demo.ts in the preview: a made-up project and enough
// answers for every screen to have something to show.
import type { Router } from "vue-router";
import { ApiError, useTransport, type Me, type Project, type Settings, type Status, type Str } from "./api";
import { connectPreview, currentSession } from "./ht-bridge";
import { i18n, t, type Key } from "./i18n";
import { me, toast } from "./state";

const ago = (hours: number) => new Date(Date.now() - hours * 3600e3).toISOString();
const texts: [key: string, source: string, value: string | null, more?: Partial<Str>][] = [
  ["home.title", "Welcome to the garden", "Willkommen im Garten"],
  ["plants.count", "{count, plural, one {# plant} other {# plants}}", "{count, plural, one {# Pflanze} other {# Pflanzen}}"],
  ["plants.watered", "{name} was watered", "{name} wurde gegossen", { pending: true, by: "Sam", at: ago(3), upstream: "{name} ist gegossen" }],
  ["plants.new", "New plant", "Neue Pflanze", { sourceAt: "Add plant" }],
  ["plants.move", "Move to another bed", "In ein anderes Beet setzen", { conflict: true, upstream: "Umpflanzen" }],
  ["plants.removed", "{name} was removed", "{nombre} wurde entfernt", { issues: [{ error: true, text: "{nombre} is not in the source text, so the app has no value for it." }] }],
  ["plants.gone", "Gone for the winter", null, { pending: true, by: "Sam", at: ago(1), upstream: "Im Winter weg" }],
  ["beds.new", "New plant", "Pflanze hinzufügen"],
  ["beds.empty", "This bed is empty", null],
  ["tools.shed", "Tool shed", "Geräteschuppen", { pending: true, by: "Sam", at: ago(9), approvedBy: "Alex" }],
];
const strings = (locale: string): Str[] => texts.map(([key, source, value, more]) =>
  locale === "en" ? { key, source, value: source, version: 0 } : { key, source, value, version: 1, ...more });

const locale = (code: string, translated: number, more = {}) => ({ code, translated, outdated: 0, conflicts: 0, pending: 0, unapproved: 0, broken: 0, ...more });
const project = (more: Partial<Project> = {}): Project => ({
  slug: "garden", name: "Garden", source: "en", syntax: "icu", total: texts.length, preview: "", codeUrl: "", ready: true, approvals: true, reviews: ["*"],
  locales: [locale("de", 8, { outdated: 1, conflicts: 1, unapproved: 2, broken: 1 }), locale("en", texts.length), locale("nl", 5), locale("pt-BR", 2)], ...more,
});
// Stands in for a project's own app inside the preview of the editor.
const app = `data:text/html,${encodeURIComponent(`<body style="font:18px system-ui;padding:40px"><h1>Willkommen im Garten</h1><script>parent.postMessage({type:"ht:ready",routes:["/"]},"*")</script>`)}`;

const admin = { id: 1, provider: "github", login: "alex", name: "Alex", avatar: "", admin: true, blocked: false, createdAt: ago(900) };
const sam = { id: 2, provider: "sso", login: "sam", name: "Sam", avatar: "", admin: false, blocked: false, createdAt: ago(200) };
const session = currentSession();
const who: Me = { user: admin, logins: [], publicRead: true, notice: "", setup: false };
if (session === "visitor") Object.assign(who, { user: null, publicRead: false, logins: [{ name: "GitHub", url: "/auth/login/github" }] });
if (session === "setup") Object.assign(who, { user: null, setup: true });
if (session === "first-day") Object.assign(who, { user: { ...admin, provider: "setup", name: "Setup" } });

const settings: Settings = {
  githubApp: session === "first-day" ? null : { name: "HomeTranslate", url: "https://github.com/apps/example", installUrl: "https://github.com/apps/example/installations/new" },
  url: "https://translate.example.com", publicRead: true, bundled: ["homebox"],
  signIns: session === "first-day" ? [] : [
    { id: "sso", name: "Example SSO", issuer: "https://auth.example.com/", clientId: "hometranslate", groupsClaim: "groups", allowedGroups: [], adminGroups: ["admins"], hasSecret: true, callback: "" },
  ],
  projects: [{ slug: "garden", git: "https://github.com/example/garden.git", branch: "main", forge: "github", apiUrl: "", deliver: "pull_request", deliverBranch: "hometranslate",
    deliverMinutes: 15, pollMinutes: 10, commitName: "HomeTranslate", commitEmail: "hometranslate@localhost", allowBuild: true, approvals: true, bundled: "", app: session === "app", hasToken: true }],
};
const status: Status = {
  status: { commit: "5008d14b26975008d14b", syncedAt: ago(0.1), syncError: "", warnings: [], deliveredAt: ago(30), deliverError: "", pullUrl: "https://github.com/example/garden/pull/1", previewError: "", building: false },
  pending: 3, unapproved: 2, reviewers: [{ userId: 2, name: "Sam", login: "sam", locale: "de" }], deliver: "pull_request", branch: "main",
  webhook: { url: "https://translate.example.com/webhooks/garden", secret: "example" },
};

export async function startDemo(router: Router) {
  useTransport(async (method, path) => {
    const at = path.split("?")[0]!;
    if (at === "/api/me") return who;
    if (at === "/api/projects") return session === "empty" ? [] : [project(), project({ slug: "kitchen", name: "Kitchen", ready: false, locales: [], total: 0 })];
    if (at === "/api/settings") return JSON.parse(JSON.stringify(settings));
    if (at === "/api/settings/github-app/repositories") return [{ full_name: "example/garden", clone_url: "https://github.com/example/garden.git", default_branch: "main" }];
    if (at === "/api/users") return [admin, sam];
    if (at.endsWith("/status")) return status;
    if (at.endsWith("/keys")) return { usages: { "plants.new": [{ file: "src/components/PlantList.vue", line: 12 }] }, preview: { scenes: [], keys: {} } };
    if (at.endsWith("/history")) return [{ value: "Neue Pflanze", by: "Sam", at: ago(20) }, { value: null, by: null, at: ago(70) }];
    const l = at.match(/\/locales\/([^/]+)$/);
    if (l && method === "GET") return strings(decodeURIComponent(l[1]!));
    if (/^\/api\/projects\/[^/]+$/.test(at)) return project({ preview: router.currentRoute.value.query.app ? app : "" });
    throw new ApiError(t("errors.offline"), 0);
  });
  Object.assign(me, who);
  await router.push("/");
  // Leaving the page first makes the editor open the text a scene asks for.
  connectPreview({ i18n, router, reset: () => router.push("/"), actions: { toast: (key: string) => toast(t(key as Key), key.startsWith("server.") || key.startsWith("errors.")) } });
}
