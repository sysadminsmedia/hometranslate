<script setup lang="ts">
import { useRoute } from "vue-router";
import { api } from "./api";
import { chooseLanguage, language, languages, t } from "./i18n";
import Setup from "./Setup.vue";
import { languageName } from "./languages";
import { dismiss, me, toast, toasts } from "./state";

const route = useRoute();
const demo = import.meta.env.MODE === "demo";
const signIn = (url: string) => url + (url.includes("?") ? "&" : "?") + "next=" + encodeURIComponent(route.fullPath);
const pick = (e: Event) => chooseLanguage((e.target as HTMLSelectElement).value).catch(e => toast(e.message, true));
async function signOut() { await api.logout(); location.reload(); }
</script>

<template>
  <header class="top">
    <RouterLink to="/" class="brand"><img src="/logo.svg" alt="" />HomeTranslate</RouterLink>
    <div id="crumb" class="crumb"></div>
    <span v-if="demo" class="demo-note">{{ t("app.demo_note") }}</span>
    <select v-if="languages.length > 1" :value="language" class="on-dark" :aria-label="t('app.site_language')" :title="t('app.site_language')" @change="pick">
      <option v-for="l in languages" :key="l" :value="l">{{ languageName(l, true) }}</option>
    </select>
    <RouterLink v-if="me.user?.admin" to="/admin">{{ t("app.admin") }}</RouterLink>
    <template v-if="me.user">
      <span class="who">{{ me.user.name }}</span>
      <button v-if="!demo" class="on-dark" @click="signOut">{{ t("app.sign_out") }}</button>
    </template>
    <template v-else>
      <a v-for="l in me.logins" :key="l.url" :href="signIn(l.url)" class="button on-dark">{{ t("app.sign_in_with", { name: l.name }) }}</a>
    </template>
  </header>
  <Setup v-if="me.setup && !me.user" />
  <main v-else-if="!me.user && !me.publicRead" class="page"><h1>{{ t("app.sign_in_first") }}</h1><p>{{ t("app.sign_in_first_note") }}</p></main>
  <RouterView v-else :key="route.path.startsWith('/admin') ? 'admin' : String(route.params.project ?? '') + '/' + String(route.params.locale ?? route.path)" />
  <div class="toasts" role="status">
    <button v-for="x in toasts" :key="x.id" :class="{ bad: x.bad }" :title="t('common.dismiss')" @click="dismiss(x.id)">{{ x.text }}</button>
  </div>
</template>
