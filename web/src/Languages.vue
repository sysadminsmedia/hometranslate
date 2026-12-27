<script setup lang="ts">
import { computed, onUnmounted, ref } from "vue";
import { useRouter } from "vue-router";
import { api, type LocaleInfo, type Project } from "./api";
import { missingLanguages } from "./languages";
import { languageName, me, on, toast } from "./state";

const props = defineProps<{ project: string }>();
const router = useRouter();
const found = ref<Project>();
const error = ref("");
const search = ref("");
const OTHER = "?";
const picked = ref<string>();
const typed = ref("");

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
  const q = search.value.trim().toLowerCase();
  const locales = p.locales
    .filter(l => !q || [l.code, languageName(l.code), languageName(l.code, true)].some(s => s.toLowerCase().includes(q)))
    .sort((a, b) => rank(a.code) - rank(b.code) || b.translated - a.translated);
  return { ...p, locales, missing: missingLanguages(p.locales.map(l => l.code), p.source) };
});
const pct = (p: Project, l: LocaleInfo) => (p.total ? Math.floor((l.translated / p.total) * 100) : 0);

async function add(p: Project) {
  const code = (picked.value === OTHER ? typed.value : picked.value)?.trim();
  if (!code) return;
  try {
    await api.addLocale(p.slug, code);
    router.push(`/${p.slug}/${code}`);
  } catch (e) { toast((e as Error).message, true); }
}
</script>

<template>
  <main class="page">
    <p v-if="error" class="notice bad">{{ error }} <button @click="load">Try again</button></p>
    <p v-else-if="!p" class="quiet">Loading languages</p>
    <section v-else>
      <div class="head">
        <h1>Translate {{ p.name }}</h1>
        <input v-model="search" type="search" placeholder="Find a language" aria-label="Find a language" />
      </div>
      <p v-if="!p.ready" class="notice">This project is still being read from its repository. It will appear here by itself.</p>
      <template v-else>
        <ul class="langs">
          <li v-for="l in p.locales" :key="l.code">
            <RouterLink :to="`/${p.slug}/${l.code}`">
              <span class="name">{{ languageName(l.code) }} <small :lang="l.code">{{ languageName(l.code, true) }}</small></span>
              <span class="bar" :title="`${l.translated} of ${p.total} translated`"><i :style="{ width: pct(p, l) + '%' }"></i></span>
              <span class="pct">{{ pct(p, l) }}%</span>
              <span class="todo">
                <template v-if="p.total - l.translated">{{ p.total - l.translated }} to do</template>
                <b v-if="l.conflicts" class="tag">{{ l.conflicts }} to settle</b>
                <b v-if="p.approvals && l.unapproved" class="tag">{{ l.unapproved }} to review</b>
                <b v-if="l.broken" class="tag bad">{{ l.broken }} broken</b>
                <span v-if="l.outdated" class="tag">{{ l.outdated }} outdated</span>
              </span>
            </RouterLink>
          </li>
        </ul>
        <p v-if="!p.locales.length" class="quiet">No language matches “{{ search }}”.</p>
        <form v-if="me.user" class="add" @submit.prevent="add(p)">
          <label for="new-language">Start a new language</label>
          <select id="new-language" v-model="picked" required>
            <option :value="undefined" disabled>Choose a language</option>
            <optgroup v-if="p.missing.yours.length" label="Your languages"><option v-for="l in p.missing.yours" :key="l.code" :value="l.code">{{ l.label }}</option></optgroup>
            <optgroup label="Not translated yet"><option v-for="l in p.missing.others" :key="l.code" :value="l.code">{{ l.label }}</option></optgroup>
            <optgroup label="Not listed"><option :value="OTHER">Another code</option></optgroup>
          </select>
          <template v-if="picked === OTHER">
            <input v-model="typed" required aria-label="Language code" placeholder="Code, such as en@pirate" pattern="[A-Za-z]{2,3}([\-_@][A-Za-z0-9]{1,8})*" />
            <span v-if="typed && languageName(typed) !== typed" class="quiet">{{ languageName(typed) }}</span>
          </template>
          <button>Add language</button>
        </form>
      </template>
    </section>
  </main>
</template>
