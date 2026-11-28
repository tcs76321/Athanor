import { test, expect } from "@playwright/test";

// The first-use happy path that must render without Ollama or a Job Pod. These
// assertions pin the truthful intake contract (ADR-0093): the operator gives a
// goal; there is no archetype or test-command field.
test("welcome, dashboard, and guided intake render", async ({ page }) => {
  await page.goto("/ui/welcome");
  await expect(page.locator("body")).toContainText(/Athanor/i);
  await expect(page.locator("body")).toContainText(/Core/i);

  await page.goto("/ui/projects/new");
  await expect(page.locator('[name="goal"]')).toBeVisible();
  await expect(page.locator('[name="archetype"]')).toHaveCount(0);
  await expect(page.locator('[name="test_command"]')).toHaveCount(0);

  await page.goto("/ui");
  await expect(page.locator("body")).toContainText(/Athanor/i);
});
