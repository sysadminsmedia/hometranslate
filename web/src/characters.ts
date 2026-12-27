// Characters that are awkward to type, offered as buttons above the translation.
import { t, type Key } from "./i18n";
import { intlTag } from "./locale";

export interface Char { text: string; label: string; name: string }
const names: Record<string, Key> = {
  "\u00a0": "characters.nbsp", "\u202f": "characters.thin_nbsp", "…": "characters.ellipsis", "–": "characters.en_dash", "—": "characters.em_dash", "’": "characters.apostrophe",
  "\u200e": "characters.lrm", "\u200f": "characters.rlm", "\u200c": "characters.zwnj", "\u2011": "characters.nb_hyphen",
  "¿": "characters.question_open", "¡": "characters.exclamation_open", "·": "characters.middle_dot", "،": "characters.arabic_comma", "؛": "characters.arabic_semicolon", "؟": "characters.arabic_question",
  "״": "characters.gershayim", "׳": "characters.geresh", "、": "characters.ideographic_comma", "。": "characters.ideographic_stop", "，": "characters.fullwidth_comma",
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
  return [...common, ...own].map(text => ({ text, label: labels[text] ?? text, name: t(names[text] ?? "characters.quotation_mark") }));
}
