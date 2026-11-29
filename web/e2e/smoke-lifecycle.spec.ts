import { expect, type Page, test } from "@playwright/test";

test("admin lifecycle: enroll, create, grant, rotate, revoke, and delete", async ({ page }) => {
  await page.goto(".");
  await expect(page.getByRole("heading", { name: "Overview", exact: true })).toBeVisible();

  await page.getByRole("link", { name: "Nodes", exact: true }).click();
  await expect(page.getByRole("heading", { name: "Nodes", exact: true })).toBeVisible();
  await page.getByRole("button", { name: "Enroll", exact: true }).click();
  await page.getByLabel("Node name").fill("edge-ui");
  await page.getByRole("dialog").getByLabel("Public host").fill("203.0.113.50");
  await page.getByRole("button", { name: "Generate bootstrap" }).click();
  await expect(page.getByText("Install command", { exact: true })).toBeVisible();
  await page.getByRole("button", { name: "Done", exact: true }).click();
  await expectRowVisible(page, "edge-ui");

  await page.getByRole("link", { name: "Users", exact: true }).click();
  await expect(page.getByRole("heading", { name: "Users", exact: true })).toBeVisible();
  await page.getByRole("button", { name: "Create", exact: true }).click();
  await page.getByLabel("Name", { exact: true }).fill("alice-ui");
  await page.getByRole("button", { name: "Create user" }).click();
  await expectRowVisible(page, "alice-ui");

  await page.getByRole("link", { name: "Proxies", exact: true }).click();
  await expect(page.getByRole("heading", { name: "Proxies", exact: true })).toBeVisible();
  await page.getByRole("button", { name: "Create", exact: true }).click();
  await page.getByLabel("Name", { exact: true }).fill("vless-ui");
  await page.getByLabel("Listen port", { exact: true }).fill("39091");
  await page.getByRole("button", { name: "Create proxy" }).click();
  await expectRowVisible(page, "vless-ui");

  await page.getByRole("link", { name: "Users", exact: true }).click();
  await openRowActions(page, "alice-ui");
  await page.getByRole("menuitem", { name: "Manage access" }).click();
  await page.getByRole("button", { name: "Expand Other", exact: true }).click();
  await page.getByRole("checkbox", { name: /vless-ui/ }).check();
  await page.getByRole("button", { name: "Save", exact: true }).click();
  await expect(page.getByRole("dialog")).toHaveCount(0);

  const activation = await page.request.patch("/api/admin/nodes/edge-ui", { data: { status: "active" } });
  expect(activation.ok()).toBeTruthy();

  const beforeRotation = await (await page.request.get("/api/admin/users/alice-ui/connection-info")).json();
  expect(beforeRotation.nodes).toHaveLength(1);

  await openRowActions(page, "alice-ui");
  await page.getByRole("menuitem", { name: "Rotate connection keys" }).click();
  const rotationDialog = page.getByRole("dialog", { name: "Rotate connection keys" });
  await rotationDialog.getByRole("button", { name: "Rotate all keys" }).click();
  await expect(rotationDialog.getByText("1 connection key replaced")).toBeVisible();
  const afterRotation = await (await page.request.get("/api/admin/users/alice-ui/connection-info")).json();
  expect(afterRotation).not.toEqual(beforeRotation);
  await rotationDialog.getByRole("button", { name: "Done" }).click();

  await openRowActions(page, "alice-ui");
  await page.getByRole("menuitem", { name: "Manage access" }).click();
  await page.getByRole("button", { name: "Expand Other", exact: true }).click();
  await page.getByRole("checkbox", { name: "vless-ui", exact: true }).uncheck();
  await page.getByRole("button", { name: "Save", exact: true }).click();
  await expect(page.getByRole("dialog")).toHaveCount(0);

  await deleteResource(page, "Proxies", "vless-ui", "Delete proxy");
  await deleteResource(page, "Users", "alice-ui", "Delete user");
  await deleteResource(page, "Nodes", "edge-ui", "Delete node");
});

async function deleteResource(page: Page, navLabel: string, name: string, dialogHeading: string) {
  await page.getByRole("link", { name: navLabel, exact: true }).click();
  await expect(page.getByRole("heading", { name: navLabel, exact: true })).toBeVisible();
  await openRowActions(page, name);
  await page.getByRole("menuitem", { name: "Delete" }).click();
  await expect(page.getByRole("heading", { name: dialogHeading })).toBeVisible();
  await page.getByRole("button", { name: "Delete", exact: true }).click();
  await expect(page.getByRole("row").filter({ hasText: name })).toHaveCount(0);
}

async function openRowActions(page: Page, rowText: string) {
  const row = page.getByRole("row").filter({ hasText: rowText });
  await expect(row).toHaveCount(1);
  await row.getByRole("button", { name: `Actions for ${rowText}` }).click();
}

async function expectRowVisible(page: Page, rowText: string) {
  const row = page.getByRole("row").filter({ hasText: rowText });
  await expect(row).toHaveCount(1);
  await expect(row).toBeVisible();
}
