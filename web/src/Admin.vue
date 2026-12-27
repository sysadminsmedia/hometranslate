<script setup lang="ts">
import { computed, onUnmounted, ref, watch } from "vue";
import { useRoute, useRouter } from "vue-router";
import { api, type Project, type Settings, type Status, type User } from "./api";
import GitHubApp from "./GitHubApp.vue";
import AdminProject from "./AdminProject.vue";
import { t, type Key } from "./i18n";
import ProjectForm from "./ProjectForm.vue";
import SignInForm from "./SignInForm.vue";
import { ago, loadMe, me, on, toast } from "./state";

const projects = ref<Project[]>([]);
const status = ref<Record<string, Status>>({});
const users = ref<User[]>([]);
const settings = ref<Settings>();
const site = ref({ url: "", publicRead: true });
const route = useRoute();
const router = useRouter();
const tabs: Record<string, Key | ""> = { projects: "projects.title", github: "", "sign-in": "admin.sign_in", site: "admin.site", people: "admin.people" };
const columns: Key[] = ["admin.name", "admin.provider", "admin.joined", "admin.is_admin", "admin.is_blocked"];
const tab = computed(() => String(route.params.tab || "projects"));
watch(() => route.fullPath, () => load());
const edits = ref(0); // makes forms start afresh after saving
async function reload() { edits.value++; await Promise.all([load(), loadMe()]); }
const loadStatus = async (slug: string) => { status.value[slug] = await api.status(slug); };
async function load() {
  try {
    projects.value = await api.projects();
    await Promise.all([...projects.value.map(p => loadStatus(p.slug)), api.users().then(u => { users.value = u; }),
      api.settings().then(s => { settings.value = s; site.value = { url: s.url, publicRead: s.publicRead }; })]);
  } catch (e) { toast((e as Error).message, true); }
}
load();
const refresh = () => api.projects().then(p => { projects.value = p; }, () => {});
const off = [on("status", d => { loadStatus(d.project).catch(() => {}); if (projects.value.some(p => !p.ready)) refresh(); }), on("synced", refresh), on("preview", refresh), on("hello", load)];
onUnmounted(() => off.forEach(f => f()));

async function act(fn: () => Promise<unknown>, done: string) {
  try { await fn(); toast(done); } catch (e) { toast((e as Error).message, true); }
}
async function change(u: User, patch: Partial<User>) {
  await act(() => api.updateUser({ ...u, ...patch }), t("admin.access_updated"));
  users.value = await api.users();
}
</script>

<template>
  <main class="page">
    <p v-if="me.user?.provider === 'setup'" class="notice">
      {{ settings?.signIns.length ? t("admin.setup_sign_in") : t("admin.setup_no_sign_in") }}
      <a v-for="l in me.logins" :key="l.url" :href="l.url + (l.url.includes('?') ? '&' : '?') + 'next=/admin'" class="button">{{ t("app.sign_in_with", { name: l.name }) }}</a>
    </p>
    <nav class="tabs" :aria-label="t('app.admin')"><RouterLink v-for="(name, id) in tabs" :key="id" :to="`/admin/${id}`" :aria-current="tab === id || (id === 'projects' && tab === 'new-project') ? 'page' : undefined">{{ name ? t(name) : "GitHub" }}</RouterLink></nav>
    <template v-if="settings && tab === 'projects'">
      <section v-if="route.params.slug === undefined">
        <div class="head"><h1>{{ t("projects.title") }}</h1><RouterLink to="/admin/new-project" class="button main">{{ t("projects.add") }}</RouterLink></div>
        <p v-if="!projects.length">{{ t("admin.no_projects") }}</p>
        <ul v-else class="langs">
          <li v-for="p in projects" :key="p.slug">
            <RouterLink :to="`/admin/projects/${p.slug}`" class="project">
              <span class="name">{{ p.name }}</span>
              <span class="quiet">{{ settings.projects.find(x => x.slug === p.slug)?.git.replace(/^https?:\/\/|\.git$/g, "") }}</span>
              <span class="todo">
                <template v-for="s in [status[p.slug]]"><template v-if="s">
                  <b v-if="s.status.syncError || s.status.deliverError || s.status.previewError" class="tag bad">{{ t("admin.needs_attention") }}</b>
                  <template v-else-if="p.ready">{{ t("admin.checked", { when: ago(s.status.syncedAt) }) }}</template>
                  <template v-else>{{ t("admin.first_read") }}</template>
                </template></template>
              </span>
            </RouterLink>
          </li>
        </ul>
      </section>
      <AdminProject v-else :key="String(route.params.slug)" :slug="String(route.params.slug)" :page="String(route.params.page ?? '') || undefined" />
    </template>
    <section v-if="settings && tab === 'new-project'">
      <p class="back"><RouterLink to="/admin/projects">{{ t("admin.all_projects") }}</RouterLink></p>
      <div class="head"><h1>{{ t("admin.new_project") }}</h1></div>
      <div class="settings"><ProjectForm :bundled="settings.bundled" :app="settings.githubApp" @added="slug => router.replace(`/admin/projects/${slug}`)" /></div>
    </section>
    <GitHubApp v-if="settings && tab === 'github'" :key="edits" :app="settings.githubApp" :used="settings.projects.some(p => p.app)" @saved="reload" />
    <template v-if="settings">
      <section v-if="tab === 'sign-in'">
        <h1>{{ t("admin.sign_in") }}</h1>
        <details v-for="s in settings.signIns" :key="s.id" class="settings"><summary>{{ s.name }}</summary><SignInForm :key="edits" :sign-in="s" :site="settings.url" :taken="[]" @saved="reload" /></details>
        <details class="settings" :open="!settings.signIns.length"><summary>{{ t("admin.add_sign_in") }}</summary><SignInForm :key="edits" :site="settings.url" :taken="settings.signIns.map(s => s.id)" @saved="reload" /></details>
      </section>
      <section v-if="tab === 'site'">
        <h1>{{ t("admin.site") }}</h1>
        <form class="form settings" @submit.prevent="act(() => api.saveSite(site), t('admin.site_saved')).then(reload)">
          <label for="site-url">{{ t("admin.address") }}</label>
          <div><input id="site-url" v-model="site.url" type="url" required /><small>{{ t("admin.address_note") }}</small></div>
          <span>{{ t("admin.visitors") }}</span>
          <div><label class="check"><input v-model="site.publicRead" type="checkbox" /> {{ t("admin.public") }}</label></div>
          <div class="end"><button class="main">{{ t("admin.save_site") }}</button></div>
        </form>
      </section>
    </template>
    <section v-if="tab === 'people'">
      <h1>{{ t("admin.people") }}</h1>
      <p class="lead">{{ t("admin.people_lead") }}</p>
      <div class="scroll">
        <table>
          <thead><tr><th v-for="k in columns" :key="k">{{ t(k) }}</th></tr></thead>
          <tbody>
            <tr v-for="u in users" :key="u.id">
              <td>{{ u.name }} <span class="quiet">{{ u.login }}</span></td>
              <td>{{ u.provider }}</td>
              <td>{{ ago(u.createdAt) }}</td>
              <td><input type="checkbox" :checked="u.admin" :disabled="u.id === me.user?.id" :aria-label="t('admin.person_is_admin', { name: u.name })" @change="change(u, { admin: !u.admin })" /></td>
              <td><input type="checkbox" :checked="u.blocked" :disabled="u.id === me.user?.id" :aria-label="t('admin.person_is_blocked', { name: u.name })" @change="change(u, { blocked: !u.blocked })" /></td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>
  </main>
</template>
