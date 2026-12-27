// Instant feedback while typing. The server checks again, more strictly, on save.
import { parse, TYPE, type MessageFormatElement } from "@formatjs/icu-messageformat-parser";
import { IntlMessageFormat } from "intl-messageformat";
import type { Issue } from "./api";
import { intlTag } from "./state";

type Syntax = "icu" | "vue-i18n";
interface Shape { args: Map<string, "text" | "number" | string[]>; error?: string }

const REASONS: Record<string, string> = {
  EXPECT_ARGUMENT_CLOSING_BRACE: "A “{” is never closed.",
  UNCLOSED_QUOTE_IN_ARGUMENT_STYLE: "A quote is never closed.",
  EMPTY_ARGUMENT: "“{}” has no name in it.",
  MALFORMED_ARGUMENT: "A placeholder is malformed.",
  MISSING_OTHER_CLAUSE: "Every plural or select needs an “other” option.",
  INVALID_ARGUMENT_TYPE: "That is not a placeholder type.",
  EXPECT_PLURAL_ARGUMENT_SELECTOR_FRAGMENT: "A plural option needs its text in braces.",
  EXPECT_SELECT_ARGUMENT_SELECTOR_FRAGMENT: "A select option needs its text in braces.",
  UNCLOSED_TAG: "A tag is never closed.",
  INVALID_TAG: "A tag is incomplete. To show HTML, quote it like '<b>'.",
  UNMATCHED_CLOSING_TAG: "A closing tag has no opening tag. To show HTML, quote it like '</b>'.",
};

const cache = new Map<string, Shape>();
export function shape(text: string, syntax: Syntax): Shape {
  const id = syntax + text;
  let s = cache.get(id);
  if (!s) {
    s = syntax === "icu" ? icu(text) : vue(text);
    if (cache.size > 5000) cache.clear();
    cache.set(id, s);
  }
  return s;
}

function icu(text: string): Shape {
  const args: Shape["args"] = new Map();
  const walk = (els: MessageFormatElement[]) => {
    for (const e of els) {
      if (e.type === TYPE.literal || e.type === TYPE.pound) continue;
      if (e.type === TYPE.tag) { walk(e.children); continue; }
      if (e.type === TYPE.plural) args.set(e.value, "number");
      else if (e.type === TYPE.select) args.set(e.value, Object.keys(e.options));
      else if (!args.has(e.value)) args.set(e.value, e.type === TYPE.number ? "number" : "text");
      if (e.type === TYPE.plural || e.type === TYPE.select) Object.values(e.options).forEach(o => walk(o.value));
    }
  };
  try {
    walk(parse(text));
    return { args };
  } catch (e) {
    const code = String((e as Error).message);
    return { args, error: REASONS[code] ?? "This is not valid ICU message syntax." };
  }
}

function vue(text: string): Shape {
  const args: Shape["args"] = new Map();
  const bare = text.replace(/\{\s*'(?:\\.|[^'\\])*'\s*\}/g, "");
  for (const m of bare.matchAll(/\{\s*([\w$-]+)\s*\}/g)) args.set(m[1]!, "text");
  const rest = bare.replace(/\{\s*[\w$-]+\s*\}/g, "");
  return { args, error: /[{}]/.test(rest) ? "A brace is unmatched. To show one, write {'{'}." : undefined };
}

export function check(source: string, text: string, syntax: Syntax): Issue[] {
  if (!text) return [];
  const t = shape(text, syntax);
  if (t.error) return [{ error: true, text: t.error }];
  const s = shape(source, syntax);
  if (s.error) return [];
  const plural = syntax === "vue-i18n" && source.includes("|");
  const out: Issue[] = [];
  for (const a of t.args.keys()) {
    if (!s.args.has(a) && !(plural && (a === "count" || a === "n"))) out.push({ error: true, text: `{${a}} is not in the source text, so the app has no value for it.` });
  }
  for (const a of s.args.keys()) if (!t.args.has(a)) out.push({ error: false, text: `{${a}} from the source text is missing.` });
  return out;
}

export type Part = { text: string; arg: boolean };
/** Splits out simple placeholders, so they can be shown apart from the words. */
export function parts(text: string): Part[] {
  return text.split(/(\{\s*[\w$-]+\s*\})/).filter(Boolean).map(t => ({ text: t, arg: /^\{\s*[\w$-]+\s*\}$/.test(t) }));
}

/** Example renderings: one per plural form the language has, or per option. */
export function examples(text: string, code: string, syntax: Syntax): { when: string; text: string }[] {
  if (syntax !== "icu" || !text) return [];
  const s = shape(text, "icu");
  if (s.error || !s.args.size) return [];
  const tag = intlTag(code);
  const base: Record<string, unknown> = {};
  for (const [name, kind] of s.args) base[name] = kind === "number" ? 3 : Array.isArray(kind) ? kind[0] : name;
  const fmt = (values: object) => {
    try { return String(new IntlMessageFormat(text, tag).format(values as any)); } catch { return null; }
  };
  const vary = [...s.args].find(([, k]) => k !== "text");
  if (!vary) return [];
  const [name, kind] = vary;
  let cases: [string, unknown][];
  if (Array.isArray(kind)) cases = kind.map(k => [k, k]);
  else {
    const rules = new Intl.PluralRules(tag);
    const seen = new Map<string, number>();
    for (const n of [1, 2, 3, 5, 11, 21, 100, 0, 1.5, 1000000]) if (!seen.has(rules.select(n))) seen.set(rules.select(n), n);
    if (![...seen.values()].includes(0)) seen.set("zero-ish", 0);
    cases = [...seen.values()].sort((a, b) => a - b).map(n => [String(n), n]);
  }
  return cases.map(([when, v]) => ({ when: `${name} = ${when}`, text: fmt({ ...base, [name]: v }) ?? "" })).filter(e => e.text);
}
