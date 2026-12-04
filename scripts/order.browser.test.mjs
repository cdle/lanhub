import assert from "node:assert/strict";
import { spawn, execFile } from "node:child_process";
import { once } from "node:events";
import { mkdtemp, readFile, writeFile, rm } from "node:fs/promises";
import net from "node:net";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { setTimeout as delay } from "node:timers/promises";
import { promisify } from "node:util";
import { after, before, test as nodeTest } from "node:test";
import { chromium } from "playwright";

const test = (name, run) => nodeTest(name, { timeout: 60000 }, run);
const token = "order-browser-fixture-token";
let temporary, binary, browser;
before(async () => {
  temporary = await mkdtemp(join(process.platform === "darwin" ? "/tmp" : tmpdir(), "lanhub-order-browser-"));
  binary = process.env.LANHUB_TEST_BINARY ? resolve(process.env.LANHUB_TEST_BINARY) : join(temporary, "lanhub");
  if (!process.env.LANHUB_TEST_BINARY) await promisify(execFile)(process.env.GO || "go", ["build", "-o", binary, "./cmd/lanhub"], { cwd: new URL("../", import.meta.url), env: { ...process.env, TMPDIR: temporary }, timeout: 120000 });
  browser = await chromium.launch({ headless: true, ...(process.env.PLAYWRIGHT_CHROMIUM_EXECUTABLE ? { executablePath: process.env.PLAYWRIGHT_CHROMIUM_EXECUTABLE } : {}) });
}, { timeout: 150000 });
after(async () => { await browser?.close(); if (temporary) await rm(temporary, { recursive: true, force: true }); });

async function until(read, matches, message) {
  const deadline = Date.now() + 10000;
  let result;
  do { result = await read(); if (matches(result)) return result; await delay(50); } while (Date.now() < deadline);
  assert.fail(`${message}: ${JSON.stringify(result)}`);
}
async function fixture(t, { unlocked = true, mobile = false, tablet = false, customWidget = false } = {}) {
  const directory = await mkdtemp(join(temporary, "data-"));
  const site = name => ({ id: name.toLowerCase(), name, url: `https://${name.toLowerCase()}.example.test/`, monitor: false });
  const alpha = [site("First"), site("Second"), site("Shared")];
  await writeFile(join(directory, "sites.json"), JSON.stringify({ title: "LanHub", interval: "30s", groups: [{ name: "Alpha", sites: alpha }, { name: "Beta", sites: [site("Shared"), site("Other")] }, { name: "Gamma", sites: [site("Last")] }] }));
  if (customWidget) await writeFile(join(directory, "widgets.json"), JSON.stringify({ first: {
    enabled: true, public: true, layout: "custom", theme: "ocean", interval_seconds: 1,
    script: 'emit({text: String(Date.now())});',
    custom_html: '<section class="drag-surface"><strong>Live service</strong><p class="live-value"></p></section>',
    custom_css: '.drag-surface {height:100%; padding:55px 16px 16px; background:#176772;color:white}.live-value{margin:8px 0}',
    custom_js: 'root.querySelector(".live-value").textContent = data.text;',
  } }));
  const reservation = net.createServer();
  await new Promise(resolve => reservation.listen(0, "127.0.0.1", resolve));
  const port = reservation.address().port;
  await new Promise(resolve => reservation.close(resolve));
  const base = `http://127.0.0.1:${port}`;
  const cleanEnv = Object.fromEntries(Object.entries(process.env).filter(([name]) => !/^LANHUB_/.test(name)));
  const child = spawn(binary, ["-addr", `127.0.0.1:${port}`, "-config", join(directory, "sites.json"), "-mcp", "off"], { env: { ...cleanEnv, LANHUB_TOKEN: token }, stdio: ["ignore", "pipe", "pipe"] });
  let log = "", spawnError;
  child.stdout.on("data", data => { log = (log + data).slice(-10000); });
  child.stderr.on("data", data => { log = (log + data).slice(-10000); });
  child.on("error", error => { spawnError = error; });
  t.after(async () => {
    if (child.exitCode === null && child.signalCode === null) {
      const stopped = once(child, "exit"); child.kill("SIGTERM");
      const timer = setTimeout(() => child.kill("SIGKILL"), 5000);
      try { await stopped; } finally { clearTimeout(timer); }
    }
  });
  await until(async () => { if (spawnError) throw spawnError; assert.equal(child.exitCode, null, log); try { return (await fetch(base + "/healthz")).status; } catch { return 0; } }, status => status === 200, "fixture startup");
  const context = await browser.newContext({ locale: "en-US", viewport: tablet ? { width: 1024, height: 768 } : { width: mobile ? 390 : 1280, height: mobile ? 844 : 900 }, reducedMotion: "reduce", ...(mobile || tablet ? { isMobile: true, hasTouch: true } : {}) });
  t.after(() => context.close());
  if (unlocked) await context.addInitScript(value => { if (window === window.top) sessionStorage.setItem("lanhub.token", value); }, token);
  const page = await context.newPage(), errors = [];
  page.on("pageerror", error => errors.push(error.message));
  t.after(() => assert.deepEqual(errors, [], "browser errors"));
  await page.goto(base); await page.locator(".card").first().waitFor();
  return { page, context, base, directory, data: async () => (await fetch(base + "/api/data")).json() };
}
const groups = page => page.locator("#chips .chip").evaluateAll(nodes => nodes.map(node => node.dataset.group));
const rail = page => page.locator("#rail button").evaluateAll(nodes => nodes.map(node => node.dataset.group));
const cards = (page, group) => page.locator(`.group[data-group="${group}"] .card`).evaluateAll(nodes => nodes.map(node => node.dataset.siteId));
async function saved(page, move) {
  const response = page.waitForResponse(response => response.url().endsWith("/api/order") && response.request().method() === "PUT");
  await move(); assert.equal((await response).status(), 200);
  await page.locator(".toast").filter({ hasText: "Order saved" }).waitFor();
  await until(() => page.locator("body.sort-saving").count(), value => value === 0, "save did not finish");
}
async function drag(page, source, target, { vertical = false } = {}) {
  const box = await target.boundingBox();
  await source.dragTo(target, { targetPosition: { x: vertical ? box.width / 2 : box.width - 3, y: vertical ? box.height - 3 : box.height / 2 } });
}

test("top categories and category index synchronize and persist after real drags", async t => {
  const { page, data } = await fixture(t);
  assert.equal(await page.locator('#chips [data-group="__all"]').getAttribute("draggable"), null);
  await saved(page, () => drag(page, page.locator('#chips [data-group="Alpha"]'), page.locator('#chips [data-group="Gamma"]')));
  assert.deepEqual(await groups(page), ["__all", "Beta", "Gamma", "Alpha"]);
  assert.deepEqual(await rail(page), ["Beta", "Gamma", "Alpha"]);
  await saved(page, () => drag(page, page.locator('#rail [data-group="Beta"]'), page.locator('#rail [data-group="Alpha"]'), { vertical: true }));
  assert.deepEqual(await groups(page), ["__all", "Gamma", "Alpha", "Beta"]);
  assert.deepEqual((await data()).groups.map(group => group.name), ["Gamma", "Alpha", "Beta"]);
  await page.reload(); await page.locator(".card").first().waitFor();
  assert.deepEqual(await rail(page), ["Gamma", "Alpha", "Beta"]);
});

test("card sorting persists only the chosen category and leaves shared memberships intact", async t => {
  const { page, data, directory } = await fixture(t);
  const card = id => page.locator(`.card[data-sort-group="Alpha"][data-site-id="${id}"]`);
  await saved(page, () => drag(page, card("first"), card("shared")));
  assert.deepEqual(await cards(page, "Alpha"), ["second", "shared", "first"]);
  assert.deepEqual(await cards(page, "Beta"), ["shared", "other"]);
  const after = await data(), savedFile = JSON.parse(await readFile(join(directory, "sites.json"), "utf8"));
  assert.deepEqual(after.groups[0].sites.map(site => site.id), ["second", "shared", "first"]);
  assert.deepEqual(after.groups[0].sites.find(site => site.id === "shared").groups, ["Alpha", "Beta"]);
  assert.deepEqual(savedFile.groups[0].sites.map(site => site.id), ["second", "shared", "first"]);
  await page.reload(); await page.locator(".card").first().waitFor();
  assert.deepEqual(await cards(page, "Alpha"), ["second", "shared", "first"]);
});

test("locked sorting becomes available through the existing token dialog and keyboard controls", async t => {
  const { page } = await fixture(t, { unlocked: false });
  assert.equal(await page.locator('[data-sort-kind]').count(), 0);
  await page.locator("#accessBtn").click(); await page.locator("#tokenInput").fill(token); await page.locator("#accessSubmit").click();
  await page.locator('.card[data-sort-kind="sites"]').first().waitFor({ state: "attached" });
  const chip = page.locator('#chips [data-group="Alpha"]');
  await chip.focus(); await saved(page, () => chip.press("Alt+ArrowRight"));
  assert.deepEqual(await groups(page), ["__all", "Beta", "Alpha", "Gamma"]);
  assert.equal(await page.evaluate(() => document.activeElement?.dataset.group), "Alpha");
  const grip = page.locator('.card[data-sort-group="Alpha"][data-site-id="first"]');
  await grip.focus(); await saved(page, () => grip.press("Alt+ArrowRight"));
  assert.deepEqual(await cards(page, "Alpha"), ["second", "first", "shared"]);
  const first = page.locator('.card[data-sort-group="Alpha"]').first();
  await first.hover(); await first.locator(".card-btn").first().click();
  await page.locator("#siteDialog").waitFor({ state: "visible" });
  assert.equal(await page.locator('[name=name]').inputValue(), "Second");
});

test("cancel and conflicting or failed saves preserve the current order", async t => {
  const { page, base, data } = await fixture(t);
  const source = page.locator('#chips [data-group="Alpha"]'), target = page.locator('#chips [data-group="Gamma"]');
  const from = await source.boundingBox(), to = await target.boundingBox();
  await page.mouse.move(from.x + from.width / 2, from.y + from.height / 2); await page.mouse.down();
  await page.mouse.move(to.x + to.width - 3, to.y + to.height / 2, { steps: 12 });
  await page.keyboard.press("Escape"); await page.mouse.up();
  assert.deepEqual(await groups(page), ["__all", "Alpha", "Beta", "Gamma"]);
  const original = await data();
  const changed = await fetch(base + "/api/order", { method: "PUT", headers: { "X-LanHub-Token": token, "Content-Type": "application/json" }, body: JSON.stringify({ hash: original.hash, groups: ["Gamma", "Beta", "Alpha"] }) });
  assert.equal(changed.status, 200);
  const conflict = page.waitForResponse(response => response.url().endsWith("/api/order"));
  await drag(page, source, target); assert.equal((await conflict).status(), 409);
  await page.locator(".toast").filter({ hasText: "directory changed" }).waitFor();
  assert.deepEqual(await groups(page), ["__all", "Gamma", "Beta", "Alpha"]);
  await page.route("**/api/order", route => route.fulfill({ status: 500, body: "fixture save failure" }));
  await drag(page, page.locator('#chips [data-group="Gamma"]'), page.locator('#chips [data-group="Alpha"]'));
  await page.locator(".toast").filter({ hasText: "Could not save" }).waitFor();
  assert.deepEqual(await groups(page), ["__all", "Gamma", "Beta", "Alpha"]);
});

test("whole categories and cards sort on a held touch without extra controls", async t => {
  const { page, context } = await fixture(t, { mobile: true });
  const session = await context.newCDPSession(page);
  async function touchMove(source, target) {
    await source.scrollIntoViewIfNeeded();
    const a = await source.boundingBox(), b = await target.boundingBox();
    const start = { x: a.x + a.width / 2, y: a.y + a.height / 2 }, end = { x: b.x + b.width / 2, y: b.y + b.height - 3 };
    await session.send("Input.dispatchTouchEvent", { type: "touchStart", touchPoints: [start] });
    await delay(450);
    for (let step = 1; step <= 8; step++) await session.send("Input.dispatchTouchEvent", { type: "touchMove", touchPoints: [{ x: start.x + (end.x - start.x) * step / 8, y: start.y + (end.y - start.y) * step / 8 }] });
    await session.send("Input.dispatchTouchEvent", { type: "touchEnd", touchPoints: [] });
  }
  await saved(page, () => touchMove(page.locator('#chips [data-group="Alpha"]'), page.locator('#chips [data-group="Gamma"]')));
  assert.deepEqual(await rail(page), ["Beta", "Gamma", "Alpha"]);
  await saved(page, () => touchMove(page.locator('.card[data-sort-group="Alpha"][data-site-id="first"]'), page.locator('.card[data-sort-group="Alpha"][data-site-id="second"]')));
  assert.deepEqual(await cards(page, "Alpha"), ["second", "first", "shared"]);
  assert.equal(await page.locator('.card').first().evaluate(node => node.getBoundingClientRect().height), 180);
  assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true);
});

async function touchDrag(page, session, source, target, { hold = 0, cancel = false } = {}) {
  await source.scrollIntoViewIfNeeded();
  const a = await source.boundingBox(), b = await target.boundingBox();
  const start = { x: a.x + a.width / 2, y: a.y + a.height / 2 };
  const end = { x: b.x + b.width - 10, y: b.y + b.height / 2 };
  await session.send("Input.dispatchTouchEvent", { type: "touchStart", touchPoints: [start] });
  if (hold) await delay(hold);
  for (let step = 1; step <= 8; step++) await session.send("Input.dispatchTouchEvent", { type: "touchMove", touchPoints: [{ x: start.x + (end.x - start.x) * step / 8, y: start.y + (end.y - start.y) * step / 8 }] });
  await session.send("Input.dispatchTouchEvent", { type: cancel ? "touchCancel" : "touchEnd", touchPoints: [] });
}

test("iPad category labels accept held touch drags while taps, cancellation and page scrolling still work", async t => {
  const { page, context } = await fixture(t, { tablet: true });
  const session = await context.newCDPSession(page);
  let writes = 0;
  page.on("request", request => { if (request.method() === "PUT" && request.url().endsWith("/api/order")) writes++; });
  const alpha = () => page.locator('#chips [data-group="Alpha"]');
  const gamma = () => page.locator('#chips [data-group="Gamma"]');
  await alpha().tap();
  assert.equal(await alpha().getAttribute("aria-selected"), "true", "ordinary category taps still select");
  await page.locator('#chips [data-group="__all"]').tap();
  await touchDrag(page, session, alpha(), gamma(), { cancel: true });
  assert.equal(writes, 0, "canceled drag must not save");
  assert.equal(await page.locator("body.sorting").count(), 0);
  await saved(page, () => touchDrag(page, session, alpha(), gamma(), { hold: 750 }));
  assert.deepEqual(await rail(page), ["Beta", "Gamma", "Alpha"]);
  assert.equal(writes, 1);
  await page.reload(); await page.locator(".card").first().waitFor();
  assert.deepEqual(await groups(page), ["__all", "Beta", "Gamma", "Alpha"]);
  const initialScroll = await page.evaluate(() => scrollY);
  const x = await page.evaluate(() => innerWidth - 8);
  await session.send("Input.dispatchTouchEvent", { type: "touchStart", touchPoints: [{ x, y: 650 }] });
  for (let y = 610; y >= 260; y -= 50) await session.send("Input.dispatchTouchEvent", { type: "touchMove", touchPoints: [{ x, y }] });
  await session.send("Input.dispatchTouchEvent", { type: "touchEnd", touchPoints: [] });
  await until(() => page.evaluate(() => scrollY), value => value > initialScroll, "swipe outside the sorting controls should scroll");
  assert.equal(writes, 1);
  assert.equal(await page.locator("body.sorting").count(), 0);
});

test("touch capable devices sort whole cards with a trackpad and have no drag buttons", async t => {
  const { page } = await fixture(t);
  assert.equal(await page.evaluate(() => matchMedia("(hover: hover)").matches), true);
  await page.addInitScript(() => Object.defineProperty(navigator, "maxTouchPoints", { get: () => 5 }));
  await page.reload(); await page.locator('.card[data-sort-kind="sites"]').first().waitFor();
  assert.equal(await page.locator(".sort-handle, .sort-grip, .sort-dots").count(), 0);
  const first = page.locator('.card[data-sort-group="Alpha"][data-site-id="first"]');
  const third = page.locator('.card[data-sort-group="Alpha"][data-site-id="shared"]');
  await saved(page, () => drag(page, first, third));
  assert.deepEqual(await cards(page, "Alpha"), ["second", "shared", "first"]);
  assert.equal(await page.locator('.card').first().evaluate(node => node.getBoundingClientRect().height), 180);
});

test("custom iframe cards drag by their rendered surface during one-second pushes", async t => {
  for (const tablet of [false, true]) {
    const { page, context } = await fixture(t, { customWidget: true, tablet });
    const source = () => page.locator('.card[data-sort-group="Alpha"][data-site-id="first"]');
    const target = () => page.locator('.card[data-sort-group="Alpha"][data-site-id="shared"]');
    await source().frameLocator("iframe").locator(".live-value").waitFor();
    const popups = [];
    page.on("popup", popup => { popups.push(popup); void popup.close(); });
    await source().scrollIntoViewIfNeeded();
    const a = await source().locator("iframe").boundingBox(), b = await target().boundingBox();
    const start = { x: a.x + a.width / 2, y: a.y + a.height / 2 };
    const end = { x: b.x + b.width - 5, y: b.y + b.height / 2 };
    const session = tablet ? await context.newCDPSession(page) : null;
    const move = async () => {
      if (session) {
        await session.send("Input.dispatchTouchEvent", { type: "touchStart", touchPoints: [start] });
        await delay(450);
      } else {
        await page.mouse.move(start.x, start.y); await page.mouse.down();
        await page.mouse.move(start.x + 12, start.y + 1, { steps: 3 });
      }
      await until(() => page.locator("body.sorting").count(), n => n === 1, "custom card did not start sorting");
      const frame = source().locator("iframe");
      await frame.evaluate(node => { node.dataset.dragIdentity = "retained"; });
      await delay(1150);
      assert.equal(await frame.getAttribute("data-drag-identity"), "retained", "push replaced an active drag surface");
      for (let i = 1; i <= 14; i++) {
        const point = { x: start.x + (end.x - start.x) * i / 14, y: start.y + (end.y - start.y) * i / 14 };
        if (session) await session.send("Input.dispatchTouchEvent", { type: "touchMove", touchPoints: [point] });
        else await page.mouse.move(point.x, point.y);
      }
      if (session) await session.send("Input.dispatchTouchEvent", { type: "touchEnd", touchPoints: [] });
      else await page.mouse.up();
    };
    await saved(page, move);
    assert.deepEqual(await cards(page, "Alpha"), ["second", "shared", "first"]);
    assert.equal(popups.length, 0, "reordering must not open the site");
    assert.equal(await page.locator(".sort-handle, .sort-grip, .sort-dots").count(), 0);
  }
});
