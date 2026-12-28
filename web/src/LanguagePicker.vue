<script setup lang="ts">
// A searchable dropdown. The full list has about ten thousand entries, so only what
// can be seen is on the page, and more follows while scrolling.
import { computed, nextTick, ref, watch } from "vue";
import { t } from "./i18n";
import { allLanguages, base, languageName, loadLanguages, matches, norm, ownName, searchLanguages, validCode, type Choice } from "./languages";

const props = defineProps<{ id: string; have: string[] }>();
const code = defineModel<string>();
const PAGE = 100;
const query = ref("");
const open = ref(false);
const active = ref(-1);
const limit = ref(PAGE);
const list = ref<HTMLElement>();
const titles = { yours: "languages.yours", common: "languages.common", special: "languages.special", all: "languages.all" } as const;

// Codes in the style the project already uses.
const underscore = computed(() => props.have.some(c => c.includes("_")) && !props.have.some(c => c.includes("-")));
const spell = (c: string) => (underscore.value ? c.replaceAll("-", "_") : c);
const have = computed(() => new Set(props.have.map(norm)));
const found = computed(() => {
  const free = allLanguages.value.filter(c => !have.value.has(norm(c.code)));
  const rows = searchLanguages(free, query.value);
  const typed = query.value.trim();
  if (allLanguages.value.length && validCode(typed) && /[-_@]|^..$|^...$/.test(typed) && !have.value.has(norm(typed)) && !rows.some(r => norm(r.code) === norm(typed)))
    return [{ code: typed, name: "", group: "all", find: "" } as Choice, ...rows];
  return rows;
});
const shown = computed(() => found.value.slice(0, limit.value));
const title = (i: number) => !query.value.trim() && shown.value[i]!.group !== shown.value[i - 1]?.group && t(titles[shown.value[i]!.group]);
const related = computed(() => (code.value ? props.have.filter(c => base(c) === base(code.value!)) : []));
const names = (codes: string[]) => t("languages.related", { languages: codes.map(c => languageName(c)).join(", ") });
// Someone who searches for a language that was added already.
const here = computed(() => {
  return query.value.trim() ? props.have.filter(c => matches(query.value, [c, languageName(c), languageName(c, true)])) : [];
});

watch(query, () => { limit.value = PAGE; active.value = query.value.trim() ? 0 : -1; if (list.value) list.value.scrollTop = 0; });
async function show() {
  if (open.value) return;
  open.value = true;
  await loadLanguages();
  await nextTick();
  list.value?.scrollIntoView({ block: "nearest" });
}
function choose(c: Choice) {
  code.value = c.name ? spell(c.code) : c.code;
  query.value = "";
  open.value = false;
}
function type(e: Event) {
  code.value = undefined;
  query.value = (e.target as HTMLInputElement).value;
  void show();
}
function close() { open.value = false; query.value = ""; }
function more(e: Event) {
  const el = e.target as HTMLElement;
  if (el.scrollTop + el.clientHeight > el.scrollHeight - 600) limit.value += PAGE;
}
async function key(e: KeyboardEvent) {
  if (e.key === "ArrowDown" || e.key === "ArrowUp") {
    e.preventDefault();
    if (!open.value) return show();
    active.value = Math.max(0, Math.min(found.value.length - 1, active.value + (e.key === "ArrowDown" ? 1 : -1)));
    if (active.value >= limit.value - 5) limit.value += PAGE;
    await nextTick();
    list.value?.querySelector(".at")?.scrollIntoView({ block: "nearest" });
  } else if (e.key === "Enter" && open.value) {
    e.preventDefault(); // chooses; the next Enter adds it
    const c = found.value[active.value];
    if (c) choose(c);
  } else if (e.key === "Escape" && open.value) { e.preventDefault(); close(); }
}
</script>

<template>
  <div class="picker" @focusout="close">
    <input :id="id" :value="code ? languageName(code) : query" type="text" role="combobox" autocomplete="off" spellcheck="false" required aria-autocomplete="list"
      :aria-expanded="open" :aria-controls="id + '-list'" :aria-activedescendant="open && active >= 0 ? `${id}-${active}` : undefined" :placeholder="t('languages.search')"
      @focus="loadLanguages" @click="show" @input="type" @keydown="key" />
    <ul v-show="open" :id="id + '-list'" ref="list" role="listbox" :aria-label="t('languages.choose')" @scroll.passive="more" @mousedown.prevent>
      <template v-for="(c, i) in open ? shown : []" :key="c.group + c.code">
        <li v-if="title(i)" role="presentation" class="title">{{ title(i) }}</li>
        <li :id="`${id}-${i}`" role="option" :aria-selected="i === active" :class="{ at: i === active }" @click="choose(c)">
          <template v-if="c.name"><span>{{ c.name }} <small :lang="c.code.split('@')[0]">{{ ownName(c.code) }}</small></span><code>{{ spell(c.code) }}</code></template>
          <template v-else>{{ t("languages.use_code", { code: c.code }) }}</template>
        </li>
      </template>
      <li v-if="allLanguages.length && !found.length && here.length" role="presentation" class="title">{{ names(here) }}</li>
      <li v-else-if="allLanguages.length && !found.length" role="presentation" class="title">{{ t("languages.none_found", { example: "en@pirate" }) }}</li>
      <li v-else-if="!allLanguages.length" role="presentation" class="title">{{ t("languages.loading") }}</li>
    </ul>
    <small v-if="related.length" class="quiet">{{ names(related) }}</small>
  </div>
</template>
