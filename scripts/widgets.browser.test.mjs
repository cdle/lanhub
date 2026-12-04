import assert from "node:assert/strict";
import { execFile, spawn } from "node:child_process";
import { once } from "node:events";
import { chmod, mkdir, mkdtemp, readFile, rm, writeFile } from "node:fs/promises";
import http from "node:http";
import net from "node:net";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { after, before, test } from "node:test";
import { setTimeout as delay } from "node:timers/promises";
import { fileURLToPath } from "node:url";
import { promisify } from "node:util";
import { chromium } from "playwright";

const root = fileURLToPath(new URL("../", import.meta.url));
const adminToken = "browser-test-administration";
const upstreamToken = "browser-test-upstream";
const collector = 'const status = http.getJSON("/api/status"); emit({title: site.name, text: status.message, metrics: [{label: "Jobs", value: status.count}]});';
let temporary, binary, browser;

before(async () => {
  // macOS workspaces may set TMPDIR to a network share without file locking.
  temporary = await mkdtemp(join(process.platform === "darwin" ? "/tmp" : tmpdir(), "lanhub-widget-browser-"));
  binary = process.env.LANHUB_TEST_BINARY ? resolve(process.env.LANHUB_TEST_BINARY) : join(temporary, process.platform === "win32" ? "lanhub.exe" : "lanhub");
  if (!process.env.LANHUB_TEST_BINARY) {
    await promisify(execFile)(process.env.GO || "go", ["build", "-o", binary, "./cmd/lanhub"], {
      cwd: root, env: { ...process.env, TMPDIR: temporary }, timeout: 120000,
    });
  }
  browser = await chromium.launch({
    headless: true,
    ...(process.env.PLAYWRIGHT_CHROMIUM_EXECUTABLE ? { executablePath: process.env.PLAYWRIGHT_CHROMIUM_EXECUTABLE } : {}),
  });
}, { timeout: 150000 });

after(async () => {
  await browser?.close();
  if (temporary) await rm(temporary, { recursive: true, force: true });
});

async function listen(server) {
  await new Promise(resolve => server.listen(0, "127.0.0.1", resolve));
  return server.address().port;
}

async function until(read, matches, message) {
  const deadline = Date.now() + 10000;
  let value;
  do {
    value = await read();
    if (matches(value)) return value;
    await delay(100);
  } while (Date.now() < deadline);
  assert.fail(`${message}; last value: ${JSON.stringify(value)}`);
}

async function fixture(t) {
  const directory = await mkdtemp(join(temporary, "data-"));
  const status = { count: 7, message: "Private summary sentinel", fail: false, requests: 0, authenticated: 0 };
  const upstream = http.createServer((request, response) => {
    if (request.url === "/0") {
      response.setHeader("Content-Type", "text/html; charset=utf-8");
      return response.end("<!doctype html><title>Fixture destination</title>");
    }
    if (request.url !== "/api/status") return response.writeHead(404).end();
    status.requests++;
    if (request.headers.authorization !== "Bearer " + upstreamToken) return response.writeHead(401).end();
    status.authenticated++;
    if (status.fail) return response.writeHead(503).end("upstream-private-error-sentinel");
    response.setHeader("Content-Type", "application/json");
    response.end(JSON.stringify({ count: status.count, message: status.message }));
  });
  const upstreamPort = await listen(upstream);
  const portReservation = net.createServer();
  const port = await listen(portReservation);
  await new Promise(resolve => portReservation.close(resolve));
  const base = "http://127.0.0.1:" + port;
  const sites = ["Metrics", "List", "Progress", "Summary"].map((name, index) => ({
    id: "browser-site-" + index, name, url: `http://127.0.0.1:${upstreamPort}/${index}`, monitor: false,
  }));
  await writeFile(join(directory, "sites.json"), JSON.stringify({ title: "LanHub", interval: "30s", groups: [{ name: "Services", sites }] }));
  const env = Object.fromEntries(Object.entries(process.env).filter(([key]) => !/^LANHUB_/.test(key)));
  const child = spawn(binary, ["-addr", "127.0.0.1:" + port, "-mcp", "off", "-config", join(directory, "sites.json")], {
    env: { ...env, LANHUB_TOKEN: adminToken }, stdio: ["ignore", "pipe", "pipe"],
  });
  let log = "";
  child.stdout.on("data", data => { log = (log + data).slice(-10000); });
  child.stderr.on("data", data => { log = (log + data).slice(-10000); });
  let spawnError;
  child.on("error", error => { spawnError = error; });
  t.after(async () => {
    if (child.exitCode === null && child.signalCode === null) {
      const exited = once(child, "exit");
      child.kill("SIGTERM");
      let stopped = false;
      const timer = setTimeout(() => { if (!stopped) child.kill("SIGKILL"); }, 5000);
      try { await exited; } finally { stopped = true; clearTimeout(timer); }
    }
    upstream.closeAllConnections();
    await new Promise(resolve => upstream.close(resolve));
  });
  await until(async () => {
    if (spawnError) throw spawnError;
    assert.equal(child.exitCode, null, log);
    try { return (await fetch(base + "/healthz")).status; } catch { return 0; }
  }, code => code === 200, "Go service did not start: " + log);

  async function request(path, { auth = true, method = "GET", body, expected = 200 } = {}) {
    const response = await fetch(base + path, {
      method, headers: { ...(auth ? { "X-LanHub-Token": adminToken } : {}), ...(body ? { "Content-Type": "application/json" } : {}) },
      ...(body ? { body: JSON.stringify(body) } : {}),
    });
    const text = await response.text();
    assert.equal(response.status, expected, `${method} ${path}: ${text}`);
    return text ? JSON.parse(text) : null;
  }
  const configPath = id => "/api/widgets/config?" + new URLSearchParams({ id });
  const widgets = async (auth = true) => (await request("/api/widgets", { auth })).widgets;
  const save = async (id, config) => request(configPath(id), { method: "PUT", body: config });
  const refresh = async id => request("/api/widgets/refresh?" + new URLSearchParams({ id }), { method: "POST", expected: 202 });
  return { base, directory, status, sites, request, configPath, widgets, save, refresh };
}

async function pageFor(t, app, { unlocked = false, ...options } = {}) {
  const context = await browser.newContext({ locale: "en-US", viewport: { width: 1280, height: 900 }, reducedMotion: "reduce", ...options });
  t.after(() => context.close());
  if (unlocked) await context.addInitScript(token => { if (window === window.top) sessionStorage.setItem("lanhub.token", token); }, adminToken);
  const page = await context.newPage();
  const errors = [];
  page.on("pageerror", error => errors.push(error.message));
  t.after(() => assert.deepEqual(errors, [], "browser JavaScript errors"));
  await page.goto(app.base);
  await page.locator(".card").first().waitFor();
  return page;
}

async function openEditor(page, id) {
  const card = page.locator(`.card[data-site-id="${id}"]`).first();
  await card.hover();
  await card.locator(".card-btn").first().click();
  if (await page.locator("#accessDialog").isVisible()) {
    await page.locator("#tokenInput").fill(adminToken);
    await page.locator("#accessSubmit").click();
  }
  await page.locator("#siteDialog").waitFor({ state: "visible" });
  const loaded = page.waitForResponse(response => response.url().includes("/api/widgets/config?"));
  await page.locator("#widgetConfigBtn").click();
  assert.equal((await loaded).status(), 200);
  await page.waitForFunction(() => !document.querySelector("#widgetTestBtn").disabled);
}

function configuration(overrides = {}) {
  return { enabled: true, public: true, layout: "metrics", theme: "paper", interval_seconds: 300, script: collector, headers: { Authorization: "Bearer " + upstreamToken }, ...overrides };
}

test("real service previews and saves private collectors, locks results, and refreshes public data", { timeout: 60000 }, async t => {
  const app = await fixture(t);
  const id = app.sites[0].id;
  const defaults = await app.request(app.configPath(id));
  assert.equal(defaults.enabled, false);
  assert.equal(defaults.public, false);
  assert.equal(defaults.layout, "metrics");
  assert.equal(defaults.interval_seconds, 30);
  assert.equal(Object.hasOwn(defaults, "config"), false, "configuration is a direct object");
  const denied = await fetch(app.base + app.configPath(id));
  assert.equal(denied.status, 401);
  await denied.text();

  const page = await pageFor(t, app);
  await openEditor(page, id);
  assert.equal(await page.locator("#widgetForm [name=enabled]").isChecked(), false);
  assert.equal(await page.locator("#widgetForm [name=visibility]").inputValue(), "private");
  await page.locator("#widgetForm [name=enabled]").check();
  await page.locator("#widgetForm [name=interval_seconds]").fill("300");
  await page.locator("#widgetForm [name=theme]").selectOption("ocean");
  await page.locator("#widgetForm details").first().locator("summary").click();
  await page.locator("#widgetForm [name=headers]").fill(JSON.stringify({ Authorization: "Bearer " + upstreamToken }));
  await page.locator("#widgetForm [name=script]").fill(collector);
  const tested = page.waitForResponse(response => response.url().includes("/api/widgets/test?"));
  await page.locator("#widgetTestBtn").click();
  assert.equal((await tested).status(), 200);
  await page.locator("#widgetPreview .widget-value").waitFor();
  assert.equal(await page.locator("#widgetPreview .widget-value").textContent(), "7");
  assert.equal(app.status.authenticated, 1, "private header reached the actual upstream");
  await page.locator("#widgetSaveBtn").click();
  await page.locator("#widgetDialog").waitFor({ state: "hidden" });
  await until(app.widgets, views => views[id]?.data?.metrics?.[0]?.value === 7, "saved collector did not populate cache");
  await page.reload();
  const card = page.locator(`.card[data-site-id="${id}"]`);
  await card.locator(".widget-text").waitFor();
  assert.equal(await card.locator(".widget-text").textContent(), app.status.message);
  const expected = configuration({ public: false, theme: "ocean" });
  assert.deepEqual(await app.request(app.configPath(id)), expected);
  const persisted = JSON.parse(await readFile(join(app.directory, "widgets.json"), "utf8"));
  assert.deepEqual(persisted[id], expected);

  await openEditor(page, id);
  assert.equal(await page.locator("#widgetForm [name=script]").inputValue(), collector);
  assert.deepEqual(JSON.parse(await page.locator("#widgetForm [name=headers]").inputValue()), expected.headers);
  assert.equal(await page.locator("#widgetForm [name=visibility]").inputValue(), "private");
  await page.locator("#widgetForm [name=script]").fill('throw new Error("collector-private-error-sentinel");');
  const failureResponse = page.waitForResponse(response => response.url().includes("/api/widgets/test?"));
  await page.locator("#widgetTestBtn").click();
  const failed = await failureResponse;
  assert.equal(failed.status(), 200);
  const failure = await failed.json();
  assert.match(failure.error, /Script failed/);
  await page.locator("#widgetError").waitFor({ state: "visible" });
  assert.match(await page.locator("#widgetError").textContent(), /Script failed|Summary temporarily unavailable/);
  assert.equal(await page.locator("#widgetPreviewSection").isVisible(), false);
  assert.equal((await page.locator("body").innerText()).includes("collector-private-error-sentinel"), false);
  await page.locator("#widgetCancel").click();
  await page.locator("#accessBtn").click();
  await page.locator("#lockBtn").click();
  await card.locator(".widget-unlock").waitFor();
  assert.equal((await page.locator("body").innerText()).includes(app.status.message), false);
  const locked = (await app.widgets(false))[id];
  assert.equal(locked.locked, true);
  assert.equal(Object.hasOwn(locked, "data"), false);
  assert.equal(Object.hasOwn(locked, "headers"), false);
  assert.equal(Object.hasOwn(locked, "script"), false);

  await openEditor(page, id);
  await page.locator("#widgetForm [name=visibility]").selectOption("public");
  await page.locator("#widgetSaveBtn").click();
  await page.locator("#widgetDialog").waitFor({ state: "hidden" });
  await until(() => app.widgets(false), views => views[id]?.data?.metrics?.[0]?.value === 7, "public cache did not become visible");
  await page.reload();
  await card.locator(".widget-value").waitFor();
  const before = await app.request("/api/data", { auth: false });
  app.status.count = 11;
  await app.refresh(id);
  await until(() => app.widgets(false), views => views[id]?.data?.metrics?.[0]?.value === 11, "refreshed collector did not populate cache");
  await page.reload();
  await page.waitForFunction(siteID => document.querySelector(`.card[data-site-id="${siteID}"] .widget-value`)?.textContent === "11", id);
  assert.equal((await app.widgets(false))[id].data.metrics[0].value, 11);
  assert.equal((await app.request("/api/data", { auth: false })).hash, before.hash, "refresh changed configuration hash");
  await page.locator("#accessBtn").click();
  await page.locator("#lockBtn").click();
  await page.waitForFunction(siteID => document.querySelector(`.card[data-site-id="${siteID}"] .widget-value`)?.textContent === "11", id);
  assert.equal(await card.locator(".widget-unlock").count(), 0);

  app.status.fail = true;
  await app.refresh(id);
  const stale = await until(() => app.widgets(false), views => views[id]?.stale && views[id]?.error, "failed refresh did not mark cache stale");
  assert.equal(stale[id].data.metrics[0].value, 11, "failed refresh discarded last successful data");
  assert.equal(JSON.stringify(stale).includes("upstream-private-error-sentinel"), false);
});

test("real cached results render four layouts, safe links, themes, and mobile widths", { timeout: 60000 }, async t => {
  const app = await fixture(t);
  const scripts = [
    'emit({title: "Storage overview", metrics: [{label: "Used", value: 42, unit: "GB"}]});',
    'emit({items: [{label: "Unsafe item", url: "javascript:alert(1)"}, {label: "Documentation", detail: "A safe link", url: "https://docs.example.test/"}]});',
    'emit({progress: [{label: "Backup", value: 72, max: 100}]});',
    'emit({title: "Service note", text: "<img src=x onerror=alert(1)>"});',
  ];
  for (const [index, layout] of ["metrics", "list", "progress", "summary"].entries()) {
    await app.save(app.sites[index].id, configuration({ layout, theme: ["paper", "night", "ocean", "paper"][index], script: scripts[index], headers: {} }));
  }
  const page = await pageFor(t, app);
  await until(() => app.widgets(false), views => Object.values(views).filter(view => view.data).length === 4, "four collectors did not populate cache");
  await page.waitForFunction(() => document.querySelectorAll(".has-widget .widget-content").length === 4);
  assert.equal(await page.locator(".widget-metrics .widget-value").textContent(), "42GB");
  assert.equal(await page.locator(".widget-list li").count(), 2);
  assert.equal(await page.locator(".widget-list a").count(), 1);
  assert.equal(await page.locator(".widget-list a").getAttribute("href"), "https://docs.example.test/");
  assert.equal(await page.locator(".widget-list [href^='javascript:']").count(), 0);
  assert.equal(await page.locator(".widget-progress-item progress").getAttribute("value"), "72");
  const summary = page.locator(`.card[data-site-id="${app.sites[3].id}"]`);
  assert.equal(await summary.locator(".widget-text").textContent(), "<img src=x onerror=alert(1)>");
  assert.equal(await summary.locator(".widget-body img").count(), 0);
  assert.equal(await page.locator(".card[data-widget-theme=night]").count(), 1);
  assert.equal(await page.locator(".card[data-widget-theme=ocean]").count(), 1);
  assert.equal(await page.locator(".widget-refresh").count(), 0);
  const colors = await page.locator(".has-widget").evaluateAll(cards => cards.map(card => getComputedStyle(card).backgroundColor));
  assert.equal(new Set(colors).size, 3, "themes did not produce distinct backgrounds");
  for (const width of [1280, 390, 320]) {
    await page.setViewportSize({ width, height: 900 });
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true, `widgets overflow at ${width}px`);
    assert.equal(await page.locator(".has-widget .widget-content").count(), 4);
    const geometry = await page.locator(".has-widget").evaluateAll(cards => cards.map(card => {
      const body = card.querySelector(".widget-body");
      return { height: card.getBoundingClientRect().height, span: getComputedStyle(card).gridColumn, scroll: getComputedStyle(body).overflowY };
    }));
    for (const box of geometry) {
      assert.equal(box.height, 180, `card height changed at ${width}px`);
      assert.equal(box.span, "auto");
      assert.equal(box.scroll, "hidden");
    }
  }
  await page.locator("#languageBtn").click();
  assert.equal(await page.locator("html").getAttribute("lang"), "zh-CN");
  assert.equal(await page.locator(".has-widget .widget-content").count(), 4);
});

test("custom interfaces render in an opaque sandbox without host access", { timeout: 60000 }, async t => {
  const app = await fixture(t);
  const id = app.sites[0].id;
  const config = configuration({
    public: false,
    layout: "custom",
    headers: {},
    script: 'emit({title: "Private custom card", metrics: [{label: "Ready", value: 23}]});',
    custom_html: '<article class="custom-card"><h3 class="custom-title"></h3><strong class="custom-value"></strong><span class="custom-isolation"></span></article>',
    custom_css: '.custom-card { padding: 20px; border-radius: 14px; background: rgb(10, 80, 90); color: white; } .custom-title { margin: 0; } .custom-value { display: block; font-size: 26px; }',
    custom_js: 'root.querySelector(".custom-title").textContent = data.title;\nroot.querySelector(".custom-value").textContent = data.metrics[0].value;\nlet parentBlocked = false, storageBlocked = false;\ntry { parent.document.body.dataset.widgetFrameEscape = "yes"; } catch { parentBlocked = true; }\ntry { sessionStorage.getItem("lanhub.token"); } catch { storageBlocked = true; }\nroot.querySelector(".custom-isolation").textContent = "sandbox=" + (parentBlocked && storageBlocked);',
  });
  await app.save(id, config);
  const page = await pageFor(t, app);
  await until(app.widgets, views => views[id]?.data?.title === "Private custom card", "custom collector did not populate cache");
  const card = page.locator(`.card[data-site-id="${id}"]`);
  await card.locator(".widget-unlock").waitFor();
  assert.equal((await page.locator("body").innerText()).includes("Private custom card"), false, "private custom data leaked while locked");
  await card.locator(".widget-unlock").click();
  await page.locator("#accessDialog").waitFor({ state: "visible" });
  await page.locator("#tokenInput").fill(adminToken);
  await page.locator("#accessSubmit").click();
  const frame = card.locator("iframe.widget-custom-frame");
  await frame.waitFor();
  const customPage = page.frameLocator(`.card[data-site-id="${id}"] iframe.widget-custom-frame`);
  await customPage.locator(".custom-isolation").waitFor();
  assert.equal(await customPage.locator(".custom-title").textContent(), "Private custom card");
  assert.equal(await customPage.locator(".custom-value").textContent(), "23");
  assert.equal(await customPage.locator(".custom-isolation").textContent(), "sandbox=true");
  assert.equal(await page.locator("body").getAttribute("data-widget-frame-escape"), null, "custom code reached the host document");
  assert.equal(await frame.getAttribute("sandbox"), "allow-scripts");
  await page.locator("#accessBtn").click();
  await page.locator("#lockBtn").click();
  await card.locator(".widget-unlock").waitFor();
  assert.equal((await page.locator("body").innerText()).includes("Private custom card"), false, "locking leaked private custom data");
  const response = await page.request.get(app.base + "/widget-frame.html");
  const policy = response.headers()["content-security-policy"];
  assert.match(policy, /connect-src 'none'/);
  assert.match(policy, /frame-ancestors 'self'/);
  assert.match(policy, /sandbox allow-scripts/);
});

test("custom frames wait for the renderer and keep both category instances usable through duplicate loads", { timeout: 60000 }, async t => {
  const app = await fixture(t);
  const site = app.sites[0];
  await app.request("/api/sites?" + new URLSearchParams({ group: "Services", url: site.url }), {
    method: "PUT", body: { name: site.name, url: site.url, groups: ["Services", "Secondary"], monitor: false },
  });
  const page = await pageFor(t, app);
  let releaseFrames, frameRequests = 0;
  const pendingFrames = new Promise(resolve => { releaseFrames = resolve; });
  t.after(() => releaseFrames());
  await page.route("**/widget-frame.html", async route => {
    frameRequests++;
    await pendingFrames;
    await route.continue();
  });
  await app.save(site.id, configuration({
    layout: "custom", headers: {}, script: 'emit({text:"Ready summary"});',
    custom_html: '<article><span class="category">${lan_group}</span><strong class="summary"></strong><span class="render-count"></span></article>',
    custom_css: 'article { padding: 45px 12px 12px; }',
    custom_js: 'globalThis.renderCount = (globalThis.renderCount || 0) + 1; root.querySelector(".summary").textContent = data.text; root.querySelector(".render-count").textContent = String(globalThis.renderCount);',
  }));
  await until(() => frameRequests, count => count === 2, "both category frames did not begin loading");
  const cards = page.locator(`.card[data-site-id="${site.id}"]`);
  const frames = cards.locator("iframe.widget-custom-frame");
  await frames.evaluateAll(nodes => nodes.forEach(frame => frame.dispatchEvent(new Event("load"))));
  assert.equal(await frames.count(), 2);
  releaseFrames();
  for (const [index, category] of ["Services", "Secondary"].entries()) {
    const renderer = cards.nth(index).frameLocator("iframe");
    await renderer.locator(".summary").waitFor();
    assert.equal(await renderer.locator(".summary").textContent(), "Ready summary");
    assert.equal(await renderer.locator(".category").textContent(), category);
    assert.equal(await renderer.locator(".render-count").textContent(), "1");
  }
  await frames.evaluateAll(nodes => nodes.forEach(frame => frame.dispatchEvent(new Event("load"))));
  await page.evaluate(() => window.postMessage({ type: "lanhub-widget-ready" }, "*"));
  for (let index = 0; index < 2; index++) {
    const renderer = cards.nth(index).frameLocator("iframe");
    assert.equal(await renderer.locator(".render-count").textContent(), "1");
    const visit = page.waitForResponse(response => response.url().endsWith("/api/visits") && response.request().method() === "POST");
    const opened = page.waitForEvent("popup");
    await renderer.locator(".summary").click();
    const popup = await opened;
    await popup.waitForLoadState();
    assert.equal(popup.url(), site.url);
    assert.equal((await visit).status(), 200);
    await popup.close();
  }
  assert.equal(await frames.count(), 2);
  assert.equal(await cards.locator(".widget-message:visible").count(), 0);
});

test("custom frames reconnect after a real reload and stop a load loop", { timeout: 60000 }, async t => {
  const app = await fixture(t);
  const site = app.sites[0];
  await app.save(site.id, configuration({
    layout: "custom", headers: {}, script: 'emit({text:"Reloaded summary"});',
    custom_html: '<article><strong class="summary"></strong></article>',
    custom_css: 'article { padding: 45px 12px 12px; }',
    custom_js: 'root.dataset.document = String(performance.timeOrigin); root.querySelector(".summary").textContent = data.text;',
  }));
  const page = await pageFor(t, app);
  const card = page.locator(`.card[data-site-id="${site.id}"]`);
  const renderer = card.frameLocator("iframe");
  await renderer.locator(".summary").waitFor();
  const originalDocument = await renderer.locator("#widget-root").getAttribute("data-document");
  await renderer.locator("#widget-root").evaluate(() => location.reload());
  await until(async () => renderer.locator("#widget-root").getAttribute("data-document"), value => !!value && value !== originalDocument, "renderer did not initialize after reload");
  assert.equal(await renderer.locator(".summary").textContent(), "Reloaded summary");
  const opened = page.waitForEvent("popup");
  await renderer.locator(".summary").click();
  const popup = await opened;
  await popup.waitForLoadState();
  assert.equal(popup.url(), site.url);
  await popup.close();
  await card.locator("iframe").evaluate(frame => {
    for (let count = 0; count < 6; count++) frame.dispatchEvent(new Event("load"));
  });
  assert.equal(await card.locator("iframe").count(), 0);
  assert.equal(await card.locator(".widget-message:visible").textContent(), "Summary temporarily unavailable");
});

test("category editor shares site details and removes only the selected membership", { timeout: 60000 }, async t => {
  const app = await fixture(t);
  const site = app.sites[0];
  await app.save(site.id, configuration({ script: 'emit({text: "Shared widget"});', headers: {} }));
  const page = await pageFor(t, app, { unlocked: true });
  const cards = page.locator(`.card[data-site-id="${site.id}"]`);
  async function edit(index = 0) {
    await cards.nth(index).hover();
    await cards.nth(index).locator(".card-btn").first().click();
    await page.locator("#siteDialog").waitFor({ state: "visible" });
  }
  async function save() {
    const response = page.waitForResponse(r => r.request().method() === "PUT" && r.url().includes("/api/sites?"));
    await page.locator("#siteForm button[type=submit]").click();
    assert.equal((await response).status(), 200);
    await page.locator("#siteDialog").waitFor({ state: "hidden" });
  }
  await edit();
  assert.equal(await page.locator('#groupChoices input[value="Services"]').isChecked(), true);
  await page.locator("#groupInput").fill("Secondary");
  await save();
  await until(() => cards.count(), count => count === 2, "second category card missing");
  await edit(1);
  assert.deepEqual(await page.locator('#groupChoices input:checked').evaluateAll(nodes => nodes.map(node => node.value)), ["Services", "Secondary"]);
  await page.locator('#siteForm [name=name]').fill("Synchronized name");
  await page.locator('#siteForm [name=desc]').fill("Shared description");
  await page.locator('#siteForm [name=tags]').fill("files, backup");
  await save();
  await until(async () => (await app.request("/api/data")).groups.flatMap(group => group.sites.filter(entry => entry.id === site.id)), entries => entries.length === 2 && entries.every(entry => entry.name === "Synchronized name" && entry.desc === "Shared description"), "linked details did not synchronize");
  const linked = (await app.request("/api/data")).groups.flatMap(group => group.sites.filter(entry => entry.id === site.id));
  for (const entry of linked) assert.deepEqual(entry.tags, ["files", "backup"]);
  assert.equal((await app.request(app.configPath(site.id))).script, 'emit({text: "Shared widget"});');
  await edit(1);
  await page.locator('#groupChoices input[value="Services"]').uncheck();
  await page.locator('#groupChoices input[value="Secondary"]').uncheck();
  await page.locator("#siteForm button[type=submit]").click();
  await page.locator("#groupError").waitFor({ state: "visible" });
  assert.equal(await page.locator("#siteDialog").evaluate(node => node.open), true);
  await page.locator('#groupChoices input[value="Services"]').check();
  await page.locator('#groupChoices input[value="Secondary"]').check();
  await page.locator("#cancelBtn").click();
  async function remove(index) {
    const response = page.waitForResponse(r => r.request().method() === "DELETE" && r.url().includes("/api/sites?"));
    page.once("dialog", dialog => dialog.accept());
    await cards.nth(index).hover();
    await cards.nth(index).locator(".card-btn").nth(1).click();
    assert.equal((await response).status(), 200);
  }
  await remove(1);
  await until(() => cards.count(), count => count === 1, "deleting a category removed the wrong number of cards");
  const remaining = (await app.request("/api/data")).groups.flatMap(group => group.sites.filter(entry => entry.id === site.id).map(entry => ({ group: group.name, entry })));
  assert.equal(remaining[0].group, "Services");
  assert.deepEqual(remaining[0].entry.groups, ["Services"]);
  assert.equal((await app.request(app.configPath(site.id))).enabled, true);
  await remove(0);
  await until(() => cards.count(), count => count === 0, "last membership was not removed");
  assert.equal(Object.hasOwn(await app.widgets(), site.id), false);
  assert.equal((await app.request("/api/data")).stats.total, 3);
});

test("custom variables interpolate safely and reflect each category in full-size cards and previews", { timeout: 60000 }, async t => {
  const app = await fixture(t);
  const site = app.sites[0];
  const name = 'A <img src=x onerror=alert(1)> "quoted"';
  await app.request("/api/sites?" + new URLSearchParams({ group: "Services", url: site.url }), {
    method: "PUT", body: { name, url: site.url, groups: ["Services", "Secondary"], monitor: false },
  });
  const config = configuration({
    layout: "custom", headers: {},
    script: 'emit({text: `${lan_name} / ${lan_group}`, group: lan_group, same: lan.url === lan_url && variables.lan_name === lan_name});',
    custom_html: '<article class="vars" title="${lan_name}"><span class="name">${lan_name}</span><span class="group">${lan_group}</span><a class="destination" href="${lan_url}">Open</a><span class="empty">${lan_delay}</span><span class="unknown">${lan_not_defined}</span><span class="proof"></span></article>',
    custom_css: '.vars { height:100%; padding:44px 12px 12px; overflow:hidden; } .vars span { display:block; white-space:nowrap; overflow:hidden; text-overflow:ellipsis; }',
    custom_js: 'if (lan_name !== variables.lan_name || lan.name !== lan_name || lan_group !== variables.lan_group) throw new Error("alias mismatch"); root.querySelector(".proof").textContent = `${lan_status}/${lan_delay === null}/${data.same}`;',
  });
  await app.save(site.id, config);
  const page = await pageFor(t, app, { unlocked: true });
  await until(app.widgets, views => views[site.id]?.data?.same === true, "collector variables missing");
  const cards = page.locator(`.card[data-site-id="${site.id}"]`);
  await until(() => cards.count(), count => count === 2, "shared cards missing");
  for (const [index, group] of ["Services", "Secondary"].entries()) {
    const card = cards.nth(index);
    const custom = card.frameLocator("iframe.widget-custom-frame");
    await custom.locator(".proof").waitFor();
    assert.equal(await custom.locator(".name").textContent(), name);
    assert.equal(await custom.locator(".vars").getAttribute("title"), name);
    assert.equal(await custom.locator(".group").textContent(), group);
    assert.equal(await custom.locator(".destination").getAttribute("href"), site.url);
    assert.equal(await custom.locator(".empty").textContent(), "");
    assert.equal(await custom.locator(".unknown").textContent(), "${lan_not_defined}");
    assert.equal(await custom.locator(".proof").textContent(), "none/true/true");
    assert.equal(await custom.locator("img").count(), 0, "interpolation interpreted untrusted HTML");
    const geometry = await card.evaluate(node => {
      const outer = node.getBoundingClientRect(), inner = node.querySelector("iframe").getBoundingClientRect();
      return { outerHeight: outer.height, width: outer.width, innerWidth: inner.width, innerHeight: inner.height, headerHidden: getComputedStyle(node.querySelector(".site-link")).display === "none", controls: node.querySelectorAll(".card-actions button").length };
    });
    assert.equal(geometry.outerHeight, 180);
    assert.equal(geometry.innerHeight, 178);
    assert.equal(Math.round(geometry.width - geometry.innerWidth), 2);
    assert.equal(geometry.headerHidden, true);
    assert.equal(geometry.controls, 2);
  }
  const firstCard = cards.first();
  await firstCard.hover();
  await firstCard.locator(".card-btn").first().click();
  await page.locator("#siteDialog").waitFor({ state: "visible" });
  const loaded = page.waitForResponse(response => response.url().includes("/api/widgets/config?"));
  await page.locator("#widgetConfigBtn").click();
  assert.equal((await loaded).status(), 200);
  await page.waitForFunction(() => !document.querySelector("#widgetTestBtn").disabled);
  await page.locator("#widgetTestBtn").click();
  const preview = page.frameLocator("#widgetPreview iframe");
  await preview.locator(".proof").waitFor();
  assert.equal(await preview.locator(".group").textContent(), "Services");
  const previewSize = await page.locator("#widgetPreview").boundingBox();
  assert.equal(previewSize.height, 180);
  assert.equal(Math.round(previewSize.width), Math.round((await cards.first().boundingBox()).width));
  await page.locator("#widgetCancel").click();
  const visit = page.waitForResponse(response => response.url().endsWith("/api/visits") && response.request().method() === "POST");
  const opened = page.waitForEvent("popup");
  await cards.first().frameLocator("iframe").locator(".destination").click();
  const popup = await opened;
  await popup.waitForLoadState();
  assert.equal(popup.url(), site.url);
  assert.equal((await visit).status(), 200);
  await popup.close();
});

test("built-in card templates preserve collector settings and render safely at desktop and mobile sizes", { timeout: 90000 }, async t => {
  const app = await fixture(t);
  const site = app.sites[0];
  const initial = configuration({
    enabled: true, public: true, layout: "custom", theme: "night", interval_seconds: 300,
    script: collector, headers: { Authorization: "Bearer " + upstreamToken },
    custom_html: '<article class="draft"><h3>Original draft</h3></article>',
    custom_css: ".draft { color: rgb(1, 2, 3); }",
    custom_js: 'root.querySelector(".draft").dataset.keep = "yes";',
  });
  await app.save(site.id, initial);
  const page = await pageFor(t, app, { unlocked: true });
  await until(app.widgets, views => views[site.id]?.data?.metrics?.[0]?.value === 7, "template collector did not populate cache");
  const card = page.locator(`.card[data-site-id="${site.id}"]`);
  const templates = ["aurora", "midnight", "paper"];

  async function openWidgetEditor() {
    await card.hover();
    await card.locator(".card-btn").first().click();
    await page.locator("#siteDialog").waitFor({ state: "visible" });
    const response = page.waitForResponse(result => result.url().includes("/api/widgets/config?"));
    await page.locator("#widgetConfigBtn").click();
    assert.equal((await response).status(), 200);
    await page.waitForFunction(() => !document.querySelector("#widgetTestBtn").disabled);
    assert.equal(await page.locator("#widgetForm [name=layout]").inputValue(), "custom");
  }

  async function applyTemplate(name, confirm = true) {
    await page.locator("#widgetTemplate").selectOption(name);
    const dialog = page.waitForEvent("dialog");
    const clicked = page.locator("#widgetApplyTemplate").click();
    const prompt = await dialog;
    assert.equal(prompt.type(), "confirm");
    assert.match(prompt.message(), /Replace|替换/);
    if (confirm) await prompt.accept(); else await prompt.dismiss();
    await clicked;
  }

  await openWidgetEditor();
  const draft = {
    html: await page.locator('[name="custom_html"]').inputValue(),
    css: await page.locator('[name="custom_css"]').inputValue(),
    js: await page.locator('[name="custom_js"]').inputValue(),
  };
  await applyTemplate("aurora", false);
  assert.equal(await page.locator('[name="custom_html"]').inputValue(), draft.html, "cancel replaced the HTML draft");
  assert.equal(await page.locator('[name="custom_css"]').inputValue(), draft.css, "cancel replaced the CSS draft");
  assert.equal(await page.locator('[name="custom_js"]').inputValue(), draft.js, "cancel replaced the renderer draft");

  for (const [index, name] of templates.entries()) {
    if (index > 0) await openWidgetEditor();
    const isPublic = index !== 1;
    const interval = 300 + index * 60;
    await page.locator('[name="visibility"]').selectOption(isPublic ? "public" : "private");
    await page.locator('[name="interval_seconds"]').fill(String(interval));
    await applyTemplate(name, true);
    const template = await page.evaluate(key => window.LanHubCardTemplates[key], name);
    assert.equal(await page.locator('[name="custom_html"]').inputValue(), template.custom_html, `${name} HTML`);
    assert.equal(await page.locator('[name="custom_css"]').inputValue(), template.custom_css, `${name} CSS`);
    assert.equal(await page.locator('[name="custom_js"]').inputValue(), template.custom_js, `${name} renderer`);
    assert.equal(await page.locator('[name="script"]').inputValue(), initial.script, `${name} replaced collector`);
    assert.deepEqual(JSON.parse(await page.locator('[name="headers"]').inputValue()), initial.headers, `${name} replaced private headers`);
    assert.equal(await page.locator('[name="enabled"]').isChecked(), true, `${name} changed enabled state`);
    assert.equal(await page.locator('[name="visibility"]').inputValue(), isPublic ? "public" : "private", `${name} changed visibility`);
    assert.equal(await page.locator('[name="interval_seconds"]').inputValue(), String(interval), `${name} changed collection interval`);
    assert.equal(await page.locator('[name="theme"]').inputValue(), "night", `${name} changed the selected card theme`);

    const previewResponse = page.waitForResponse(response => response.url().includes("/api/widgets/test?"));
    await page.locator("#widgetTestBtn").click();
    assert.equal((await previewResponse).status(), 200, `${name} preview request`);
    const preview = page.frameLocator("#widgetPreview iframe.widget-custom-frame");
    await preview.locator(".snapshot-title").waitFor();
    assert.equal(await preview.locator(".snapshot-title").textContent(), site.name, `${name} preview title`);
    assert.equal(await preview.locator(".snapshot-detail").textContent(), app.status.message, `${name} preview data`);
    assert.equal(await preview.locator(".snapshot-value").textContent(), "7", `${name} preview metric`);
    assert.equal(await page.locator("#widgetPreview").evaluate(node => node.getBoundingClientRect().height), 180, `${name} preview height`);

    await page.locator("#widgetSaveBtn").click();
    await page.locator("#widgetDialog").waitFor({ state: "hidden" });
    const expected = { ...initial, ...template, public: isPublic, interval_seconds: interval };
    assert.deepEqual(await app.request(app.configPath(site.id)), expected, `${name} saved config`);
    const persisted = JSON.parse(await readFile(join(app.directory, "widgets.json"), "utf8"));
    assert.deepEqual(persisted[site.id], expected, `${name} on-disk config`);
    await until(app.widgets, views => views[site.id]?.data?.metrics?.[0]?.value === 7, `${name} actual renderer data missing`);
    await page.reload();
    await card.locator("iframe.widget-custom-frame").waitFor();
    const rendered = page.frameLocator(`.card[data-site-id="${site.id}"] iframe.widget-custom-frame`);
    await rendered.locator(".snapshot-title").waitFor();
    assert.equal(await rendered.locator(".snapshot-title").textContent(), site.name, `${name} rendered title`);
    assert.equal(await rendered.locator(".snapshot-detail").textContent(), app.status.message, `${name} rendered actual collector data`);
    assert.equal(await rendered.locator(".snapshot-value").textContent(), "7", `${name} rendered actual metric`);

    const controls = card.locator(".card-actions .card-btn");
    assert.equal(await controls.count(), 2, `${name} must preserve separate edit and delete controls`);
    for (const button of await controls.all()) assert.equal(await button.isVisible(), true, `${name} control visible`);
    assert.match(await controls.nth(0).getAttribute("aria-label"), /^Edit:/);
    assert.match(await controls.nth(1).getAttribute("aria-label"), /^Delete:/);

    const mobile = await pageFor(t, app, { unlocked: true, viewport: { width: 390, height: 844 }, isMobile: true, hasTouch: true });
    const mobileCard = mobile.locator(`.card[data-site-id="${site.id}"]`);
    await mobileCard.frameLocator("iframe.widget-custom-frame").locator(".snapshot-value").waitFor();
    for (const [device, devicePage, deviceCard, width] of [["desktop", page, card, 1280], ["mobile", mobile, mobileCard, 390]]) {
      await deviceCard.scrollIntoViewIfNeeded();
      assert.equal(await devicePage.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true, `${name} page overflows at ${width}px`);
      assert.equal(await deviceCard.frameLocator("iframe").locator(".snapshot-value").textContent(), "7", `${name} data at ${width}px`);
      assert.equal(await deviceCard.frameLocator("iframe").locator("html").evaluate(node => node.scrollWidth <= innerWidth), true, `${name} frame overflows at ${width}px`);
      const geometry = await deviceCard.evaluate(node => ({
        height: node.getBoundingClientRect().height,
        frameHeight: node.querySelector("iframe.widget-custom-frame").getBoundingClientRect().height,
        frameTop: node.querySelector("iframe.widget-custom-frame").getBoundingClientRect().top,
        cardWidth: node.getBoundingClientRect().width,
        controls: [...node.querySelectorAll(".card-actions .card-btn")].map(button => {
          const rect = button.getBoundingClientRect();
          return { left: rect.left, right: rect.right, top: rect.top, bottom: rect.bottom, width: rect.width, height: rect.height };
        }),
      }));
      assert.equal(geometry.height, 180, `${name} card height at ${width}px`);
      assert.equal(geometry.frameHeight, 178, `${name} renderer height at ${width}px`);
      assert(geometry.controls.every(box => box.width >= (device === "mobile" ? 44 : 28) && box.height >= (device === "mobile" ? 44 : 24)), `${name} edit/delete hit targets at ${width}px`);
      const titleTop = await deviceCard.frameLocator("iframe").locator(".snapshot-title").evaluate(node => node.getBoundingClientRect().top);
      assert(geometry.controls.every(box => box.bottom <= geometry.frameTop + titleTop), `${name} controls cover the template title at ${width}px`);
      assert(geometry.controls.every(box => box.left >= 0 && box.right <= width && box.top >= 0), `${name} controls within viewport at ${width}px`);
      await deviceCard.locator(".card-btn").nth(0).click({ trial: true });
      await deviceCard.locator(".card-btn").nth(1).click({ trial: true });
      if (process.env.LANHUB_TEST_SCREENSHOT_DIR) {
        await mkdir(process.env.LANHUB_TEST_SCREENSHOT_DIR, { recursive: true });
        const screenshot = join(process.env.LANHUB_TEST_SCREENSHOT_DIR, `${name}-${device}.png`);
        await deviceCard.screenshot({ path: screenshot });
        await chmod(screenshot, 0o600);
      }
    }
    await mobile.close();
    await card.hover();
    await controls.nth(0).click();
    await page.locator("#siteDialog").waitFor({ state: "visible" });
    await page.locator("#cancelBtn").click();
  }
});
