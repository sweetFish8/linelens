"use strict";

const $ = (s) => document.querySelector(s);
const api = (p) => fetch(p).then((r) => r.json());

const WEEK = ["日", "月", "火", "水", "木", "金", "土"];

function fmtDur(secs) {
  if (!secs) return "—";
  if (secs < 60) return secs + "秒";
  if (secs < 3600) return Math.round(secs / 60) + "分";
  return (secs / 3600).toFixed(1) + "時間";
}
function fmtDate(ts) {
  const d = new Date(ts * 1000);
  return `${d.getFullYear()}/${d.getMonth() + 1}/${d.getDate()} ${String(d.getHours()).padStart(2, "0")}:${String(d.getMinutes()).padStart(2, "0")}`;
}
function esc(s) {
  return (s || "").replace(/[&<>]/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;" }[c]));
}

/* ---------- upload ---------- */
const dz = $("#dropzone"),
  fileInput = $("#fileInput"),
  uploadMsg = $("#uploadMsg");

dz.addEventListener("click", () => fileInput.click());
fileInput.addEventListener("change", () => {
  if (fileInput.files[0]) upload(fileInput.files[0]);
  fileInput.value = ""; // allow re-selecting the same file
});

// persistent "import / replace" button in the top bar
$("#importBtn").addEventListener("click", () => fileInput.click());

// full-screen drag-and-drop: works anywhere on the page, even once a chat is loaded
const overlay = $("#dropOverlay");
let dragDepth = 0;
window.addEventListener("dragenter", (ev) => {
  if (![...(ev.dataTransfer?.types || [])].includes("Files")) return;
  dragDepth++;
  overlay.classList.add("show");
});
window.addEventListener("dragover", (ev) => ev.preventDefault());
window.addEventListener("dragleave", () => {
  if (--dragDepth <= 0) { dragDepth = 0; overlay.classList.remove("show"); }
});
window.addEventListener("drop", (ev) => {
  ev.preventDefault();
  dragDepth = 0;
  overlay.classList.remove("show");
  const f = ev.dataTransfer.files[0];
  if (f) upload(f);
});

const loadingEl = $("#loading");
function showLoading(msg) {
  $("#loadingMsg").textContent = msg || "読み込み中…";
  loadingEl.classList.add("show");
}
function hideLoading() { loadingEl.classList.remove("show"); }

let toastTimer = null;
function toast(msg, kind) {
  const el = $("#toast");
  el.textContent = msg;
  el.className = "toast show " + (kind || "ok");
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => el.classList.remove("show"), 3500);
}

async function upload(file) {
  if (!/\.txt$/i.test(file.name)) {
    toast("⚠️ LINEの .txt ファイルを選んでください", "err");
    return;
  }
  // mirror the message in the empty-state too (in case the dashboard isn't shown yet)
  uploadMsg.className = "upload-msg";
  uploadMsg.textContent = "読み込み中…";
  showLoading(`「${file.name}」を解析中…`);
  const fd = new FormData();
  fd.append("file", file);
  try {
    const res = await fetch("/api/import", { method: "POST", body: fd }).then((r) => r.json());
    if (res.error) {
      uploadMsg.className = "upload-msg err";
      uploadMsg.textContent = "⚠️ " + res.error;
      toast("⚠️ " + res.error, "err");
      return;
    }
    await loadAll();
    const where = res.conversation ? `「${res.conversation}」` : "";
    toast(`✓ ${where} ${res.imported.toLocaleString()} 件を読み込みました`, "ok");
    uploadMsg.className = "upload-msg ok";
    uploadMsg.textContent = `✓ ${res.imported.toLocaleString()} 件を読み込みました`;
  } catch (e) {
    uploadMsg.className = "upload-msg err";
    uploadMsg.textContent = "⚠️ アップロードに失敗しました";
    toast("⚠️ アップロードに失敗しました", "err");
  } finally {
    hideLoading();
  }
}

/* ---------- load + render ---------- */
async function loadAll() {
  const [sum, act, dyn, hi] = await Promise.all([
    api("/api/summary"), api("/api/activity"), api("/api/dynamics"), api("/api/highlights"),
  ]);
  if (!sum.total) return;

  $("#dropzone").classList.add("hidden");
  $("#dashboard").classList.remove("hidden");
  const badge = $("#convBadge");
  badge.textContent = sum.conversation || "トーク";
  badge.classList.remove("hidden");
  $("#importBtn").classList.remove("hidden");

  renderKPIs(sum, dyn);
  renderShares(sum);
  renderMedia(sum);
  renderHeatmap(act);
  renderDynamics(sum, dyn);
  renderTimeline(act);
  renderHighlights(hi);
  $("#footStat").textContent = `${sum.total.toLocaleString()} 件 / ${sum.active_days} 日`;
}

function renderKPIs(sum, dyn) {
  const span = `${fmtDate(sum.first_ts).split(" ")[0]} 〜`;
  const kpis = [
    { v: sum.total.toLocaleString(), l: "総メッセージ" },
    { v: sum.active_days.toLocaleString(), l: "やり取りした日数" },
    { v: dyn.longest_streak_days, l: "最長連続日数" },
    { v: span, l: "開始日", small: true },
  ];
  $("#kpis").innerHTML = kpis.map((k) =>
    `<div class="kpi"><div class="v" ${k.small ? 'style="font-size:1.05rem"' : ""}>${k.v}</div><div class="l">${k.l}</div></div>`).join("");
}

function renderShares(sum) {
  const max = Math.max(...sum.senders.map((s) => s.messages), 1);
  $("#shareBars").innerHTML = sum.senders.map((s) => {
    const w = (s.messages / max) * 100;
    return `<div class="share-row"><div class="name" title="${esc(s.sender)}">${esc(s.sender)}</div>
      <div class="bar-track"><div class="bar-fill" style="width:${w}%">${(s.share * 100).toFixed(0)}%</div></div></div>`;
  }).join("");
}

function renderMedia(sum) {
  const cols = [
    { k: "stickers", label: "スタンプ", icon: "😀" },
    { k: "photos", label: "写真", icon: "🖼️" },
    { k: "videos", label: "動画", icon: "🎬" },
    { k: "voices", label: "ボイス", icon: "🎤" },
    { k: "files", label: "ファイル", icon: "📎" },
    { k: "calls", label: "通話", icon: "📞" },
  ];
  // keep only columns that actually have data, so the panel stays tidy
  const active = cols.filter((c) => sum.senders.some((s) => s[c.k] > 0));
  const head =
    `<div class="media-row media-head"><div class="media-name"></div>` +
    active.map((c) => `<div class="media-cell" title="${c.label}">${c.icon}<span>${c.label}</span></div>`).join("") +
    `<div class="media-cell">メディア率</div></div>`;
  const rows = sum.senders.map((s) => {
    const cells = active.map((c) => `<div class="media-cell"><b>${(s[c.k] || 0).toLocaleString()}</b></div>`).join("");
    const ms = (s.media_share * 100).toFixed(1);
    return `<div class="media-row"><div class="media-name" title="${esc(s.sender)}">${esc(s.sender)}</div>${cells}<div class="media-cell media-share">${ms}%</div></div>`;
  }).join("");
  $("#mediaPanel").innerHTML = head + rows;
}

function renderHeatmap(act) {
  let max = 1;
  act.heatmap.forEach((row) => row.forEach((v) => (max = Math.max(max, v))));
  const level = (v) => (v === 0 ? 0 : v / max > 0.66 ? 4 : v / max > 0.4 ? 3 : v / max > 0.15 ? 2 : 1);
  let html = `<div class="heat-col-label"></div>`;
  for (let h = 0; h < 24; h++) html += `<div class="heat-col-label">${h % 6 === 0 ? h : ""}</div>`;
  for (let d = 0; d < 7; d++) {
    html += `<div class="heat-row-label">${WEEK[d]}</div>`;
    for (let h = 0; h < 24; h++) {
      const v = act.heatmap[d][h];
      html += `<div class="heat-cell h${level(v)}" title="${WEEK[d]} ${h}時: ${v}件"></div>`;
    }
  }
  $("#heatmap").innerHTML = html;
  $("#peakLabel").textContent = `ピーク: ${WEEK[act.peak_day]}曜 ${act.peak_hour}時台`;
}

function renderDynamics(sum, dyn) {
  const names = sum.senders.map((s) => s.sender);
  const block = (label, rows) =>
    `<div class="dyn-block"><div class="dyn-label">${label}</div>${rows}</div>`;
  const rowsFrom = (obj, fmt) =>
    names.map((n) => `<div class="dyn-row"><span class="who">${esc(n)}</span><span class="val">${fmt(obj[n] || 0)}</span></div>`).join("");

  // LINE timestamps are minute-resolution, so same-minute replies read as 0s.
  const fmtReply = (secs) => (secs === 0 ? "1分未満" : fmtDur(secs));
  $("#dynamics").innerHTML =
    block("返信の速さ（中央値）", rowsFrom(dyn.reply_median_secs, fmtReply)) +
    block(`会話の口火を切る回数（${dyn.session_gap_hours}h以上空いたら新しい会話）`, rowsFrom(dyn.starts, (v) => v + "回")) +
    block("会話を締めくくる回数", rowsFrom(dyn.ends, (v) => v + "回"));
}

function renderTimeline(act) {
  const max = Math.max(...act.timeline.map((m) => m.count), 1);
  $("#timeline").innerHTML = act.timeline.map((m) => {
    const h = (m.count / max) * 100;
    return `<div class="tl-bar" style="height:${h}%" title="${m.month}: ${m.count}件"><span>${m.month.slice(2)}</span></div>`;
  }).join("");
}

function renderHighlights(hi) {
  let html = "";
  if (hi.first_message) {
    html += `<div class="hl"><div class="hl-k">最初のメッセージ</div>
      <div class="hl-v">${esc(hi.first_message.sender)} · ${fmtDate(hi.first_message.ts)}</div>
      <div class="bubble">${esc(hi.first_message.body)}</div></div>`;
  }
  if (hi.busiest_day) {
    html += `<div class="hl"><div class="hl-k">一番盛り上がった日</div>
      <div class="hl-v">${hi.busiest_day.day} に ${hi.busiest_day.count} 件</div></div>`;
  }
  if (hi.on_this_day && hi.on_this_day.length) {
    html += `<div class="hl"><div class="hl-k">📅 n年前の今日</div>` +
      hi.on_this_day.slice(0, 3).map((m) =>
        `<div class="bubble">${esc(m.sender)}: ${esc(m.body)}</div>`).join("") + `</div>`;
  }
  $("#highlights").innerHTML = html;

  $("#emoji").innerHTML = (hi.top_emoji || []).map((e) =>
    `<div class="chip">${esc(e.key)}<b>${e.count}</b></div>`).join("") || `<span class="muted">絵文字なし</span>`;
  $("#phrases").innerHTML = (hi.top_phrases || []).map((p) =>
    `<div class="phrase"><span>${esc(p.key)}</span><span class="c">${p.count}回</span></div>`).join("") ||
    `<span class="muted">繰り返しの定型句なし</span>`;
}

/* ---------- search ---------- */
const searchInput = $("#searchInput"),
  searchResults = $("#searchResults");
let searchTimer = null;
searchInput.addEventListener("input", () => {
  clearTimeout(searchTimer);
  searchTimer = setTimeout(runSearch, 220);
});

async function runSearch() {
  const q = searchInput.value.trim();
  if (!q) { searchResults.innerHTML = ""; return; }
  const res = await api("/api/search?limit=100&q=" + encodeURIComponent(q));
  const hits = res.hits || [];
  if (!hits.length) {
    searchResults.innerHTML = `<div class="search-empty">「${esc(q)}」は見つかりませんでした</div>`;
    return;
  }
  searchResults.innerHTML =
    `<div class="search-empty">${hits.length} 件ヒット</div>` +
    hits.map((h) => {
      const body = esc(h.snippet).replace(/«/g, "<mark>").replace(/»/g, "</mark>");
      return `<div class="hit"><div class="meta"><b>${esc(h.sender)}</b> · ${fmtDate(h.ts)}</div>${body}</div>`;
    }).join("");
}

/* ---------- boot ---------- */
loadAll();
