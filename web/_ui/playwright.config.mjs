import { defineConfig } from "@playwright/test";

const baseURL = "http://127.0.0.1:19385";

export default defineConfig({
  testDir: "./e2e",
  testMatch: "*.e2e.ts",
  outputDir: "./node_modules/.cache/playwright",
  use: { baseURL, locale: "ja-JP", timezoneId: "Asia/Tokyo" },
  webServer: {
    command: "npm run build && cd ../.. && go test -count=1 -run '^TestWebE2E$' ./cmd/bookshelf",
    env: { BOOKSHELF_E2E: "1" },
    url: baseURL + "/healthz",
    gracefulShutdown: { signal: "SIGTERM", timeout: 3000 },
  },
});
