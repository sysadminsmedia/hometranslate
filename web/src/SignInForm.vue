<script setup lang="ts">
import { computed, ref } from "vue";
import { api, type Settings } from "./api";
import { t } from "./i18n";
import { toast } from "./state";

const props = defineProps<{ signIn?: Settings["signIns"][number]; site: string; taken: string[] }>();
const emit = defineEmits<{ saved: [] }>();
const github = ref(props.signIn ? props.signIn.id === "github" : !props.taken.includes("github"));
const s = ref({ id: "", name: "", issuer: "", clientId: "", groupsClaim: "groups", ...props.signIn });
const allowed = ref(props.signIn?.allowedGroups.join(", ") ?? "");
const admins = ref(props.signIn?.adminGroups.join(", ") ?? "");
const secret = ref("");
const slug = computed(() => (github.value ? "github" : s.value.id));
const callback = computed(() => `${props.site}/auth/callback/${slug.value || "…"}`);
const el = (n: string) => `signin-${props.signIn?.id ?? "new"}-${n}`;
const list = (t: string) => t.split(",").map(x => x.trim()).filter(Boolean);
const error = ref("");
async function run(what: () => Promise<unknown>, done: string) {
  error.value = "";
  try { await what(); secret.value = ""; toast(done); emit("saved"); } catch (e) { error.value = (e as Error).message; }
}
const save = () => run(() => api.saveSignIn({ id: slug.value, name: s.value.name, issuer: s.value.issuer, clientId: s.value.clientId, groupsClaim: s.value.groupsClaim,
  allowedGroups: list(allowed.value), adminGroups: list(admins.value), secret: secret.value, new: !props.signIn }), t("sign_in_form.saved"));
</script>

<template>
  <form class="form" @submit.prevent="save">
    <template v-if="!signIn">
      <label :for="el('kind')">{{ t("sign_in_form.kind") }}</label>
      <div><select :id="el('kind')" v-model="github"><option :value="true" :disabled="taken.includes('github')">GitHub</option><option :value="false">{{ t("sign_in_form.oidc") }}</option></select></div>
    </template>
    <template v-if="!github">
      <template v-if="!signIn">
        <label :for="el('id')">{{ t("common.short_name") }}</label>
        <div><input :id="el('id')" v-model="s.id" required pattern="[a-z0-9][a-z0-9\-]*" placeholder="sso" /></div>
      </template>
      <label :for="el('name')">{{ t("sign_in_form.name") }}</label>
      <div><input :id="el('name')" v-model="s.name" placeholder="Example SSO" /></div>
      <label :for="el('issuer')">{{ t("sign_in_form.issuer") }}</label>
      <div><input :id="el('issuer')" v-model="s.issuer" type="url" required placeholder="https://auth.example.com/application/o/hometranslate/" /></div>
    </template>
    <span>{{ t("sign_in_form.redirect") }}</span>
    <div><code>{{ callback }}</code><small>{{ github ? t("sign_in_form.redirect_github") : t("sign_in_form.redirect_oidc") }}</small></div>
    <label :for="el('client')">{{ t("sign_in_form.client_id") }}</label>
    <div><input :id="el('client')" v-model="s.clientId" required autocomplete="off" /></div>
    <label :for="el('secret')">{{ t("sign_in_form.client_secret") }}</label>
    <div><input :id="el('secret')" v-model="secret" type="password" autocomplete="new-password" :required="!signIn?.hasSecret" :placeholder="signIn?.hasSecret ? t('common.saved_secret') : ''" /></div>
    <template v-if="!github">
      <label :for="el('allowed')">{{ t("sign_in_form.allowed") }}</label>
      <div><input :id="el('allowed')" v-model="allowed" :placeholder="t('sign_in_form.everyone')" /><small>{{ t("sign_in_form.groups_note") }}</small></div>
      <label :for="el('admins')">{{ t("sign_in_form.admins") }}</label>
      <div><input :id="el('admins')" v-model="admins" :placeholder="t('sign_in_form.admins_default')" /><small>{{ t("sign_in_form.admins_note") }}</small></div>
      <label :for="el('claim')">{{ t("sign_in_form.groups_claim") }}</label>
      <div><input :id="el('claim')" v-model="s.groupsClaim" /></div>
    </template>
    <div class="end">
      <p v-if="error" class="notice bad" role="alert">{{ error }}</p>
      <button class="main">{{ signIn ? t("sign_in_form.save") : t("sign_in_form.add") }}</button>
      <button v-if="signIn" type="button" @click="run(() => api.deleteSignIn(signIn!.id), t('sign_in_form.removed'))">{{ t("sign_in_form.remove") }}</button>
    </div>
  </form>
</template>
