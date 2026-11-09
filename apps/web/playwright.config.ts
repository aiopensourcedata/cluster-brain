import { defineConfig } from "@playwright/test";
export default defineConfig({
  testDir: "./e2e",
  workers: 1,
  use: {
    baseURL: process.env.CB_TEST_URL ?? "http://127.0.0.1:18080",
    viewport: { width: 1440, height: 1000 },
    launchOptions: {
      ...(process.env.CB_TEST_CHROME
        ? { executablePath: process.env.CB_TEST_CHROME }
        : {}),
      args: ["--no-sandbox"],
    },
  },
});
