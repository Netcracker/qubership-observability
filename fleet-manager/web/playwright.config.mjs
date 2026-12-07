import process from "node:process";
import { defineConfig } from "@playwright/test";

// GitHub's Ubuntu runners ship Google Chrome, so CI uses it and downloads no browser.
// Elsewhere the tests use the Chromium build that `make web-browser` installs.
const channel = process.env.CI ? "chrome" : undefined;

export default defineConfig({
  testDir: "test",
  testMatch: "*.spec.mjs",
  globalSetup: "./test/global-setup.mjs",
  outputDir: "../bin/web/test-results",
  forbidOnly: !!process.env.CI,
  reporter: "list",
  projects: [
    {
      name: "chromium",
      use: { browserName: "chromium", channel },
    },
  ],
});
