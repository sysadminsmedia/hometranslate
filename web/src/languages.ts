// Names of languages, and the list to choose a new one from. languages.json has
// every language of ISO 639 and is only loaded once something needs it.
import { computed, shallowRef } from "vue";
import { language, t } from "./i18n";
import { intlTag } from "./locale";

interface Standard { names: Record<string, string>; also: Record<string, string>; own: Record<string, string>; variants: Record<string, string> }
const standard = shallowRef<Standard>();
let loading: Promise<unknown> | undefined;
/** Fetches the full list. Whatever shows a name updates by itself. */
export const loadLanguages = () =>
  (loading ??= import("./languages.json").then(m => { standard.value = m.default as unknown as Standard; }, () => { loading = undefined; }));

const formats = new Map<string, Intl.DisplayNames>();
function display(tag: string, type: "language" | "region" | "script", of: string) {
  const id = `${tag} ${type}`;
  if (!formats.has(id)) formats.set(id, new Intl.DisplayNames([tag, "en"], { type, fallback: "none", languageDisplay: "standard" }));
  return formats.get(id)!.of(of);
}

// What follows the "@" in codes that go beyond the standards.
const extras: Record<string, () => string> = {
  pirate: () => t("languages.v_pirate"), lolcat: () => t("languages.v_lolcat"), upsidedown: () => t("languages.v_upsidedown"), piglatin: () => t("languages.v_piglatin"),
  formal: () => t("languages.v_formal"), informal: () => t("languages.v_informal"), easy: () => t("languages.v_easy"), latin: () => t("languages.v_latin"),
  cyrillic: () => t("languages.v_cyrillic"), arabic: () => t("languages.v_arabic"), valencia: () => t("languages.v_valencia"), ijekavian: () => t("languages.v_ijekavian"),
};

/** A language's name in the site's language, or with inIts in that language itself. */
export function languageName(code: string, inIts = false): string {
  const [plain, extra] = code.split("@") as [string, string?];
  if (extra) {
    const name = languageName(plain, inIts);
    return `${name} (${(!inIts && Object.hasOwn(extras, extra) && extras[extra]!()) || extra.charAt(0).toUpperCase() + extra.slice(1)})`;
  }
  try {
    const tag = Intl.getCanonicalLocales(plain.replaceAll("_", "-"))[0]!;
    const { language: base, script, region } = new Intl.Locale(tag);
    const wide: Record<string, string> = { "001": t("languages.v_world"), 150: t("languages.v_europe") };
    const parts = (site: string) => [script && (display(site, "script", script) ?? script), region && (display(site, "region", region) ?? wide[region] ?? region)].filter(Boolean).join(", ");
    const capital = (s: string) => (inIts ? s.charAt(0).toLocaleUpperCase(tag) + s.slice(1) : s);
    // A browser that does not speak a language would answer in another one.
    // Browsers take some languages for a bigger relative, such as Tosk for Albanian.
    const asked = plain.split(/[-_]/)[0]!.toLowerCase();
    const exact = asked === base || !Object.hasOwn(standard.value?.names ?? {}, asked);
    if (asked !== base && !standard.value) void loadLanguages();
    const speaks = !inIts || new Intl.Locale(new Intl.DisplayNames(tag, { type: "language" }).resolvedOptions().locale).language === base;
    const site = inIts && speaks ? tag : intlTag(language.value);
    if (exact && speaks && display(site, "language", base)) {
      const plainName = display(site, "language", base)!;
      const name = display(site, "language", tag);
      // Not every browser has a name for every region, and some then leave it out.
      if (name && (name !== plainName || !(script || region))) return capital(name);
      return `${capital(plainName)} (${parts(site)})`;
    }
    if (!standard.value) void loadLanguages();
    const from = inIts ? standard.value?.own : standard.value?.names;
    if (inIts && !(from && Object.hasOwn(from, asked))) return languageName(code);
    const name = from && Object.hasOwn(from, asked) ? capital(from[asked]!) : undefined;
    if (!name) return code;
    return script || region ? `${name} (${parts(site)})` : name;
  } catch { return code; }
}

/** The name in the language itself, or "" when that says nothing new. */
export const ownName = (code: string) => { const n = languageName(code, true); return n === code || n === languageName(code) ? "" : n; };

// Languages software is most often translated into.
const common = `af am ar az be bg bn bs ca cs cy da de de-AT de-CH el en en-AU en-CA en-GB en-US eo es es-419 es-AR es-ES es-MX et eu fa fi fil fr
  fr-BE fr-CA fr-CH ga gl gu he hi hr hu hy id is it ja ka kk km kn ko ku ky lb lo lt lv mk ml mn mr ms my nb ne nl nl-BE nn pa pl pt pt-BR pt-PT
  ro ru si sk sl sq sr sr-Latn sv sw ta te th tr uk ur uz vi zh-CN zh-HK zh-TW zu`.split(/\s+/);

// Jokes, tones of voice and test languages, which no standard lists.
const special = `en@pirate en@lolcat en@upsidedown en@piglatin de@formal de@informal de@easy es@formal es@informal fr@formal fr@informal it@formal it@informal
  nl@formal nl@informal pl@formal pl@informal pt@formal pt@informal ca@valencia sr@latin sr@cyrillic sr@ijekavian uz@latin uz@cyrillic be@latin
  tt@latin kk@latin ku@arabic en-XA ar-XB`.split(/\s+/);

export const norm = (c: string) => c.toLowerCase().replaceAll("_", "-");
export const base = (c: string) => norm(c).split(/[-@]/)[0]!;
const fold = (s: string) => s.normalize("NFD").replace(/\p{M}/gu, "").toLowerCase();

const words = (s: string) => fold(s).split(/[\s(),;/]+/).filter(Boolean);
/** Whether these texts contain every word of a search, in any order. */
export function matches(query: string, texts: string[]) {
  const all = texts.flatMap(words);
  return words(query).every(q => all.some(w => w.includes(q)));
}

export interface Choice { code: string; name: string; group: "yours" | "common" | "special" | "all"; find: string }

/** Every language there is, in the order to show them. */
export const allLanguages = computed<Choice[]>(() => {
  const s = standard.value;
  if (!s) return [];
  const mine = new Set(navigator.languages.flatMap(l => [norm(l), base(l)]));
  const often = new Set(common.map(norm));
  const codes = Object.keys(s.names).flatMap(c => [c, ...(s.variants[c]?.split(" ") ?? []).map(v => `${c}-${v}`)]);
  const row = (code: string, group: Choice["group"]): Choice => {
    const b = base(code);
    const name = languageName(code);
    // Also found by its own name, its English ones, and what people call Chinese.
    const chinese = b === "zh" && (new Intl.Locale(code).maximize().script === "Hant" ? "traditional" : "simplified");
    return { code, name, group, find: ` ${words([name, s.own[b], s.names[b], s.also[b], chinese || "", code].join(" ")).join(" ")}` };
  };
  const rows = codes.map(c => row(c, mine.has(norm(c)) ? "yours" : often.has(norm(c)) ? "common" : "all"));
  const order = new Intl.Collator(intlTag(language.value)).compare;
  rows.sort((a, b) => order(a.name, b.name));
  const of = (g: Choice["group"]) => rows.filter(r => r.group === g);
  return [...of("yours"), ...of("common"), ...special.map(c => row(c, "special")), ...of("all")];
});

/** Searches the list, for words in any order. The best matches come first. */
export function searchLanguages(list: Choice[], query: string) {
  const parts = words(query);
  if (!parts.length) return list;
  const code = norm(query.trim());
  const group = { yours: 0, common: 0, special: 1, all: 1 };
  const score = (c: Choice) => {
    const own = norm(c.code);
    if (own === code) return 0;
    const name = fold(c.name);
    if (name === parts.join(" ")) return 1;
    if (own.startsWith(code + "-") || own.startsWith(code + "@")) return 2;
    // A word that starts like this beats one that only contains it.
    return (parts.every(p => c.find.includes(" " + p)) ? 3 : 7) + (name.startsWith(parts[0]!) ? 0 : 2) + group[c.group];
  };
  return list.filter(c => parts.every(p => c.find.includes(p)) || norm(c.code).startsWith(code))
    .map(c => [score(c), c] as const).sort((a, b) => a[0] - b[0]).map(x => x[1]);
}

export const validCode = (c: string) => c.length <= 35 && /^[A-Za-z]{2,3}([-_@][A-Za-z0-9]{1,8})*$/.test(c);
