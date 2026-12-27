// Characters that are awkward to type, offered as buttons above the translation.
import { intlTag } from "./state";

export interface Char { text: string; label: string; name: string }
const names: Record<string, string> = {
  "\u00a0": "Non-breaking space", "\u202f": "Narrow non-breaking space", "…": "Ellipsis", "–": "En dash", "—": "Em dash", "’": "Apostrophe",
  "\u200e": "Left-to-right mark", "\u200f": "Right-to-left mark", "\u200c": "Zero-width non-joiner", "\u2011": "Non-breaking hyphen",
  "¿": "Opening question mark", "¡": "Opening exclamation mark", "·": "Middle dot", "،": "Arabic comma", "؛": "Arabic semicolon", "؟": "Arabic question mark",
  "״": "Gershayim", "׳": "Geresh", "、": "Ideographic comma", "。": "Ideographic full stop", "，": "Full-width comma",
};
// What cannot be seen on a button gets a short name instead.
const labels: Record<string, string> = { "\u00a0": "nbsp", "\u202f": "thin nbsp", "\u200e": "LRM", "\u200f": "RLM", "\u200c": "ZWNJ", "\u2011": "nb‑" };

const common = ["…", "–", "—", "\u00a0", "\u2011"];
const english = "“”‘’";
const groups: [string, string][] = [
  ["de cs sk sl lt is et lb hsb bg mk", "„“‚‘’"],
  ["pl ro hr sr bs hu", "„”«»’"],
  ["nl af", "“”‘’„"],
  ["fr", "«»“”’\u202f"],
  ["es gl", "«»“”¿¡"],
  ["ca", "«»“”·’"],
  ["it pt", "«»“”’"],
  ["ru uk be kk", "«»„“’"],
  ["nb nn no el sq hy az eu", "«»“”’"],
  ["da", "»«„“’"],
  ["sv fi", "”’»«"],
  ["ja", "「」『』、。"],
  ["zh", "“”「」《》，。"],
  ["ar ckb ur ps", "«»“”،؛؟\u200f\u200e"],
  ["fa", "«»،؛؟\u200c\u200f\u200e"],
  ["he yi", "“”״׳\u200f\u200e"],
];

export function characters(locale: string): Char[] {
  const lang = intlTag(locale).split("-")[0]!;
  const own = groups.find(([langs]) => langs.split(" ").includes(lang))?.[1] ?? english;
  return [...common, ...own].map(text => ({ text, label: labels[text] ?? text, name: names[text] ?? "Quotation mark" }));
}
