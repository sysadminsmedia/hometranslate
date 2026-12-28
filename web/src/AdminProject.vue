<script setup lang="ts">
// One project: how it is doing, and its settings.
import { computed, onUnmounted, ref } from "vue";
import { useRouter } from "vue-router";
import { api, type Project, type Settings, type Status, type User } from "./api";
import { fromServer, Rich, t } from "./i18n";
import ProjectForm from "./ProjectForm.vue";
import { languageName } from "./languages";
import { ago, me, on, toast } from "./state";

const props = defineProps<{ slug: string; page?: string }>();
const router = useRouter();
const p = ref<Project>();
const s = ref<Status>();
const users = ref<User[]>([]);
const settings = ref<Settings>();
const error = ref("");
const edits = ref(0);
const saved = computed(() => settings.value?.projects.find(x => x.slug === props.slug));

const loadStatus = async () => { s.value = await api.status(props.slug); };
const loadProject = async () => { p.value = await api.project(props.slug); };
async function load() {
  try {
    await Promise.all([loadProject(), loadStatus(), api.users().then(u => { users.value = u; }), api.settings().then(x => { settings.value = x; })]);
    error.value = "";
  } catch (e) { error.value = (e as Error).message; }
}
load();
async function changed() {
  const all = await api.settings().catch(() => undefined);
  if (all && !all.projects.some(x => x.slug === props.slug)) return router.replace("/admin/projects");
  edits.value++;
  load();
}
const quiet = (f: () => Promise<unknown>) => () => { f().catch(() => {}); };
const mine = (f: () => Promise<unknown>) => (d: { project: string }) => { if (d.project === props.slug) f().catch(() => {}); };
const off = [on("status", mine(async () => { await loadStatus(); if (!p.value?.ready) await loadProject(); })), on("synced", mine(loadProject)), on("preview", mine(loadProject)), on("hello", quiet(load))];
onUnmounted(() => off.forEach(f => f()));

async function act(fn: () => Promise<unknown>, done: string) {
  try { await fn(); toast(done); } catch (e) { toast((e as Error).message, true); }
}
const reviewer = ref<{ user?: number; locale: string }>({ locale: "*" });
async function review(userId: number, locale: string, on: boolean) {
  await act(() => api.setReviewer(props.slug, userId, locale, on), on ? t("project.reviewer_added") : t("project.reviewer_removed"));
  await loadStatus().catch(() => {});
}
const image = ref("status"); // which README image
const imageUrl = computed(() => `${location.origin}/badge/${props.slug}/${encodeURIComponent(image.value)}.svg`);
const markdown = computed(() => `[![Translation status](${imageUrl.value})](${location.origin}/${props.slug})`);
const copy = (what: string) => act(() => navigator.clipboard.writeText(what), t("project.copied"));
const real = (when: string) => !when.startsWith("0001");
</script>

<template>
  <section>
    <p class="back"><RouterLink to="/admin/projects">{{ t("admin.all_projects") }}</RouterLink></p>
    <p v-if="error" class="notice bad">{{ error }} <button @click="load">{{ t('common.try_again') }}</button></p>
    <template v-if="p && s && saved">
      <div class="head"><h1>{{ p.name }}</h1><RouterLink v-if="p.ready" :to="`/${slug}`" class="button">{{ t("project.translate") }}</RouterLink></div>
      <nav class="tabs" :aria-label="p.name">
        <RouterLink :to="`/admin/projects/${slug}`" :aria-current="page ? undefined : 'page'">{{ t("project.overview") }}</RouterLink>
        <RouterLink :to="`/admin/projects/${slug}/settings`" :aria-current="page ? 'page' : undefined">{{ t("project.settings") }}</RouterLink>
      </nav>
      <div v-if="page === 'settings'" class="settings"><ProjectForm :key="edits" :project="saved" :bundled="settings!.bundled" :app="settings!.githubApp" @saved="changed" /></div>
      <template v-else>
        <dl class="facts">
          <dt>{{ t("project.repository") }}</dt>
          <dd>
            <template v-if="s.status.syncError"><p class="notice bad">{{ fromServer(s.status.syncError) }}</p></template>
            <template v-else-if="s.status.commit"><Rich k="project.up_to_date" :values="{ branch: s.branch, commit: s.status.commit.slice(0, 10), when: ago(s.status.syncedAt) }" /></template>
            <template v-else>{{ t("admin.first_read") }}</template>
            <p v-for="w in s.status.warnings" :key="w" class="notice">{{ fromServer(w) }}</p>
            <button @click="act(() => api.sync(slug), t('project.checking'))">{{ t("project.check_now") }}</button>
          </dd>
          <dt>{{ t("project.webhook") }}</dt>
          <dd v-if="saved.app">{{ t("project.webhook_app") }}</dd>
          <dd v-else>
            <Rich k="project.webhook_note" :values="{ type: 'application/json' }" />
            <p><code>{{ s.webhook.url }}</code> <button @click="copy(s.webhook.url)">{{ t("project.copy_address") }}</button> <button @click="copy(s.webhook.secret)">{{ t("project.copy_secret") }}</button></p>
          </dd>
          <dt>{{ t("project.waiting") }}</dt>
          <dd>
            {{ s.unapproved ? t("project.waiting_approval", { ready: s.pending, unapproved: s.unapproved }) : s.pending }}{{ " " }}
            <span v-if="s.deliver === 'off'" class="quiet">{{ t("project.not_sent") }}</span>
            <template v-else>
              <span v-if="real(s.status.deliveredAt)" class="quiet">{{ t("project.last_sent", { when: ago(s.status.deliveredAt) }) }}{{ " " }}</span>
              <a v-if="s.status.pullUrl" :href="s.status.pullUrl" target="_blank" rel="noopener">{{ t("project.open_pull") }}</a>
              <p v-if="s.status.deliverError" class="notice bad">{{ fromServer(s.status.deliverError) }}</p>
              <button :disabled="!s.pending" @click="act(() => api.deliver(slug), t('project.sending'))">{{ t("project.send_now") }}</button>
            </template>
          </dd>
          <dt>{{ t("project.approvals") }}</dt>
          <dd v-if="!p.approvals" class="quiet">{{ t("project.approvals_off") }}</dd>
          <dd v-else>
            {{ t("project.approvals_on") }}
            <ul v-if="s.reviewers.length" class="people">
              <li v-for="r in s.reviewers" :key="r.locale + r.userId">
                {{ r.name }} <span class="quiet">{{ r.locale === "*" ? t("project.all_languages") : languageName(r.locale) }}</span>
                <button :aria-label="t('project.remove_reviewer', { name: r.name })" @click="review(r.userId, r.locale, false)">{{ t("project.remove") }}</button>
              </li>
            </ul>
            <form class="add" @submit.prevent="review(reviewer.user!, reviewer.locale, true)">
              <select v-model="reviewer.user" required :aria-label="t('project.person')">
                <option :value="undefined" disabled>{{ t("project.choose_person") }}</option>
                <option v-for="u in users.filter(u => !u.blocked && !u.admin)" :key="u.id" :value="u.id">{{ u.name }} ({{ u.login }})</option>
              </select>
              <select v-model="reviewer.locale" :aria-label="t('project.language')">
                <option value="*">{{ t("project.all_languages") }}</option>
                <option v-for="l in p.locales.filter(l => l.code !== p!.source)" :key="l.code" :value="l.code">{{ languageName(l.code) }}</option>
              </select>
              <button>{{ t("project.add_reviewer") }}</button>
            </form>
          </dd>
          <dt>{{ t("preview.title") }}</dt>
          <dd>
            <p v-if="s.status.previewError" class="notice bad">{{ fromServer(s.status.previewError) }}</p>
            <template v-else>{{ s.status.building ? t("project.building") : p.preview ? t("project.ready") : t("project.unavailable") }}</template>
          </dd>
          <template v-if="p.ready">
          <dt><label for="image">{{ t("project.image") }}</label></dt>
          <dd class="readme">
            <p v-if="!me.publicRead" class="notice">{{ t("project.image_private") }}</p>
            <select id="image" v-model="image">
              <option value="status">{{ t("project.image_status") }}</option>
              <option value="languages">{{ t("project.image_languages") }}</option>
              <optgroup :label="t('project.image_one')"><option v-for="l in p.locales" :key="l.code" :value="l.code">{{ languageName(l.code) }}</option></optgroup>
            </select>
            <img :src="imageUrl" :alt="t('project.image_alt')" />
            <code>{{ markdown }}</code>
            <button @click="copy(markdown)">{{ t("project.copy_markdown") }}</button>
          </dd>
          </template>
        </dl>
      </template>
    </template>
  </section>
</template>
