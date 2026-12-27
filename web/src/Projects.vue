<script setup lang="ts">
import { onUnmounted, ref } from "vue";
import { useRouter } from "vue-router";
import { api, type Project } from "./api";
import { me, on } from "./state";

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
const pct = (p: Project) => (p.total && p.locales.length ? Math.floor((p.locales.reduce((n, l) => n + l.translated, 0) / (p.total * p.locales.length)) * 100) : 0);
</script>

<template>
  <main class="page">
    <p v-if="error" class="notice bad">{{ error }} <button @click="load">Try again</button></p>
    <template v-else-if="projects">
      <div class="head"><h1>Projects</h1><RouterLink v-if="me.user?.admin" to="/admin/new-project" class="button">Add project</RouterLink></div>
      <p v-if="!projects.length">Nothing to translate yet.</p>
      <ul v-else class="langs">
        <li v-for="p in projects" :key="p.slug">
          <RouterLink :to="`/${p.slug}`">
            <span class="name">{{ p.name }}</span>
            <span class="bar"><i :style="{ width: pct(p) + '%' }"></i></span>
            <span class="pct">{{ pct(p) }}%</span>
            <span class="todo">{{ p.ready ? `${p.total} ${p.total === 1 ? "text" : "texts"}, ${p.locales.length} ${p.locales.length === 1 ? "language" : "languages"}` : "Still being read" }}</span>
          </RouterLink>
        </li>
      </ul>
    </template>
  </main>
</template>
