// Facts about language codes, and choices kept in this browser.
import { ref, watch } from "vue";

/** A code the browser's Intl functions accept. */
export const intlTag = (code: string) => {
  const t = code.replaceAll("_", "-").split("@")[0]!;
  try { return Intl.getCanonicalLocales(t)[0]!; } catch { return "en"; }
};
const rtl = ["Arab", "Hebr", "Thaa", "Syrc", "Nkoo", "Adlm", "Rohg", "Mand", "Samr", "Mend", "Aran"];
export const dir = (code: string) => (code.endsWith("@arabic") || rtl.includes(new Intl.Locale(intlTag(code)).maximize().script ?? "") ? "rtl" : "ltr");

/** A choice kept in this browser. Storage can be blocked, as in a sandbox. */
export function remembered(name: string, initial: string) {
  let v = initial;
  try { v = localStorage.getItem("ht:" + name) ?? initial; } catch { /* use the default */ }
  const r = ref(v);
  watch(r, x => { try { localStorage.setItem("ht:" + name, x); } catch { /* not kept */ } });
  return r;
}
