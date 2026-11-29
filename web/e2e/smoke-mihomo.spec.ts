import { expect, test } from "@playwright/test";

test("mihomo profiles create, edit YAML/JS processors, and preview config", async ({ page }) => {
  const pageErrors: string[] = [];
  page.on("pageerror", (error) => pageErrors.push(error.message));

  await page.goto("users");
  await page.getByRole("button", { name: "Create", exact: true }).click();
  await page.getByLabel("Name", { exact: true }).fill("mihomo-smoke");
  await page.getByRole("button", { name: "Create user" }).click();

  await page.getByRole("link", { name: "Mihomo Profiles", exact: true }).click();
  await expect(page.getByRole("heading", { name: "Mihomo Profiles", exact: true })).toBeVisible();

  await page.getByRole("button", { name: "New configuration" }).click();
  await expect(page).toHaveURL(/\/admin\/mihomo-profiles\/new$/);
  await page.getByLabel("Configuration name").fill("mihomo-smoke");
  await page.getByRole("button", { name: "Continue" }).click();
  await expect(page.getByText("Processor pipeline", { exact: true })).toBeVisible();
  await page.getByRole("button", { name: "Create configuration" }).click();
  await expect(page).toHaveURL(/\/admin\/mihomo-profiles\/[^/]+\/edit$/);

  await page.getByRole("button", { name: "Custom YAML" }).click();
  await page.getByLabel("Processor name").fill("Custom routes");
  await expect(page.locator(".monaco-editor").first()).toBeVisible();

  await page.getByRole("button", { name: "Custom JS" }).click();
  await expect(page.locator(".monaco-editor").first()).toBeVisible();

  await page.getByRole("button", { name: "Preview config" }).click();
  await expect(page.getByText("mixed-port", { exact: false }).first()).toBeVisible();
  expect(pageErrors).toEqual([]);
});
