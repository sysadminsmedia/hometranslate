<script setup lang="ts">
// Everything about the text being translated. Both views use it: under the app
// in one, in the middle of the list in the other.
import { computed, ref, watch } from "vue";
import { characters } from "./characters";
import { api, type Change, type Issue, type Project, type Str } from "./api";
import { Rich, t } from "./i18n";
import { dir, intlTag } from "./locale";
import { examples, parts, shape } from "./message";
import { languageName } from "./languages";
import { ago, me } from "./state";

const props = defineProps<{ info: Project; locale: string; s: Str; strings: Str[]; drafted: boolean; issues: Issue[]; usages: { file: string; line: number }[]; canApprove: boolean }>();
const text = defineModel<string>("text", { required: true });
const history = defineModel<boolean>("history", { required: true });
const emit = defineEmits<{ put: [value: string | null, approve: boolean]; save: [next: boolean, approve: boolean]; discard: [] }>();

const field = ref<HTMLTextAreaElement>();
defineExpose({ focus: () => field.value?.focus({ preventScroll: true }) });

const isMain = computed(() => props.locale === props.info.source);
const may = computed(() => !!me.user && !isMain.value);
const blocked = computed(() => props.issues.some(i => i.error));
const args = computed(() => [...shape(props.s.source, props.info.syntax).args.keys()]);
const samples = computed(() => (blocked.value ? [] : examples(text.value || props.s.source, text.value ? props.locale : props.info.source, props.info.syntax)));
const twins = computed(() => {
  const seen = new Set<string>([text.value]);
  return props.strings.filter(o => o.key !== props.s.key && o.value && o.source.toLowerCase() === props.s.source.toLowerCase() && !seen.has(o.value) && seen.add(o.value));
});
const waiting = computed(() => props.info.approvals && props.s.pending && !props.s.approvedBy);
const short = (f: string) => f.split("/").slice(-2).join("/");

const chars = computed(() => characters(props.locale));
function insert(what: string) {
  const el = field.value!;
  el.focus();
  // Deprecated, but the only way that keeps the field's own undo working.
  if (!document.execCommand("insertText", false, what)) el.setRangeText(what, el.selectionStart, el.selectionEnd, "end");
  text.value = el.value;
}

const changes = ref<Change[]>();
watch(() => [props.s.key, props.s.version, history.value], async () => {
  if (!history.value) return;
  const { key, version } = props.s;
  const h = await api.history(props.info.slug, props.locale, key).catch(() => []);
  if (key === props.s.key && version === props.s.version) changes.value = h;
}, { immediate: true });
watch(() => props.s.key, () => { changes.value = undefined; });
</script>

<template>
  <section class="edit" :aria-label="t('panel.translation')">
    <div class="col">
      <h2>{{ languageName(info.source) }}</h2>
      <p class="source" :lang="info.source" :dir="dir(info.source)"><template v-for="(p, i) in parts(s.source)" :key="i"><code v-if="p.arg">{{ p.text }}</code><template v-else>{{ p.text }}</template></template></p>
      <p v-if="s.sourceAt !== undefined" class="notice">
        <Rich k="panel.source_changed" :values="{ language: languageName(info.source), text: s.sourceAt }" />
        <button v-if="may && !drafted" @click="emit('put', s.value, false)">{{ t("panel.still_right") }}</button>
      </p>
      <p class="where">
        <span class="key">{{ s.key }}</span>
        <template v-for="u in usages.slice(0, 3)" :key="u.file + u.line">
          <a v-if="info.codeUrl" :href="`${info.codeUrl}${u.file}#L${u.line}`" target="_blank" rel="noopener">{{ short(u.file) }}</a>
          <span v-else :title="`${u.file}:${u.line}`">{{ short(u.file) }}</span>
        </template>
      </p>
    </div>
    <div class="col">
      <div class="over">
        <h2><label for="translation">{{ languageName(locale) }}</label></h2>
        <div v-if="may" class="chars" role="group" :aria-label="t('panel.special_characters')">
          <button v-for="c in chars" :key="c.text" :title="c.name" :aria-label="c.name" :class="{ word: c.label.length > 2 }" @mousedown.prevent @click="insert(c.text)">{{ c.label }}</button>
        </div>
      </div>
      <div v-if="s.conflict" class="notice">
        {{ t("panel.conflict") }}
        <q :lang="intlTag(locale)">{{ s.upstream ?? t("panel.removed") }}</q>
        <span v-if="may" class="actions"><button @click="emit('put', s.value, canApprove)">{{ t("panel.keep_ours") }}</button><button @click="emit('put', s.upstream ?? null, false)">{{ t("panel.use_theirs") }}</button></span>
      </div>
      <div v-else-if="waiting" class="notice">
        {{ !s.by || !s.at ? t("panel.waiting") : t(s.value === null ? "panel.removed_waiting" : "panel.written_waiting", { name: s.by, when: ago(s.at) }) }}
        <template v-if="s.upstream !== undefined">{{ t("panel.until_then") }} <q :lang="intlTag(locale)">{{ s.upstream }}</q></template>
        <span v-if="may && !drafted" class="actions"><button @click="emit('put', s.upstream ?? null, false)">{{ s.upstream === undefined ? t("panel.remove") : t("panel.go_back") }}</button></span>
      </div>
      <p v-else-if="isMain" class="notice">{{ t("panel.main_language") }}</p>
      <p v-else-if="info.approvals && s.pending" class="notice">{{ t("panel.approved", { name: s.approvedBy }) }}</p>
      <textarea id="translation" ref="field" v-model="text" :lang="intlTag(locale)" :dir="dir(locale)" :readonly="!may" :aria-invalid="blocked" aria-describedby="issues" spellcheck="true"
        :placeholder="may ? t('panel.type_here') : t('app.sign_in_first')"></textarea>
      <ul v-if="issues.length" id="issues" class="issues"><li v-for="i in issues" :key="i.text" :class="{ bad: i.error }">{{ i.text }}</li></ul>
      <div v-if="may" class="actions">
        <button class="main" :disabled="blocked" title="Ctrl Enter" @click="emit('save', true, canApprove)">{{ canApprove ? t("panel.approve_next") : t("panel.save_next") }}</button>
        <button v-if="canApprove && drafted" :disabled="blocked" @click="emit('save', true, false)">{{ t("panel.save_only") }}</button>
        <button v-if="drafted" @click="emit('discard')">{{ t("panel.discard") }}</button>
        <span v-if="args.length" class="args">{{ t("panel.insert") }}{{ " " }}<button v-for="a in args" :key="a" @mousedown.prevent @click="insert(`{${a}}`)">{{ "{" + a + "}" }}</button></span>
      </div>
    </div>
    <aside class="col help">
      <template v-if="samples.length">
        <h2>{{ t("panel.how_it_reads") }}</h2>
        <dl><template v-for="e in samples" :key="e.when"><dt>{{ e.when }}</dt><dd :lang="intlTag(locale)">{{ e.text }}</dd></template></dl>
      </template>
      <template v-if="twins.length && may">
        <h2>{{ t("panel.same_elsewhere") }}</h2>
        <button v-for="o in twins" :key="o.key" class="use" :title="o.key" @click="text = o.value!">{{ o.value }}</button>
      </template>
      <details :open="history" @toggle="history = ($event.target as HTMLDetailsElement).open">
        <summary>{{ t("panel.history") }}</summary>
        <p v-if="changes && !changes.length" class="quiet">{{ t("panel.no_changes") }}</p>
        <ol><li v-for="c in changes" :key="c.at"><q>{{ c.value ?? t("panel.cleared") }}</q> <small>{{ c.by ?? t("panel.repository") }}, {{ ago(c.at) }}</small></li></ol>
      </details>
    </aside>
  </section>
</template>
