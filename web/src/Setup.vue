<script setup lang="ts">
import { ref } from "vue";
import { useRouter } from "vue-router";
import { api } from "./api";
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
    <h1>Set up HomeTranslate</h1>
    <p class="lead">Enter the setup code from the end of the server's log. It proves that you run this server.</p>
    <form class="form" @submit.prevent="go">
      <label for="code">Setup code</label>
      <div><input id="code" v-model="code" required autocomplete="off" spellcheck="false" size="30" /></div>
      <span>Address</span>
      <p>This site will be known as <b>{{ here }}</b>. If people reach it at another address, open it there first.</p>
      <div class="end"><p v-if="error" class="notice bad" role="alert">{{ error }}</p><button class="main">Continue</button></div>
    </form>
  </main>
</template>
