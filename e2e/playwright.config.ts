import { defineConfig } from "@playwright/test";

// CI-only browser smoke for the supported Core Pod. The base URL is provided by
// scripts/e2e-core.sh; a developer can point it at any running Core.
export default defineConfig({
  testDir: ".",
  testMatch: "*.spec.ts",
  timeout: 30_000,
  expect: { timeout: 10_000 },
  fullyParallel: false,
  workers: 1,
  retries: 1,
  reporter: [["list"]],
  use: {
    baseURL: process.env.ATHANOR_E2E_BASE_URL || "http://127.0.0.1:7420",
    trace: "retain-on-failure",
    screenshot: "only-on-failure",
    video: "retain-on-failure",
  },
});
