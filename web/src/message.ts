// Instant feedback while typing. The server checks again, more strictly, on save.
import { parse, TYPE, type MessageFormatElement } from "@formatjs/icu-messageformat-parser";
import { IntlMessageFormat } from "intl-messageformat";
import type { Issue } from "./api";
import { t, type Key } from "./i18n";
import { intlTag } from "./locale";

type Syntax = "icu" | "vue-i18n";
interface Shape { args: Map<string, "text" | "number" | string[]>; error?: Key }

const REASONS: Record<string, Key> = {
  EXPECT_ARGUMENT_CLOSING_BRACE: "server.unclosed",
  UNCLOSED_QUOTE_IN_ARGUMENT_STYLE: "checks.quote",
  EMPTY_ARGUMENT: "server.no_name",
  MALFORMED_ARGUMENT: "checks.malformed",
  MISSING_OTHER_CLAUSE: "checks.no_other",
  INVALID_ARGUMENT_TYPE: "checks.type",
  EXPECT_PLURAL_ARGUMENT_SELECTOR_FRAGMENT: "checks.option_braces",
  EXPECT_SELECT_ARGUMENT_SELECTOR_FRAGMENT: "checks.option_braces",
  UNCLOSED_TAG: "checks.tag_unclosed",
  INVALID_TAG: "checks.tag_incomplete",
  UNMATCHED_CLOSING_TAG: "server.closing_tag",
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
    return { args, error: REASONS[code] ?? "checks.invalid" };
  }
}

function vue(text: string): Shape {
  const args: Shape["args"] = new Map();
  const bare = text.replace(/\{\s*'(?:\\.|[^'\\])*'\s*\}/g, "");
  for (const m of bare.matchAll(/\{\s*([\w$-]+)\s*\}/g)) args.set(m[1]!, "text");
  const rest = bare.replace(/\{\s*[\w$-]+\s*\}/g, "");
  return { args, error: /[{}]/.test(rest) ? "checks.vue_brace" : undefined };
}

export function check(source: string, text: string, syntax: Syntax): Issue[] {
  if (!text) return [];
  const own = shape(text, syntax);
  if (own.error) return [{ error: true, text: t(own.error) }];
  const s = shape(source, syntax);
  if (s.error) return [];
  const plural = syntax === "vue-i18n" && source.includes("|");
  const out: Issue[] = [];
  for (const a of own.args.keys()) {
    if (!s.args.has(a) && !(plural && (a === "count" || a === "n"))) out.push({ error: true, text: t("server.arg_unknown", { name: a }) });
  }
  for (const a of s.args.keys()) if (!own.args.has(a)) out.push({ error: false, text: t("server.arg_missing", { name: a }) });
  return out;
}

export type Part = { text: string; arg: boolean };
/** Splits out simple placeholders, so they can be shown apart from the words. */
export function parts(text: string): Part[] {
  return text.split(/(\{\s*[\w$-]+\s*\})/).filter(Boolean).map(x => ({ text: x, arg: /^\{\s*[\w$-]+\s*\}$/.test(x) }));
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
