<script setup lang="ts">
import { computed, reactive, ref, watch } from "vue";
import { api, type ProjectSettings, type Repository, type Settings } from "./api";
import { Rich, t } from "./i18n";
import { toast } from "./state";

const props = defineProps<{ project?: Settings["projects"][number]; bundled: string[]; app: Settings["githubApp"] }>();
const emit = defineEmits<{ saved: []; added: [slug: string] }>();
const blank: ProjectSettings = { slug: "", git: "", branch: "main", forge: "", apiUrl: "", deliver: "off", deliverBranch: "hometranslate", deliverMinutes: 15, pollMinutes: 10,
  commitName: "HomeTranslate", commitEmail: "hometranslate@localhost", allowBuild: false, approvals: false, bundled: "", app: !!props.app };
const { hasToken = false, ...saved } = props.project ?? { ...blank, hasToken: false };
const p = reactive<ProjectSettings>({ ...saved });
const token = ref("");
const id = (n: string) => `${props.project?.slug ?? "new"}-${n}`;
const onGitHub = computed(() => /^https:\/\/github\.com\//.test(p.git));

const throughApp = computed(() => p.app && !!props.app && onGitHub.value);
const repositories = ref<Repository[]>([]);
if (props.app) api.githubRepositories().then(r => { repositories.value = r; }, () => {}); // only suggestions
watch(() => p.git, git => { const r = repositories.value.find(r => r.clone_url === git); if (r) p.branch = r.default_branch; });

const error = ref("");
const busy = ref(false);
async function run(what: () => Promise<unknown>, done: string) {
  error.value = "";
  busy.value = true;
  try {
    await what();
    token.value = "";
    toast(done);
    if (props.project) emit("saved");
    else emit("added", p.slug);
  } catch (e) { error.value = (e as Error).message; }
  busy.value = false;
}
const save = () => run(() => api.saveProject({ ...p, app: throughApp.value, token: token.value, new: !props.project }), props.project ? t("project_form.saved") : t("project_form.added"));
const sure = ref(false);
</script>

<template>
  <form class="form" @submit.prevent="save">
    <template v-if="!project">
      <label :for="id('slug')">{{ t("common.short_name") }}</label>
      <div><input :id="id('slug')" v-model="p.slug" required pattern="[a-z0-9][a-z0-9\-]*" placeholder="my-app" /><small>{{ t("project_form.short_name_note") }}</small></div>
    </template>
    <label :for="id('git')">{{ t("project.repository") }}</label>
    <div><input :id="id('git')" v-model="p.git" :list="id('repositories')" required placeholder="https://github.com/owner/name.git" /><datalist :id="id('repositories')"><option v-for="r in repositories" :key="r.clone_url" :value="r.clone_url" /></datalist></div>
    <label :for="id('branch')">{{ t("project_form.branch") }}</label>
    <div><input :id="id('branch')" v-model="p.branch" required /></div>
    <template v-if="!onGitHub">
      <label :for="id('forge')">{{ t("project_form.hosted_on") }}</label>
      <div><select :id="id('forge')" v-model="p.forge"><option value="">{{ t("project_form.host_other") }}</option><option value="forgejo">{{ t("project_form.host_forgejo") }}</option><option value="github">GitHub Enterprise</option></select></div>
    </template>
    <template v-if="onGitHub && app">
      <label :for="id('access')">{{ t("project_form.access") }}</label>
      <div>
        <select :id="id('access')" v-model="p.app"><option :value="true">{{ t("project_form.access_app", { name: app.name }) }}</option><option :value="false">{{ t("project_form.access_token") }}</option></select>
        <small v-if="p.app">{{ t("project_form.access_app_note") }} <a :href="app.installUrl" target="_blank" rel="noopener">{{ t("github.choose") }}</a></small>
      </div>
    </template>
    <template v-if="!throughApp">
      <label :for="id('token')">{{ t("project_form.token") }}</label>
      <div>
        <input :id="id('token')" v-model="token" type="password" autocomplete="new-password" :placeholder="hasToken ? t('common.saved_secret') : ''" />
        <small>{{ t("project_form.token_note") }}</small>
        <small v-if="onGitHub && !app"><Rich k="project_form.access_offer"><template #link="{ text }"><RouterLink to="/admin/github"><component :is="() => text" /></RouterLink></template></Rich></small>
      </div>
    </template>

    <label :for="id('deliver')">{{ t("project_form.send") }}</label>
    <div>
      <select :id="id('deliver')" v-model="p.deliver"><option value="off">{{ t("project_form.send_off") }}</option><option value="pull_request">{{ t("project_form.send_pull") }}</option><option value="push">{{ t("project_form.send_push") }}</option></select>
      {{ " " }}<label v-if="p.deliver !== 'off'" class="inline"><Rich k="project_form.every" :values="{ minutes: p.deliverMinutes || 0 }"><template #input><input v-model.number="p.deliverMinutes" type="number" min="1" max="10080" required /></template></Rich></label>
    </div>
    <span>{{ t("project.approvals") }}</span>
    <div><label class="check"><input v-model="p.approvals" type="checkbox" /> {{ t("project_form.approvals") }}</label></div>

    <span>{{ t("preview.title") }}</span>
    <div><label class="check"><input v-model="p.allowBuild" type="checkbox" /> {{ t("project_form.preview") }}</label><small>{{ t("project_form.preview_note") }}</small></div>
    <template v-if="bundled.length">
      <label :for="id('bundled')">{{ t("project_form.bundled") }}</label>
      <div>
        <select :id="id('bundled')" v-model="p.bundled"><option value="">{{ t("project_form.bundled_none") }}</option><option v-for="b in bundled" :key="b" :value="b">{{ t("project_form.bundled_one", { name: b }) }}</option></select>
        <small><Rich k="project_form.bundled_note" :values="{ file: '.hometranslate/project.yaml' }" /></small>
      </div>
    </template>

    <details class="more">
      <summary>{{ t("project_form.more") }}</summary>
      <div class="form">
        <label :for="id('poll')">{{ t("project_form.poll") }}</label>
        <div><label class="inline"><Rich k="project_form.poll_every" :values="{ minutes: p.pollMinutes || 0 }"><template #input><input :id="id('poll')" v-model.number="p.pollMinutes" type="number" min="1" max="10080" required /></template></Rich></label></div>
        <label :for="id('name')">{{ t("project_form.commit_as") }}</label>
        <div><input :id="id('name')" v-model="p.commitName" /> <input v-model="p.commitEmail" :aria-label="t('project_form.commit_email')" /><small>{{ t("project_form.commit_note") }}</small></div>
        <label :for="id('db')">{{ t("project_form.pull_branch") }}</label>
        <div><input :id="id('db')" v-model="p.deliverBranch" /></div>
        <label :for="id('api')">{{ t("project_form.api") }}</label>
        <div><input :id="id('api')" v-model="p.apiUrl" type="url" :placeholder="t('project_form.api_default')" /></div>
      </div>
    </details>

    <div class="end">
      <p v-if="error" class="notice bad" role="alert">{{ error }}</p>
      <button class="main" :disabled="busy">{{ project ? t("project_form.save") : t("projects.add") }}</button>
      <template v-if="project">
        <button v-if="!sure" type="button" @click="sure = true">{{ t("project_form.remove") }}</button>
        <span v-else class="notice">
          {{ t("project_form.remove_note", { slug: project.slug }) }}
          <button type="button" :disabled="busy" @click="run(() => api.deleteProject(project!.slug), t('project_form.removed'))">{{ t("project_form.remove_yes") }}</button>
          <button type="button" @click="sure = false">{{ t("project_form.remove_no") }}</button>
        </span>
      </template>
    </div>
  </form>
</template>
