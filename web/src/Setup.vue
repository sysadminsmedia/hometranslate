<script setup lang="ts">
import { ref } from "vue";
import { useRouter } from "vue-router";
import { api } from "./api";
import { Rich, t } from "./i18n";
import { loadMe } from "./state";

const router = useRouter();
const code = ref("");
const error = ref("");
const here = location.origin;
async function go() {
  error.value = "";
  try {
    await api.setup(code.value);
    await loadMe();
    router.push("/admin");
  } catch (e) { error.value = (e as Error).message; }
}
</script>

<template>
  <main class="page">
    <h1>{{ t("setup.title") }}</h1>
    <p class="lead">{{ t("setup.lead") }}</p>
    <form class="form" @submit.prevent="go">
      <label for="code">{{ t("setup.code") }}</label>
      <div><input id="code" v-model="code" required autocomplete="off" spellcheck="false" size="30" /></div>
      <span>{{ t("setup.address") }}</span>
      <p><Rich k="setup.address_note" :values="{ address: here }" /></p>
      <div class="end"><p v-if="error" class="notice bad" role="alert">{{ error }}</p><button class="main">{{ t("setup.continue") }}</button></div>
    </form>
  </main>
</template>
