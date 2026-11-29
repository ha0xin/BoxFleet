import { expect, test } from "@playwright/test";

test("responsive shell, theme persistence, and stream network events", async ({ page }) => {
  const pageErrors: string[] = [];
  page.on("pageerror", (error) => pageErrors.push(error.message));

  const at = new Date().toISOString();
  await page.route("**/api/admin/network-events?*", (route) =>
    route.fulfill({
      json: {
        total: 1,
        events: [
          {
            id: "stream-1",
            event_time: at,
            source: "stream",
            connection_id: "session-smoke-1",
            node_name: "edge",
            user_name: "alice",
            auth_name: "vless@alice",
            source_ip: "192.0.2.10",
            target_host: "example.com",
            target_port: 443,
            action: "connect",
            raw_message: "",
            count: 1,
            network: "tcp",
            uplink_bytes: 1024,
            downlink_bytes: 2048,
            duration_ms: 60000,
            connections_closed: 1,
            outbound: "direct",
            window_start: at,
            window_end: at,
            created_at: at
          }
        ]
      }
    })
  );

  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto("network-events");
  await expect(page.locator("aside")).toBeVisible();
  await expect(page.getByText("192.0.2.10", { exact: true })).toBeVisible();
  await expect(page.getByText("Closed", { exact: true })).toBeVisible();
  await page.getByRole("button", { name: "Expand network event" }).click();
  await expect(page.getByLabel("Log entry details")).toContainText("session-smoke-1");

  await page.getByRole("button", { name: "Switch to dark mode" }).click();
  await expect(page.locator("html")).toHaveAttribute("data-mode", "dark");
  await page.reload();
  await expect(page.locator("html")).toHaveAttribute("data-mode", "dark");

  await page.setViewportSize({ width: 390, height: 844 });
  await expect(page.locator("aside")).toHaveCount(0);
  const trigger = page.locator('main button[aria-label*="sidebar"]').first();
  await expect(trigger).toBeVisible();
  await trigger.click();
  await page.getByRole("link", { name: "System Logs", exact: true }).click();
  await expect(page.getByRole("heading", { name: "System Logs", exact: true })).toBeVisible();
  const overflow = await page.evaluate(() => document.documentElement.scrollWidth > window.innerWidth);
  expect(overflow).toBe(false);
  expect(pageErrors).toEqual([]);
});
