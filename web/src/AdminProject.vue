<script setup lang="ts">
// One project: how it is doing, and its settings.
import { computed, onUnmounted, ref } from "vue";
import { useRouter } from "vue-router";
import { api, type Project, type Settings, type Status, type User } from "./api";
import ProjectForm from "./ProjectForm.vue";
import { ago, languageName, me, on, toast } from "./state";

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
  await act(() => api.setReviewer(props.slug, userId, locale, on), on ? "Reviewer added" : "Reviewer removed");
  await loadStatus().catch(() => {});
}
const image = ref("status"); // which README image
const imageUrl = computed(() => `${location.origin}/badge/${props.slug}/${encodeURIComponent(image.value)}.svg`);
const markdown = computed(() => `[![Translation status](${imageUrl.value})](${location.origin}/${props.slug})`);
const copy = (t: string) => act(() => navigator.clipboard.writeText(t), "Copied");
const real = (t: string) => !t.startsWith("0001");
</script>

<template>
  <section>
    <p class="back"><RouterLink to="/admin/projects">All projects</RouterLink></p>
    <p v-if="error" class="notice bad">{{ error }} <button @click="load">Try again</button></p>
    <template v-if="p && s && saved">
      <div class="head"><h1>{{ p.name }}</h1><RouterLink v-if="p.ready" :to="`/${slug}`" class="button">Translate</RouterLink></div>
      <nav class="tabs" :aria-label="p.name">
        <RouterLink :to="`/admin/projects/${slug}`" :aria-current="page ? undefined : 'page'">Overview</RouterLink>
        <RouterLink :to="`/admin/projects/${slug}/settings`" :aria-current="page ? 'page' : undefined">Settings</RouterLink>
      </nav>
      <div v-if="page === 'settings'" class="settings"><ProjectForm :key="edits" :project="saved" :bundled="settings!.bundled" @saved="changed" /></div>
      <template v-else>
        <dl class="facts">
          <dt>Repository</dt>
          <dd>
            <template v-if="s.status.syncError"><p class="notice bad">{{ s.status.syncError }}</p></template>
            <template v-else-if="s.status.commit">Up to date with {{ s.branch }} at <code>{{ s.status.commit.slice(0, 10) }}</code>, checked {{ ago(s.status.syncedAt) }}</template>
            <template v-else>Reading for the first time</template>
            <p v-for="w in s.status.warnings" :key="w" class="notice">{{ w }}</p>
            <button @click="act(() => api.sync(slug), 'Checking the repository')">Check now</button>
          </dd>
          <dt>Webhook</dt>
          <dd>
            Add this to the repository so changes arrive at once. Content type <code>application/json</code>, push events only.
            <p><code>{{ s.webhook.url }}</code> <button @click="copy(s.webhook.url)">Copy address</button> <button @click="copy(s.webhook.secret)">Copy secret</button></p>
          </dd>
          <dt>Translations waiting</dt>
          <dd>
            {{ s.pending }}<template v-if="s.unapproved"> ready, {{ s.unapproved }} waiting for approval</template>{{ " " }}
            <span v-if="s.deliver === 'off'" class="quiet">Not being sent. Choose how under Settings.</span>
            <template v-else>
              <span v-if="real(s.status.deliveredAt)" class="quiet">Last sent {{ ago(s.status.deliveredAt) }}</span>
              <a v-if="s.status.pullUrl" :href="s.status.pullUrl" target="_blank" rel="noopener">Open pull request</a>
              <p v-if="s.status.deliverError" class="notice bad">{{ s.status.deliverError }}</p>
              <button :disabled="!s.pending" @click="act(() => api.deliver(slug), 'Sending translations')">Send now</button>
            </template>
          </dd>
          <dt>Approvals</dt>
          <dd v-if="!p.approvals" class="quiet">Off. Whatever translators save is sent.</dd>
          <dd v-else>
            Only approved translations are sent. Admins can approve every language.
            <ul v-if="s.reviewers.length" class="people">
              <li v-for="r in s.reviewers" :key="r.locale + r.userId">
                {{ r.name }} <span class="quiet">{{ r.locale === "*" ? "all languages" : languageName(r.locale) }}</span>
                <button :aria-label="`Remove ${r.name} as a reviewer`" @click="review(r.userId, r.locale, false)">Remove</button>
              </li>
            </ul>
            <form class="add" @submit.prevent="review(reviewer.user!, reviewer.locale, true)">
              <select v-model="reviewer.user" required aria-label="Person">
                <option :value="undefined" disabled>Choose a person</option>
                <option v-for="u in users.filter(u => !u.blocked && !u.admin)" :key="u.id" :value="u.id">{{ u.name }} ({{ u.login }})</option>
              </select>
              <select v-model="reviewer.locale" aria-label="Language">
                <option value="*">All languages</option>
                <option v-for="l in p.locales" :key="l.code" :value="l.code">{{ languageName(l.code) }}</option>
              </select>
              <button>Add reviewer</button>
            </form>
          </dd>
          <dt>Live preview</dt>
          <dd>
            <p v-if="s.status.previewError" class="notice bad">{{ s.status.previewError }}</p>
            <template v-else>{{ s.status.building ? "Building" : p.preview ? "Ready" : "Not available" }}</template>
          </dd>
          <template v-if="p.ready">
          <dt><label for="image">README image</label></dt>
          <dd class="readme">
            <p v-if="!me.publicRead" class="notice">Images only load for visitors when anyone may look at this site. See Site.</p>
            <select id="image" v-model="image">
              <option value="status">Badge for the whole project</option>
              <option value="languages">Chart of all languages</option>
              <optgroup label="Badge for one language"><option v-for="l in p.locales" :key="l.code" :value="l.code">{{ languageName(l.code) }}</option></optgroup>
            </select>
            <img :src="imageUrl" alt="Preview of the image" />
            <code>{{ markdown }}</code>
            <button @click="copy(markdown)">Copy Markdown</button>
          </dd>
          </template>
        </dl>
      </template>
    </template>
  </section>
</template>
