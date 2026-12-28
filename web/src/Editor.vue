<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, reactive, ref, shallowRef, watch } from "vue";
import { useRoute, useRouter } from "vue-router";
import { api, ApiError, type Keys, type Project, type Str } from "./api";
import { t, type Key } from "./i18n";
import { remembered } from "./locale";
import { check } from "./message";
import Panel from "./Panel.vue";
import Preview from "./Preview.vue";
import Row from "./Row.vue";
import { languageName } from "./languages";
import { me, on, toast } from "./state";

const props = defineProps<{ project: string; locale: string }>();
const route = useRoute();
const router = useRouter();

const info = shallowRef<Project>();
const keys = shallowRef<Keys>({ usages: {}, preview: { scenes: [], keys: {} } });
const strings = ref<Str[]>([]);
const loading = ref(true);
const error = ref("");
const byKey = computed(() => new Map(strings.value.map(s => [s.key, s])));

// Unsaved text survives moving between strings.
const drafts = reactive(new Map<string, string>());
const selected = ref("");
const current = computed(() => byKey.value.get(selected.value));
const text = computed({
  get: () => drafts.get(selected.value) ?? current.value?.value ?? "",
  set: v => { if (v === (current.value?.value ?? "")) drafts.delete(selected.value); else drafts.set(selected.value, v); },
});

async function load() {
  try {
    const [p, k, s] = await Promise.all([api.project(props.project), api.keys(props.project), api.strings(props.project, props.locale)]);
    info.value = p; keys.value = k; strings.value = s; error.value = "";
  } catch (e) { error.value = (e as Error).message; }
  loading.value = false;
}

// ---- list ---------------------------------------------------------------------
type Filter = "all" | "todo" | "review" | "outdated" | "conflict" | "broken" | "view";
const filter = ref<Filter>("all");
const search = ref("");
const inView = ref(new Set<string>());
const tests: Record<Filter, (s: Str) => boolean> = {
  all: () => true,
  todo: s => !s.value,
  review: s => !!info.value?.approvals && !!s.pending && !s.approvedBy,
  outdated: s => s.sourceAt !== undefined,
  conflict: s => !!s.conflict,
  broken: s => !!s.issues?.some(i => i.error),
  view: s => inView.value.has(s.key),
};
const labels: Record<Filter, Key> = { all: "filters.all", todo: "filters.todo", review: "filters.review", outdated: "filters.outdated", conflict: "filters.conflict", broken: "filters.broken", view: "filters.view" };
const counts = computed(() => Object.fromEntries((Object.keys(tests) as Filter[]).map(f => [f, strings.value.filter(tests[f]).length])) as Record<Filter, number>);
const filters = computed(() => (Object.keys(labels) as Filter[]).filter(f => f === "all" || f === "todo" || f === filter.value || (f === "view" ? !flat.value && info.value?.preview : counts.value[f])));

// Saving a "to do" string must not pull the list out from under the translator,
// so the matches are held until the filter or search changes.
const list = ref<string[]>([]);
function refilter() {
  const q = search.value.trim().toLowerCase();
  list.value = strings.value
    .filter(s => tests[filter.value](s) && (!q || s.source.toLowerCase().includes(q) || s.value?.toLowerCase().includes(q) || s.key.toLowerCase().includes(q)))
    .map(s => s.key);
  if (scroller.value) scroller.value.scrollTop = 0;
}
watch([filter, search], refilter);
watch(inView, () => { if (filter.value === "view") refilter(); });

const ROW = 60;
const scroller = ref<HTMLElement>();
const top = ref(0);
const height = ref(600);
const rows = computed(() => {
  const from = Math.max(0, Math.floor(top.value / ROW) - 6);
  return list.value.slice(from, from + Math.ceil(height.value / ROW) + 12).map((key, i) => ({ s: byKey.value.get(key), n: from + i })).filter(r => r.s) as { s: Str; n: number }[];
});
function reveal() {
  const i = list.value.indexOf(selected.value);
  const el = scroller.value;
  if (i < 0 || !el) return;
  if (i * ROW < el.scrollTop) el.scrollTop = i * ROW;
  else if ((i + 1) * ROW > el.scrollTop + el.clientHeight) el.scrollTop = (i + 1) * ROW - el.clientHeight;
}

const empty = computed(() => (loading.value ? t("editor.loading") : search.value ? t("editor.no_match", { search: search.value }) : filter.value === "todo" ? t("editor.all_translated") : filter.value === "review" ? t("editor.none_to_review") : t("editor.none")));

// ---- views ----------------------------------------------------------------------
// Either the running app with one text below it, or just the list, with the text
// being worked on opened in place.
const view = remembered("view", "app");
const flat = computed(() => (route.query.view ?? view.value) === "list");
async function show(v: "app" | "list") {
  view.value = v;
  if (v === "list" && filter.value === "view") filter.value = "all";
  await router.replace({ query: query(selected.value, v) });
  await nextTick();
  resize.disconnect();
  if (scroller.value) { resize.observe(scroller.value); top.value = scroller.value.scrollTop; }
  if (selected.value) select(selected.value);
}
const query = (key: string, v = flat.value ? "list" : "app") => ({ ...(key && { key }), ...(v === "list" && { view: "list" }) });

// A ref inside v-for is a list.
const panel = ref<InstanceType<typeof Panel> | InstanceType<typeof Panel>[]>();
const open = () => (Array.isArray(panel.value) ? panel.value[0] : panel.value);
function settle(was?: number) {
  const el = scroller.value, now = el?.querySelector(".open");
  if (!el || !now) return;
  // Closing the text above must not move the one that was just clicked.
  if (was !== undefined) el.scrollTop += now.getBoundingClientRect().top - was;
  const box = el.getBoundingClientRect(), r = now.getBoundingClientRect(), room = 70;
  if (r.top < box.top + room) el.scrollTop -= box.top + room - r.top;
  else if (r.bottom > box.bottom - room) el.scrollTop += Math.min(r.bottom - box.bottom + room, r.top - box.top - room);
}
function select(key: string, focus = true) {
  const row = flat.value ? scroller.value?.querySelector(`[data-key="${CSS.escape(key)}"]`) : undefined;
  const was = row?.getBoundingClientRect().top;
  selected.value = key;
  router.replace({ query: query(key) });
  nextTick(() => { if (flat.value) settle(was); else reveal(); if (focus && !matchMedia("(max-width: 800px)").matches) open()?.focus(); });
}
function step(by: number) {
  const i = list.value.indexOf(selected.value);
  const next = list.value[Math.min(list.value.length - 1, Math.max(0, i + by))];
  if (next) select(next);
}

// ---- editing --------------------------------------------------------------------
const issues = computed(() => {
  const s = current.value;
  if (!s || !info.value) return [];
  // The server has already judged what is saved, including things only it checks.
  if (!drafts.has(s.key)) return s.issues ?? [];
  return check(s.source, text.value, info.value.syntax);
});
const blocked = computed(() => issues.value.some(i => i.error));
const usages = computed(() => (keys.value.usages[selected.value] ?? []).filter((u, i, all) => all.findIndex(o => o.file === u.file) === i));

const replace = (s: Str) => { const i = strings.value.findIndex(x => x.key === s.key); if (i >= 0 && strings.value[i]!.version <= s.version) strings.value[i] = s; };

const canApprove = computed(() => !!info.value?.approvals && props.locale !== info.value.source && info.value.reviews.some(l => l === "*" || l === props.locale));
const panelProps = (s: Str, info: Project) => ({ info, locale: props.locale, s, strings: strings.value, drafted: drafts.has(s.key), issues: issues.value, usages: usages.value, canApprove: canApprove.value });
const panelEvents = {
  put: (value: string | null, approve: boolean) => { if (current.value) put(current.value, value, approve); },
  save: (next: boolean, approve: boolean) => save(next, approve),
  discard: () => { drafts.delete(selected.value); },
};

async function put(s: Str, value: string | null, approve = false) {
  // Show it as saved straight away; put things back if the server disagrees.
  const before = { ...s };
  drafts.delete(s.key);
  const same = value === before.value;
  Object.assign(s, { value, conflict: false, sourceAt: undefined, issues: undefined, pending: same ? before.pending : true,
    by: same ? before.by : me.user?.name, at: same ? before.at : new Date().toISOString(), approvedBy: approve ? me.user?.name : same ? before.approvedBy : undefined });
  try {
    replace(await api.save(props.project, props.locale, s.key, value, before.version, approve));
  } catch (e) {
    const theirs = e instanceof ApiError && e.status === 409 ? (e.body.current as Str) : undefined;
    const i = strings.value.findIndex(x => x.key === s.key);
    strings.value[i] = theirs ?? before;
    if (value !== null && !drafts.has(s.key)) drafts.set(s.key, value);
    toast(t("editor.kept_as_draft", { reason: (e as Error).message }), true);
    if (selected.value !== s.key) select(s.key);
  }
}
function save(next: boolean, approve = canApprove.value) {
  const s = current.value;
  if (!s || !me.user || blocked.value || props.locale === info.value?.source) return;
  const value = text.value.trim() ? text.value : null;
  if (drafts.has(s.key) || s.conflict || s.sourceAt !== undefined || (approve && tests.review(s))) put(s, value, approve);
  if (next) step(1);
}

const showHistory = ref(false);

function onKey(e: KeyboardEvent) {
  const mod = e.ctrlKey || e.metaKey;
  if (mod && e.key === "Enter") { e.preventDefault(); save(true); }
  else if (mod && e.key === "s") { e.preventDefault(); save(false); }
  else if (e.altKey && (e.key === "ArrowDown" || e.key === "ArrowUp")) { e.preventDefault(); step(e.key === "ArrowDown" ? 1 : -1); }
  else if (mod && e.key === "k") { e.preventDefault(); find.value?.select(); }
}
const find = ref<HTMLInputElement>();

function picked(found: string[]) {
  const key = found.find(k => byKey.value.has(k));
  if (!key) return;
  if (!list.value.includes(key)) { search.value = ""; filter.value = "all"; nextTick(() => select(key)); } else select(key);
}

const leave = (e: BeforeUnloadEvent) => { if (drafts.size) e.preventDefault(); };
const resize = new ResizeObserver(([e]) => { height.value = e!.contentRect.height; });
const off = [
  on("string", d => { if (d.project === props.project && d.locale === props.locale) replace(d.string); }),
  on("synced", d => { if (d.project === props.project && (d.all || d.locales.includes(props.locale))) load(); }),
  on("preview", d => { if (d.project === props.project) load().then(() => { previewVersion.value++; }); }),
  on("hello", load),
];
const previewVersion = ref(0);
onMounted(async () => {
  addEventListener("keydown", onKey);
  addEventListener("beforeunload", leave);
  await load();
  refilter();
  const wanted = String(route.query.key ?? "");
  const first = byKey.value.has(wanted) ? wanted : (strings.value.find(tests.todo) ?? strings.value[0])?.key;
  await nextTick();
  if (scroller.value) resize.observe(scroller.value);
  if (first) select(first);
});
onUnmounted(() => {
  removeEventListener("keydown", onKey);
  removeEventListener("beforeunload", leave);
  resize.disconnect();
  off.forEach(f => f());
});
const done = computed(() => strings.value.filter(s => s.value).length);
</script>

<template>
  <Teleport to="#crumb">
    <RouterLink :to="`/${project}`">{{ info?.name ?? project }}</RouterLink>
    <b>{{ languageName(locale) }}</b>
    <span v-if="strings.length">{{ t("editor.progress", { done, total: strings.length }) }}</span>
    <span class="views" role="group" :aria-label="t('editor.view')">
      <button :aria-pressed="!flat" @click="show('app')">{{ info?.preview ? t("editor.view_app") : t("editor.view_single") }}</button>
      <button :aria-pressed="flat" @click="show('list')">{{ t("editor.view_list") }}</button>
    </span>
  </Teleport>
  <main v-if="error" class="page"><p class="notice bad">{{ error }} <button @click="load">{{ t('common.try_again') }}</button></p></main>
  <main v-else class="editor" :class="{ alone: !flat && !info?.preview, flat }">
    <section class="list" :aria-label="t('editor.texts')">
      <input ref="find" v-model="search" type="search" :placeholder="t('editor.find')" :aria-label="t('editor.find')" title="Ctrl K" />
      <div class="filters">
        <button v-for="f in filters" :key="f" :aria-pressed="filter === f" @click="filter = f">{{ t(labels[f]) }} <small>{{ counts[f] }}</small></button>
      </div>
      <div v-if="flat" ref="scroller" class="rows flow">
        <template v-for="key in list" :key="key">
          <Panel v-if="key === selected && current && info" ref="panel" class="open" v-bind="panelProps(current, info)" v-model:text="text" v-model:history="showHistory" v-on="panelEvents" />
          <Row v-else-if="byKey.get(key)" :s="byKey.get(key)!" :data-key="key" :locale="locale" :drafts="drafts" :approvals="!!info?.approvals" @click="select(key)" />
        </template>
        <p v-if="!list.length" class="quiet none">{{ empty }}</p>
      </div>
      <div v-else ref="scroller" class="rows" @scroll.passive="top = ($event.target as HTMLElement).scrollTop">
        <div :style="{ height: list.length * ROW + 'px' }">
          <Row v-for="{ s, n } in rows" :key="s.key" :s="s" :locale="locale" :drafts="drafts" :approvals="!!info?.approvals" :aria-current="s.key === selected" :style="{ top: n * ROW + 'px' }" @click="select(s.key)" />
        </div>
        <p v-if="!list.length" class="quiet none">{{ empty }}</p>
      </div>
    </section>

    <Preview v-if="!flat && info?.preview" :key="previewVersion" :url="info.preview" :keys="keys.preview" :locale="locale" :strings="strings" :syntax="info.syntax"
      :selected="selected" :usages="usages" :draft="blocked ? undefined : drafts.get(selected)" @visible="inView = $event" @pick="picked" />
    <Panel v-if="!flat && current && info" ref="panel" v-bind="panelProps(current, info)" v-model:text="text" v-model:history="showHistory" v-on="panelEvents" />
  </main>
</template>
