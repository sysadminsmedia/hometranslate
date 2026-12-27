<script setup lang="ts">
import { useRoute } from "vue-router";
import { api } from "./api";
import Setup from "./Setup.vue";
import { dismiss, me, toasts } from "./state";

const route = useRoute();
const demo = import.meta.env.MODE === "demo";
const signIn = (url: string) => url + (url.includes("?") ? "&" : "?") + "next=" + encodeURIComponent(route.fullPath);
async function signOut() { await api.logout(); location.reload(); }
</script>

<template>
  <header class="top">
    <RouterLink to="/" class="brand"><img src="/logo.svg" alt="" />HomeTranslate</RouterLink>
    <div id="crumb" class="crumb"></div>
    <span v-if="demo" class="demo-note">Demo. Your edits stay in this browser tab.</span>
    <RouterLink v-if="me.user?.admin" to="/admin">Admin</RouterLink>
    <template v-if="me.user">
      <span class="who">{{ me.user.name }}</span>
      <button v-if="!demo" class="on-dark" @click="signOut">Sign out</button>
    </template>
    <template v-else>
      <a v-for="l in me.logins" :key="l.url" :href="signIn(l.url)" class="button on-dark">Sign in with {{ l.name }}</a>
    </template>
  </header>
  <Setup v-if="me.setup && !me.user" />
  <main v-else-if="!me.user && !me.publicRead" class="page"><h1>Sign in to translate</h1><p>This site is only open to signed-in translators.</p></main>
  <RouterView v-else :key="route.path.startsWith('/admin') ? 'admin' : String(route.params.project ?? '') + '/' + String(route.params.locale ?? route.path)" />
  <div class="toasts" role="status">
    <button v-for="t in toasts" :key="t.id" :class="{ bad: t.bad }" title="Dismiss" @click="dismiss(t.id)">{{ t.text }}</button>
  </div>
</template>
