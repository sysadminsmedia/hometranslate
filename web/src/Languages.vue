<script setup lang="ts">
import { computed, onUnmounted, ref } from "vue";
import { useRouter } from "vue-router";
import { api, type LocaleInfo, type Project } from "./api";
import { t } from "./i18n";
import LanguagePicker from "./LanguagePicker.vue";
import { languageName, matches, ownName } from "./languages";
import { me, on, percent, toast } from "./state";

const props = defineProps<{ project: string }>();
const router = useRouter();
const found = ref<Project>();
const error = ref("");
const search = ref("");
const picked = ref<string>();

const load = () => api.project(props.project).then(p => { found.value = p; error.value = ""; }, e => { error.value = e.message; });
load();
const off = [on("synced", load), on("status", () => found.value && !found.value.ready && load()), on("hello", load)];
onUnmounted(() => off.forEach(f => f()));

// People come here for their own language, so that goes first.
const mine = navigator.languages.map(l => l.toLowerCase());
const rank = (c: string) => {
  const l = c.toLowerCase();
  const i = mine.findIndex(m => m === l || m.split("-")[0] === l.split("-")[0]);
  return i < 0 ? 99 : i;
};
const p = computed(() => {
  const p = found.value;
  if (!p) return;
  const locales = p.locales
    .filter(l => matches(search.value, [l.code, languageName(l.code), languageName(l.code, true)]))
    .sort((a, b) => rank(a.code) - rank(b.code) || b.translated - a.translated);
  return { ...p, locales, have: [...new Set([p.source, ...p.locales.map(l => l.code)])] };
});
const share = (p: Project, l: LocaleInfo) => (100 * l.translated) / (p.total || 1);

async function add(p: Project) {
  const code = picked.value;
  if (!code) return;
  try {
    await api.addLocale(p.slug, code);
    router.push(`/${p.slug}/${code}`);
  } catch (e) { toast((e as Error).message, true); }
}
</script>

<template>
  <main class="page">
    <p v-if="error" class="notice bad">{{ error }} <button @click="load">{{ t('common.try_again') }}</button></p>
    <p v-else-if="!p" class="quiet">{{ t("languages.loading") }}</p>
    <section v-else>
      <div class="head">
        <h1>{{ t("languages.title", { project: p.name }) }}</h1>
        <input v-model="search" type="search" :placeholder="t('languages.find')" :aria-label="t('languages.find')" />
      </div>
      <p v-if="!p.ready" class="notice">{{ t("languages.not_ready") }}</p>
      <template v-else>
        <ul class="langs">
          <li v-for="l in p.locales" :key="l.code">
            <RouterLink :to="`/${p.slug}/${l.code}`">
              <span class="name">{{ languageName(l.code) }} <small :lang="l.code">{{ ownName(l.code) }}</small></span>
              <span class="bar" :title="t('languages.progress', { done: l.translated, total: p.total })"><i :style="{ width: share(p, l) + '%' }"></i></span>
              <span class="pct">{{ percent(l.translated, p.total) }}</span>
              <span class="todo">
                <template v-if="l.code === p.source">{{ t("languages.main") }}</template>
                <template v-else-if="p.total - l.translated">{{ t("languages.todo", { count: p.total - l.translated }) }}</template>
                <b v-if="l.conflicts" class="tag">{{ t("languages.to_settle", { count: l.conflicts }) }}</b>
                <b v-if="p.approvals && l.unapproved" class="tag">{{ t("languages.to_review", { count: l.unapproved }) }}</b>
                <b v-if="l.broken" class="tag bad">{{ t("languages.broken", { count: l.broken }) }}</b>
                <span v-if="l.outdated" class="tag">{{ t("languages.outdated", { count: l.outdated }) }}</span>
              </span>
            </RouterLink>
          </li>
        </ul>
        <p v-if="!p.locales.length" class="quiet">{{ t("languages.no_match", { search }) }}</p>
        <form v-if="me.user" class="add" @submit.prevent="add(p)">
          <label for="new-language">{{ t("languages.start_new") }}</label>
          <LanguagePicker id="new-language" v-model="picked" :have="p.have" />
          <button>{{ t("languages.add") }}</button>
        </form>
      </template>
    </section>
  </main>
</template>
