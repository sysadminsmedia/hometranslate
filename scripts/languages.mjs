// Writes web/src/languages.json: every living, extinct and constructed language of
// ISO 639, and the regions and scripts each is used with. Run it now and then to
// pick up changes to the standards:
//   node scripts/languages.mjs
// Languages come from IANA's registry, which follows ISO 639 and prefers the short
// code where there is one. Regions come from the Unicode CLDR.
import { writeFile } from "node:fs/promises";

const get = async url => {
  const r = await fetch(url);
  if (!r.ok) throw new Error(`${url}: ${r.status}`);
  return r.text();
};
const cldr = async file => JSON.parse(await get(`https://raw.githubusercontent.com/unicode-org/cldr-json/main/cldr-json/cldr-core/${file}.json`));
const [registry, territories, available] = await Promise.all([
  get("https://www.iana.org/assignments/language-subtag-registry/language-subtag-registry"),
  cldr("supplemental/territoryInfo"), cldr("availableLocales"),
]);

const names = {};
// Other names to find a language by: the registry's, and a few it lacks.
const also = { fa: "Farsi", zh: "Mandarin" };
for (const record of registry.replace(/\n +/g, " ").split("\n%%\n")) {
  const field = n => record.match(new RegExp(`^${n}: (.*)$`, "m"))?.[1];
  const code = field("Subtag");
  if (field("Type") !== "language" || field("Deprecated") || code.includes("..")) continue;
  // Groups of languages and "undetermined" are nothing to translate into.
  if (["collection", "special"].includes(field("Scope")) || code === "zxx") continue;
  names[code] = field("Description");
  const more = [...record.matchAll(/^Description: (.*)$/gm)].slice(1).map(m => m[1]);
  if (more.length) also[code] = [also[code], ...more].filter(Boolean).join("; ");
}

const variants = {};
const add = tag => {
  const l = new Intl.Locale(tag.replaceAll("_", "-"));
  if (!names[l.language] || !(l.region || l.script)) return;
  // zh-Hant-TW is known as zh-TW: leave out a script that goes without saying.
  const short = [l.language, l.region].filter(Boolean).join("-");
  const implied = l.script && new Intl.Locale(short).maximize().script === l.script;
  const rest = [implied && l.region ? undefined : l.script, l.region].filter(Boolean).join("-");
  (variants[l.language] ??= new Set()).add(rest);
};
for (const [region, info] of Object.entries(territories.supplemental.territoryInfo)) {
  if (region === "ZZ") continue;
  for (const l of Object.keys(info.languagePopulation ?? {})) add(`${l}-${region}`);
}
for (const tag of available.availableLocales.full) if (!/[a-z\d]{5,}/.test(tag)) add(tag);

// CLDR files Northern Kurdish under Kurdish, which is mostly that.
variants.kmr ??= variants.ku;

const own = {};
for (const code of Object.keys(names)) {
  if (!Intl.DisplayNames.supportedLocalesOf(code).length) continue;
  const n = new Intl.DisplayNames(code, { type: "language", fallback: "none" }).of(code);
  if (n) own[code] = n;
}
const sorted = o => Object.fromEntries(Object.entries(o).sort(([a], [b]) => (a < b ? -1 : 1)));
const out = { names: sorted(names), also: sorted(also), own: sorted(own), variants: sorted(Object.fromEntries(Object.entries(variants).map(([k, v]) => [k, [...v].sort().join(" ")]))) };
await writeFile(new URL("../web/src/languages.json", import.meta.url), JSON.stringify(out, null, 0).replaceAll('","', '",\n"').replaceAll("},", "},\n") + "\n");
console.log(`${Object.keys(names).length} languages, ${Object.values(variants).reduce((n, v) => n + v.size, 0)} regional versions, ${Object.keys(own).length} names of their own`);
