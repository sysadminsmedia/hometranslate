<script setup lang="ts">
// The site's own GitHub App: created here, then installed on repositories.
import { ref } from "vue";
import { api, type Repository, type Settings } from "./api";
import { t } from "./i18n";
import { toast } from "./state";

const props = defineProps<{ app: Settings["githubApp"]; used: boolean }>();
const emit = defineEmits<{ saved: [] }>();
const organization = ref("");
const error = ref("");
const repositories = ref<Repository[]>();
if (props.app) api.githubRepositories().then(r => { repositories.value = r; }, e => { error.value = e.message; });

async function create() {
  error.value = "";
  try {
    const { url, manifest } = await api.startGitHubApp(organization.value);
    // GitHub takes the description of the app as a form, sent by the browser.
    const form = Object.assign(document.createElement("form"), { method: "post", action: url });
    form.append(Object.assign(document.createElement("input"), { type: "hidden", name: "manifest", value: JSON.stringify(manifest) }));
    document.body.append(form);
    form.submit();
  } catch (e) { error.value = (e as Error).message; }
}
const sure = ref(false);
async function remove() {
  error.value = "";
  try { await api.deleteGitHubApp(); toast(t("github.disconnected")); emit("saved"); } catch (e) { error.value = (e as Error).message; }
}
</script>

<template>
  <section>
    <div class="head"><h1>GitHub</h1></div>
    <p class="lead">{{ t("github.lead") }}</p>
    <form v-if="!app" class="form settings" @submit.prevent="create">
      <label for="organization">{{ t("github.organization") }}</label>
      <div><input id="organization" v-model="organization" autocomplete="off" spellcheck="false" :placeholder="t('github.own_account')" /><small>{{ t("github.organization_note") }}</small></div>
      <div class="end"><p v-if="error" class="notice bad" role="alert">{{ error }}</p><button class="main">{{ t("github.create") }}</button></div>
    </form>
    <dl v-else class="facts">
      <dt>{{ t("github.app") }}</dt>
      <dd><a :href="app.url" target="_blank" rel="noopener">{{ app.name }}</a></dd>
      <dt>{{ t("github.repositories") }}</dt>
      <dd>
        <p v-if="error" class="notice bad" role="alert">{{ error }}</p>
        <template v-else-if="repositories">
          <p v-if="!repositories.length">{{ t("github.none") }}</p>
          <ul v-else class="people"><li v-for="r in repositories" :key="r.full_name">{{ r.full_name }}</li></ul>
        </template>
        <p><a :href="app.installUrl" class="button">{{ t("github.choose") }}</a></p>
      </dd>
      <dt>{{ t("github.disconnect") }}</dt>
      <dd>
        <template v-if="used">{{ t("github.in_use") }}</template>
        <button v-else-if="!sure" @click="sure = true">{{ t("github.disconnect") }}</button>
        <div v-else class="notice">{{ t("github.disconnect_note") }}
          <span class="actions"><button @click="remove">{{ t("github.disconnect_yes") }}</button><button @click="sure = false">{{ t("project_form.remove_no") }}</button></span>
        </div>
      </dd>
    </dl>
  </section>
</template>
