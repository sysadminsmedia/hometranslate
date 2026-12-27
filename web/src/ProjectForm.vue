<script setup lang="ts">
import { computed, reactive, ref } from "vue";
import { api, type ProjectSettings, type Settings } from "./api";
import { toast } from "./state";

const props = defineProps<{ project?: Settings["projects"][number]; bundled: string[] }>();
const emit = defineEmits<{ saved: []; added: [slug: string] }>();
const blank: ProjectSettings = { slug: "", git: "", branch: "main", forge: "", apiUrl: "", deliver: "off", deliverBranch: "hometranslate", deliverMinutes: 15, pollMinutes: 10,
  commitName: "HomeTranslate", commitEmail: "hometranslate@localhost", allowBuild: false, approvals: false, bundled: "" };
const { hasToken = false, ...saved } = props.project ?? { ...blank, hasToken: false };
const p = reactive<ProjectSettings>({ ...saved });
const token = ref("");
const id = (n: string) => `${props.project?.slug ?? "new"}-${n}`;
const onGitHub = computed(() => /^https:\/\/github\.com\//.test(p.git));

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
const save = () => run(() => api.saveProject({ ...p, token: token.value, new: !props.project }), props.project ? "Project saved" : "Project added");
const sure = ref(false);
</script>

<template>
  <form class="form" @submit.prevent="save">
    <template v-if="!project">
      <label :for="id('slug')">Short name</label>
      <div><input :id="id('slug')" v-model="p.slug" required pattern="[a-z0-9][a-z0-9\-]*" placeholder="my-app" /><small>Used in web addresses. Lowercase letters, digits and dashes.</small></div>
    </template>
    <label :for="id('git')">Repository</label>
    <div><input :id="id('git')" v-model="p.git" required placeholder="https://github.com/owner/name.git" /></div>
    <label :for="id('branch')">Branch</label>
    <div><input :id="id('branch')" v-model="p.branch" required /></div>
    <template v-if="!onGitHub">
      <label :for="id('forge')">Hosted on</label>
      <div><select :id="id('forge')" v-model="p.forge"><option value="">Something else</option><option value="forgejo">Forgejo or Gitea</option><option value="github">GitHub Enterprise</option></select></div>
    </template>
    <label :for="id('token')">Access token</label>
    <div>
      <input :id="id('token')" v-model="token" type="password" autocomplete="new-password" :placeholder="hasToken ? 'Saved. Type to replace it' : ''" />
      <small>Needed for private repositories and for sending translations. On GitHub, a fine-grained token that can read and write Contents and Pull requests.</small>
    </div>

    <label :for="id('deliver')">Send translations</label>
    <div>
      <select :id="id('deliver')" v-model="p.deliver"><option value="off">Not yet, only collect them</option><option value="pull_request">As a pull request</option><option value="push">Straight to the branch</option></select>
      <label v-if="p.deliver !== 'off'" class="inline">every <input v-model.number="p.deliverMinutes" type="number" min="1" max="10080" required /> minutes</label>
    </div>
    <span>Approvals</span>
    <div><label class="check"><input v-model="p.approvals" type="checkbox" /> Only send translations a reviewer has approved</label></div>

    <span>Live preview</span>
    <div><label class="check"><input v-model="p.allowBuild" type="checkbox" /> Show texts in the app's real interface</label><small>Compiles the repository's Vue code, in the build container, for the translator's browser to show. The app itself is not run or hosted.</small></div>
    <template v-if="bundled.length">
      <label :for="id('bundled')">Settings to use</label>
      <div>
        <select :id="id('bundled')" v-model="p.bundled"><option value="">Only the repository's own</option><option v-for="b in bundled" :key="b" :value="b">The ones included for {{ b }}</option></select>
        <small>A repository describes its files in <code>.hometranslate/project.yaml</code>. Included ones are used until it has that file.</small>
      </div>
    </template>

    <details class="more">
      <summary>More settings</summary>
      <div class="form">
        <label :for="id('poll')">Check for changes</label>
        <div><label class="inline">every <input :id="id('poll')" v-model.number="p.pollMinutes" type="number" min="1" max="10080" required /> minutes, in case a webhook is missed</label></div>
        <label :for="id('name')">Commit as</label>
        <div><input :id="id('name')" v-model="p.commitName" /> <input v-model="p.commitEmail" aria-label="Commit email" /><small>Translators stay the authors of their own commits.</small></div>
        <label :for="id('db')">Pull request branch</label>
        <div><input :id="id('db')" v-model="p.deliverBranch" /></div>
        <label :for="id('api')">API address</label>
        <div><input :id="id('api')" v-model="p.apiUrl" type="url" placeholder="Worked out from the repository" /></div>
      </div>
    </details>

    <div class="end">
      <p v-if="error" class="notice bad" role="alert">{{ error }}</p>
      <button class="main" :disabled="busy">{{ project ? "Save project" : "Add project" }}</button>
      <template v-if="project">
        <button v-if="!sure" type="button" @click="sure = true">Remove project</button>
        <span v-else class="notice">
          Stops translating it here. Its translations are kept, and come back if you add it again as “{{ project.slug }}”.
          <button type="button" :disabled="busy" @click="run(() => api.deleteProject(project!.slug), 'Project removed')">Remove it</button>
          <button type="button" @click="sure = false">Keep it</button>
        </span>
      </template>
    </div>
  </form>
</template>
