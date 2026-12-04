import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import http from "node:http";
import { after, before, test as nodeTest } from "node:test";
import { setTimeout as delay } from "node:timers/promises";
import { chromium } from "playwright";

const test = (name, run) => nodeTest(name, { timeout: 60000 }, run);
const root = new URL("../internal/app/web/", import.meta.url);
const token = "widget-stream-test-administration";
const site = { id: "stream-site", name: "Stream service", url: "https://service.example.test/", monitored: false };
let server, browser, base;

before(async () => {
  server = http.createServer(async (request, response) => {
    response.setHeader("Content-Type", "application/json");
    if (request.url === "/api/data") {
      return response.end(JSON.stringify({ title: "LanHub", hash: "stream-fixture", groups: [{ name: "Services", sites: [site] }],
        interval_seconds: 30, stats: { total: 1, up: 0, down: 0, unknown: 0 },
        auth_required: true, can_write: request.headers["x-lanhub-token"] === token, quick_access: [] }));
    }
    if (request.url === "/api/widgets/config?id=" + site.id) {
      return response.end(JSON.stringify({ enabled: false, public: false, layout: "metrics", theme: "paper", interval_seconds: 30, script: 'emit({text: "Ready"});' }));
    }
    if (request.url === "/api/widgets") return response.end('{"widgets":{}}');
    const name = request.url === "/" ? "index.html" : request.url.slice(1);
    if (!["index.html", "style.css", "app.js", "card-templates.js", "widget-frame.html"].includes(name)) return response.writeHead(404).end();
    response.setHeader("Content-Type", name.endsWith(".js") ? "text/javascript" : name.endsWith(".css") ? "text/css" : "text/html");
    response.end(await readFile(new URL(name, root)));
  });
  await new Promise(resolve => server.listen(0, "127.0.0.1", resolve));
  base = "http://127.0.0.1:" + server.address().port;
  browser = await chromium.launch({ headless: true,
    ...(process.env.PLAYWRIGHT_CHROMIUM_EXECUTABLE ? { executablePath: process.env.PLAYWRIGHT_CHROMIUM_EXECUTABLE } : {}) });
});
after(async () => {
  await browser?.close();
  if (server) await new Promise(resolve => server.close(resolve));
});

async function until(read, matches, message) {
  const deadline = Date.now() + 10000;
  let value;
  do { value = await read(); if (matches(value)) return value; await delay(50); } while (Date.now() < deadline);
  assert.fail(`${message}: ${JSON.stringify(value)}`);
}
function view(value, { private: privateCard = false, authorized = true } = {}) {
  return { enabled: true, public: !privateCard, locked: privateCard && !authorized, stale: false,
    layout: "metrics", theme: "paper", interval_seconds: 1,
    ...(!privateCard || authorized ? { data: { title: "Pushed summary", metrics: [{ label: "Jobs", value }] } } : {}) };
}
function snapshot(value, options) { return JSON.stringify({ widgets: { [site.id]: view(value, options) } }); }
async function pageFor(t, { unlocked = false, privateCard = false, value = 7 } = {}) {
  const context = await browser.newContext({ locale: "en-US", viewport: { width: 1280, height: 900 }, reducedMotion: "reduce" });
  t.after(() => context.close());
  if (unlocked) await context.addInitScript(token => sessionStorage.setItem("lanhub.token", token), token);
  const page = await context.newPage(), connections = [], errors = [], requests = [];
  page.on("pageerror", error => errors.push(error.message));
  page.on("request", request => requests.push(request.url()));
  t.after(() => assert.deepEqual(errors, [], "browser JavaScript errors"));
  let currentValue = value, hold = false;
  await page.routeWebSocket("**/api/widgets/ws", route => {
    const client = { route, token: null, closed: false };
    connections.push(client);
    assert.equal(new URL(route.url()).search, "", "credentials must stay out of the WebSocket URL");
    route.onClose(() => { client.closed = true; });
    route.onMessage(message => {
      const subscription = JSON.parse(String(message));
      assert.equal(subscription.type, "subscribe");
      client.token = subscription.token;
      if (!hold) route.send(snapshot(currentValue, { private: privateCard, authorized: client.token === token }));
    });
  });
  await page.goto(base);
  await until(() => page.locator(".widget-body").count(), n => n === 1, "initial WebSocket snapshot");
  return { page, context, connections, requests,
    hold: value => { hold = value; },
    push: value => {
      currentValue = value;
      for (const client of connections) if (!client.closed && client.token !== null)
        client.route.send(snapshot(value, { private: privateCard, authorized: client.token === token }));
    } };
}

test("two frontends render pushed card data without widget HTTP polling", async t => {
  const first = await pageFor(t), second = await pageFor(t);
  for (const client of [first, second]) {
    client.push(42);
    await until(() => client.page.locator(".widget-body").innerText(), text => text.includes("42"), "pushed card update");
    await client.page.evaluate(async () => { await load(false); await load(false); await load(false); });
    assert.equal(client.connections.length, 1, "navigation refreshes reuse the active stream");
    assert.equal(client.requests.filter(url => url === base + "/api/widgets").length, 0, "widget snapshots must not be polled over HTTP");
    assert.equal(client.connections[0].token, "");
  }
});

test("logging out clears private data and ignores queued messages from the old stream", async t => {
  const client = await pageFor(t, { unlocked: true, privateCard: true, value: "private-before-logout" });
  const { page } = client;
  await until(() => page.locator(".widget-body").innerText(), text => text.includes("private-before-logout"), "authorized private snapshot");
  await page.evaluate(() => { window.previousWidgetSocket = widgetSocket; });
  await page.locator("#accessBtn").click();
  await page.locator("#lockBtn").click();
  await until(() => client.connections.length, n => n === 2, "anonymous subscription after logout");
  await until(() => page.locator(".widget-body").innerText(), text => text.includes("Unlock to view summary"), "locked card after logout");
  await page.evaluate(payload => window.previousWidgetSocket.dispatchEvent(new MessageEvent("message", { data: payload })),
    snapshot("late-private-data", { private: true, authorized: true }));
  assert.equal(await page.locator("body").innerText().then(text => text.includes("late-private-data")), false);
  assert.equal(client.connections[0].closed, true);
  assert.equal(client.connections[1].token, "");
});

test("stream reconnects with cached data and releases connections when the page leaves", async t => {
  const client = await pageFor(t, { value: 15 }), { page } = client;
  client.hold(true);
  await client.connections[0].route.close({ code: 1012, reason: "Restart" });
  await until(() => client.connections.filter(connection => connection.token !== null).length, n => n === 2, "stream reconnect after restart");
  assert.match(await page.locator(".widget-body").innerText(), /15/, "cached display survives reconnect");
  client.push(16);
  await until(() => page.locator(".widget-body").innerText(), text => text.includes("16"), "reconnected snapshot");
  await page.evaluate(() => window.dispatchEvent(new PageTransitionEvent("pagehide")));
  await until(() => client.connections[1].closed, Boolean, "pagehide closes the subscription");
  await page.evaluate(() => window.dispatchEvent(new PageTransitionEvent("pageshow")));
  await until(() => client.connections.filter(connection => connection.token !== null).length, n => n === 3, "pageshow restores the subscription");
  client.push(17);
  await until(() => page.locator(".widget-body").innerText(), text => text.includes("17"), "restored snapshot");
  await client.context.setOffline(true);
  await until(() => client.connections[2].closed, Boolean, "offline releases the subscription");
  await client.context.setOffline(false);
  await until(() => client.connections.filter(connection => connection.token !== null).length, n => n === 4, "online reconnects the subscription");
});

test("editor distinguishes backend collectors and frontend renderers with one-second minimum", async t => {
  const { page } = await pageFor(t, { unlocked: true });
  await page.locator(".card").hover();
  await page.locator(".card .card-btn").first().click();
  await page.locator("#widgetConfigBtn").click();
  await page.waitForFunction(() => !document.querySelector("#widgetTestBtn").disabled);
  const interval = page.locator('[name="interval_seconds"]');
  assert.equal(await interval.getAttribute("min"), "1");
  assert.equal(await interval.inputValue(), "30");
  await interval.fill("1");
  assert.equal(await interval.evaluate(input => input.checkValidity()), true);
  assert.match(await page.locator('[data-i18n="widgetScript"]').innerText(), /Backend collector/);
  assert.match(await page.locator("#widgetScriptHelp").innerText(), /emit\(data\)/);
  assert.match(await page.locator('[data-i18n="widgetIntro"]').innerText(), /WebSocket/);
  await page.locator('[name="layout"]').selectOption("custom");
  assert.match(await page.locator('[data-i18n="widgetCustomJS"]').innerText(), /Frontend renderer/);
  assert.match(await page.locator('[data-i18n="widgetCustomHelp"]').innerText(), /delivered by Go/);
});
