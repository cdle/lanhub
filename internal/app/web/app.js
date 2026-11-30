"use strict";

const $ = (selector, root = document) => root.querySelector(selector);
const $$ = (selector, root = document) => Array.from(root.querySelectorAll(selector));
const stored = (storage, key) => { try { return window[storage].getItem(key) || ""; } catch { return ""; } };
const storeValue = (storage, key, value) => {
  try { value ? window[storage].setItem(key, value) : window[storage].removeItem(key); } catch { /* Storage may be disabled. */ }
};
const savedLanguage = stored("localStorage", "lanhub.language");
const state = {
  data: null, hash: "", query: "", group: "__all", statuses: new Map(), lastSeen: null,
  quickAccess: [], visitRequest: 0, visitsPending: 0, loadRequest: 0, checking: false,
  token: stored("sessionStorage", "lanhub.token"),
  language: ["zh-CN", "en"].includes(savedLanguage) ? savedLanguage : navigator.language.toLowerCase().startsWith("zh") ? "zh-CN" : "en",
};

const messages = {
  "zh-CN": {
    subtitle: "你的局域网，一站直达", navigation: "局域网导航", checking: "正在巡检…",
    searchPlaceholder: "搜索名称、端口、标签", search: "搜索", categories: "分类", categoryNav: "分类导航",
    add: "+ 添加", quickAccess: "快捷访问", all: "全部", index: "分类索引", recheck: "立即巡检",
    noMonitor: "不探测", probing: "探测中", offline: "离线", invalidURL: "不支持此地址格式",
    entries: n => `${n} 个入口`, summary: (n, up) => `${n} 个入口 · ${up} 在线`, down: n => `${n} 离线`, unknown: n => `${n} 待测`,
    lastWait: "等待首次巡检", secondsAgo: n => `${n} 秒前更新`, minutesAgo: n => `${n} 分钟前更新`,
    footer: (n, interval) => `LanHub · ${n} 个分类 · 每 ${interval} 秒巡检一次`,
    noMatch: "没有匹配的入口。按 Esc 清空搜索。", noEntries: "还没有入口。点击「+ 添加」创建第一个入口。", emptyReadOnly: "还没有入口。解锁管理权限后可添加。",
    connectionError: "无法连接导航服务", removeQuick: name => `清零并移除「${name}」的快捷访问`,
    quickRemoved: "已移除快捷入口", quickFailed: "清零失败，请重试", edit: "编辑", delete: "删除", cancel: "取消", save: "保存",
    addTitle: "添加入口", editTitle: "编辑入口", name: "名称", address: "地址", description: "描述", icon: "图标", tags: "标签", group: "分类",
    namePlaceholder: "例如 NAS 文件", urlPlaceholder: "http:// 或 https://", descPlaceholder: "一句说明（可选）", iconPlaceholder: "单字符图标（可选）",
    tagsPlaceholder: "逗号分隔（可选）", groupPlaceholder: "选择或输入新分类", monitor: "开启在线探测",
    deleteConfirm: name => `删除「${name}」？`, deleted: "已删除", deleteFailed: "删除失败，请重试", added: "已添加", updated: "已更新", saveFailed: "保存失败，请重试",
    checkStarted: "已触发巡检", checkFailed: "巡检请求失败", accessTitle: "管理权限", unlock: "解锁", lock: "退出管理", accessToken: "管理令牌",
    tokenPlaceholder: "输入管理令牌", tokenHelp: "令牌仅保存在当前浏览器会话中。", accessLocked: "输入令牌后，可编辑入口、清零访问记录和发起巡检。",
    accessUnlocked: "当前会话已获得管理权限。", accessInvalid: "令牌无效，请重试。", accessFailed: "无法验证令牌，请检查连接。",
    unlocked: "已解锁管理权限", locked: "已退出管理", authNeeded: "请先解锁管理权限", verify: "验证令牌", verifying: "正在验证…", languageLabel: "Switch language to English",
  },
  en: {
    subtitle: "Your local network, one place", navigation: "Local network directory", checking: "Checking services…",
    searchPlaceholder: "Search names, ports, tags", search: "Search", categories: "Categories", categoryNav: "Category navigation",
    add: "+ Add", quickAccess: "Quick access", all: "All", index: "Category index", recheck: "Check now",
    noMonitor: "Not monitored", probing: "Checking", offline: "Offline", invalidURL: "Unsupported address format",
    entries: n => `${n} ${n === 1 ? "entry" : "entries"}`, summary: (n, up) => `${n} ${n === 1 ? "entry" : "entries"} · ${up} online`, down: n => `${n} offline`, unknown: n => `${n} pending`,
    lastWait: "Waiting for the first check", secondsAgo: n => `Updated ${n}s ago`, minutesAgo: n => `Updated ${n}m ago`,
    footer: (n, interval) => `LanHub · ${n} ${n === 1 ? "category" : "categories"} · checks every ${interval}s`,
    noMatch: "No matching entries. Press Esc to clear the search.", noEntries: "No entries yet. Choose “+ Add” to create your first entry.", emptyReadOnly: "No entries yet. Unlock editing to add one.",
    connectionError: "Cannot connect to LanHub", removeQuick: name => `Reset visits and remove “${name}” from quick access`,
    quickRemoved: "Removed from quick access", quickFailed: "Could not reset visits. Please retry.", edit: "Edit", delete: "Delete", cancel: "Cancel", save: "Save",
    addTitle: "Add an entry", editTitle: "Edit entry", name: "Name", address: "Address", description: "Description", icon: "Icon", tags: "Tags", group: "Category",
    namePlaceholder: "e.g. NAS files", urlPlaceholder: "http:// or https://", descPlaceholder: "A short description (optional)", iconPlaceholder: "A symbol or emoji (optional)",
    tagsPlaceholder: "Comma separated (optional)", groupPlaceholder: "Choose or create a category", monitor: "Monitor availability",
    deleteConfirm: name => `Delete “${name}”?`, deleted: "Entry deleted", deleteFailed: "Could not delete the entry. Please retry.", added: "Entry added", updated: "Entry updated", saveFailed: "Could not save the entry. Please retry.",
    checkStarted: "Availability check started", checkFailed: "Could not start the check", accessTitle: "Manage access", unlock: "Unlock editing", lock: "Lock editing", accessToken: "Admin token",
    tokenPlaceholder: "Enter your admin token", tokenHelp: "The token is stored only for this browser session.", accessLocked: "Enter a token to edit entries, reset visit counts, and start availability checks.",
    accessUnlocked: "Editing is unlocked for this browser session.", accessInvalid: "Invalid token. Please retry.", accessFailed: "Could not verify the token. Check your connection.",
    unlocked: "Editing unlocked", locked: "Editing locked", authNeeded: "Unlock editing to continue", verify: "Verify token", verifying: "Verifying…", languageLabel: "切换为中文",
  },
};
const t = (key, ...args) => {
  const value = messages[state.language][key];
  return typeof value === "function" ? value(...args) : value || key;
};
const canWrite = () => !!state.data && (state.data.can_write ?? !state.data.auth_required);
const tokenHeaders = (token = state.token) => token ? { "X-LanHub-Token": token } : {};
const mutationHeaders = () => ({ ...tokenHeaders(), "Content-Type": "application/json" });
const SAFE_PROTOCOLS = new Set(["http:", "https:", "smb:", "ssh:", "rtsp:", "rdp:", "vnc:", "ftp:", "sftp:"]);
function safeURL(value) {
  try {
    const url = new URL(value);
    return SAFE_PROTOCOLS.has(url.protocol) && url.hostname ? url.href : "";
  } catch { return ""; }
}
function el(tag, className, text) {
  const node = document.createElement(tag);
  if (className) node.className = className;
  if (text != null) node.textContent = text;
  return node;
}
const TINTS = ["#e9d8c8", "#d8e4d8", "#dde0ea", "#efe2c0", "#e6d5d9", "#d3e3e3"];
function tintFor(text) {
  let hash = 0;
  for (const character of text) hash = (hash * 31 + character.codePointAt(0)) % 997;
  return TINTS[hash % TINTS.length];
}
function parseHost(value) {
  try {
    const url = new URL(value);
    const web = url.protocol === "http:" || url.protocol === "https:";
    return { label: web ? url.hostname : url.protocol.replace(":", "") + "://" + url.hostname, port: url.port };
  } catch { return { label: value, port: "" }; }
}
function statusMeta(status, monitored = true) {
  if (!monitored) return { state: "none", text: t("noMonitor") };
  if (status?.state === "up") return { state: "up", text: `${status.latency_ms}ms` };
  if (status?.state === "down") return { state: "down", text: t("offline") };
  return { state: "unknown", text: t("probing") };
}
function applyLanguage() {
  document.documentElement.lang = state.language;
  for (const node of $$("[data-i18n]")) node.textContent = t(node.dataset.i18n);
  for (const node of $$("[data-i18n-placeholder]")) node.placeholder = t(node.dataset.i18nPlaceholder);
  $("#q").setAttribute("aria-label", t("search"));
  $("#chips").setAttribute("aria-label", t("categories"));
  $("#rail").setAttribute("aria-label", t("categoryNav"));
  $("#quickAccess").setAttribute("aria-label", t("quickAccess"));
  $("#languageBtn").textContent = state.language === "zh-CN" ? "English" : "中文";
  $("#languageBtn").setAttribute("aria-label", t("languageLabel"));
  $("#dialogTitle").textContent = t(editingSite ? "editTitle" : "addTitle");
  if (state.data) {
    render(state.data);
    renderQuickAccess(state.quickAccess, true);
  }
  if ($("#accessDialog").open) updateAccessDialog();
}

function renderQuickAccess(sites, force = false) {
  const ranked = (Array.isArray(sites) ? sites : sites ? [sites] : []).filter(site => safeURL(site.url));
  const unchanged = !force && ranked.length === state.quickAccess.length && ranked.every((site, index) => {
    const previous = state.quickAccess[index];
    return site.url === previous.url && site.name === previous.name && site.icon === previous.icon;
  });
  state.quickAccess = ranked;
  $("#quickAccess").hidden = ranked.length === 0;
  if (unchanged) { scheduleQuickAccessFit(); return; }
  const list = $("#quickList");
  list.replaceChildren();
  for (const site of ranked) {
    const entry = el("span", "quick-entry");
    const link = el("a", "quick-link");
    link.href = safeURL(site.url);
    link.target = "_blank";
    link.rel = "noreferrer noopener";
    link.title = site.url;
    link.append(el("span", "quick-glyph", site.icon || site.name.slice(0, 1)), el("span", "quick-name", site.name));
    trackLink(link, () => site.url);
    entry.append(link);
    if (canWrite()) {
      const clear = el("button", "quick-clear", "×");
      clear.type = "button";
      clear.title = t("removeQuick", site.name);
      clear.setAttribute("aria-label", clear.title);
      clear.addEventListener("click", () => updateVisit(site.url, true));
      entry.append(clear);
    } else { entry.style.paddingRight = "0"; }
    list.append(entry);
  }
  fitQuickAccess();
}
function fitQuickAccess() {
  if ($("#quickAccess").hidden) return;
  const list = $("#quickList");
  const entries = Array.from(list.children);
  const available = list.getBoundingClientRect().width;
  const gap = parseFloat(getComputedStyle(list).columnGap) || 0;
  // Measure natural widths so growing the window restores previously hidden entries.
  for (const entry of entries) { entry.hidden = false; entry.style.maxWidth = "none"; }
  const widths = entries.map(entry => entry.getBoundingClientRect().width);
  for (const entry of entries) entry.style.maxWidth = "100%";
  let used = 0;
  let full = false;
  for (let index = 0; index < entries.length; index++) {
    const needed = widths[index] + (index > 0 ? gap : 0);
    if (index === 0 && widths[index] > available) {
      entries[index].style.maxWidth = `${available}px`;
      entries[index].hidden = available <= 0;
      full = true;
      continue;
    }
    full = full || used + needed > available;
    entries[index].hidden = full;
    if (!full) used += needed;
  }
}
let quickFitFrame = 0;
function scheduleQuickAccessFit() {
  if (quickFitFrame) return;
  quickFitFrame = requestAnimationFrame(() => { quickFitFrame = 0; fitQuickAccess(); });
}
if (typeof ResizeObserver !== "undefined") new ResizeObserver(scheduleQuickAccessFit).observe($("#quickList"));
window.addEventListener("resize", scheduleQuickAccessFit);
if (document.fonts) document.fonts.ready.then(scheduleQuickAccessFit);

async function updateVisit(url, clear = false) {
  if (!safeURL(url)) return;
  if (clear && !canWrite()) { toast(t("authNeeded")); return; }
  const request = ++state.visitRequest;
  state.visitsPending++;
  try {
    const response = await fetch(clear ? "/api/visits?" + new URLSearchParams({ url }) : "/api/visits", {
      method: clear ? "DELETE" : "POST",
      headers: clear ? tokenHeaders() : { "Content-Type": "application/json" },
      body: clear ? undefined : JSON.stringify({ url }), keepalive: true,
    });
    if (!response.ok) {
      if (response.status === 401 || response.status === 403) await load(true);
      throw new Error("visit update failed");
    }
    const data = await response.json();
    if (request === state.visitRequest) renderQuickAccess(data.quick_access);
    if (clear) toast(t("quickRemoved"));
  } catch { if (clear) toast(t("quickFailed")); }
  finally {
    state.visitsPending--;
    // The last request refreshes the ranking after concurrent writes settle.
    if (!state.visitsPending) load(false);
  }
}
function trackLink(link, getURL) {
  link.addEventListener("click", event => {
    if (event.button === 0 && !event.defaultPrevented) updateVisit(getURL());
  });
  link.addEventListener("auxclick", event => {
    if (event.button === 1 && !event.defaultPrevented) updateVisit(getURL());
  });
}
function siteQuery(site) { return new URLSearchParams({ group: site.group, url: site.url }).toString(); }
function makeCard(site, index, group) {
  const status = state.statuses.get(site.url);
  const meta = statusMeta(status, site.monitored);
  const address = parseHost(site.url);
  const identity = { group, url: site.url, name: site.name };
  const card = el("article", "card");
  card.dataset.url = site.url;
  card.style.setProperty("--i", String(index % 24));
  card.style.setProperty("--tint", tintFor(site.name));
  const link = el("a");
  const target = safeURL(site.url);
  if (target) {
    link.href = target;
    link.target = "_blank";
    link.rel = "noreferrer noopener";
    trackLink(link, () => site.url);
  } else { link.setAttribute("aria-disabled", "true"); }
  link.title = target ? status?.error || site.url : t("invalidURL");
  const top = el("div", "card-top");
  const statusNode = el("span", "state");
  statusNode.dataset.state = meta.state;
  statusNode.append(el("i"), el("span", "state-text", meta.text));
  top.append(el("span", "glyph", site.icon || site.name.slice(0, 1)), statusNode);
  const foot = el("div", "card-foot");
  const host = el("span", "host", address.label);
  if (address.port) host.append(el("span", "port", ":" + address.port));
  foot.append(host, el("span", "lat", status?.code ? String(status.code) : ""));
  link.append(top, el("h3", null, site.name), el("p", "desc", site.desc || ""), foot);
  card.append(link);
  if (canWrite()) {
    const actions = el("div", "card-actions");
    const edit = el("button", "card-btn", "✎");
    edit.type = "button";
    edit.title = t("edit");
    edit.setAttribute("aria-label", `${t("edit")}: ${site.name}`);
    edit.addEventListener("click", () => {
      const freshGroup = state.data.groups.find(candidate => candidate.name === group);
      const freshSite = freshGroup?.sites.find(candidate => candidate.url === site.url);
      if (freshSite) openEdit(freshSite, group);
    });
    const remove = el("button", "card-btn danger", "✕");
    remove.type = "button";
    remove.title = t("delete");
    remove.setAttribute("aria-label", `${t("delete")}: ${site.name}`);
    remove.addEventListener("click", () => removeSite(identity));
    actions.append(edit, remove);
    card.append(actions);
  }
  return card;
}
function renderChips() {
  const box = $("#chips");
  box.replaceChildren();
  const groups = [{ name: "__all", label: t("all"), count: state.data.stats.total }, ...state.data.groups.map(group => ({ name: group.name, label: group.name, count: group.sites.length }))];
  for (const group of groups) {
    const chip = el("button", "chip", group.label);
    chip.type = "button";
    chip.setAttribute("role", "tab");
    chip.dataset.group = group.name;
    chip.append(el("span", "n", String(group.count)));
    chip.setAttribute("aria-selected", String(state.group === group.name));
    chip.addEventListener("click", () => selectGroup(group.name));
    box.append(chip);
  }
}
function renderRail() {
  const rail = $("#rail");
  rail.replaceChildren(el("div", "rail-head", t("index")));
  state.data.groups.forEach((group, index) => {
    const button = el("button");
    button.type = "button";
    button.dataset.group = group.name;
    button.append(el("span", "num", String(index + 1).padStart(2, "0")), el("span", null, group.name), el("span", "count", String(group.sites.length)));
    button.setAttribute("aria-current", String(state.group === group.name));
    button.addEventListener("click", () => selectGroup(group.name));
    rail.append(button);
  });
}
function renderStream() {
  const stream = $("#stream");
  stream.replaceChildren();
  let index = 0;
  state.data.groups.forEach((group, groupIndex) => {
    const section = el("section", "group");
    section.dataset.group = group.name;
    section.id = "g-" + groupIndex;
    const heading = el("div", "group-head");
    heading.append(el("span", "tag", String(groupIndex + 1).padStart(2, "0")), el("h2", null, group.name));
    if (group.note) heading.append(el("span", "note", group.note));
    heading.append(el("span", "rule"), el("span", "count", t("entries", group.sites.length)));
    const grid = el("div", "grid");
    for (const site of group.sites) {
      const card = makeCard(site, index++, group.name);
      card.dataset.monitored = String(site.monitored !== false);
      card.dataset.search = [site.name, site.desc, site.url, (site.tags || []).join(" "), group.name].join(" ").toLowerCase();
      grid.append(card);
    }
    section.append(heading, grid);
    stream.append(section);
  });
  applyFilter();
}
function buildStatusMap(data) {
  const map = new Map();
  for (const group of data.groups) for (const site of group.sites) if (site.status) map.set(site.url, site.status);
  state.statuses = map;
  state.lastSeen = data.stats.last_seen ? new Date(data.stats.last_seen) : null;
}
function updateLive() {
  if (!state.data) return;
  const { total, up, down, unknown } = state.data.stats;
  let text = t("summary", total, up);
  if (down) text += " · " + t("down", down);
  if (unknown) text += " · " + t("unknown", unknown);
  $("#summary").textContent = text;
  $("#liveDot").dataset.state = down > 0 ? "down" : up > 0 ? "up" : "unknown";
  for (const card of $$(".card")) {
    const status = state.statuses.get(card.dataset.url);
    const meta = statusMeta(status, card.dataset.monitored !== "false");
    const node = $(".state", card);
    node.dataset.state = meta.state;
    $(".state-text", node).textContent = meta.text;
    $(".lat", card).textContent = status?.code ? String(status.code) : "";
    const link = $("a", card);
    if (link.hasAttribute("href")) link.title = status?.error || card.dataset.url;
  }
  updateLastSeen();
}
function updateLastSeen() {
  if (!state.lastSeen || Number.isNaN(state.lastSeen.getTime())) { $("#lastSeen").textContent = t("lastWait"); return; }
  const seconds = Math.max(0, Math.round((Date.now() - state.lastSeen.getTime()) / 1000));
  $("#lastSeen").textContent = seconds < 60 ? t("secondsAgo", seconds) : t("minutesAgo", Math.round(seconds / 60));
}
function applyFilter() {
  const query = state.query.trim().toLowerCase();
  let visible = 0;
  for (const group of $$(".group")) {
    let shown = 0;
    for (const card of $$(".card", group)) {
      const matches = (state.group === "__all" || state.group === group.dataset.group) && (!query || card.dataset.search.includes(query));
      card.hidden = !matches;
      if (matches) shown++;
    }
    group.hidden = shown === 0;
    visible += shown;
  }
  $("#empty").hidden = visible > 0;
  $("#empty").textContent = state.data?.stats.total === 0 ? t(canWrite() ? "noEntries" : "emptyReadOnly") : t("noMatch");
}
function selectGroup(name) {
  state.group = name;
  for (const chip of $$(".chip")) chip.setAttribute("aria-selected", String(chip.dataset.group === name));
  for (const button of $$(".rail button")) button.setAttribute("aria-current", String(button.dataset.group === name));
  applyFilter();
  if (name === "__all") window.scrollTo({ top: 0, behavior: "smooth" });
  else $$(".group").find(group => group.dataset.group === name)?.scrollIntoView({ behavior: "smooth", block: "start" });
}
function updateAccessControls() {
  $("#accessBtn").hidden = !state.data?.auth_required;
  $("#accessBtn").textContent = t(canWrite() ? "accessTitle" : "unlock");
  $("#addBtn").hidden = !canWrite();
  $("#recheck").hidden = !canWrite();
  $("#recheck").disabled = state.checking;
  if (!canWrite() && $("#siteDialog").open) $("#siteDialog").close();
}
function render(data) {
  state.data = data;
  state.hash = data.hash;
  if (state.group !== "__all" && !data.groups.some(group => group.name === state.group)) state.group = "__all";
  buildStatusMap(data);
  document.title = data.title && data.title !== "LanHub" ? `${data.title} · LanHub` : "LanHub";
  $("#title").textContent = data.title || "LanHub";
  $("#subtitle").textContent = data.subtitle || t("subtitle");
  updateAccessControls();
  renderChips();
  renderRail();
  renderStream();
  updateLive();
  $("#footMeta").textContent = t("footer", data.groups.length, Math.round(data.interval_seconds));
}
async function load(force = false) {
  const request = ++state.loadRequest;
  const visitRequest = state.visitRequest;
  const visitsPending = state.visitsPending;
  try {
    const response = await fetch("/api/data", { cache: "no-store", headers: tokenHeaders() });
    if (!response.ok) throw new Error("data request failed");
    const data = await response.json();
    if (request !== state.loadRequest) return;
    const accessChanged = !state.data || !!data.auth_required !== !!state.data.auth_required || (data.can_write ?? !data.auth_required) !== canWrite();
    if (force || data.hash !== state.hash || accessChanged) render(data);
    else { state.data = data; buildStatusMap(data); updateLive(); updateAccessControls(); }
    if (!visitsPending && !state.visitsPending && visitRequest === state.visitRequest) renderQuickAccess(data.quick_access, accessChanged);
    if (accessChanged && $("#accessDialog").open) updateAccessDialog();
  } catch {
    if (request === state.loadRequest) { $("#summary").textContent = t("connectionError"); $("#liveDot").dataset.state = "down"; }
  }
}
let toastTimer = 0;
function toast(text) {
  const node = $("#toast");
  node.textContent = text;
  node.hidden = false;
  requestAnimationFrame(() => node.classList.add("show"));
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => { node.classList.remove("show"); setTimeout(() => { if (!node.classList.contains("show")) node.hidden = true; }, 220); }, 2400);
}

const search = $("#q");
search.addEventListener("input", () => { state.query = search.value; applyFilter(); });
search.addEventListener("keydown", event => {
  if (event.key === "Escape") { search.value = ""; state.query = ""; applyFilter(); search.blur(); }
  if (event.key === "Enter") {
    const first = $$(".card a[href]").find(link => link.offsetParent !== null);
    if (first) first.click();
  }
});
document.addEventListener("keydown", event => {
  if (event.altKey || event.ctrlKey || event.metaKey || event.target.closest("input, textarea, select, [contenteditable='true']") || $$("dialog[open]").length) return;
  if (event.key === "/") { event.preventDefault(); search.focus(); search.select(); return; }
  if (event.key === "Escape" && state.group !== "__all") { selectGroup("__all"); return; }
  if (event.key === "r" && canWrite()) { event.preventDefault(); recheck(); return; }
  if (event.key === "ArrowDown" || event.key === "ArrowUp") {
    const links = $$(".card a[href]").filter(link => link.offsetParent !== null);
    if (!links.length) return;
    event.preventDefault();
    const index = links.indexOf(document.activeElement);
    const next = index === -1 ? 0 : Math.max(0, Math.min(links.length - 1, index + (event.key === "ArrowDown" ? 1 : -1)));
    links[next].focus();
    links[next].scrollIntoView({ block: "nearest" });
  }
});
async function recheck() {
  if (!canWrite() || state.checking) return;
  state.checking = true;
  updateAccessControls();
  try {
    const response = await fetch("/api/check", { method: "POST", headers: tokenHeaders() });
    if (!response.ok) {
      if (response.status === 401 || response.status === 403) await load(true);
      throw new Error("check failed");
    }
    toast(t("checkStarted"));
    setTimeout(() => load(false), 1200);
  } catch { toast(t("checkFailed")); }
  finally { state.checking = false; updateAccessControls(); }
}
$("#recheck").addEventListener("click", recheck);

const dialog = $("#siteDialog");
const form = $("#siteForm");
const deleteBtn = $("#deleteBtn");
let editingSite = null;
const field = name => form.elements.namedItem(name);
function fillGroups(selected) {
  $("#groupOptions").replaceChildren();
  for (const group of state.data.groups) {
    const option = el("option");
    option.value = group.name;
    $("#groupOptions").append(option);
  }
  field("group").value = selected || "";
}
function openAdd() {
  if (!canWrite()) return;
  editingSite = null;
  form.reset();
  $("#dialogTitle").textContent = t("addTitle");
  deleteBtn.hidden = true;
  fillGroups(state.group === "__all" ? state.data.groups[0]?.name : state.group);
  dialog.showModal();
}
function openEdit(site, group) {
  if (!canWrite()) return;
  editingSite = { group, url: site.url, name: site.name };
  form.reset();
  $("#dialogTitle").textContent = t("editTitle");
  deleteBtn.hidden = false;
  for (const name of ["name", "url", "desc", "icon"]) field(name).value = site[name] || "";
  field("tags").value = (site.tags || []).join(", ");
  field("monitor").checked = site.monitored !== false;
  fillGroups(group);
  dialog.showModal();
}
async function removeSite(site) {
  if (!canWrite() || !confirm(t("deleteConfirm", site.name))) return;
  try {
    const response = await fetch("/api/sites?" + siteQuery(site), { method: "DELETE", headers: tokenHeaders() });
    if (!response.ok) {
      if (response.status === 401 || response.status === 403) await load(true);
      throw new Error("delete failed");
    }
    toast(t("deleted"));
    dialog.close();
    await load(true);
  } catch { toast(t("deleteFailed")); }
}
$("#addBtn").addEventListener("click", openAdd);
$("#cancelBtn").addEventListener("click", () => dialog.close());
deleteBtn.addEventListener("click", () => { if (editingSite) removeSite(editingSite); });
form.addEventListener("submit", async event => {
  event.preventDefault();
  if (!canWrite()) { dialog.close(); toast(t("authNeeded")); return; }
  const data = new FormData(form);
  const payload = Object.fromEntries(["group", "name", "url", "desc", "icon", "tags"].map(name => [name, String(data.get(name) || "").trim()]));
  payload.monitor = data.get("monitor") === "on";
  const editing = editingSite;
  const submit = $("button[type='submit']", form);
  submit.disabled = true;
  try {
    const response = await fetch(editing ? "/api/sites?" + siteQuery(editing) : "/api/sites", {
      method: editing ? "PUT" : "POST", headers: mutationHeaders(), body: JSON.stringify(payload),
    });
    if (!response.ok) {
      if (response.status === 401 || response.status === 403) { await load(true); toast(t("authNeeded")); }
      else toast((await response.text()).trim().slice(0, 240) || t("saveFailed"));
      return;
    }
    toast(t(editing ? "updated" : "added"));
    dialog.close();
    await load(true);
  } catch { toast(t("saveFailed")); }
  finally { submit.disabled = false; }
});

function updateAccessDialog() {
  $("#accessNote").textContent = t(canWrite() ? "accessUnlocked" : "accessLocked");
  $("#lockBtn").hidden = !state.token;
  $("#accessSubmit").textContent = t(canWrite() ? "verify" : "unlock");
}
$("#accessBtn").addEventListener("click", () => {
  $("#tokenInput").value = "";
  $("#accessError").hidden = true;
  updateAccessDialog();
  $("#accessDialog").showModal();
});
$("#accessCancel").addEventListener("click", () => $("#accessDialog").close());
$("#accessDialog").addEventListener("close", () => { $("#tokenInput").value = ""; });
$("#lockBtn").addEventListener("click", async () => {
  state.token = "";
  storeValue("sessionStorage", "lanhub.token", "");
  $("#accessDialog").close();
  await load(true);
  toast(t("locked"));
});
$("#accessForm").addEventListener("submit", async event => {
  event.preventDefault();
  const token = $("#tokenInput").value.trim();
  const error = $("#accessError");
  error.hidden = true;
  if (!token) { error.textContent = t("accessInvalid"); error.hidden = false; $("#tokenInput").focus(); return; }
  const button = $("#accessSubmit");
  button.disabled = true;
  button.textContent = t("verifying");
  try {
    const response = await fetch("/api/data", { cache: "no-store", headers: tokenHeaders(token) });
    if (!response.ok) throw new Error("access request failed");
    const data = await response.json();
    if (!data.can_write) { error.textContent = t("accessInvalid"); error.hidden = false; return; }
    state.token = token;
    storeValue("sessionStorage", "lanhub.token", token);
    ++state.loadRequest;
    render(data);
    renderQuickAccess(data.quick_access, true);
    $("#accessDialog").close();
    toast(t("unlocked"));
  } catch { error.textContent = t("accessFailed"); error.hidden = false; }
  finally { button.disabled = false; updateAccessDialog(); }
});
$("#languageBtn").addEventListener("click", () => {
  state.language = state.language === "zh-CN" ? "en" : "zh-CN";
  storeValue("localStorage", "lanhub.language", state.language);
  applyLanguage();
});

applyLanguage();
load(true);
setInterval(() => load(false), 10000);
setInterval(updateLastSeen, 5000);
