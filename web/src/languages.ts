import { language } from "./i18n";
import { intlTag } from "./locale";
import { languageName } from "./state";

// Languages software is commonly translated into, and the regional forms that
// differ enough to be translated separately. Anything else can be typed in.
const plain = `af am ar as ast az be bg bn br brx bs ca ceb ckb co cs cy da de dv dz el en eo es et eu fa fi fil fo fr fur fy
  ga gd gl gn gu ha haw he hi hr hsb hu hy ia id ig is it ja jv ka kab kk km kmr kn ko kok ky la lb lo lt lv mai mg mi mk ml mn
  mr ms mt my nb ne nl nn nso oc or pa pl ps pt qu rm ro ru rw sa sc sd si sk sl sm sn so sq sr st su sv sw szl ta te tg th ti
  tk tn to tr ts tt ug uk ur uz vi wo xh yi yo zu`.split(/\s+/);
const regional = `ar-EG ar-MA de-AT de-CH en-AU en-CA en-GB es-419 es-AR es-MX fr-BE fr-CA fr-CH it-CH nl-BE pt-BR pt-PT
  sr-Latn uz-Cyrl zh-CN zh-HK zh-TW`.split(/\s+/);

const norm = (c: string) => c.toLowerCase().replaceAll("_", "-");
const base = (c: string) => norm(c).split(/[-@]/)[0]!;

/** Languages a project does not have yet, as codes in the style it already uses. */
export function missingLanguages(have: string[], source: string) {
  const all = [...have, source];
  const codes = new Set(all.map(norm));
  // "af" is covered by "af-ZA", but "en@pirate" does not cover "en".
  const bases = new Set(all.filter(c => !c.includes("@")).map(base));
  const underscore = have.some(c => c.includes("_")) && !have.some(c => c.includes("-"));
  const rows = [...plain.filter(c => !bases.has(c)), ...regional.filter(c => !codes.has(norm(c)))]
    .map(c => {
      const own = languageName(c, true);
      const name = languageName(c);
      return { code: underscore ? c.replace("-", "_") : c, label: own && own !== name && own !== c ? `${name} / ${own}` : name };
    })
    .sort((a, b) => a.label.localeCompare(b.label, intlTag(language.value)));
  const mine = new Set(navigator.languages.flatMap(l => [norm(l), base(l)]));
  const yours = rows.filter(r => mine.has(norm(r.code)));
  return { yours, others: rows.filter(r => !yours.includes(r)) };
}
