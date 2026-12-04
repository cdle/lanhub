"use strict";

// Renderer sources contain display data only. Applying a style never replaces
// a collector, private headers, visibility, or its refresh schedule.
window.LanHubCardTemplates = (() => {
  const html = '<section class="snapshot">\n  <span class="snapshot-group">${lan_group}</span>\n  <h3 class="snapshot-title">${lan_name}</h3>\n  <div class="snapshot-metrics"></div>\n  <p class="snapshot-detail"></p>\n</section>';
  const css = `.snapshot { position: relative; isolation: isolate; height: 100%; padding: 14px 16px; overflow: hidden; color: #143f42; background: #e9f5f0; font-family: system-ui, sans-serif; }
.snapshot::before { content: ""; position: absolute; z-index: -1; width: 190px; height: 190px; right: -110px; bottom: -115px; border: 26px solid #4ba99424; border-radius: 50%; }
.snapshot-group { display: block; height: 14px; max-width: calc(100% - 140px); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-size: 10px; line-height: 14px; letter-spacing: .08em; opacity: .7; }
.snapshot-title { margin: 28px 0 12px; font-size: 16px; font-weight: 650; line-height: 21px; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.snapshot-metrics { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 12px; }
.snapshot-metric { min-width: 0; }
.snapshot-label { display: block; font-size: 10px; line-height: 14px; opacity: .65; overflow: hidden; white-space: nowrap; text-overflow: ellipsis; }
.snapshot-value { display: block; margin-top: 3px; font-size: 23px; line-height: 28px; font-weight: 600; font-variant-numeric: tabular-nums; letter-spacing: -.04em; overflow: hidden; white-space: nowrap; text-overflow: ellipsis; }
.snapshot-value small { margin-left: 3px; font-size: 10px; font-weight: 400; letter-spacing: 0; }
.snapshot-detail { margin: 10px 0 0; font-size: 11px; line-height: 16px; opacity: .7; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }`;
  const js = `root.querySelector(".snapshot-title").textContent = data.title || lan_name;
root.querySelector(".snapshot-detail").textContent = data.text || lan_desc || lan_url;
let values = Array.isArray(data.metrics) ? data.metrics.filter(item => item && typeof item === "object").slice(0, 2) : [];
if (!values.length && Array.isArray(data.items)) values = data.items.filter(item => item && typeof item === "object").slice(0, 2).map(item => ({label: item.label || item.title, value: item.value ?? item.detail ?? "—"}));
if (!values.length) values = [{label: "Status", value: lan_status}, {label: "Latency", value: lan_delay === null ? "—" : lan_delay, unit: lan_delay === null ? "" : "ms"}];
for (const item of values) {
  const metric = document.createElement("div"); metric.className = "snapshot-metric";
  const label = document.createElement("span"); label.className = "snapshot-label"; label.textContent = String(item.label ?? "");
  const value = document.createElement("strong"); value.className = "snapshot-value"; value.textContent = String(item.value ?? "—");
  if (item.unit) { const unit = document.createElement("small"); unit.textContent = String(item.unit); value.append(unit); }
  metric.append(label, value); root.querySelector(".snapshot-metrics").append(metric);
}`;
  const make = extra => Object.freeze({ custom_html: html, custom_css: css + extra, custom_js: js });
  return Object.freeze({
    aurora: make('\n.snapshot { background: linear-gradient(135deg, #eaf7ed, #ccebe7); }'),
    midnight: make('\n.snapshot { color: #e3eefb; background: linear-gradient(135deg, #182338, #293e56); }\n.snapshot::before { border-color: #86b8e51c; }\n.snapshot-group { color: #a3d9d2; opacity: 1; }\n.snapshot-value { color: #f7dca4; }'),
    paper: make('\n.snapshot { color: #342e25; background: #f7f1e5; }\n.snapshot::before { display: none; }\n.snapshot-title { font-family: Georgia, serif; font-size: 19px; font-weight: 500; }\n.snapshot-metrics { border-top: 1px solid #342e2526; padding-top: 8px; }\n.snapshot-value { font-family: Georgia, serif; font-size: 22px; line-height: 25px; }\n.snapshot-detail { margin-top: 6px; }'),
  });
})();
