// Browser acceptance check; run with Playwright and its Chromium browser installed.
import assert from "node:assert/strict";
import { chromium } from "playwright";

const assets = new URL("../ui/static/", import.meta.url);
const browser = await chromium.launch();
try {
  for (const mode of ["local", "fleet"]) {
    const page = await browser.newPage({ viewport: { width: 320, height: 600 }, reducedMotion: "reduce" });
    try {
      await page.route("http://alloy.example/**", async (route) => {
        switch (new URL(route.request().url()).pathname) {
          case "/": return route.fulfill({ path: new URL("index.html", assets).pathname });
          case "/app.css": return route.fulfill({ path: new URL("app.css", assets).pathname });
          case "/app.js": return route.fulfill({ path: new URL("app.js", assets).pathname });
          case "/api/config": return route.fulfill({ json: {
            mode, mode_configured: true, options: { operation_mode: mode }, secrets: {}, restart_required: false,
          } });
          case "/api/status": return route.fulfill({ json: { alloy_ready: true, alloy_healthy: true } });
          default: return route.abort();
        }
      });
      await page.goto("http://alloy.example/");
      await page.locator(".actions").waitFor({ state: "visible" });
      const { width, scrollWidth, buttons } = await page.evaluate(() => ({
        width: document.documentElement.clientWidth,
        scrollWidth: document.documentElement.scrollWidth,
        buttons: Array.from(document.querySelectorAll(".actions button"), (button) => {
          const { left, right } = button.getBoundingClientRect();
          return { label: button.textContent, left, right };
        }),
      }));
      assert.equal(scrollWidth, width, `${mode} Step 2 must not scroll sideways at 320px`);
      for (const { label, left, right } of buttons) {
        assert.ok(0 <= left && right <= width, `${mode}: ${label} must fit the viewport`);
      }

      await page.evaluate(() => {
        document.querySelectorAll("details").forEach((details) => { details.open = true; });
      });
      await page.locator("#wizard-mode-back").focus();
      let focusedFields = 0;
      for (let tab = 0; tab < 100; tab += 1) {
        await page.keyboard.press("Tab");
        const focus = await page.evaluate(() => {
          const active = document.activeElement;
          if (active.closest(".actions")) return { atActions: true };
          if (!active.matches("input, select, textarea, summary")) return null;
          const rect = active.getBoundingClientRect();
          const bar = document.querySelector(".actions").getBoundingClientRect();
          return { label: active.name || active.id || active.textContent, bottom: rect.bottom, barTop: bar.top };
        });
        if (!focus) continue;
        if (focus.atActions) break;
        focusedFields += 1;
        assert.ok(focus.bottom <= focus.barTop + 1, `${mode}: focused ${focus.label} must not be behind the action bar`);
      }
      assert.ok(focusedFields > 0, `${mode}: reach form fields by Tab`);
      assert.equal(await page.locator("#test-connections").evaluate((button) => button === document.activeElement), true);
      console.log(`${mode}: Step 2 fits 320px; ${focusedFields} focused controls clear the action bar`);
    } finally {
      await page.close();
    }
  }
} finally {
  await browser.close();
}
