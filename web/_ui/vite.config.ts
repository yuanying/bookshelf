import { defineConfig } from "vite";

// `npm run dev` and `npm run preview` need a running bookshelf for /api.
const api = process.env.BOOKSHELF_API ?? "http://127.0.0.1:18082";

export default defineConfig({
  server: { proxy: { "/api": api } },
  preview: { proxy: { "/api": api } },
});
