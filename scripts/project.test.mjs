import assert from "node:assert/strict";
import { readFileSync, readdirSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import vm from "node:vm";
import test from "node:test";

const root = fileURLToPath(new URL("../", import.meta.url));
const read = path => readFileSync(join(root, path), "utf8");

function markdownFiles(directory = root) {
  return readdirSync(directory, { withFileTypes: true }).flatMap(entry => {
    if ([".git", "node_modules", "bin", "dist", "__pycache__"].includes(entry.name)) return [];
    const path = join(directory, entry.name);
    return entry.isDirectory() ? markdownFiles(path) : path.endsWith(".md") ? [path] : [];
  });
}

test("local Markdown links and images resolve", () => {
  for (const file of markdownFiles()) {
    const text = readFileSync(file, "utf8");
    for (const [, target] of text.matchAll(/!?\[[^\]]*\]\(([^\s)]+)(?:\s+"[^"]*")?\)/g)) {
      if (/^(?:[a-z][a-z\d+.-]*:|#)/i.test(target)) continue;
      const path = decodeURIComponent(target.split("#")[0]);
      assert.doesNotThrow(() => readFileSync(resolve(dirname(file), path)), `${file}: ${target}`);
    }
  }
});

test("English and Chinese translations cover all interface keys", () => {
  const source = read("internal/app/web/app.js");
  const end = source.indexOf("\nconst t =");
  assert(end > 0, "translation declarations not found");
  const prefix = source.slice(0, end);
  const context = vm.createContext({ window: {}, navigator: { language: "en-US" } });
  vm.runInContext(prefix + "\nglobalThis.catalog = messages;", context);
  const { en, "zh-CN": zh } = context.catalog;
  assert.deepEqual(Object.keys(en).sort(), Object.keys(zh).sort());
  for (const key of Object.keys(en)) {
    assert.equal(typeof en[key], typeof zh[key], key);
    if (typeof en[key] === "string") {
      assert(en[key].trim(), `empty English translation: ${key}`);
      assert(zh[key].trim(), `empty Chinese translation: ${key}`);
    } else {
      assert.equal(en[key].length, zh[key].length, `argument count: ${key}`);
    }
  }
  const html = read("internal/app/web/index.html");
  const used = [
    ...Array.from(source.matchAll(/\bt\("([^"]+)"/g), match => match[1]),
    ...Array.from(html.matchAll(/data-i18n(?:-placeholder)?="([^"]+)"/g), match => match[1]),
  ];
  for (const key of used) assert(Object.hasOwn(en, key), `missing translation: ${key}`);
});

test("the example config has stable IDs and reserved example hosts", () => {
  const config = JSON.parse(read("examples/sites.json"));
  for (const group of config.groups) {
    for (const site of group.sites) {
      assert.match(site.id, /^[A-Za-z0-9_-]{1,64}$/);
      assert(new URL(site.url).hostname.endsWith(".test"), site.url);
    }
  }
});
