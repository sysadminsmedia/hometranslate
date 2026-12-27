<script setup lang="ts">
import { computed, ref } from "vue";
import { api, type Settings } from "./api";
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
  allowedGroups: list(allowed.value), adminGroups: list(admins.value), secret: secret.value, new: !props.signIn }), "Sign-in saved");
</script>

<template>
  <form class="form" @submit.prevent="save">
    <template v-if="!signIn">
      <label :for="el('kind')">Kind</label>
      <div><select :id="el('kind')" v-model="github"><option :value="true" :disabled="taken.includes('github')">GitHub</option><option :value="false">OpenID Connect: Authentik, Keycloak, Forgejo and others</option></select></div>
    </template>
    <template v-if="!github">
      <template v-if="!signIn">
        <label :for="el('id')">Short name</label>
        <div><input :id="el('id')" v-model="s.id" required pattern="[a-z0-9][a-z0-9\-]*" placeholder="sso" /></div>
      </template>
      <label :for="el('name')">Name on the button</label>
      <div><input :id="el('name')" v-model="s.name" placeholder="Example SSO" /></div>
      <label :for="el('issuer')">Issuer</label>
      <div><input :id="el('issuer')" v-model="s.issuer" type="url" required placeholder="https://auth.example.com/application/o/hometranslate/" /></div>
    </template>
    <span>Redirect address</span>
    <div><code>{{ callback }}</code><small>{{ github ? "Enter this as the authorization callback URL of a GitHub OAuth app. Anyone with a GitHub account will be able to translate." : "Enter this in the provider." }}</small></div>
    <label :for="el('client')">Client ID</label>
    <div><input :id="el('client')" v-model="s.clientId" required autocomplete="off" /></div>
    <label :for="el('secret')">Client secret</label>
    <div><input :id="el('secret')" v-model="secret" type="password" autocomplete="new-password" :required="!signIn?.hasSecret" :placeholder="signIn?.hasSecret ? 'Saved. Type to replace it' : ''" /></div>
    <template v-if="!github">
      <label :for="el('allowed')">Who may translate</label>
      <div><input :id="el('allowed')" v-model="allowed" placeholder="Everyone" /><small>Groups, separated by commas.</small></div>
      <label :for="el('admins')">Who is an admin</label>
      <div><input :id="el('admins')" v-model="admins" placeholder="Decided under People" /><small>Groups, separated by commas. Checked at each sign-in.</small></div>
      <label :for="el('claim')">Groups claim</label>
      <div><input :id="el('claim')" v-model="s.groupsClaim" /></div>
    </template>
    <div class="end">
      <p v-if="error" class="notice bad" role="alert">{{ error }}</p>
      <button class="main">{{ signIn ? "Save sign-in" : "Add sign-in" }}</button>
      <button v-if="signIn" type="button" @click="run(() => api.deleteSignIn(signIn!.id), 'Sign-in removed')">Remove sign-in</button>
    </div>
  </form>
</template>
