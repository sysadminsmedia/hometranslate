// Facts about language codes, and choices kept in this browser.
import { ref, watch } from "vue";

/** A code the browser's Intl functions accept. */
export const intlTag = (code: string) => {
  const t = code.replaceAll("_", "-").split("@")[0]!;
  try { return Intl.getCanonicalLocales(t)[0]!; } catch { return "en"; }
};
export const dir = (code: string) => (["ar", "he", "fa", "ur", "ckb", "ps", "dv", "yi"].includes(intlTag(code).split("-")[0]!) ? "rtl" : "ltr");

/** A choice kept in this browser. Storage can be blocked, as in a sandbox. */
export function remembered(name: string, initial: string) {
  let v = initial;
  try { v = localStorage.getItem("ht:" + name) ?? initial; } catch { /* use the default */ }
  const r = ref(v);
  watch(r, x => { try { localStorage.setItem("ht:" + name, x); } catch { /* not kept */ } });
  return r;
}
