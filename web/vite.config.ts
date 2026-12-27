import vue from "@vitejs/plugin-vue";
import { defineConfig } from "vite";

export default defineConfig({
  plugins: [vue()],
  server: {
    // `pnpm dev` against a server started with url: http://localhost:5173
    proxy: Object.fromEntries(["/api", "/auth", "/webhooks"].map(p => [p, "http://127.0.0.1:8080"])),
  },
});
