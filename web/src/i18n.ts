// The site's own texts: ICU messages in locales/, English built in and the other
// languages fetched when chosen. A new file in locales/ is all a language needs.
import { IntlMessageFormat } from "intl-messageformat";
import { h, watch, type FunctionalComponent, type Ref } from "vue";
import { createI18n } from "vue-i18n";
import { dir, intlTag, remembered } from "./locale";
import en from "./locales/en.json";

type Tree = { [k: string]: string | Tree };
type Paths<T> = { [K in keyof T & string]: T[K] extends string ? K : `${K}.${Paths<T[K]>}` }[keyof T & string];
/** Every message there is, so a mistyped key does not compile. */
export type Key = Paths<typeof en>;
type Values = Record<string, unknown>;

const cache = new Map<string, IntlMessageFormat>();
function format(message: string, locale: string, values: Values): unknown {
  const id = locale + "\n" + message;
  try {
    let f = cache.get(id);
    if (!f) cache.set(id, (f = new IntlMessageFormat(message, intlTag(locale))));
    return f.format(values as any);
  } catch {
    return message; // a damaged translation should not take the page down
  }
}

export const i18n = createI18n({
  legacy: false,
  locale: "en",
  fallbackLocale: "en",
  missingWarn: false,
  fallbackWarn: false,
  messages: { en } as any,
  messageCompiler: ((message: string, { locale }: { locale: string }) => (ctx: { values: Values }) => format(message, locale, ctx.values)) as any,
});
const g = i18n.global;
/** The language the site is shown in. */
export const language = g.locale as unknown as Ref<string>;
export const t = (key: Key, values: Values = {}): string => (g.t as any)(key, values);

function raw(locale: string, key: string) {
  let v: any = g.getLocaleMessage(locale);
  for (const k of key.split(".")) v = v?.[k];
  return typeof v === "string" && v ? v : undefined;
}
/**
 * A message with elements in it. <b>, <code> and <q> work as they are; a slot
 * fills the placeholder of the same name, or wraps the text in the tag of that name.
 */
export const Rich: FunctionalComponent<{ k: Key; values?: Values }> = ({ k, values }, { slots }) => {
  const own = raw(language.value, k);
  const all: Values = { ...values };
  for (const tag of ["b", "code", "q"]) all[tag] = (chunks: unknown[]) => h(tag, chunks as any);
  const message = own ?? raw("en", k)!;
  for (const name in slots) all[name] = message.includes(`<${name}>`) ? (text: unknown[]) => slots[name]!({ text }) : slots[name]!();
  return format(message, own ? language.value : "en", all) as any;
};
Rich.props = ["k", "values"];

// ---- choosing a language ------------------------------------------------------
const files = import.meta.glob<{ default: Tree }>(["./locales/*.json", "!./locales/en.json"]);
const path = (l: string) => `./locales/${l}.json`;
export const languages = ["en", ...Object.keys(files).map(f => f.slice("./locales/".length, -".json".length))].sort();

const chosen = remembered("language", "");
function preferred(): string {
  if (languages.includes(chosen.value)) return chosen.value;
  const parts = (l: string) => new Intl.Locale(intlTag(l)).maximize();
  for (const wish of navigator.languages) {
    const w = parts(wish);
    // Another region will do, but another script would be unreadable.
    const near = languages.filter(l => !l.includes("@") && parts(l).language === w.language && parts(l).script === w.script);
    const best = near.find(l => intlTag(l).toLowerCase() === wish.toLowerCase()) ?? near.find(l => parts(l).region === w.region) ?? near[0];
    if (best) return best;
  }
  return "en";
}
async function use(l: string) {
  if (l !== "en" && !g.availableLocales.includes(l as any)) g.setLocaleMessage(l as any, withoutBlanks((await files[path(l)]!()).default) as any);
  language.value = l;
}
/** Texts nobody has translated yet are shown in English, not as nothing. */
function withoutBlanks(t: Tree): Tree {
  return Object.fromEntries(Object.entries(t).filter(([, v]) => v !== "").map(([k, v]) => [k, typeof v === "string" ? v : withoutBlanks(v)]));
}
export const startLanguage = () => use(preferred()).catch(() => {});
export async function chooseLanguage(l: string) { await use(l); chosen.value = l; }

watch(language, l => { document.documentElement.lang = intlTag(l); document.documentElement.dir = dir(l); }, { immediate: true });

// ---- what the server says --------------------------------------------------------
// The server answers in English, and those sentences are messages here too. A test
// (web/catalog_test.go) keeps the two in step.
const known = Object.entries({ ...en.server }).map(([k, message]) => {
  const names: string[] = [];
  let pattern = "";
  for (const e of new IntlMessageFormat(message, "en").getAst() as { type: number; value: string }[]) {
    if (e.type === 0) pattern += e.value.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
    else { names.push(e.value); pattern += "([^]+?)"; }
  }
  return { key: `server.${k}` as Key, names, test: new RegExp(`^${pattern}$`) };
}).sort((a, b) => a.names.length - b.names.length);

/** Anything unknown, such as what git reported, is passed on as it is. */
export function fromServer(text: string): string {
  for (const m of known) {
    const found = m.test.exec(text);
    if (found) return t(m.key, Object.fromEntries(m.names.map((n, i) => [n, found[i + 1]!])));
  }
  return text;
}
