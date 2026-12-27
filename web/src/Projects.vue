<script setup lang="ts">
import { onUnmounted, ref } from "vue";
import { useRouter } from "vue-router";
import { api, type Project } from "./api";
import { t } from "./i18n";
import { me, on, percent } from "./state";

const router = useRouter();
const projects = ref<Project[]>();
const error = ref("");
async function load() {
  try {
    const list = await api.projects();
    // With a single project there is nothing to choose.
    if (list.length === 1) return void router.replace(`/${list[0]!.slug}`);
    projects.value = list;
    error.value = "";
  } catch (e) { error.value = (e as Error).message; }
}
load();
const off = [on("synced", load), on("status", () => { if (projects.value?.some(p => !p.ready)) load(); }), on("hello", load)];
onUnmounted(() => off.forEach(f => f()));
const pct = (p: Project) => percent(p.locales.reduce((n, l) => n + l.translated, 0), p.total * p.locales.length);
</script>

<template>
  <main class="page">
    <p v-if="error" class="notice bad">{{ error }} <button @click="load">{{ t('common.try_again') }}</button></p>
    <template v-else-if="projects">
      <div class="head"><h1>{{ t("projects.title") }}</h1><RouterLink v-if="me.user?.admin" to="/admin/new-project" class="button">{{ t("projects.add") }}</RouterLink></div>
      <p v-if="!projects.length">{{ t("projects.none") }}</p>
      <ul v-else class="langs">
        <li v-for="p in projects" :key="p.slug">
          <RouterLink :to="`/${p.slug}`">
            <span class="name">{{ p.name }}</span>
            <span class="bar"><i :style="{ width: (100 * p.locales.reduce((n, l) => n + l.translated, 0)) / (p.total * p.locales.length || 1) + '%' }"></i></span>
            <span class="pct">{{ pct(p) }}</span>
            <span class="todo">{{ p.ready ? t("projects.size", { texts: p.total, languages: p.locales.length }) : t("projects.being_read") }}</span>
          </RouterLink>
        </li>
      </ul>
    </template>
  </main>
</template>
