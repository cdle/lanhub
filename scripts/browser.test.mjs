import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import http from "node:http";
import { after, before, test as nodeTest } from "node:test";
import { chromium } from "playwright";

const test = (name, run) => nodeTest(name, { timeout: 60000 }, run);
const root = new URL("../internal/app/web/", import.meta.url);
const groups = [{ name: "Services", sites: [
  { name: "First", url: "https://first.example.test/", desc: "first saved", monitor: false, monitored: false },
  { name: "Second", url: "https://second.example.test/", desc: "second saved", monitor: false, monitored: false },
  { name: "Files", url: "smb://files.example.test/share", desc: "files", monitor: true, monitored: false },
] }];
const data = writable => ({
  title: "LanHub", hash: "fixture", groups, interval_seconds: 60,
  stats: { total: 3, up: 0, down: 0, unknown: 0 },
  auth_required: true, can_write: writable, quick_access: [],
});
let server, browser, base;

before(async () => {
  server = http.createServer(async (request, response) => {
    if (request.url === "/api/data") {
      response.setHeader("Content-Type", "application/json");
      response.end(JSON.stringify(data(request.headers["x-lanhub-token"] === "fixture-token")));
      return;
    }
    const name = request.url === "/" ? "index.html" : request.url.slice(1);
    if (!["index.html", "style.css", "app.js", "card-templates.js", "widget-frame.html"].includes(name)) {
      response.writeHead(404).end();
      return;
    }
    response.setHeader("Content-Type", name.endsWith(".js") ? "text/javascript" : name.endsWith(".css") ? "text/css" : "text/html");
    response.end(await readFile(new URL(name, root)));
  });
  await new Promise(resolve => server.listen(0, "127.0.0.1", resolve));
  base = "http://127.0.0.1:" + server.address().port;
  browser = await chromium.launch({
    headless: true,
    ...(process.env.PLAYWRIGHT_CHROMIUM_EXECUTABLE ? { executablePath: process.env.PLAYWRIGHT_CHROMIUM_EXECUTABLE } : {}),
  });
});

after(async () => {
  await browser?.close();
  if (server) await new Promise(resolve => server.close(resolve));
});

async function pageFor(t, { unlocked = true, ...options } = {}) {
  const context = await browser.newContext({ viewport: { width: 1280, height: 900 }, locale: "en-US", reducedMotion: "reduce", ...options });
  t.after(() => context.close());
  if (unlocked) await context.addInitScript(() => { if (window === window.top) sessionStorage.setItem("lanhub.token", "fixture-token"); });
  const page = await context.newPage();
  const errors = [];
  page.on("pageerror", error => errors.push(error.message));
  t.after(() => assert.deepEqual(errors, [], "browser JavaScript errors"));
  await page.routeWebSocket("**/api/widgets/ws", socket => {
    socket.onMessage(message => {
      assert.equal(JSON.parse(String(message)).type, "subscribe");
      socket.send('{"widgets":{}}');
    });
  });
  await page.goto(base);
  await page.locator(".card").first().waitFor();
  return page;
}

async function edit(page, index) {
  const card = page.locator(".card").nth(index);
  await card.hover();
  await card.locator(".card-btn").first().click();
}

function deferred() {
  let resolve;
  const promise = new Promise(done => { resolve = done; });
  return { promise, resolve };
}

async function pendingMutation(page, method) {
  const started = deferred(), release = deferred();
  await page.route("**/api/sites?**", async route => {
    if (route.request().method() !== method) return route.continue();
    started.resolve(route.request());
    await release.promise;
    await route.fulfill({ status: 200, contentType: "application/json", body: '{"ok":true}' });
  });
  return { started: started.promise, release: async () => {
    const refreshed = page.waitForResponse(response => response.url() === base + "/api/data");
    release.resolve();
    await (await refreshed).finished();
    // Widget snapshots use the existing WebSocket. A newer mutation may still
    // be pending, so wait only for this dashboard response.
  } };
}

test("offline cards cover normal and custom content in gray and clear automatically on recovery", async t => {
  const page = await pageFor(t);
  await page.clock.install();
  let health = "down";
  const sites = [
    { id: "offline-standard", name: "Standard service", url: "https://first.example.test/", monitored: true },
    { id: "offline-custom", name: "Custom service", url: "https://second.example.test/", monitored: true },
    { id: "unknown-service", name: "Still probing", url: "https://unknown.example.test/", monitored: true },
    { id: "unmonitored-service", name: "Unmonitored", url: "https://unmonitored.example.test/", monitored: false },
  ];
  await page.route("**/api/data", route => route.fulfill({ json: {
    ...data(true), hash: "offline-overlay-fixture",
    groups: [{ name: "Services", sites: sites.map((site, index) => ({
      ...site, monitor: site.monitored,
      status: { state: index === 2 ? "unknown" : index === 3 ? "down" : health, latency_ms: 8, code: health === "up" ? 200 : 0 },
    })) }],
    stats: { total: 4, up: health === "up" ? 2 : 0, down: health === "down" ? 2 : 0, unknown: 1 },
  } }));
  await page.routeWebSocket("**/api/widgets/ws", socket => {
    socket.onMessage(message => {
      assert.equal(JSON.parse(String(message)).type, "subscribe");
      socket.send(JSON.stringify({ widgets: {
        "offline-custom": {
          enabled: true, public: true, layout: "custom", theme: "night", data: { text: "Saved custom summary" },
          custom_html: '<article class="overlay-custom">Saved custom summary</article>',
          custom_css: '.overlay-custom { box-sizing:border-box; height:100%; padding:60px 12px 12px; background:#005fa3; color:#fff; }',
          custom_js: "",
        },
      } }));
    });
  });
  await page.reload();
  const standard = page.locator('.card[data-site-id="offline-standard"]');
  const custom = page.locator('.card[data-site-id="offline-custom"]');
  await custom.frameLocator("iframe").locator(".overlay-custom").waitFor();
  for (const card of [standard, custom]) {
    const mask = await card.evaluate(node => {
      const style = getComputedStyle(node, "::after");
      const actions = getComputedStyle(node.querySelector(".card-actions"));
      return { state: node.dataset.state, content: style.content, background: style.backgroundColor, pointerEvents: style.pointerEvents,
        width: parseFloat(style.width), height: parseFloat(style.height), innerWidth: node.clientWidth, innerHeight: node.clientHeight,
        layer: Number(style.zIndex), actionLayer: Number(actions.zIndex), grayscale: style.backdropFilter || style.webkitBackdropFilter };
    });
    assert.equal(mask.state, "down");
    assert.equal(mask.content, '\"\"');
    assert.equal(mask.background, "rgba(128, 128, 128, 0.32)");
    assert.equal(mask.pointerEvents, "none", "gray mask must preserve card interactions");
    assert.equal(Math.round(mask.width), mask.innerWidth);
    assert.equal(Math.round(mask.height), mask.innerHeight);
    assert(mask.layer > 0 && mask.actionLayer > mask.layer, "mask covers card content while keeping edit controls above it");
    assert.equal(mask.grayscale, "grayscale(1)");
    await card.evaluate(node => { node.dataset.overlayIdentity = "preserved"; });
  }
  for (const [id, state] of [["unknown-service", "unknown"], ["unmonitored-service", "none"]]) {
    const card = page.locator(`.card[data-site-id="${id}"]`);
    assert.equal(await card.getAttribute("data-state"), state);
    assert.equal(await card.evaluate(node => getComputedStyle(node, "::after").content), "none");
  }
  if (process.env.LANHUB_TEST_ARTIFACTS) await page.screenshot({ path: process.env.LANHUB_TEST_ARTIFACTS + "/offline-overlay.png", fullPage: true });
  for (const card of [standard, custom]) {
    await card.hover();
    await card.locator(".card-btn").first().click();
    await page.locator("#siteDialog").waitFor({ state: "visible" });
    await page.locator("#cancelBtn").click();
  }
  health = "up";
  await page.clock.fastForward(10000);
  await page.waitForFunction(() => [...document.querySelectorAll('.card[data-site-id^="offline-"]')].every(node => node.dataset.state === "up"));
  for (const card of [standard, custom]) {
    assert.equal(await card.evaluate(node => getComputedStyle(node, "::after").content), "none");
    assert.equal(await card.getAttribute("data-overlay-identity"), "preserved", "status polling should update the existing cards");
  }
  await custom.frameLocator("iframe").locator(".overlay-custom").waitFor();
});

test("a completed save preserves a later editor draft", async t => {
  const page = await pageFor(t);
  const pending = await pendingMutation(page, "PUT");
  await edit(page, 0);
  await page.locator("[name=desc]").fill("first updated");
  await page.locator("#siteForm button[type=submit]").click();
  await pending.started;
  await page.locator("#cancelBtn").click();
  await edit(page, 1);
  await page.locator("[name=desc]").fill("second unsaved draft");
  assert.equal(await page.locator("#siteForm button[type=submit]").isDisabled(), false);
  await pending.release();
  assert.equal(await page.locator("#siteDialog").evaluate(node => node.open), true);
  assert.equal(await page.locator("[name=desc]").inputValue(), "second unsaved draft");

});

test("an old save cannot enable controls during a newer pending save", async t => {
  const page = await pageFor(t);
  const first = await pendingMutation(page, "PUT");
  await edit(page, 0);
  await page.locator("#siteForm button[type=submit]").click();
  await first.started;
  await page.locator("#cancelBtn").click();
  await edit(page, 1);
  const second = await pendingMutation(page, "PUT");
  await page.locator("#siteForm button[type=submit]").click();
  await second.started;
  await first.release();
  assert.equal(await page.locator("#siteDialog").evaluate(node => node.open), true);
  assert.equal(await page.locator("#siteForm button[type=submit]").isDisabled(), true);
  assert.equal(await page.locator("#deleteBtn").isDisabled(), true);
  await second.release();
  assert.equal(await page.locator("#siteDialog").evaluate(node => node.open), false);
});

test("a completed card deletion preserves a later editor draft", async t => {
  const page = await pageFor(t);
  const pending = await pendingMutation(page, "DELETE");
  page.once("dialog", dialog => dialog.accept());
  const first = page.locator(".card").first();
  await first.hover();
  await first.locator(".card-btn").nth(1).click();
  await pending.started;
  await edit(page, 1);
  await page.locator("[name=desc]").fill("draft during delete");
  await pending.release();
  assert.equal(await page.locator("#siteDialog").evaluate(node => node.open), true);
  assert.equal(await page.locator("[name=desc]").inputValue(), "draft during delete");
});

test("non-HTTP editing preserves the stored monitor preference", async t => {
  const page = await pageFor(t);
  await edit(page, 2);
  assert.equal(await page.locator("[name=monitor]").isChecked(), true);
  await page.locator("[name=url]").fill("https://files.example.test/");
  const pending = await pendingMutation(page, "PUT");
  await page.locator("#siteForm button[type=submit]").click();
  const request = await pending.started;
  assert.equal(request.postDataJSON().monitor, true);
  await pending.release();
});

test("locked actions retry invalid tokens and resume the selected editor", async t => {
  const page = await pageFor(t, { unlocked: false });
  await edit(page, 1);
  assert.equal(await page.locator("#accessDialog").evaluate(node => node.open), true);
  await page.locator("#tokenInput").fill("wrong-fixture-token");
  await page.locator("#accessSubmit").click();
  await page.locator("#accessError").waitFor({ state: "visible" });
  await page.locator("#tokenInput").fill("fixture-token");
  await page.locator("#accessSubmit").click();
  await page.locator("#siteDialog").waitFor({ state: "visible" });
  assert.equal(await page.locator("[name=url]").inputValue(), groups[0].sites[1].url);
  await page.waitForFunction(() => document.querySelector("#tokenInput").value === "");
  for (const label of ["Delete", "删除"]) {
    const remove = page.locator("#deleteBtn");
    assert.equal(await remove.textContent(), "");
    assert.equal(await remove.getAttribute("title"), label);
    assert.equal(await remove.getAttribute("aria-label"), label);
    assert.equal(await remove.locator("svg").isVisible(), true);
    await page.locator("#cancelBtn").click();
    if (label === "Delete") {
      await page.locator("#languageBtn").click();
      await edit(page, 1);
    }
  }
});

test("Chinese and English actions fit desktop and touch layouts", async t => {
  for (const locale of ["en-US", "zh-CN"]) {
    for (const width of [320, 390, 1280]) {
      const page = await pageFor(t, { unlocked: false, locale, hasTouch: width < 500, isMobile: width < 500, viewport: { width, height: 900 } });
      const card = page.locator(".card").first();
      if (width >= 500) await card.hover();
      const geometry = await card.evaluate(node => {
        const actions = node.querySelector(".card-actions").getBoundingClientRect();
        const status = node.querySelector(".state").getBoundingClientRect();
        const glyph = node.querySelector(".glyph").getBoundingClientRect();
        return {
          noOverflow: document.documentElement.scrollWidth <= window.innerWidth,
          noOverlap: actions.right <= status.left || actions.left >= status.right || actions.bottom <= status.top || actions.top >= status.bottom,
          glyphWidth: glyph.width,
          visible: getComputedStyle(node.querySelector(".card-actions")).pointerEvents !== "none",
          buttons: [...node.querySelectorAll(".card-btn")].map(button => {
            const icon = button.querySelector("svg");
            const box = icon?.getBoundingClientRect();
            const target = button.getBoundingClientRect();
            return {
              text: button.textContent,
              title: button.title,
              label: button.getAttribute("aria-label"),
              width: target.width,
              height: target.height,
              iconVisible: box?.width > 0 && box?.height > 0 && icon.querySelector("path").getTotalLength() > 0,
            };
          }),
        };
      });
      assert.equal(geometry.noOverflow, true, `${locale} at ${width}px overflows`);
      assert.equal(geometry.noOverlap, true, `${locale} at ${width}px has overlapping controls`);
      assert.equal(geometry.glyphWidth, 32);
      assert.equal(geometry.visible, true);
      const labels = locale === "zh-CN" ? ["编辑", "删除"] : ["Edit", "Delete"];
      assert.equal(geometry.buttons.length, 2);
      for (const [index, button] of geometry.buttons.entries()) {
        assert.equal(button.text, "");
        assert.equal(button.title, labels[index]);
        assert.equal(button.label, labels[index] + ": First");
        assert.equal(button.iconVisible, true);
        assert(button.width >= (width < 500 ? 44 : 28) && button.height >= (width < 500 ? 44 : 24), `${locale} at ${width}px has small action targets`);
      }
      await page.close();
    }
  }
});
