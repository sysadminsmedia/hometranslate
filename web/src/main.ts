import "@fontsource-variable/atkinson-hyperlegible-next";
import "./style.css";
import { createApp } from "vue";
import { createMemoryHistory, createRouter, createWebHistory } from "vue-router";
import App from "./App.vue";
import { startLanguage } from "./i18n";
import Admin from "./Admin.vue";
import Editor from "./Editor.vue";
import Projects from "./Projects.vue";
import Languages from "./Languages.vue";
import { connect, loadMe, toast } from "./state";

const demo = import.meta.env.MODE === "demo";
const router = createRouter({
  history: demo ? createMemoryHistory() : createWebHistory(),
  routes: [
    { path: "/", component: Projects },
    { path: "/admin/:tab(projects)/:slug/:page(settings)?", component: Admin },
    { path: "/admin/:tab(projects|new-project|github|sign-in|site|people)?", component: Admin },
    { path: "/:project", component: Languages, props: true },
    { path: "/:project/:locale", component: Editor, props: true },
    { path: "/:rest(.*)", redirect: "/" },
  ],
});

async function start() {
  if (demo) await (await import("./demo")).startDemo(router);
  else connect();
  await startLanguage();
  await loadMe().catch(e => toast(e.message, true));
  createApp(App).use(router).mount("#app");
}
start();
