import vue from "@vitejs/plugin-vue";
import { defineConfig } from "vite";

export default defineConfig({
  plugins: [vue()],
  server: {
    // `pnpm dev` beside a running server; see docs/development.md
    proxy: Object.fromEntries(["/api", "/auth", "/badge", "/preview", "/webhooks"].map(p => [p, "http://127.0.0.1:8080"])),
  },
});
