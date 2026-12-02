import { defineConfig, devices } from "@playwright/test";

// Run through e2e/run.sh, which boots the stack the spec talks to.
export default defineConfig({
  testDir: "e2e",
  timeout: 60_000,
  expect: { timeout: 10_000 },
  workers: 1,
  reporter: [["list"]],
  outputDir: "e2e/.results",
  use: {
    ...devices["Desktop Chrome"],
    baseURL: process.env.E2E_SITE_URL ?? "http://localhost:14173",
    trace: "retain-on-failure",
  },
});
