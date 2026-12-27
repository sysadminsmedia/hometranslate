import { fromServer, t } from "./i18n";

export interface Issue { error: boolean; text: string }
export interface Str {
  key: string; source: string; value: string | null; upstream?: string; sourceAt?: string;
  conflict?: boolean; version: number; by?: string; at?: string; issues?: Issue[];
  pending?: boolean; approvedBy?: string;
}
export interface LocaleInfo { code: string; translated: number; outdated: number; conflicts: number; pending: number; unapproved: number; broken: number }
export interface Project {
  slug: string; name: string; source: string; syntax: "icu" | "vue-i18n"; total: number;
  locales: LocaleInfo[]; preview: string; codeUrl: string; ready: boolean;
  approvals: boolean; reviews: string[];
}
export interface Step { click?: string; type?: [string, string]; call?: [string, ...unknown[]]; wait?: number }
export interface Scene { id: string; title: string; group: string; path: string; session?: string; steps?: Step[]; match?: string }
export interface Keys { usages: Record<string, { file: string; line: number }[]>; preview: { scenes: Scene[]; keys: Record<string, string[]> } }
export interface User { id: number; provider: string; login: string; name: string; avatar: string; admin: boolean; blocked: boolean; createdAt: string }
export interface Me { user: User | null; logins: { name: string; url: string }[]; publicRead: boolean; notice: string; setup: boolean }
export interface SignIn { id: string; name: string; issuer: string; clientId: string; groupsClaim: string; allowedGroups: string[]; adminGroups: string[] }
export interface ProjectSettings {
  slug: string; git: string; branch: string; forge: string; apiUrl: string; deliver: "off" | "push" | "pull_request"; deliverBranch: string; deliverMinutes: number;
  pollMinutes: number; commitName: string; commitEmail: string; allowBuild: boolean; approvals: boolean; bundled: string; app: boolean;
}
export interface Repository { full_name: string; clone_url: string; default_branch: string }
export interface Settings { githubApp: { name: string; url: string; installUrl: string } | null; url: string; publicRead: boolean; signIns: (SignIn & { hasSecret: boolean; callback: string })[]; projects: (ProjectSettings & { hasToken: boolean })[]; bundled: string[] }
export interface Change { value: string | null; by: string | null; at: string }
export interface Reviewer { userId: number; name: string; login: string; locale: string }
export interface Status {
  status: { commit: string; syncedAt: string; syncError: string; warnings: string[]; deliveredAt: string; deliverError: string; pullUrl: string; previewError: string; building: boolean };
  pending: number; unapproved: number; reviewers: Reviewer[]; deliver: "off" | "push" | "pull_request"; branch: string; webhook: { url: string; secret: string };
}

export class ApiError extends Error {
  constructor(message: string, public status: number, public body: any = {}) { super(message); }
}

export type Transport = (method: string, path: string, body?: unknown) => Promise<any>;

const http: Transport = async (method, path, body) => {
  let r: Response;
  try {
    r = await fetch(path, { method, headers: body ? { "Content-Type": "application/json" } : {}, body: body ? JSON.stringify(body) : undefined });
  } catch {
    throw new ApiError(t("errors.offline"), 0);
  }
  const text = await r.text();
  let data: any = {};
  try { data = text ? JSON.parse(text) : {}; } catch { /* handled below */ }
  if (!r.ok) throw new ApiError(data.error ? fromServer(data.error) : t("errors.status", { status: r.status }), r.status, data);
  return data;
};

let send: Transport = http;
export const useTransport = (t: Transport) => { send = t; };

const at = (p: string, rest = "") => `/api/projects/${encodeURIComponent(p)}${rest}`;
const loc = (p: string, l: string, rest = "") => at(p, `/locales/${encodeURIComponent(l)}${rest}`);
export const api = {
  me: (): Promise<Me> => send("GET", "/api/me"),
  logout: () => send("POST", "/auth/logout"),
  projects: (): Promise<Project[]> => send("GET", "/api/projects"),
  project: (p: string): Promise<Project> => send("GET", at(p)),
  keys: (p: string): Promise<Keys> => send("GET", at(p, "/keys")),
  strings: (p: string, l: string): Promise<Str[]> => send("GET", loc(p, l)),
  save: (p: string, l: string, key: string, value: string | null, version: number, approve = false): Promise<Str> => send("PUT", loc(p, l), { key, value, version, approve }),
  history: (p: string, l: string, key: string): Promise<Change[]> => send("GET", loc(p, l, `/history?key=${encodeURIComponent(key)}`)),
  addLocale: (p: string, code: string) => send("POST", at(p, "/locales"), { code }),
  status: (p: string): Promise<Status> => send("GET", at(p, "/status")),
  sync: (p: string) => send("POST", at(p, "/sync")),
  deliver: (p: string) => send("POST", at(p, "/deliver")),
  setReviewer: (p: string, userId: number, locale: string, on: boolean) => send("PUT", at(p, "/reviewers"), { userId, locale, on }),
  setup: (code: string) => send("POST", "/api/setup", { code }),
  settings: (): Promise<Settings> => send("GET", "/api/settings"),
  saveSite: (s: { url: string; publicRead: boolean }) => send("PUT", "/api/settings", s),
  saveSignIn: (s: SignIn & { secret: string; new: boolean }) => send("PUT", `/api/settings/sign-ins/${encodeURIComponent(s.id)}`, s),
  deleteSignIn: (id: string) => send("DELETE", `/api/settings/sign-ins/${encodeURIComponent(id)}`),
  saveProject: (p: ProjectSettings & { token: string; new: boolean }) => send("PUT", `/api/settings/projects/${encodeURIComponent(p.slug)}`, p),
  deleteProject: (slug: string) => send("DELETE", `/api/settings/projects/${encodeURIComponent(slug)}`),
  startGitHubApp: (organization: string): Promise<{ url: string; manifest: object }> => send("POST", "/api/settings/github-app", { organization }),
  deleteGitHubApp: () => send("DELETE", "/api/settings/github-app"),
  githubRepositories: (): Promise<Repository[]> => send("GET", "/api/settings/github-app/repositories"),
  users: (): Promise<User[]> => send("GET", "/api/users"),
  updateUser: (u: User) => send("PUT", `/api/users/${u.id}`, { admin: u.admin, blocked: u.blocked }),
};
