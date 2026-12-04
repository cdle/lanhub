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
  pendingSiteAction: null, accessRequest: 0, widgets: {}, widgetRequest: 0,
  sortDrag: null, sortSaving: false, sortQueued: false, sortIgnoreUntil: 0,
  token: stored("sessionStorage", "lanhub.token"),
  language: ["zh-CN", "en"].includes(savedLanguage) ? savedLanguage : navigator.language.toLowerCase().startsWith("zh") ? "zh-CN" : "en",
};

const messages = {
  "zh-CN": {
    widgetTemplate: "样式模板", widgetAurora: "青绿晨光", widgetMidnight: "午夜蓝", widgetEditorial: "暖纸简报", widgetApplyTemplate: "应用样式模板", widgetTemplateHelp: "替换下方 HTML、CSS 和界面脚本；保留采集脚本、私有请求头及其他设置。可继续修改，保存后生效。", widgetTemplateConfirm: "替换当前 HTML、CSS 和界面脚本？尚未保存的界面修改将被替换。",
    sortHelp: "直接拖动分类或卡片可排序，触摸屏长按后拖动；也可按 Alt + 方向键移动", sortLabel: name => `调整「${name}」的顺序`, sortSaved: "顺序已保存", sortFailed: "排序保存失败，请重试", sortConflict: "内容已更新，已载入最新顺序，请重新拖拽。",
    widgetCustom: "自定义界面", widgetCustomHTML: "HTML 结构", widgetCustomCSS: "CSS 样式", widgetCustomJS: "前端渲染脚本（JavaScript）", widgetCustomHelp: "在浏览器中用 HTML、CSS 和前端脚本渲染卡片。data 是后端 emit(data) 经 Go 推送的结果；脚本使用 root、data、site、variables，不读取后端采集脚本或私有请求头。卡片保持原尺寸，编辑和删除按钮固定保留。点击卡片空白处或链接可打开网站。每项最多 32 KiB。",
    widgetVariableHelp: "系统变量：lan_id、lan_name、lan_url、lan_desc、lan_icon、lan_group、lan_delay（毫秒，未知为 null）、lan_status、lan_status_code、lan_checked_at。脚本可直接读取或使用 variables；HTML 文字和属性可写 ${lan_name}、${lan_url} 等占位符。",
    groupsLabel: "分类（可多选）", newGroup: "新建分类", groupsHelp: "至少选择一个分类；网站资料和信息卡片在所有分类中同步。", groupsRequired: "请至少选择一个分类或输入新分类名称。",
    widgetTitle: "信息卡片", widgetIntro: "有前端 WebSocket 连接时，Go 按间隔执行后端采集脚本并推送数据，前端脚本负责渲染。默认 30 秒，最低 1 秒。", widgetEnabled: "启用信息卡片", widgetLayout: "展示方式", widgetMetrics: "指标", widgetList: "列表", widgetProgress: "进度", widgetSummary: "文字摘要", widgetTheme: "配色", widgetPaper: "纸色", widgetOcean: "海蓝", widgetNight: "夜色", widgetVisibility: "可见范围", widgetPrivate: "解锁后可见", widgetPublic: "所有访客可见", widgetInterval: "刷新间隔（秒）", widgetHeaders: "私有请求头", widgetHeaderHelp: "填写 JSON 对象，例如 {\"Authorization\": \"Bearer …\"}。请求头仅用于本站的数据采集，保存在服务端管理配置中。", widgetScript: "后端采集脚本（JavaScript）", widgetScriptHelp: "仅在 Go 后端执行取数和处理逻辑。使用 site 读取入口信息，http.getJSON(\"/api/path\") 读取本站 JSON；最后调用 emit(data)，把包含 title、text、metrics、items 或 progress 的对象交给 Go 推送。采集限时 3 秒。前端渲染请填写下方独立脚本。", widgetPreview: "试运行结果", widgetRawData: "返回数据", widgetTest: "试运行", widgetTesting: "正在试运行…", widgetLoading: "正在获取摘要…", widgetLocked: "解锁后查看摘要", widgetRefresh: "刷新摘要", widgetRefreshStarted: "已开始刷新摘要", widgetStale: "当前显示上次成功获取的数据", widgetError: "摘要暂不可用", widgetSaved: "信息卡片已保存", widgetInvalidHeaders: "请求头必须是由名称和字符串值组成的 JSON 对象。", widgetNoData: "还没有摘要数据", widgetUpdated: time => `更新于 ${time}`, widgetLoadFailed: "无法读取信息卡片设置", widgetSaveFirst: "先保存入口，再配置卡片",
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
    tagsPlaceholder: "逗号分隔（可选）", groupPlaceholder: "输入新分类名称（可选）", monitor: "开启在线探测",
    deleteConfirm: name => `删除「${name}」？`, deleted: "已删除", deleteFailed: "删除失败，请重试", added: "已添加", updated: "已更新", saveFailed: "保存失败，请重试",
    checkStarted: "已触发巡检", checkFailed: "巡检请求失败", accessTitle: "管理权限", unlock: "解锁", lock: "退出管理", accessToken: "管理令牌",
    tokenPlaceholder: "输入管理令牌", tokenHelp: "令牌仅保存在当前浏览器会话中。", accessLocked: "输入令牌后，可编辑入口、清零访问记录和发起巡检。",
    unlockToEdit: "验证管理令牌后继续编辑此入口。", unlockToDelete: "验证管理令牌后继续删除此入口。", actionUnavailable: "这个入口已不存在，请刷新页面。",
    accessUnlocked: "当前会话已获得管理权限。", accessInvalid: "令牌无效，请重试。", accessFailed: "无法验证令牌，请检查连接。",
    unlocked: "已解锁管理权限", locked: "已退出管理", authNeeded: "请先解锁管理权限", verify: "验证令牌", verifying: "正在验证…", languageLabel: "Switch language to English",
  },
  en: {
    widgetTemplate: "Style template", widgetAurora: "Aurora", widgetMidnight: "Midnight", widgetEditorial: "Warm paper", widgetApplyTemplate: "Apply style template", widgetTemplateHelp: "Replace the HTML, CSS and renderer below; keep the collector, private headers and other settings. Continue editing, then save to apply.", widgetTemplateConfirm: "Replace the current HTML, CSS and renderer? Unsaved interface changes will be replaced.",
    sortHelp: "Drag a category or card to reorder; on touch screens, hold first. Or press Alt + arrow keys", sortLabel: name => `Reorder ${name}`, sortSaved: "Order saved", sortFailed: "Could not save the order. Please retry.", sortConflict: "The directory changed. The latest order is loaded; please drag again.",
    widgetCustom: "Custom interface", widgetCustomHTML: "HTML markup", widgetCustomCSS: "CSS styles", widgetCustomJS: "Frontend renderer script (JavaScript)", widgetCustomHelp: "Render the card in the browser with HTML, CSS and a frontend script. data is the backend emit(data) result delivered by Go. Scripts receive root, data, site and variables; collector scripts and private headers stay on the server. Cards keep their size and edit/delete controls. Click a link or empty card space to open the website. Each field is limited to 32 KiB.",
    widgetVariableHelp: "System variables: lan_id, lan_name, lan_url, lan_desc, lan_icon, lan_group, lan_delay (milliseconds, null when unknown), lan_status, lan_status_code and lan_checked_at. Read them directly in scripts or through variables. HTML text and attributes accept placeholders such as ${lan_name} and ${lan_url}.",
    groupsLabel: "Categories (select multiple)", newGroup: "New category", groupsHelp: "Choose at least one category. Website details and its information card stay in sync across categories.", groupsRequired: "Choose at least one category or enter a new category name.",
    widgetTitle: "Information card", widgetIntro: "While a frontend WebSocket is connected, Go runs backend collectors at the configured interval and pushes data to frontend renderers. Default: 30 seconds; minimum: 1 second.", widgetEnabled: "Enable information card", widgetLayout: "Layout", widgetMetrics: "Metrics", widgetList: "List", widgetProgress: "Progress", widgetSummary: "Text summary", widgetTheme: "Colors", widgetPaper: "Paper", widgetOcean: "Ocean", widgetNight: "Night", widgetVisibility: "Visibility", widgetPrivate: "Visible after unlocking", widgetPublic: "Visible to all visitors", widgetInterval: "Refresh interval (seconds)", widgetHeaders: "Private request headers", widgetHeaderHelp: 'Enter a JSON object, e.g. {"Authorization": "Bearer …"}. Headers apply only to this site’s data requests and stay in the server’s private settings.', widgetScript: "Backend collector script (JavaScript)", widgetScriptHelp: 'Runs only in the Go backend to fetch and process data. Use site for entry details and http.getJSON("/api/path") for this site’s JSON. Finish with emit(data), passing an object with title, text, metrics, items or progress to Go for delivery. Collection has a 3-second limit; rendering belongs in the separate frontend script below.', widgetPreview: "Test result", widgetRawData: "Returned data", widgetTest: "Test run", widgetTesting: "Testing…", widgetLoading: "Loading summary…", widgetLocked: "Unlock to view summary", widgetRefresh: "Refresh summary", widgetRefreshStarted: "Summary refresh started", widgetStale: "Showing the last successful result", widgetError: "Summary temporarily unavailable", widgetSaved: "Information card saved", widgetInvalidHeaders: "Headers must be a JSON object with names and string values.", widgetNoData: "No summary data yet", widgetUpdated: time => `Updated ${time}`, widgetLoadFailed: "Could not load card settings", widgetSaveFirst: "Save the entry before configuring its card",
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
    tagsPlaceholder: "Comma separated (optional)", groupPlaceholder: "New category name (optional)", monitor: "Monitor availability",
    deleteConfirm: name => `Delete “${name}”?`, deleted: "Entry deleted", deleteFailed: "Could not delete the entry. Please retry.", added: "Entry added", updated: "Entry updated", saveFailed: "Could not save the entry. Please retry.",
    checkStarted: "Availability check started", checkFailed: "Could not start the check", accessTitle: "Manage access", unlock: "Unlock editing", lock: "Lock editing", accessToken: "Admin token",
    tokenPlaceholder: "Enter your admin token", tokenHelp: "The token is stored only for this browser session.", accessLocked: "Enter a token to edit entries, reset visit counts, and start availability checks.",
    unlockToEdit: "Verify your admin token to continue editing this entry.", unlockToDelete: "Verify your admin token to continue deleting this entry.", actionUnavailable: "This entry no longer exists. Refresh the page.",
    accessUnlocked: "Editing is unlocked for this browser session.", accessInvalid: "Invalid token. Please retry.", accessFailed: "Could not verify the token. Check your connection.",
    unlocked: "Editing unlocked", locked: "Editing locked", authNeeded: "Unlock editing to continue", verify: "Verify token", verifying: "Verifying…", languageLabel: "切换为中文",
  },
};
const t = (key, ...args) => {
  const value = messages[state.language][key];
  return typeof value === "function" ? value(...args) : value || key;
};
const canWrite = () => !!state.data && !!state.data.can_write;
const tokenHeaders = (token = state.token) => token ? { "X-LanHub-Token": token } : {};
const mutationHeaders = () => ({ ...tokenHeaders(), "Content-Type": "application/json" });
const SAFE_PROTOCOLS = new Set(["http:", "https:", "smb:", "ssh:", "rtsp:", "rdp:", "vnc:", "ftp:", "sftp:"]);
// iPadOS can report a hovering primary pointer while touch hardware is still available.
document.documentElement.classList.toggle("has-touch", navigator.maxTouchPoints > 0);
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
const ACTION_PATHS = {
  edit: "M16 4a2.8 2.8 0 0 1 4 4L8 20l-5 1 1-5ZM14 6l4 4",
  delete: "M3 6h18M9 6V4a1 1 0 0 1 1-1h4a1 1 0 0 1 1 1v2M5 6l1 14a1 1 0 0 0 1 1h10a1 1 0 0 0 1-1l1-14M10 10v7M14 10v7",
};
function actionIcon(action) {
  const icon = document.createElementNS("http://www.w3.org/2000/svg", "svg");
  icon.setAttribute("class", "action-icon");
  icon.setAttribute("viewBox", "0 0 24 24");
  icon.setAttribute("aria-hidden", "true");
  icon.setAttribute("focusable", "false");
  const path = document.createElementNS("http://www.w3.org/2000/svg", "path");
  path.setAttribute("d", ACTION_PATHS[action]);
  icon.append(path);
  return icon;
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
  $("#deleteBtn").title = t("delete");
  $("#deleteBtn").setAttribute("aria-label", t("delete"));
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
  const card = el("article", "card");
  card.dataset.url = site.url;
  card.dataset.siteId = site.id || "";
  card.dataset.state = meta.state;
  card._widgetSite = { ...site, group };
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
  link.classList.add("site-link");
  card.append(link);
  if (site.id) renderWidget(card, state.widgets[site.id]);
  if (canWrite() || state.data?.auth_required) {
    const actions = el("div", "card-actions");
    const edit = el("button", "card-btn");
    edit.type = "button";
    edit.append(actionIcon("edit"));
    edit.title = t("edit");
    edit.setAttribute("aria-label", `${t("edit")}: ${site.name}`);
    edit.addEventListener("click", () => requestSiteAction("edit", group, site.url));
    const remove = el("button", "card-btn danger");
    remove.type = "button";
    remove.append(actionIcon("delete"));
    remove.title = t("delete");
    remove.setAttribute("aria-label", `${t("delete")}: ${site.name}`);
    remove.addEventListener("click", () => requestSiteAction("delete", group, site.url));
    actions.append(edit, remove);
    card.append(actions);
  }
  if (canWrite() && site.id) makeSortable(card, "sites", site.id, group, site.name);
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
    if (canWrite() && group.name !== "__all") makeSortable(chip, "groups", group.name);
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
    if (canWrite()) makeSortable(button, "groups", group.name);
    rail.append(button);
  });
}
function renderStream() {
  const stream = $("#stream");
  disposeWidgetFrames(stream);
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

function makeSortable(node, kind, key, group = "", label = key) {
  node.classList.add("sortable");
  node.dataset.sortKind = kind;
  node.dataset.sortKey = key;
  node.dataset.sortGroup = group;
  node.draggable = true;
  node.title = t("sortHelp");
  node.setAttribute("aria-description", t("sortHelp"));
  node.setAttribute("aria-keyshortcuts", "Alt+ArrowLeft Alt+ArrowRight Alt+ArrowUp Alt+ArrowDown");
  if (kind === "sites") {
    node.tabIndex = 0;
    node.setAttribute("aria-label", t("sortLabel", label));
    const link = $(".site-link", node);
    if (link) link.draggable = false;
  }
  node.addEventListener("touchstart", event => beginTouchSort(event, node), { passive: true });
  node.addEventListener("pointerdown", event => { if (event.pointerType === "pen") beginPointerSort(event, node, node); }, { passive: false });
  node.addEventListener("contextmenu", event => { if (sortPointer?.node === node) event.preventDefault(); });
}

let sortPointer = null, sortScrollFrame = 0;
function sortScope(node) { return node.closest(".grid, #chips, #rail"); }
function beginSort(source) {
  if (!canWrite() || state.sortSaving || state.sortDrag || document.querySelector("dialog[open]")) return null;
  ++state.loadRequest;
  const drag = {
    kind: source.dataset.sortKind, key: source.dataset.sortKey, group: source.dataset.sortGroup,
    hash: state.hash, source, scope: sortScope(source), target: null, before: true,
    order: source.dataset.sortKind === "groups" ? state.data.groups.map(group => group.name) : state.data.groups.find(group => group.name === source.dataset.sortGroup)?.sites.map(site => site.id) || [],
  };
  source.classList.add("sort-source");
  document.body.classList.add("sorting");
  state.sortDrag = drag;
  return drag;
}
function clearSortTarget() {
  if (state.sortDrag?.target) delete state.sortDrag.target.dataset.sortDrop;
  if (state.sortDrag) state.sortDrag.target = null;
}
function updateSortTarget(target, x, y) {
  const drag = state.sortDrag;
  if (!drag) return;
  clearSortTarget();
  if (!target || target.hidden || target.dataset.sortKind !== drag.kind || target.dataset.sortGroup !== drag.group || target.dataset.sortKey === drag.key) return;
  const rect = target.getBoundingClientRect();
  const scope = sortScope(target);
  const horizontal = scope.id === "chips" || (drag.kind === "sites" && getComputedStyle(scope).gridTemplateColumns.split(" ").length > 1);
  drag.target = target;
  drag.before = horizontal ? x < rect.left + rect.width / 2 : y < rect.top + rect.height / 2;
  target.dataset.sortDrop = `${horizontal ? "x" : "y"}-${drag.before ? "before" : "after"}`;
}
function finishSort(reload = true) {
  const drag = state.sortDrag;
  clearSortTarget();
  drag?.source.classList.remove("sort-source");
  state.sortDrag = null;
  document.body.classList.remove("sorting");
  cancelAnimationFrame(sortScrollFrame);
  sortScrollFrame = 0;
  if (sortPointer) {
    const { handle, id, nativeDrags, timer, input } = sortPointer;
    sortPointer = null;
    clearTimeout(timer);
    handle.classList.remove("sort-pressed");
    for (const [element, draggable] of nativeDrags) element.draggable = draggable;
    if (!input && handle.hasPointerCapture(id)) handle.releasePointerCapture(id);
  }
  if (reload && state.sortQueued && !state.sortSaving) { state.sortQueued = false; void load(); }
  if (reload && !state.sortSaving) updateWidgets();
}
function orderFor(drag) {
  return [...drag.order];
}
async function saveSort(drag, targetKey, before) {
  if (state.sortSaving || !canWrite()) return;
  const order = orderFor(drag);
  const from = order.indexOf(drag.key);
  if (from < 0 || !order.includes(targetKey)) return;
  order.splice(from, 1);
  const to = order.indexOf(targetKey) + (before ? 0 : 1);
  order.splice(to, 0, drag.key);
  if (order.every((key, index) => key === orderFor(drag)[index])) {
    if (state.sortQueued) { state.sortQueued = false; void load(); }
    updateWidgets();
    return;
  }
  state.sortSaving = true;
  ++state.loadRequest;
  document.body.classList.add("sort-saving");
  for (const node of [$("#chips"), $("#rail"), $("#stream")]) node.setAttribute("aria-busy", "true");
  let notice = "sortSaved";
  try {
    const body = drag.kind === "groups" ? { hash: drag.hash, groups: order } : { hash: drag.hash, group: drag.group, sites: order };
    const response = await fetch("/api/order", { method: "PUT", headers: mutationHeaders(), body: JSON.stringify(body) });
    if (!response.ok) notice = response.status === 409 ? "sortConflict" : [401, 403].includes(response.status) ? "authNeeded" : "sortFailed";
  } catch { notice = "sortFailed"; }
  finally {
    state.sortSaving = false;
    state.sortQueued = false;
    document.body.classList.remove("sort-saving");
    for (const node of [$("#chips"), $("#rail"), $("#stream")]) node.removeAttribute("aria-busy");
  }
  await load(true);
  const focusScope = drag.kind === "groups" ? document.getElementById(drag.scope.id) : document;
  const focus = $$('[data-sort-kind]', focusScope).find(node => node.dataset.sortKind === drag.kind && node.dataset.sortKey === drag.key && node.dataset.sortGroup === drag.group);
  focus?.focus({ preventScroll: true });
  toast(t(notice));
}
function commitSort() {
  const drag = state.sortDrag;
  if (!drag) return;
  const targetKey = drag.target?.dataset.sortKey, before = drag.before;
  state.sortIgnoreUntil = performance.now() + 350;
  finishSort(!targetKey);
  if (targetKey) void saveSort(drag, targetKey, before);
}
for (const container of [$("#chips"), $("#rail"), $("#stream")]) {
  container.addEventListener("dragstart", event => {
    if (sortPointer) { event.preventDefault(); return; }
    const source = event.target.closest('[data-sort-kind]');
    if (!source || event.target.closest(".card-actions") || !beginSort(source)) { event.preventDefault(); return; }
    event.dataTransfer.effectAllowed = "move";
    event.dataTransfer.setData("text/plain", source.dataset.sortKey);
  });
  container.addEventListener("dragover", event => {
    if (!state.sortDrag) return;
    updateSortTarget(event.target.closest('[data-sort-kind]'), event.clientX, event.clientY);
    if (state.sortDrag.target) { event.preventDefault(); event.dataTransfer.dropEffect = "move"; }
  });
  container.addEventListener("drop", event => {
    if (!state.sortDrag) return;
    event.preventDefault();
    updateSortTarget(event.target.closest('[data-sort-kind]'), event.clientX, event.clientY);
    commitSort();
  });
  container.addEventListener("dragend", () => finishSort());
  container.addEventListener("keydown", event => {
    if (!event.altKey || !["ArrowLeft", "ArrowRight", "ArrowUp", "ArrowDown"].includes(event.key)) return;
    const source = event.target.closest('[data-sort-kind]');
    if (!source || event.target.closest(".card-actions, input, textarea, select, [contenteditable='true']")) return;
    event.preventDefault();
    const drag = beginSort(source);
    if (!drag) return;
    const order = orderFor(drag), index = order.indexOf(drag.key);
    const before = ["ArrowLeft", "ArrowUp"].includes(event.key);
    const target = order[index + (before ? -1 : 1)];
    finishSort(!target);
    if (target) void saveSort(drag, target, before);
  });
}
function beginTouchSort(event, node) {
  if (event.touches.length !== 1 || state.sortSaving || state.sortDrag || sortPointer || !canWrite() || document.querySelector("dialog[open]") || event.target.closest(".card-actions, button:not(.chip), input, textarea, select, [contenteditable='true']")) return;
  const touch = event.touches[0];
  const nativeDrags = [[node, node.draggable]];
  node.draggable = false;
  const pointer = { input: "touch", id: touch.identifier, node, handle: node, nativeDrags, x: touch.clientX, y: touch.clientY, startX: touch.clientX, startY: touch.clientY };
  sortPointer = pointer;
  ++state.loadRequest;
  pointer.timer = setTimeout(() => {
    if (sortPointer !== pointer) return;
    if (!beginSort(node)) { finishSort(); return; }
    node.classList.add("sort-pressed");
    sortScrollFrame = requestAnimationFrame(scrollPointerSort);
  }, 350);
}
function beginPointerSort(event, node, handle) {
  if (event.pointerType === "mouse" || !event.isPrimary || state.sortSaving || state.sortDrag || sortPointer || !canWrite() || document.querySelector("dialog[open]")) return;
  // Keep Safari's long-press HTML drag from canceling our touch pointer sequence.
  event.preventDefault();
  const nativeDrags = [...new Set([node, handle])].map(element => [element, element.draggable]);
  for (const [element] of nativeDrags) element.draggable = false;
  sortPointer = { id: event.pointerId, node, handle, nativeDrags, x: event.clientX, y: event.clientY, startX: event.clientX, startY: event.clientY };
  handle.classList.add("sort-pressed");
  ++state.loadRequest;
  try { handle.setPointerCapture(event.pointerId); }
  catch { finishSort(); }
}
function frameSortGesture(frame, message) {
  if (!message || !["start", "move", "end", "cancel"].includes(message.phase) || !Number.isFinite(message.x) || !Number.isFinite(message.y)) return;
  const rect = frame.getBoundingClientRect();
  const x = rect.left + message.x, y = rect.top + message.y;
  if (message.phase === "start") {
    const node = frame.closest(".card.sortable");
    if (!node || !canWrite() || sortPointer || state.sortDrag || state.sortSaving || document.querySelector("dialog[open]") || !navigator.userActivation?.isActive) return;
    const pointer = { input: "frame", id: message.id, frame, node, handle: node, nativeDrags: [], x, y, startX: x, startY: y, mouse: message.pointerType === "mouse" };
    sortPointer = pointer;
    ++state.loadRequest;
    if (!pointer.mouse) pointer.timer = setTimeout(() => {
      if (sortPointer !== pointer) return;
      if (!beginSort(node)) { finishSort(); return; }
      node.classList.add("sort-pressed");
      sortScrollFrame = requestAnimationFrame(scrollPointerSort);
    }, 350);
    return;
  }
  const pointer = sortPointer;
  if (pointer?.input !== "frame" || pointer.frame !== frame || pointer.id !== message.id) return;
  pointer.x = x; pointer.y = y;
  if (message.phase === "cancel") { finishSort(); return; }
  if (message.phase === "end") {
    if (state.sortDrag) { pointerSortTarget(); commitSort(); } else finishSort();
    return;
  }
  if (!state.sortDrag && Math.hypot(x - pointer.startX, y - pointer.startY) >= 8) {
    if (!pointer.mouse || !beginSort(pointer.node)) { finishSort(); return; }
    pointer.node.classList.add("sort-pressed");
    sortScrollFrame = requestAnimationFrame(scrollPointerSort);
  }
  if (state.sortDrag) pointerSortTarget();
}
function pointerSortTarget() {
  if (!sortPointer || !state.sortDrag) return;
  updateSortTarget(document.elementFromPoint(sortPointer.x, sortPointer.y)?.closest('[data-sort-kind]'), sortPointer.x, sortPointer.y);
}
function scrollPointerSort() {
  if (!sortPointer || !state.sortDrag) return;
  const edge = 64;
  const step = sortPointer.y < edge ? -12 : sortPointer.y > innerHeight - edge ? 12 : 0;
  if (step) { window.scrollBy(0, step); pointerSortTarget(); }
  sortScrollFrame = requestAnimationFrame(scrollPointerSort);
}
document.addEventListener("pointermove", event => {
  // Pointer capture inside an iframe stops at its viewport boundary.
  if (sortPointer?.input === "frame" && sortPointer.mouse && event.pointerType === "mouse") {
    const rect = sortPointer.frame.getBoundingClientRect();
    frameSortGesture(sortPointer.frame, { phase: "move", id: sortPointer.id, x: event.clientX - rect.left, y: event.clientY - rect.top });
    if (state.sortDrag) event.preventDefault();
    return;
  }
  if (!sortPointer || sortPointer.input || sortPointer.id !== event.pointerId) return;
  sortPointer.x = event.clientX; sortPointer.y = event.clientY;
  if (!state.sortDrag && Math.hypot(event.clientX - sortPointer.startX, event.clientY - sortPointer.startY) >= 8) {
    if (!beginSort(sortPointer.node)) { finishSort(); return; }
    sortScrollFrame = requestAnimationFrame(scrollPointerSort);
  }
  if (state.sortDrag) { event.preventDefault(); pointerSortTarget(); }
}, { passive: false });
document.addEventListener("pointerup", event => {
  if (sortPointer?.input === "frame" && sortPointer.mouse && event.pointerType === "mouse") {
    const rect = sortPointer.frame.getBoundingClientRect();
    frameSortGesture(sortPointer.frame, { phase: "end", id: sortPointer.id, x: event.clientX - rect.left, y: event.clientY - rect.top });
    return;
  }
  if (!sortPointer || sortPointer.input || sortPointer.id !== event.pointerId) return;
  if (state.sortDrag) { event.preventDefault(); pointerSortTarget(); commitSort(); }
  else finishSort();
});
document.addEventListener("pointercancel", event => { if (!sortPointer?.input && sortPointer?.id === event.pointerId) finishSort(); });
document.addEventListener("lostpointercapture", event => { if (!sortPointer?.input && sortPointer?.id === event.pointerId) finishSort(); });
document.addEventListener("touchmove", event => {
  if (sortPointer?.input !== "touch") return;
  const touch = Array.from(event.touches).find(touch => touch.identifier === sortPointer.id);
  if (!touch || event.touches.length !== 1) { finishSort(); return; }
  sortPointer.x = touch.clientX; sortPointer.y = touch.clientY;
  if (!state.sortDrag) {
    // A swipe before the hold threshold keeps normal page scrolling.
    if (Math.hypot(touch.clientX - sortPointer.startX, touch.clientY - sortPointer.startY) >= 8) finishSort();
    return;
  }
  if (!event.cancelable) { finishSort(); return; }
  event.preventDefault(); pointerSortTarget();
}, { passive: false });
document.addEventListener("touchend", event => {
  if (sortPointer?.input !== "touch" || !Array.from(event.changedTouches).some(touch => touch.identifier === sortPointer.id)) return;
  if (state.sortDrag) { if (event.cancelable) event.preventDefault(); pointerSortTarget(); commitSort(); }
  else finishSort();
}, { passive: false });
document.addEventListener("touchcancel", () => { if (sortPointer?.input === "touch") finishSort(); });
window.addEventListener("blur", () => {
  // Entering a sandboxed card focuses its iframe and blurs this window.
  if (sortPointer?.input === "frame" && document.activeElement === sortPointer.frame) return;
  if (state.sortDrag || sortPointer) finishSort();
});
document.addEventListener("visibilitychange", () => {
  if (document.hidden && (state.sortDrag || sortPointer)) finishSort();
});
document.addEventListener("keydown", event => {
  if (event.key === "Escape" && (state.sortDrag || sortPointer)) { event.preventDefault(); event.stopImmediatePropagation(); finishSort(); }
}, true);
document.addEventListener("click", event => {
  if (performance.now() < state.sortIgnoreUntil && event.target.closest('[data-sort-kind]')) { event.preventDefault(); event.stopImmediatePropagation(); }
}, true);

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
    card.dataset.state = meta.state;
    const node = $(".state", card);
    if (node) {
      node.dataset.state = meta.state;
      $(".state-text", node).textContent = meta.text;
    }
    const latency = $(".lat", card);
    if (latency) latency.textContent = status?.code ? String(status.code) : "";
    const link = $("a.site-link", card);
    if (link?.hasAttribute("href")) link.title = status?.error || card.dataset.url;
  }
  updateWidgets();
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
  if (!canWrite() && $("#widgetDialog").open) $("#widgetDialog").close();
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
  if (sortPointer || state.sortDrag || state.sortSaving) { state.sortQueued = true; return; }
  const request = ++state.loadRequest;
  const visitRequest = state.visitRequest;
  const visitsPending = state.visitsPending;
  try {
    const response = await fetch("/api/data", { cache: "no-store", headers: tokenHeaders() });
    if (!response.ok) throw new Error("data request failed");
    const data = await response.json();
    if (request !== state.loadRequest) return;
    if (sortPointer || state.sortDrag || state.sortSaving) { state.sortQueued = true; return; }
    const accessChanged = !state.data || !!data.auth_required !== !!state.data.auth_required || !!data.can_write !== canWrite();
    if (force || data.hash !== state.hash || accessChanged) render(data);
    else { state.data = data; buildStatusMap(data); updateLive(); updateAccessControls(); }
    if (!visitsPending && !state.visitsPending && visitRequest === state.visitRequest) renderQuickAccess(data.quick_access, accessChanged);
    if (accessChanged && !canWrite()) clearWidgetAccess();
    if (accessChanged && $("#accessDialog").open) updateAccessDialog();
    void loadWidgets();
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
deleteBtn.replaceChildren(actionIcon("delete"));
let editingSite = null;
let editorSession = 0;
let editorBusy = false;
const field = name => form.elements.namedItem(name);
function setEditorBusy(busy) {
  editorBusy = busy;
  $("button[type='submit']", form).disabled = busy;
  deleteBtn.disabled = busy;
}
function requestSiteAction(action, group, url) {
  const pending = { action, group, url };
  if (canWrite()) runSiteAction(pending);
  else if (state.data?.auth_required) openAccess(pending);
}
function runSiteAction(action) {
  const group = state.data?.groups.find(candidate => candidate.name === action.group);
  const site = group?.sites.find(candidate => candidate.url === action.url);
  if (!site) { toast(t("actionUnavailable")); return; }
  if (action.action === "edit") openEdit(site, action.group);
  else if (action.action === "delete") removeSite({ group: action.group, url: action.url, name: site.name });
}
function fillGroups(selected) {
  const names = new Set(Array.isArray(selected) ? selected : selected ? [selected] : []);
  const choices = $("#groupChoices");
  choices.replaceChildren();
  for (const group of state.data.groups) {
    const label = el("label", "check group-choice");
    const checkbox = el("input");
    checkbox.type = "checkbox"; checkbox.name = "groups"; checkbox.value = group.name;
    checkbox.checked = names.has(group.name);
    label.append(checkbox, el("span", null, group.name));
    choices.append(label);
  }
  field("group").value = "";
  $("#groupError").hidden = true;
}
function openAdd() {
  if (!canWrite()) return;
  ++editorSession;
  setEditorBusy(false);
  editingSite = null;
  $("#widgetConfigBtn").hidden = true;
  form.reset();
  $("#dialogTitle").textContent = t("addTitle");
  deleteBtn.hidden = true;
  fillGroups(state.group === "__all" ? state.data.groups[0]?.name : state.group);
  dialog.showModal();
}
function openEdit(site, group) {
  if (!canWrite()) return;
  ++editorSession;
  setEditorBusy(false);
  editingSite = { ...site, group };
  $("#widgetConfigBtn").hidden = !site.id;
  form.reset();
  $("#dialogTitle").textContent = t("editTitle");
  deleteBtn.hidden = false;
  for (const name of ["name", "url", "desc", "icon"]) field(name).value = site[name] || "";
  field("tags").value = (site.tags || []).join(", ");
  field("monitor").checked = site.monitor !== false;
  const memberships = site.id ? state.data.groups.filter(candidate => candidate.sites.some(entry => entry.id === site.id)).map(candidate => candidate.name) : [group];
  fillGroups(memberships);
  dialog.showModal();
}
async function removeSite(site) {
  const ownsEditor = dialog.open && editingSite?.group === site.group && editingSite?.url === site.url;
  if (ownsEditor && editorBusy) return;
  if (!canWrite() || !confirm(t("deleteConfirm", site.name))) return;
  const session = editorSession;
  if (ownsEditor) setEditorBusy(true);
  try {
    const response = await fetch("/api/sites?" + siteQuery(site), { method: "DELETE", headers: tokenHeaders() });
    if (!response.ok) {
      if (response.status === 401 || response.status === 403) await load(true);
      throw new Error("delete failed");
    }
    toast(t("deleted"));
    if (ownsEditor && session === editorSession) dialog.close();
    await load(true);
  } catch { toast(t("deleteFailed")); }
  finally { if (ownsEditor && session === editorSession) setEditorBusy(false); }
}
$("#addBtn").addEventListener("click", openAdd);
$("#cancelBtn").addEventListener("click", () => dialog.close());
deleteBtn.addEventListener("click", () => { if (editingSite) removeSite(editingSite); });
form.addEventListener("submit", async event => {
  event.preventDefault();
  if (editorBusy) return;
  if (!canWrite()) { dialog.close(); toast(t("authNeeded")); return; }
  const data = new FormData(form);
  const payload = Object.fromEntries(["name", "url", "desc", "icon"].map(name => [name, String(data.get(name) || "").trim()]));
  payload.groups = [...new Set([...data.getAll("groups").map(String), String(data.get("group") || "").trim()].filter(Boolean))];
  payload.tags = String(data.get("tags") || "").split(",").map(tag => tag.trim()).filter(Boolean);
  if (!payload.groups.length) {
    $("#groupError").textContent = t("groupsRequired"); $("#groupError").hidden = false;
    field("group").focus(); return;
  }
  $("#groupError").hidden = true;
  payload.monitor = data.get("monitor") === "on";
  const editing = editingSite;
  const session = editorSession;
  setEditorBusy(true);
  try {
    const response = await fetch(editing ? "/api/sites?" + siteQuery(editing) : "/api/sites", {
      method: editing ? "PUT" : "POST", headers: mutationHeaders(), body: JSON.stringify(payload),
    });
    if (!response.ok) {
      if (response.status === 401 || response.status === 403) { await load(true); toast(t("authNeeded")); }
      else {
        const message = (await response.text()).trim().slice(0, 240) || t("saveFailed");
        if (session === editorSession) toast(message);
      }
      return;
    }
    if (session === editorSession) {
      toast(t(editing ? "updated" : "added"));
      dialog.close();
    }
    await load(true);
  } catch { if (session === editorSession) toast(t("saveFailed")); }
  finally { if (session === editorSession) setEditorBusy(false); }
});

function updateAccessDialog() {
  const pending = state.pendingSiteAction;
  const note = pending ? (pending.action === "edit" ? "unlockToEdit" : "unlockToDelete") : "accessLocked";
  $("#accessNote").textContent = t(canWrite() ? "accessUnlocked" : note);
  $("#lockBtn").hidden = !state.token;
  $("#accessSubmit").textContent = t(canWrite() ? "verify" : "unlock");
}
function openAccess(pending = null) {
  ++state.accessRequest;
  state.pendingSiteAction = pending;
  $("#tokenInput").value = "";
  $("#accessError").hidden = true;
  $("#accessSubmit").disabled = false;
  updateAccessDialog();
  $("#accessDialog").showModal();
  $("#tokenInput").focus();
}
$("#accessBtn").addEventListener("click", () => openAccess());
$("#accessCancel").addEventListener("click", () => $("#accessDialog").close());
$("#accessDialog").addEventListener("close", () => {
  ++state.accessRequest;
  state.pendingSiteAction = null;
  $("#tokenInput").value = "";
});
$("#lockBtn").addEventListener("click", async () => {
  state.token = "";
  ++state.loadRequest;
  clearWidgetAccess();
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
  const request = ++state.accessRequest;
  button.disabled = true;
  button.textContent = t("verifying");
  try {
    const response = await fetch("/api/data", { cache: "no-store", headers: tokenHeaders(token) });
    if (!response.ok) throw new Error("access request failed");
    const data = await response.json();
    if (request !== state.accessRequest || !$("#accessDialog").open) return;
    if (!data.can_write) { error.textContent = t("accessInvalid"); error.hidden = false; return; }
    clearWidgetAccess();
    state.token = token;
    storeValue("sessionStorage", "lanhub.token", token);
    ++state.loadRequest;
    render(data);
    renderQuickAccess(data.quick_access, true);
    void loadWidgets();
    const action = state.pendingSiteAction;
    state.pendingSiteAction = null;
    $("#accessDialog").close();
    if (action) runSiteAction(action);
    else toast(t("unlocked"));
  } catch {
    if (request === state.accessRequest && $("#accessDialog").open) { error.textContent = t("accessFailed"); error.hidden = false; }
  } finally {
    if (request === state.accessRequest) { button.disabled = false; updateAccessDialog(); }
  }
});
$("#languageBtn").addEventListener("click", () => {
  state.language = state.language === "zh-CN" ? "en" : "zh-CN";
  storeValue("localStorage", "lanhub.language", state.language);
  applyLanguage();
});

// Go pushes collector output separately from the private collector settings.
// Custom interfaces receive only display data inside an opaque-origin frame
// through a private message channel.
function disposeWidgetFrames(container) {
  for (const frame of $$("iframe.widget-custom-frame", container)) frame._widgetDispose?.();
}
function widgetVariables(site) {
  const status = state.statuses.get(site?.url);
  const monitored = site?.monitored !== false && /^https?:\/\//i.test(site?.url || "");
  const checked = monitored && status?.checked_at && !String(status.checked_at).startsWith("0001-");
  return {
    lan_id: site?.id || "", lan_name: site?.name || "", lan_url: site?.url || "",
    lan_desc: site?.desc || "", lan_icon: site?.icon || "", lan_group: site?.group || "",
    lan_delay: checked && Number.isFinite(status?.latency_ms) ? status.latency_ms : null,
    lan_status: !monitored ? "none" : ["up", "down"].includes(status?.state) ? status.state : "unknown",
    lan_status_code: monitored && Number.isFinite(status?.code) ? status.code : 0,
    lan_checked_at: checked ? status.checked_at : "",
  };
}
function customWidgetNode(config, data, site) {
  const root = el("div", "widget-content widget-custom");
  const frame = el("iframe", "widget-custom-frame");
  frame.title = `${t("widgetCustom")}: ${site?.name || ""}`;
  frame.setAttribute("sandbox", "allow-scripts");
  frame.setAttribute("referrerpolicy", "no-referrer");
  const error = el("p", "widget-message", t("widgetError"));
  error.hidden = true;
  let port = null, disposed = false, frameLoads = 0;
  const connect = () => {
    if (disposed || !frame.isConnected) return;
    if (port) { port.onmessage = null; port.close(); }
    const channel = new MessageChannel();
    port = channel.port1;
    port.onmessage = event => {
      if (disposed || !frame.isConnected || !event.data || typeof event.data !== "object") return;
      if (event.data.type === "open-site") {
        const target = safeURL(site?.url);
        if (!target || !navigator.userActivation?.isActive || state.sortDrag || performance.now() < state.sortIgnoreUntil) return;
        const link = el("a");
        link.href = target; link.target = "_blank"; link.rel = "noreferrer noopener";
        link.click(); void updateVisit(site.url);
      } else if (event.data.type === "sort-gesture") {
        frameSortGesture(frame, event.data);
      } else if (event.data.type === "error") {
        error.hidden = false;
        frame._widgetDispose();
        frame.remove();
      }
    };
    frame.contentWindow.postMessage({
      type: "lanhub-widget-init",
      html: config.custom_html || "", css: config.custom_css || "", js: config.custom_js || "",
      data, site: { id: site?.id || "", name: site?.name || "", url: site?.url || "" },
      variables: widgetVariables(site),
      sortable: canWrite(),
      errorText: t("widgetError"),
    }, "*", [channel.port2]);
  };
  // A load event can belong to the initial about:blank document. Wait for the
  // renderer's own ready message, and keep its channel through duplicate loads.
  const frameReady = event => {
    if (event.source === frame.contentWindow && event.data?.type === "lanhub-widget-ready") connect();
  };
  const frameLoaded = () => {
    frameLoads++;
    if (frameLoads <= 5) return;
    error.hidden = false;
    frame._widgetDispose();
    frame.remove();
  };
  frame._widgetDispose = () => {
    disposed = true;
    window.removeEventListener("message", frameReady);
    frame.removeEventListener("load", frameLoaded);
    if (port) { port.onmessage = null; port.close(); port = null; }
  };
  window.addEventListener("message", frameReady);
  frame.addEventListener("load", frameLoaded);
  frame.src = "/widget-frame.html";
  root.append(frame, error);
  return root;
}
function widgetDataNode(data, layout = "metrics") {
  const root = el("div", "widget-content");
  if (!data || typeof data !== "object") { root.append(el("p", "widget-message", t("widgetNoData"))); return root; }
  if (data.title) root.append(el("h4", "widget-data-title", String(data.title)));
  if (data.text) root.append(el("p", "widget-text", String(data.text)));
  if (layout === "metrics" && Array.isArray(data.metrics)) {
    const metrics = el("div", "widget-metrics");
    for (const metric of data.metrics.slice(0, data.text ? 2 : 4)) {
      if (!metric || typeof metric !== "object") continue;
      const cell = el("div", "widget-metric");
      cell.append(el("span", "widget-label", String(metric.label ?? "")));
      const value = el("strong", "widget-value", String(metric.value ?? "—"));
      if (metric.unit) value.append(el("small", null, String(metric.unit)));
      cell.append(value); metrics.append(cell);
    }
    root.append(metrics);
  }
  if (layout === "list" && Array.isArray(data.items)) {
    const list = el("ul", "widget-list");
    for (const item of data.items.slice(0, data.text ? 1 : 2)) {
      if (!item || typeof item !== "object") continue;
      const row = el("li");
      const main = el("div", "widget-list-main");
      const target = safeURL(item.url);
      const label = el(target ? "a" : "span", "widget-item-label", String(item.label ?? item.title ?? ""));
      if (target) { label.href = target; label.target = "_blank"; label.rel = "noreferrer noopener"; }
      main.append(label);
      if (item.value != null) main.append(el("strong", null, String(item.value)));
      row.append(main);
      if (item.detail) row.append(el("span", "widget-item-detail", String(item.detail)));
      list.append(row);
    }
    root.append(list);
  }
  if (layout === "progress") {
    const entries = Array.isArray(data.progress) ? data.progress : data.progress && typeof data.progress === "object" ? [data.progress] : [];
    const list = el("div", "widget-progress-list");
    for (const entry of entries.slice(0, data.text ? 1 : 2)) {
      if (!entry || typeof entry !== "object") continue;
      const value = Number(entry.value), max = Number(entry.max ?? 100);
      const ratio = Number.isFinite(value) && Number.isFinite(max) && max > 0 ? Math.max(0, Math.min(100, value / max * 100)) : 0;
      const row = el("div", "widget-progress-item");
      const label = el("div", "widget-list-main");
      label.append(el("span", null, String(entry.label ?? "")), el("strong", null, `${Math.round(ratio)}%`));
      const bar = el("progress"); bar.max = 100; bar.value = ratio;
      bar.setAttribute("aria-label", String(entry.label ?? ""));
      row.append(label, bar); list.append(row);
    }
    root.append(list);
  }
  if (!root.childNodes.length) root.append(el("p", "widget-message", t("widgetNoData")));
  return root;
}
function renderWidget(card, view) {
  disposeWidgetFrames(card);
  $(".widget-body", card)?.remove();
  card.classList.remove("has-widget", "widget-full");
  const link = $("a.site-link", card);
  if (link) link.hidden = false;
  delete card.dataset.widgetTheme;
  if (!view || view.enabled === false) return;
  card.classList.add("has-widget");
  const full = view.layout === "custom" && !view.locked;
  card.classList.toggle("widget-full", full);
  if (link) link.hidden = full;
  card.dataset.widgetTheme = ["paper", "ocean", "night"].includes(view.theme) ? view.theme : "paper";
  const body = el("section", "widget-body");
  body.dataset.layout = view.layout;
  body.setAttribute("aria-label", t("widgetTitle"));
  if (view.locked) {
    const unlock = el("button", "widget-unlock", t("widgetLocked"));
    unlock.type = "button"; unlock.addEventListener("click", () => openAccess()); body.append(unlock);
  } else {
    body.append(view.data ? view.layout === "custom" ? customWidgetNode(view, view.data, card._widgetSite) : widgetDataNode(view.data, view.layout) : el("p", "widget-message", t(view.error ? "widgetError" : "widgetLoading")));
    if (view.data && (view.stale || view.error)) body.title = t("widgetStale");
  }
  card.append(body);
}
function updateWidgets() {
  if (sortPointer || state.sortDrag || state.sortSaving) return;
  for (const card of $$(".card")) {
    const view = state.widgets[card.dataset.siteId];
    const revision = JSON.stringify([view || null, state.language, canWrite(), view?.layout === "custom" ? widgetVariables(card._widgetSite) : null]);
    if (card._widgetRevision === revision) continue;
    card._widgetRevision = revision; renderWidget(card, view);
  }
}
let widgetSocket = null, widgetSocketToken = "", widgetReconnectTimer = 0, widgetReconnectAttempt = 0;
let widgetPageActive = true;
function stopWidgetStream() {
  ++state.widgetRequest;
  clearTimeout(widgetReconnectTimer); widgetReconnectTimer = 0;
  const socket = widgetSocket;
  widgetSocket = null; widgetSocketToken = "";
  socket?.close(1000, "Widget subscription changed");
}
function clearWidgetAccess() {
  if (sortPointer || state.sortDrag) finishSort(false);
  stopWidgetStream(); widgetReconnectAttempt = 0;
  state.widgets = {};
  updateWidgets();
  if ($("#widgetDialog").open) $("#widgetDialog").close();
  clearWidgetEditor();
}
function loadWidgets() {
  if (!widgetPageActive || !state.data || !navigator.onLine) return;
  if (widgetSocket && widgetSocketToken !== state.token) stopWidgetStream();
  if (widgetReconnectTimer || (widgetSocket && widgetSocket.readyState < WebSocket.CLOSING)) return;
  const request = ++state.widgetRequest, token = state.token;
  const url = new URL("/api/widgets/ws", location.href);
  url.protocol = location.protocol === "https:" ? "wss:" : "ws:";
  let socket;
  const current = () => widgetPageActive && request === state.widgetRequest && widgetSocket === socket && token === state.token;
  const reconnect = () => {
    if (!current()) return;
    widgetSocket = null; widgetSocketToken = "";
    const wait = Math.min(30000, 1000 * 2 ** Math.min(widgetReconnectAttempt++, 5));
    widgetReconnectTimer = setTimeout(() => { widgetReconnectTimer = 0; loadWidgets(); }, wait);
  };
  try {
    socket = new WebSocket(url);
    widgetSocket = socket; widgetSocketToken = token;
    socket.addEventListener("open", () => {
      if (!current()) { socket.close(1000, "Widget subscription superseded"); return; }
      // Keep credentials out of URLs and access logs.
      socket.send(JSON.stringify({ type: "subscribe", token }));
    });
    socket.addEventListener("message", event => {
      if (!current()) return;
      try {
        const result = JSON.parse(event.data), widgets = result?.widgets;
        if (!widgets || typeof widgets !== "object") return;
        state.widgets = widgets;
        widgetReconnectAttempt = 0;
        updateWidgets();
      } catch { /* Ignore malformed messages; keep the last valid display. */ }
    });
    socket.addEventListener("close", reconnect);
  } catch {
    // Browsers can reject construction before a close event exists.
    widgetSocket = socket;
    reconnect();
  }
}
window.addEventListener("pagehide", () => { widgetPageActive = false; stopWidgetStream(); });
window.addEventListener("pageshow", () => { widgetPageActive = true; loadWidgets(); });
window.addEventListener("offline", stopWidgetStream);
window.addEventListener("online", () => {
  clearTimeout(widgetReconnectTimer); widgetReconnectTimer = 0; widgetReconnectAttempt = 0;
  loadWidgets();
});

const widgetDialog = $("#widgetDialog");
const widgetForm = $("#widgetForm");
const widgetField = name => widgetForm.elements.namedItem(name);
let widgetSite = null, widgetSession = 0, widgetBusy = false, widgetReady = false;
const DEFAULT_WIDGET_SCRIPT = 'emit({\n  title: site.name,\n  text: "Service overview",\n  metrics: [{ label: "Status", value: "Ready" }]\n});';
const DEFAULT_CUSTOM_HTML = '<section class="overview">\n  <h4 class="overview-title"></h4>\n  <div class="overview-metrics"></div>\n  <p class="overview-text"></p>\n</section>';
const DEFAULT_CUSTOM_CSS = '.overview { height: 100%; padding: 16px; background: linear-gradient(135deg, #153f48, #236b72); color: #f1fffb; overflow: hidden; }\n.overview-title { margin: 0 0 12px; padding-right: 82px; font-size: 14px; line-height: 20px; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }\n.overview-metrics { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 12px; }\n.overview-metric { display: flex; flex-direction: column; gap: 4px; min-width: 0; }\n.overview-metric span, .overview-metric strong { white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }\n.overview-metric span { font-size: 11px; opacity: .75; }\n.overview-metric strong { font-size: 22px; font-weight: 600; }\n.overview-text { margin: 12px 0 0; font-size: 12px; line-height: 1.5; opacity: .85; display: -webkit-box; -webkit-line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; }\n.overview-text:empty { display: none; }';
const DEFAULT_CUSTOM_JS = 'root.querySelector(".overview-title").textContent = data.title || lan_name;\nroot.querySelector(".overview-text").textContent = data.text || "";\nconst metrics = root.querySelector(".overview-metrics");\nfor (const metric of (Array.isArray(data.metrics) ? data.metrics : []).slice(0, 2)) {\n  if (!metric || typeof metric !== "object") continue;\n  const cell = document.createElement("div");\n  cell.className = "overview-metric";\n  const label = document.createElement("span");\n  label.textContent = metric.label || "";\n  const value = document.createElement("strong");\n  value.textContent = String(metric.value ?? "—") + (metric.unit ? " " + metric.unit : "");\n  cell.append(label, value);\n  metrics.append(cell);\n}';
function updateCustomEditor() {
  $("#widgetCustomFields").hidden = widgetField("layout").value !== "custom";
}
$("#widgetApplyTemplate").addEventListener("click", () => {
  if (widgetBusy || !widgetReady || !canWrite()) return;
  const template = window.LanHubCardTemplates?.[$("#widgetTemplate").value];
  if (!template) return;
  const names = ["custom_html", "custom_css", "custom_js"];
  if (names.some(name => widgetField(name).value && widgetField(name).value !== template[name]) && !confirm(t("widgetTemplateConfirm"))) return;
  for (const name of names) widgetField(name).value = template[name];
  disposeWidgetFrames($("#widgetPreview"));
  $("#widgetPreview").replaceChildren(); $("#widgetRawData").textContent = "";
  $("#widgetPreviewSection").hidden = true;
});
widgetField("layout").addEventListener("change", () => {
  if (widgetField("layout").value === "custom" && ["custom_html", "custom_css", "custom_js"].every(name => !widgetField(name).value)) {
    widgetField("custom_html").value = DEFAULT_CUSTOM_HTML;
    widgetField("custom_css").value = DEFAULT_CUSTOM_CSS;
    widgetField("custom_js").value = DEFAULT_CUSTOM_JS;
  }
  updateCustomEditor();
});
function clearWidgetEditor() {
  ++widgetSession; widgetSite = null; widgetReady = false;
  widgetForm.reset(); widgetField("script").value = ""; widgetField("headers").value = "{}";
  updateCustomEditor();
  disposeWidgetFrames($("#widgetPreview"));
  $("#widgetRawData").textContent = ""; $("#widgetPreview").replaceChildren();
  $("#widgetPreviewSection").hidden = true; $("#widgetError").hidden = true;
  setWidgetBusy(false);
}
function setWidgetBusy(busy) {
  widgetBusy = busy;
  $("#widgetSaveBtn").disabled = busy || !widgetReady; $("#widgetTestBtn").disabled = busy || !widgetReady;
  $("#widgetTestBtn").textContent = t("widgetTest");
}
function widgetFailure(message) { $("#widgetError").textContent = message; $("#widgetError").hidden = false; }
function readWidgetConfig() {
  let headers;
  try { headers = JSON.parse(widgetField("headers").value); } catch { throw new Error(t("widgetInvalidHeaders")); }
  if (!headers || typeof headers !== "object" || Array.isArray(headers) || Object.values(headers).some(value => typeof value !== "string")) throw new Error(t("widgetInvalidHeaders"));
  const config = {
    enabled: widgetField("enabled").checked,
    layout: widgetField("layout").value, theme: widgetField("theme").value,
    public: widgetField("visibility").value === "public",
    interval_seconds: Number(widgetField("interval_seconds").value),
    script: widgetField("script").value, headers,
  };
  for (const name of ["custom_html", "custom_css", "custom_js"]) {
    if (widgetField(name).value) config[name] = widgetField(name).value;
  }
  return config;
}
async function widgetResponse(response) {
  if (response.status === 401 || response.status === 403) {
    clearWidgetAccess(); await load(true); throw new Error(t("authNeeded"));
  }
  if (!response.ok) throw new Error((await response.text()).trim().slice(0, 500) || t("widgetError"));
  return response.json();
}
async function openWidgetEditor(site) {
  if (!canWrite() || !site?.id) return;
  dialog.close(); clearWidgetEditor(); widgetSite = { ...site };
  const session = widgetSession;
  $("#widgetSiteName").textContent = site.name;
  $("#widgetPreview").dataset.siteName = site.name;
  const displayedCard = $$(".card").find(card => card.dataset.siteId === site.id && card._widgetSite?.group === site.group);
  const width = displayedCard?.getBoundingClientRect().width;
  $("#widgetPreview").style.setProperty("--widget-preview-width", `${width || 292}px`);
  widgetField("script").value = DEFAULT_WIDGET_SCRIPT;
  widgetDialog.showModal(); setWidgetBusy(true);
  try {
    const result = await widgetResponse(await fetch("/api/widgets/config?" + new URLSearchParams({ id: site.id }), { cache: "no-store", headers: tokenHeaders() }));
    if (session !== widgetSession || !widgetDialog.open) return;
    const config = result;
    for (const name of ["layout", "theme", "interval_seconds", "script", "custom_html", "custom_css", "custom_js"]) {
      if (config[name] != null) widgetField(name).value = config[name];
    }
    widgetField("enabled").checked = !!config.enabled;
    widgetField("visibility").value = config.public ? "public" : "private";
    widgetField("headers").value = JSON.stringify(config.headers || {}, null, 2);
    updateCustomEditor();
    widgetReady = true;
  } catch (error) { if (session === widgetSession) widgetFailure(error.message || t("widgetLoadFailed")); }
  finally { if (session === widgetSession) setWidgetBusy(false); }
}
$("#widgetConfigBtn").addEventListener("click", () => openWidgetEditor(editingSite));
$("#widgetCancel").addEventListener("click", () => widgetDialog.close());
widgetDialog.addEventListener("close", clearWidgetEditor);
$("#widgetTestBtn").addEventListener("click", async () => {
  if (!widgetSite || widgetBusy || !widgetReady || !canWrite() || !widgetForm.reportValidity()) return;
  const session = widgetSession, site = widgetSite;
  $("#widgetError").hidden = true; $("#widgetPreviewSection").hidden = true;
  disposeWidgetFrames($("#widgetPreview"));
  $("#widgetPreview").replaceChildren();
  try {
    const config = readWidgetConfig(); setWidgetBusy(true); $("#widgetTestBtn").textContent = t("widgetTesting");
    const result = await widgetResponse(await fetch("/api/widgets/test?" + new URLSearchParams({ id: site.id }), { method: "POST", headers: mutationHeaders(), body: JSON.stringify(config) }));
    if (session !== widgetSession || !widgetDialog.open) return;
    if (result.error) throw new Error(t("widgetError"));
    const data = result.data;
    $("#widgetPreview").dataset.widgetTheme = config.theme;
    $("#widgetPreview").dataset.widgetLayout = config.layout;
    $("#widgetPreview").replaceChildren(config.layout === "custom" ? customWidgetNode(config, data, site) : widgetDataNode(data, config.layout));
    $("#widgetRawData").textContent = JSON.stringify(data, null, 2);
    $("#widgetPreviewSection").hidden = false;
  } catch (error) { if (session === widgetSession) widgetFailure(error.message); }
  finally { if (session === widgetSession) { setWidgetBusy(false); $("#widgetTestBtn").textContent = t("widgetTest"); } }
});
widgetForm.addEventListener("submit", async event => {
  event.preventDefault();
  if (!widgetSite || widgetBusy || !widgetReady || !canWrite() || !widgetForm.reportValidity()) return;
  const session = widgetSession, site = widgetSite;
  $("#widgetError").hidden = true;
  try {
    const config = readWidgetConfig(); setWidgetBusy(true);
    await widgetResponse(await fetch("/api/widgets/config?" + new URLSearchParams({ id: site.id }), { method: "PUT", headers: mutationHeaders(), body: JSON.stringify(config) }));
    if (session !== widgetSession || !widgetDialog.open) return;
    widgetDialog.close(); toast(t("widgetSaved")); await loadWidgets();
  } catch (error) { if (session === widgetSession) widgetFailure(error.message); }
  finally { if (session === widgetSession) setWidgetBusy(false); }
});

applyLanguage();
load(true);
setInterval(() => load(false), 10000);
setInterval(updateLastSeen, 5000);
