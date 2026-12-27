import { reactive, ref } from "vue";
import { api, type Me } from "./api";
import { fromServer, language, t } from "./i18n";
import { intlTag } from "./locale";

export const me = reactive<Me>({ user: null, logins: [], publicRead: true, notice: "", setup: false });
export const loadMe = async () => { Object.assign(me, await api.me()); if (me.notice) toast(fromServer(me.notice), true); };

export const toasts = ref<{ id: number; text: string; bad: boolean }[]>([]);
let n = 0;
export function toast(text: string, bad = false) {
  const id = ++n;
  toasts.value.push({ id, text, bad });
  setTimeout(() => dismiss(id), bad ? 9000 : 3500);
}
export const dismiss = (id: number) => { toasts.value = toasts.value.filter(t => t.id !== id); };

// Live events. The stream reconnects by itself; "hello" after a reconnect means
// something may have been missed, so listeners reload.
type Listener = (data: any) => void;
const listeners = new Map<string, Set<Listener>>();
let source: EventSource | undefined;
export function on(event: string, fn: Listener) {
  if (!listeners.has(event)) {
    listeners.set(event, new Set());
    source?.addEventListener(event, relay);
  }
  listeners.get(event)!.add(fn);
  return () => { listeners.get(event)!.delete(fn); };
}
let greeted = false;
const relay = (e: Event) => {
  if (e.type === "hello" && !greeted) { greeted = true; return; }
  const data = JSON.parse((e as MessageEvent).data);
  listeners.get(e.type)?.forEach(f => f(data));
};
export function connect() {
  source?.close();
  source = new EventSource("/api/events");
  for (const name of new Set(["hello", ...listeners.keys()])) source.addEventListener(name, relay);
}

// Browsers know these codes but not all have a name for them.
const unnamed: Record<string, string> = { brx: "Bodo", dz: "Dzongkha", fur: "Friulian", hsb: "Upper Sorbian", kab: "Kabyle", sc: "Sardinian", szl: "Silesian" };

export function languageName(code: string, inIts = false): string {
  try {
    const tag = code.replace("_", "-");
    const name = new Intl.DisplayNames([inIts ? tag : intlTag(language.value), "en"], { type: "language", fallback: "none", languageDisplay: "standard" }).of(tag) ?? (inIts ? undefined : unnamed[tag]);
    if (name) return inIts ? name.charAt(0).toLocaleUpperCase(tag) + name.slice(1) : name;
  } catch { /* codes such as en@pirate are not standard */ }
  const [base, variant] = code.split("@");
  if (variant && base !== code) return `${languageName(base!, inIts)} (${variant})`;
  return code;
}
export function ago(iso: string): string {
  const s = (Date.now() - new Date(iso).getTime()) / 1000;
  const f = new Intl.RelativeTimeFormat(intlTag(language.value), { numeric: "auto" });
  for (const [unit, size] of [["year", 31536e3], ["month", 2592e3], ["day", 86400], ["hour", 3600], ["minute", 60]] as const) {
    if (s >= size) return f.format(-Math.floor(s / size), unit);
  }
  return t("common.just_now");
}
export const percent = (done: number, total: number) => new Intl.NumberFormat(intlTag(language.value), { style: "percent" }).format((total ? Math.floor((done / total) * 100) : 0) / 100);
