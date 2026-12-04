// usnfetch web UI — no framework, no build step. Hash routes:
//   #/catalog  #/share/<id>[/<folder path>]  #/activity  #/settings  #/system  #/login

// ---------------------------------------------------------------- helpers
const $ = (s, el = document) => el.querySelector(s);
const PROPS = new Set(["value", "checked", "disabled", "selected", "indeterminate", "htmlFor"]);

function h(tag, attrs, ...kids) {
  const el = document.createElement(tag);
  for (const [k, v] of Object.entries(attrs || {})) {
    if (v == null || v === false) continue;
    if (k === "class") el.className = v;
    else if (k === "style" && typeof v === "object") Object.assign(el.style, v);
    else if (k.startsWith("on") && typeof v === "function") el.addEventListener(k.slice(2), v);
    else if (k === "html") el.innerHTML = v;
    else if (PROPS.has(k)) el[k] = v;
    else el.setAttribute(k, v === true ? "" : v);
  }
  for (const c of kids.flat(Infinity)) {
    if (c == null || c === false) continue;
    el.append(c instanceof Node ? c : document.createTextNode(String(c)));
  }
  return el;
}

// replaceChildren that skips null/false placeholders (the DOM would print them as text)
const put = (el, ...kids) => el.replaceChildren(...kids.flat(Infinity).filter((k) => k != null && k !== false));

// inTurn: a queue for saves that must reach the server in order (two at once may be applied
// either way round): each fn starts once the one before it has finished, failed or not.
// turn.last(), inside fn: no other save waits behind this one, so its answer is the state to show
// (an earlier answer would undo the clicks made since).
function inTurn() {
  let last = Promise.resolve(), n = 0;
  const turn = (fn) => { n++; const p = last.then(fn, fn).finally(() => { n--; }); last = p.catch(() => {}); return p; };
  turn.last = () => n === 1;
  return turn;
}

// what the pointer is pressed on, from pointerdown until its click: a repaint in between
// would swap the button out from under the click, and the click would never arrive
let pressed = null, pressN = 0;
addEventListener("pointerdown", (ev) => { pressed = ev.target; pressN++; }, true);
addEventListener("click", () => { pressed = null; }, true);
addEventListener("pointerup", () => { const n = pressN; setTimeout(() => { if (n === pressN) pressed = null; }, 0); }, true);   // no click came
addEventListener("pointercancel", () => { pressed = null; }, true);

// putLive: put for a repaint on a timer. It leaves el as it is (and says false) while the
// pointer is pressed in it or text in it is selected, so the next tick paints instead, and
// keyboard focus stays on the same spot (the same button in the same row) after it.
function putLive(el, ...kids) {
  if (pressed && el.contains(pressed)) return false;
  const sel = getSelection();
  if (sel && !sel.isCollapsed && (el.contains(sel.anchorNode) || el.contains(sel.focusNode))) return false;
  const a = document.activeElement, path = [];
  if (a && a !== el && el.contains(a)) for (let n = a; n !== el; n = n.parentElement) path.unshift([...n.parentElement.children].indexOf(n));
  put(el, ...kids);
  if (path.length) {
    let n = el;
    for (const i of path) n = n && n.children[i];
    if (n && n.tagName === a.tagName && n.textContent === a.textContent && n.getAttribute("title") === a.getAttribute("title")) n.focus({ preventScroll: true });
  }
  return true;
}

const ICONS = {
  catalog: "M4 5h16M4 12h16M4 19h10", activity: "M12 4v11m0 0-4.5-4.5M12 15l4.5-4.5M5 20h14",
  settings: "M12 15.5a3.5 3.5 0 1 0 0-7 3.5 3.5 0 0 0 0 7Z M19.4 15a1.7 1.7 0 0 0 .3 1.8l.1.1a2 2 0 1 1-2.8 2.8l-.1-.1a1.7 1.7 0 0 0-1.8-.3 1.7 1.7 0 0 0-1 1.5V21a2 2 0 1 1-4 0v-.1a1.7 1.7 0 0 0-1.1-1.5 1.7 1.7 0 0 0-1.8.3l-.1.1a2 2 0 1 1-2.8-2.8l.1-.1a1.7 1.7 0 0 0 .3-1.8 1.7 1.7 0 0 0-1.5-1H3a2 2 0 1 1 0-4h.1a1.7 1.7 0 0 0 1.5-1.1 1.7 1.7 0 0 0-.3-1.8l-.1-.1a2 2 0 1 1 2.8-2.8l.1.1a1.7 1.7 0 0 0 1.8.3H9a1.7 1.7 0 0 0 1-1.5V3a2 2 0 1 1 4 0v.1a1.7 1.7 0 0 0 1 1.5 1.7 1.7 0 0 0 1.8-.3l.1-.1a2 2 0 1 1 2.8 2.8l-.1.1a1.7 1.7 0 0 0-.3 1.8V9a1.7 1.7 0 0 0 1.5 1H21a2 2 0 1 1 0 4h-.1a1.7 1.7 0 0 0-1.5 1Z",
  system: "M4 17l6-6-6-6M12 19h8", folder: "M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2Z",
  file: "M14 3H7a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2V8Z M14 3v5h5", eye: "M2 12s3.5-7 10-7 10 7 10 7-3.5 7-10 7S2 12 2 12Z M12 15a3 3 0 1 0 0-6 3 3 0 0 0 0 6Z",
  filter: "M4 5h16l-6.5 8v5.5l-3 1.5V13Z",
  download: "M12 4v11m0 0-4.5-4.5M12 15l4.5-4.5M5 20h14", plus: "M12 5v14M5 12h14", search: "M11 18a7 7 0 1 0 0-14 7 7 0 0 0 0 14Z M20 20l-4-4",
  upload: "M12 20V9m0 0-4.5 4.5M12 9l4.5 4.5M5 4h14", trash: "M4 7h16M9 7V4h6v3M6 7l1 13h10l1-13", stop: "M7 7h10v10H7Z",
  play: "M7 5l12 7-12 7Z", refresh: "M20 11a8 8 0 1 0-2.3 5.7M20 11V5m0 6h-6", shield: "M12 3l8 3v6c0 5-3.5 8-8 9-4.5-1-8-4-8-9V6Z",
  link: "M10 14a4 4 0 0 0 5.7 0l3-3a4 4 0 0 0-5.7-5.7l-1 1M14 10a4 4 0 0 0-5.7 0l-3 3a4 4 0 0 0 5.7 5.7l1-1", x: "M6 6l12 12M18 6 6 18",
  ext: "M14 4h6v6M20 4l-9 9M18 14v5a1 1 0 0 1-1 1H5a1 1 0 0 1-1-1V7a1 1 0 0 1 1-1h5", check: "M5 12l5 5 9-10", chevl: "M15 6l-6 6 6 6M20 6l-6 6 6 6", chevr: "M9 6l6 6-6 6M4 6l6 6-6 6", pulse: "M3 12h4l3 7 4-14 3 7h4",
  edit: "M4 20h4L19 9l-4-4L4 16Z", back: "M15 18l-6-6 6-6", server: "M4 5h16v6H4Z M4 13h16v6H4Z M8 8h.01M8 16h.01",
  grid: "M4 4h7v7H4Z M13 4h7v7h-7Z M4 13h7v7H4Z M13 13h7v7h-7Z", list: "M8 6h12M8 12h12M8 18h12M4 6h.01M4 12h.01M4 18h.01",
  pause: "M8 5v14M16 5v14", up: "M12 19V5m0 0-6 6m6-6 6 6", drag: "M9 6h.01M15 6h.01M9 12h.01M15 12h.01M9 18h.01M15 18h.01", gauge: "M4 18a8 8 0 1 1 16 0M12 18l4-6",
  save: "M12 4v10m0 0-4-4m4 4 4-4M4 15v4a1 1 0 0 0 1 1h14a1 1 0 0 0 1-1v-4", more: "M5 12h.01M12 12h.01M19 12h.01", info: "M12 21a9 9 0 1 0 0-18 9 9 0 0 0 0 18Z M12 11v5M12 8h.01",
  copy: "M9 9h10v11H9Z M5 15V4h10", chevd: "M6 9l6 6 6-6",
};
function icon(name, cls = "i") {
  const s = document.createElementNS("http://www.w3.org/2000/svg", "svg");
  s.setAttribute("viewBox", "0 0 24 24"); s.setAttribute("class", cls);
  for (const d of ICONS[name].split(" M").map((p, i) => (i ? "M" + p : p))) {
    const p = document.createElementNS("http://www.w3.org/2000/svg", "path"); p.setAttribute("d", d); s.append(p);
  }
  return s;
}

const GB = 1e9;
// nOf: a count and its word, one or many ("1 file", "2 files")
const nOf = (n, one, many = one + "s") => `${(n || 0).toLocaleString()} ${n === 1 ? one : many}`;
function fmtBytes(n, digits = 1) {
  if (n == null) return "—";
  const u = [["TB", 1e12], ["GB", 1e9], ["MB", 1e6], ["KB", 1e3]];
  for (const [s, v] of u) if (Math.abs(n) >= v) return (n / v).toFixed(n / v >= 100 ? 0 : digits) + " " + s;
  return Math.round(n) + " B";   // a rate under 1 KB/s comes as a fraction
}
const fmtRate = (r) => (r > 0 ? fmtBytes(r) + "/s" : "—");
function fmtEta(s) {
  if (!s || !isFinite(s)) return "—";
  s = Math.round(s); const hh = Math.floor(s / 3600), mm = Math.floor((s % 3600) / 60);
  return hh ? `${hh}h ${mm}m` : mm ? `${mm}m ${s % 60}s` : `${s}s`;
}
function ago(t) {
  if (!t) return "—";
  const s = Date.now() / 1000 - t;
  if (s < 60) return "just now"; if (s < 3600) return `${Math.floor(s / 60)} min ago`;
  if (s < 86400) return `${Math.floor(s / 3600)} h ago`; return new Date(t * 1000).toLocaleDateString();
}
const pct = (a, b) => (b ? Math.min(100, (100 * a) / b) : 0);
// webLink: a link from an imported list is followed only when it's a web page (http or https)
const webLink = (u) => typeof u === "string" && /^https?:\/\/[^\s]+$/i.test(u.trim());

async function api(path, opts = {}) {
  const o = { method: opts.method || (opts.body !== undefined ? "POST" : "GET"), headers: {}, credentials: "same-origin", signal: opts.signal };
  if (opts.body !== undefined) { o.headers["Content-Type"] = "application/json"; o.body = JSON.stringify(opts.body); }
  const r = await fetch("/api" + path, o);
  let data = null;
  try { data = await r.json(); } catch { /* empty body */ }
  if (!r.ok) {
    const d = (data && data.detail) || {};
    const e = new Error(d.message || (typeof d === "string" ? d : r.statusText));
    e.code = d.error; e.status = r.status;
    if (r.status === 401 && d.error === "login") { location.hash = "#/login"; }
    throw e;
  }
  return data;
}

const cap = (s) => (s ? s.charAt(0).toUpperCase() + s.slice(1) : s);
// toast: a short message in the corner; action { label, run } or { label, href } adds a button
function toast(msg, kind = "", action = null) {
  const t = h("div", { class: "toast " + kind }, h("span", {}, typeof msg === "string" ? cap(msg) : msg),
    action ? h(action.href ? "a" : "button", { class: "btn sm ghost tact", href: action.href || null,
      onclick: () => { t.remove(); if (action.run) action.run(); } }, action.label) : null);
  $("#toasts").append(t); setTimeout(() => t.remove(), action ? 9000 : kind === "bad" ? 7000 : 3800);
}
const fail = (e) => toast(e.message || String(e), "bad");

// modal: a dialog. actions: { label, kind, run, ref } -- run returning false keeps it open,
// ref(button) hands over the button. Enter in a one-line field runs the primary action.
function modal({ title, body, actions = [], wide = false, onclose }) {
  let open = true;
  const close = () => { if (!open) return; open = false; back.remove(); document.removeEventListener("keydown", esc); onclose && onclose(); };
  const esc = (ev) => { if (ev.key === "Escape" && back === $("#modal-root").lastElementChild) close(); };
  const buttons = actions.map((a) => {
    const b = h("button", { class: "btn " + (a.kind || ""), type: "button", onclick: async () => {
      if (!a.run) return close();
      b.disabled = true;
      try { if ((await a.run()) !== false) close(); } catch (e) { fail(e); } finally { b.disabled = false; }
    } }, a.label);
    if (a.ref) a.ref(b);
    return b;
  });
  const back = h("div", { class: "modal-back", onmousedown: (ev) => { if (ev.target === back) close(); } },
    h("div", { class: "modal" + (wide ? " wide" : ""), role: "dialog", "aria-label": title,
      onkeydown: (ev) => {
        const t = ev.target;
        if (ev.key !== "Enter" || ev.isComposing || t.tagName !== "INPUT" || ["checkbox", "radio", "button", "file"].includes(t.type)) return;
        const p = [...buttons].reverse().find((b) => b.classList.contains("primary") && !b.disabled);
        if (p) { ev.preventDefault(); p.click(); }
      } },
      h("div", { class: "mh" }, h("h3", {}, title), h("button", { class: "btn ghost icon", onclick: close, title: "Close" }, icon("x"))),
      h("div", { class: "mb" }, body),
      buttons.length ? h("div", { class: "mf" }, buttons) : null));
  $("#modal-root").append(back); document.addEventListener("keydown", esc);
  // the first field in view (one folded away under Options can't take focus), else the main button: Enter works either way
  const f = [...back.querySelectorAll(".mb input:not([type=radio]):not([type=checkbox]),.mb textarea,.mb select")].find((x) => x.getClientRects().length) || back.querySelector(".mf .btn.primary");
  if (f) setTimeout(() => f.focus(), 30);
  return close;
}

// menu: a small list of labelled actions under a button ([label, run, kind] items)
// menu: a list of actions under a button. A click outside or Tab closes it, Escape closes it
// back onto its button, and the arrow keys move between its items (it opens on the first).
function menu(anchor, items) {
  if (typeof openPop !== "undefined" && openPop) openPop.close();
  document.querySelectorAll(".popmenu").forEach((m) => m.remove());
  const r = anchor.getBoundingClientRect();
  let m = null;
  const close = (refocus) => {
    m.remove(); document.removeEventListener("mousedown", away, true); document.removeEventListener("keydown", keys, true);
    if (refocus && anchor.isConnected) anchor.focus();
  };
  const away = (ev) => { if (!m.contains(ev.target)) close(false); };
  const keys = (ev) => {
    if (!m.isConnected) { document.removeEventListener("keydown", keys, true); return; }   // gone with a repaint
    const its = [...m.querySelectorAll(".mi")], i = its.indexOf(document.activeElement);
    if (ev.key === "Escape") { ev.preventDefault(); ev.stopPropagation(); close(true); }
    else if (ev.key === "ArrowDown" || ev.key === "ArrowUp") {
      ev.preventDefault();
      const down = ev.key === "ArrowDown";
      const to = i < 0 ? (down ? 0 : its.length - 1) : (i + (down ? 1 : its.length - 1)) % its.length;
      if (its[to]) its[to].focus();
    } else if (ev.key === "Tab") close(false);
  };
  m = h("div", { class: "popmenu", role: "menu", style: { top: `${r.bottom + 4}px`, right: `${Math.max(8, window.innerWidth - r.right)}px` } },
    items.filter(Boolean).map(([label, run, kind]) => h("button", { class: "mi " + (kind || ""), type: "button", role: "menuitem", onclick: () => { close(false); run(); } }, label)));
  document.body.append(m);
  if (m.getBoundingClientRect().left < 8) { m.style.right = "auto"; m.style.left = "8px"; }   // not past the left edge (phones)
  setTimeout(() => document.addEventListener("mousedown", away, true), 0);
  document.addEventListener("keydown", keys, true);
  const first = m.querySelector(".mi");
  if (first) first.focus({ preventScroll: true });
}

// popover: a small panel under a button (filters and the like); a click outside, Escape or
// the button again closes it
let openPop = null;
function popover(anchor, content) {
  if (openPop) { const again = openPop.anchor === anchor; openPop.close(); if (again) return null; }
  document.querySelectorAll(".popmenu").forEach((m) => m.remove());
  const r = anchor.getBoundingClientRect();
  const m = h("div", { class: "popmenu pop", role: "dialog", style: { top: `${r.bottom + 4}px`, right: `${Math.max(8, window.innerWidth - r.right)}px` } }, content);
  document.body.append(m);
  const close = () => { m.remove(); document.removeEventListener("mousedown", away, true); document.removeEventListener("keydown", esc); if (openPop && openPop.m === m) openPop = null; };
  openPop = { anchor, close, m };
  const away = (ev) => { if (!m.contains(ev.target) && !anchor.contains(ev.target)) close(); };
  const esc = (ev) => { if (ev.key === "Escape") { close(); anchor.focus(); } };
  setTimeout(() => { document.addEventListener("mousedown", away, true); document.addEventListener("keydown", esc); }, 0);
  const f = m.querySelector("select,input,button"); if (f) f.focus();
  return close;
}

// emptyState: the one look for "nothing here yet"
function emptyState(ic, title, text, ...extra) {
  return h("div", { class: "empty" }, ic ? icon(ic) : null, title ? h("h3", {}, title) : null, text ? h("div", { class: "muted" }, text) : null, ...extra);
}

async function copyText(t) {
  try { await navigator.clipboard.writeText(t); toast("Copied", "ok"); }
  catch { modal({ title: "Copy", body: h("input", { class: "input", value: t, readonly: true, onfocus: (ev) => ev.target.select() }) }); }
}
function confirmBox(title, text, label = "OK", kind = "primary") {
  return new Promise((res) => modal({ title, body: h("div", { class: "muted" }, text), onclose: () => res(false),
    actions: [{ label: "Cancel" }, { label, kind, run: () => { res(true); } }] }));
}

const store = {
  get(k, d) { try { const v = localStorage.getItem("usnf." + k); return v == null ? d : JSON.parse(v); } catch { return d; } },
  set(k, v) { try { localStorage.setItem("usnf." + k, JSON.stringify(v)); } catch { /* private mode */ } },
};

// how the site looks, per browser: layout (side | rail), density, theme (system or one of THEMES)
// themes: [id, name, tone]; the console ones are colours only, just for fun
const THEMES = [["dark", "Dark", "dark"], ["light", "Light", "light"],
  ["famicom", "Super Famicom", "light"], ["n64", "N64", "dark"], ["gameboy", "Game Boy", "light"],
  ["gamegear", "Game Gear", "dark"], ["megadrive", "Mega Drive", "dark"], ["dreamcast", "Dreamcast", "light"]];
const toneOf = (t) => (THEMES.find((x) => x[0] === t) || [0, 0, "dark"])[2];
// layout: "side" (the full menu) or "rail" (collapsed to icons); the old menu across the top is gone
// advanced: Settings → Show advanced. Expert settings and details carry the class "adv" and
// stay hidden until it's on (app.css), unless they've been changed from their default.
const UI = { layout: store.get("ui.layout", "side") === "rail" ? "rail" : "side", density: store.get("ui.density", "comfortable"), theme: store.get("ui.theme", "dark"),
  advanced: store.get("ui.advanced", false) === true };
const lightQuery = window.matchMedia ? matchMedia("(prefers-color-scheme: light)") : null;
function applyUI() {
  const r = document.documentElement.dataset;
  r.layout = UI.layout; r.density = UI.density; r.advanced = UI.advanced ? "on" : "off";
  r.theme = UI.theme === "system" ? (lightQuery && lightQuery.matches ? "light" : "dark") : (THEMES.some((x) => x[0] === UI.theme) ? UI.theme : "dark");
  r.tone = toneOf(r.theme);
  const c = $(".side .collapse");
  if (c) {
    const folded = UI.layout === "rail";
    c.title = folded ? "Show the full menu" : "Collapse the menu to icons";
    c.setAttribute("aria-expanded", folded ? "false" : "true");
    put(c, icon(folded ? "chevr" : "chevl"), h("span", {}, "Collapse menu"));
  }
}
function setUI(k, v) { UI[k] = v; store.set("ui." + k, v); applyUI(); }
if (lightQuery) lightQuery.addEventListener("change", () => { if (UI.theme === "system") applyUI(); });
// the menu's collapse button, at its foot
$(".side").append(h("button", { class: "collapse", type: "button", onclick: () => setUI("layout", UI.layout === "rail" ? "side" : "rail") }));
applyUI();

const STATE_CHIP = { queued: "", paused: "warn", planning: "info", downloading: "info", extracting: "info", stopping: "warn",
  completed: "ok", failed: "bad", stopped: "warn" };
const jobLabel = (j) => (j.picked ? `${j.name} — ${j.picked}` : j.name);
const stateChip = (s) => h("span", { class: "chip " + (STATE_CHIP[s] ?? "") }, s);
// Health is one scale, worst to best: Gone (its manifest isn't at your provider any more), Missing
// and Partly missing (a sample of its articles, some or all not there), Found (the manifest is
// there: the light link check), Verified (a sample of its articles all there, checked when it's
// opened). link_ok / gone come from the link check, the others from the sample.
const VERDICT = { available: ["ok", "Verified"], partial: ["warn", "Partly missing"], missing: ["bad", "Missing"], error: ["", "Check failed"], empty: ["", "Empty"],
  link_ok: ["info", "Found"], gone: ["bad", "Gone"] };
function healthChip(hl) {
  if (!hl || !hl.verdict) return h("span", { class: "faint", title: "Not checked yet. Opening the share checks it; so does Check links." }, "—");
  const [k, label] = VERDICT[hl.verdict] || ["", hl.verdict];
  const when = hl.checked_at ? ago(hl.checked_at) : "";
  const title = hl.verdict === "link_ok" ? `Found: the share's manifest is at your provider (${when}). Opening the share checks a sample of its files too, to verify it.`
    : hl.verdict === "gone" ? `Gone: the share's manifest isn't at any of your providers any more (${when}), so the share can't be opened.`
    : hl.verdict === "available" ? `Verified: all ${hl.sampled || ""} sampled articles are at your provider · ${when}`
    : hl.sampled ? `${hl.available} of ${hl.sampled} sampled articles found · ${when}` : "";
  return h("span", { class: `chip ${k} hl-${hl.verdict}`, title }, h("span", { class: "dot" }), label);
}

// ---------------------------------------------------------------- shell
const NAV = [["catalog", "Catalog", "catalog"], ["search", "Search", "search"], ["activity", "Activity", "activity"], ["settings", "Settings", "settings"], ["system", "System", "system"]];
let page = { stop: [] };
function every(ms, fn) { fn(); const t = setInterval(fn, ms); page.stop.push(() => clearInterval(t)); }
function setTitle(text, crumb, href) {
  const c = !crumb ? "" : href ? h("a", { class: "crumb", href }, crumb) : h("span", { class: "crumb" }, crumb);
  $("#title").replaceChildren(c, crumb ? h("span", { class: "crumb" }, " / ") : "", text);
}
function toolbar(...els) { put($("#toolbar"), ...els); }

function buildNav(active) {
  $("#nav").replaceChildren(...NAV.map(([id, label, ic]) => h("a", { href: "#/" + id, class: active === id ? "on" : "", title: label },
    icon(ic), label, id === "activity" ? [h("span", { class: "badge hidden", id: "nav-badge" }), h("span", { class: "badge bad hidden", id: "nav-fail" })] : null)));
  navBadges(lastStatus);   // right away, not at the next poll
}

// failed downloads: the nav and the status bar say how many until Activity has been looked
// at (in this browser); a new failure says so again
const onActivity = () => /^#\/?activity\b/.test(location.hash);
const unseenFailed = (s) => (s && s.failed && s.failed_at > store.get("ui.failSeen", 0) ? s.failed : 0);
function navBadges(s) {
  if (!s) return;
  if (onActivity() && s.failed_at > store.get("ui.failSeen", 0)) store.set("ui.failSeen", s.failed_at);
  const b = $("#nav-badge"); if (b) { b.textContent = s.active; b.classList.toggle("hidden", !s.active); }
  const nf = unseenFailed(s), f = $("#nav-fail");
  if (f) { f.textContent = nf; f.title = `${nOf(nf, "download")} failed`; f.classList.toggle("hidden", !nf); }
  if (!nf) { const c = $(".sb-fail"); if (c) c.remove(); }
}

let lastStatus = null;
let SESSION = {};          // /api/session: local (this browser runs on the usnfetch machine), tray_notify
// the folders downloads go to and the 7-Zip/UnRAR paths change only on the usnfetch machine (guard.go)
const ONLY_HERE = "Only on the machine running usnfetch";
const hereOnly = () => (SESSION.local ? {} : { disabled: true, title: ONLY_HERE });
let seenFinished = null;   // the newest finish time already told about (null: not polled yet)

// "Show in folder": open a download's folder in Explorer (only from the machine running usnfetch)
const revealJob = (id) => api(`/jobs/${id}/reveal`, { body: {} }).catch(fail);

// browser notifications: only when usnfetch can't notify from the Windows tray, and the page
// is out of sight; they need a secure page (this machine, or https)
const canBrowserNotify = () => window.isSecureContext && "Notification" in window;
function browserNotify(title, body) {
  if (SESSION.tray_notify || !document.hidden || !canBrowserNotify() || Notification.permission !== "granted" || !store.get("ui.notify", false)) return;
  try {
    const n = new Notification(title, { body, icon: "/static/icon-idle.png" });
    n.onclick = () => { window.focus(); location.hash = "#/activity"; n.close(); };
  } catch { /* not allowed here */ }
}
function announceFinished(s) {
  const recent = s.recent || [];
  const newest = recent.reduce((a, j) => Math.max(a, j.finished || 0), 0);
  if (seenFinished == null) { seenFinished = newest; return; }   // first look: old news
  const fresh = recent.filter((x) => x.finished > seenFinished).reverse();
  const view = onActivity() ? null : { label: "View", href: "#/activity" };   // (on Activity they're right there)
  // several at once (a provider gone fails the lot): one toast for them, not a stack. The
  // status has the last few only: when all of them are new, there may be more
  const more = recent.length >= 6 && fresh.length === recent.length;
  for (const ok of [true, false]) {
    const list = fresh.filter((j) => j.state === (ok ? "completed" : "failed"));
    if (!list.length) continue;
    const j = list[0], one = list.length === 1 && !more;
    const why = !ok && j.detail && list.every((x) => x.detail === j.detail) ? j.detail : "";
    const head = one ? `${ok ? "Finished" : "Failed"}: ${jobLabel(j)}` : `${list.length}${more ? " or more" : ""} downloads ${ok ? "finished" : "failed"}`;
    toast(head + (why ? " — " + why : ""), ok ? "ok" : "bad", view);
    browserNotify(one ? `Download ${ok ? "finished" : "failed"}` : head, (one ? jobLabel(j) : list.map((x) => jobLabel(x)).join(", ")) + (why ? ": " + why : ""));
  }
  for (const j of fresh) if (page.onJobDone) page.onJobDone(j);
  seenFinished = Math.max(seenFinished, newest);
}
async function pollStatus() {
  try {
    const s = await api("/status"); lastStatus = s;
    announceFinished(s);
    const th = s.throttle || {};
    // the app icon follows the state: red while downloading, grey while paused
    const look = th.paused ? "paused" : s.running > 0 ? "busy" : "idle";
    const src = `/static/icon-${look}.png`;
    if ($("#logo") && !$("#logo").src.endsWith(src)) { $("#logo").src = src; $("#favicon").href = src; }
    navBadges(s);   // (first: on Activity, failures count as seen)
    renderStatusBar(s, look);
    $("#ver").textContent = "v" + s.version;
  } catch { /* login page or offline */ }
}

// the status bar at the bottom of every page: the transfer in progress, speed, queue, free space, pause
const RUNNING = new Set(["planning", "downloading", "extracting", "stopping"]);
function renderStatusBar(s, look) {
  const bar = $("#statusbar"); if (!bar) return;
  const th = s.throttle || {};
  const jobs = s.transfer || [];   // the first 4 jobs, running ones first: the counts come from the whole queue
  const running = jobs.filter((j) => RUNNING.has(j.state));
  const cur = running[0];
  const nRunning = s.running ?? running.length;
  const held = s.paused ?? jobs.filter((j) => j.state === "paused").length;   // paused one by one: not "waiting to start"
  const waiting = Math.max(0, (s.active || 0) - nRunning - held);
  const p = cur && cur.size ? pct(cur.bytes, cur.size) : 0;
  // a share's index being fetched (a job's, or a share being opened, when no job runs)
  // (paused: the bar says so, whatever still runs)
  const opening = s.opening || [], open1 = !cur && !th.paused ? opening[0] : null;
  const idx = th.paused ? null : cur ? cur.index : open1;
  let main, href = "#/activity";
  if (th.paused) {
    main = [h("b", {}, throttleText(th)), h("span", { class: "faint" }, s.active ? `${s.active} waiting in the queue` : "nothing waiting")];
  } else if (cur) {
    const checking = cur.state === "planning" && /^(verifying|checking)/.test(cur.current || "");
    const verb = checking ? "Checking" : { planning: "Preparing", downloading: /^verifying/.test(cur.phase || "") ? "Verifying" : "Downloading", extracting: "Extracting", stopping: "Stopping" }[cur.state] || cur.state;
    const fp = cur.file_pos && cur.file_pos[1] > 1 ? `file ${cur.file_pos[0].toLocaleString()} of ${cur.file_pos[1].toLocaleString()}` : "";
    main = [h("span", { class: "sb-verb" }, verb), h("b", { class: "sb-name", title: jobLabel(cur) }, jobLabel(cur)),
      cur.state === "planning" && !cur.current ? h("span", { class: "faint" }, cur.index ? (cur.index.saving ? "saving its index" : "downloading its index") : "loading the share index…") : null,
      fp ? h("span", { class: "faint nowrap sb-fp adv" }, fp) : null,   // these two change every second
      cur.current ? h("span", { class: "faint sb-file adv", title: cur.current }, cur.current) : null,
      nRunning > 1 ? h("span", { class: "chip plain" }, `+${nRunning - 1} more running`) : null];
  } else if (open1) {
    href = "#/share/" + open1.id;
    main = [h("span", { class: "sb-verb" }, open1.rest ? "Fetching" : "Opening"), h("b", { class: "sb-name", title: open1.title }, open1.title || "a share"),
      h("span", { class: "faint" }, open1.saving ? "saving its index" : open1.rest ? "the rest of its index" : "downloading its index"),
      opening.length > 1 ? h("span", { class: "chip plain" }, `+${opening.length - 1} more`) : null];
  } else {
    main = [h("b", {}, waiting ? `${waiting} queued` : "Idle"), h("span", { class: "faint" }, waiting ? "waiting to start" : "nothing downloading"),
      held ? h("span", { class: "faint" }, `· ${held} paused in Activity`) : null];
  }
  const progBar = (done, size, eta) => {
    const q = size ? pct(done, size) : 0;
    return h("div", { class: "sb-prog" }, h("div", { class: "bar" }, h("i", { style: { width: q + "%" } })),
      h("div", { class: "sb-pline" }, h("b", {}, q.toFixed(1) + "%"), h("span", { class: "sb-of" }, ` · ${fmtBytes(done)} of ${fmtBytes(size)}`),
        eta ? [" · ETA ", h("b", {}, fmtEta(eta))] : null));
  };
  const prog = cur && cur.state === "downloading" ? progBar(cur.bytes, cur.size, cur.eta)
    : idx && !idx.saving ? progBar(idx.done, idx.total, idx.rate > 0 ? (idx.total - idx.done) / idx.rate : 0) : null;
  putLive(bar,
    h("img", { class: "sb-icon", src: `/static/icon-${look}.png`, alt: "" }),
    h("a", { class: "sb-main", href, title: open1 ? "Open this share" : "Open Activity" }, main),
    prog,
    h("div", { class: "sb-stats" },
      unseenFailed(s) ? h("a", { class: "chip bad sb-fail", href: "#/activity", title: "Open Activity: History has Retry failed" }, `${unseenFailed(s)} failed`) : null,
      th.paused ? null : h("span", { class: "sb-speed", title: th.limit ? `Limited to ${fmtRate(th.limit)}` : "Download speed" },
        icon("download"), h("b", {}, s.speed > 0 ? fmtRate(s.speed) : "0 B/s"), th.limit ? h("span", { class: "faint" }, " / " + fmtRate(th.limit)) : null),
      cur && waiting ? h("span", { class: "sb-queue" }, h("b", {}, waiting), " queued") : null,
      s.disk && s.disk.free != null ? h("span", { class: "sb-free", title: s.disk.path }, h("b", {}, fmtBytes(s.disk.free)), " free") : null),
    th.disk ? h("span", { class: "chip warn", title: "Downloads carry on by themselves once there's room (Settings → Downloads)" }, "free up space")
      : h("button", { class: "btn sm " + (th.paused ? "primary" : "ghost"), title: th.paused ? "Resume downloads" : "Pause downloads",
        onclick: (ev) => { ev.stopPropagation(); (th.paused ? resumeAll() : pausePrompt()).catch(fail); } }, icon(th.paused ? "play" : "pause"), h("span", { class: "sb-btxt" }, th.paused ? "Resume" : "Pause")));
  bar.className = "statusbar " + look;
  document.title = cur && cur.state === "downloading" ? `${p.toFixed(0)}% · ${fmtRate(s.speed)} — usnfetch`
    : idx ? (idx.saving ? "Saving index — usnfetch" : `Index ${pct(idx.done, idx.total).toFixed(0)}% · ${fmtRate(s.speed)} — usnfetch`) : th.paused ? "Paused — usnfetch" : "usnfetch";
}

const ROUTES = { catalog: pageCatalog, search: pageSearch, share: pageShare, activity: pageActivity, settings: pageSettings, system: pageSystem, login: pageLogin, setup: pageSetup };
async function route() {
  page.stop.forEach((f) => f()); page = { stop: [] };
  document.querySelectorAll(".popmenu").forEach((m) => m.remove());
  const parts = location.hash.replace(/^#\/?/, "").split("/");
  const name = ROUTES[parts[0]] ? parts[0] : "catalog";
  buildNav(name === "share" ? "catalog" : name);
  $("#view").replaceChildren(); toolbar();
  try { await ROUTES[name](parts.slice(1)); } catch (e) { if (e.status !== 401) { fail(e); } }
}

// ---------------------------------------------------------------- login
async function pageLogin() {
  setTitle("Log in");
  const pw = h("input", { class: "input", type: "password", placeholder: "Password", autocomplete: "current-password" });
  const go = async (ev) => {
    ev && ev.preventDefault();
    try { await api("/login", { body: { password: pw.value } }); location.hash = "#/catalog"; } catch (e) { fail(e); pw.select(); }
  };
  $("#view").append(h("div", { class: "center" }, h("form", { class: "panel login", onsubmit: go },
    h("h2", {}, "usnfetch"), h("div", { class: "muted" }, "Enter the web password set on the machine running usnfetch."),
    pw, h("button", { class: "btn primary", type: "submit" }, "Log in"))));
  pw.focus();
}

// ---------------------------------------------------------------- catalog
// no provider yet: say so, with the way to add one (instead of a page that can only fail)
function noProviderDialog() {
  modal({ title: "No Usenet provider yet", body: h("div", { class: "muted" }, "usnfetch reads shares from your own Usenet account. Add your provider first: it takes a minute."),
    actions: [{ label: "Not now" }, { label: "Add a provider", kind: "primary", run: () => { location.hash = "#/setup/providers"; } }] });
}
const needsProvider = () => !!(lastStatus && lastStatus.needs_setup);

async function openShare(body) {
  if (needsProvider()) { noProviderDialog(); return; }
  const s = await api("/shares/open", { body });
  if (body.link) store.set("link." + s.id, body.link);
  location.hash = "#/share/" + s.id;
}

// thinking: "working on it" while a share opens, in place of its raw log (that's on the System
// page): a text-mode progress bar in the icon's style, block characters with the sparkle, in
// the theme's colours, as wide as the room it has. It fills as far as is known (downloading
// the index), with a shine running along; while that isn't known, a dithered comet sweeps
// across like the icon's swoosh. el.update(share) moves it along; it stops by itself once
// it's off the page.
const ANSI_SPIN = "⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏", ANSI_COMET = "░▒▓██▓▒░";
function thinking() {
  const spin = h("span", { class: "an-spin", "aria-hidden": "true" }, ANSI_SPIN[0]);
  const text = h("span", { class: "an-text" }, "Finding the share on Usenet");
  const bar = h("span", { class: "an-cells" });
  const pctEl = h("span", { class: "an-pct" });
  const line = h("div", { class: "an-bar", "aria-hidden": "true" }, bar, pctEl);
  const stat = h("div", { class: "an-stat" });   // while its index downloads: how much, how fast, how long
  const sub = h("div", { class: "an-sub faint small" });
  const el = h("div", { class: "thinking ansi", role: "status", "aria-live": "polite" },
    h("div", { class: "an-line" }, h("span", { class: "an-star", "aria-hidden": "true" }, "✦"), spin, text), line, stat, sub);
  const still = matchMedia("(prefers-reduced-motion: reduce)").matches;
  let pct = null, frame = 0, seen = false, cols = 34, cw = 0;
  // fit: as many cells as the line has room for, next to the caps and a "100%"
  const fit = () => {
    if (!cw) {   // a cell's width: the block characters' own (the font may borrow them from another)
      const probe = h("span", { class: "an-cells", style: { position: "absolute", visibility: "hidden" } }, "░".repeat(20));
      line.append(probe);
      cw = probe.getBoundingClientRect().width / 20;
      probe.remove();
    }
    const room = line.clientWidth - pctEl.getBoundingClientRect().width - parseFloat(getComputedStyle(line).columnGap || "0");
    if (cw > 0 && room > 0) cols = Math.max(8, Math.floor(room / cw) - 2);
  };
  const sized = new ResizeObserver(() => { const was = cols; fit(); if (cols !== was) draw(); });
  sized.observe(line);
  const draw = () => {
    const cells = [];
    if (pct == null) {
      const n = ANSI_COMET.length, at = still ? (cols - n) >> 1 : (frame % (cols + n)) - n;
      for (let i = 0; i < cols; i++) cells.push(i - at >= 0 && i - at < n ? [ANSI_COMET[i - at], "hot"] : ["░", "dim"]);
    } else {
      const full = Math.round((pct / 100) * cols), shine = still ? -1 : frame % (full + 8);
      for (let i = 0; i < cols; i++) {
        cells.push(i < full ? [i === shine ? "▓" : "█", i === shine ? "hot" : "fill"] : i === full ? ["▓▒░▒"[still ? 0 : frame % 4], "hot"] : ["░", "dim"]);
      }
    }
    const runs = [];   // one span per run of a kind
    for (const [ch, k] of cells) {
      const last = runs[runs.length - 1];
      if (last && last.k === k) last.s += ch; else runs.push({ k, s: ch });
    }
    bar.replaceChildren(h("span", { class: "an-cap" }, "▐"), ...runs.map((r) => h("span", { class: "an-" + r.k }, r.s)), h("span", { class: "an-cap" }, "▌"));
    pctEl.textContent = pct == null ? "" : String(pct).padStart(3) + "%";
    spin.textContent = ANSI_SPIN[frame % ANSI_SPIN.length];
  };
  const tick = setInterval(() => {
    if (el.isConnected) seen = true;
    else if (seen || frame > 200) { clearInterval(tick); sized.disconnect(); return; }
    frame++;
    if (!still || frame % 10 === 0) draw();
  }, 90);
  const t0 = Date.now();
  el.update = (s) => {
    const p = sharePhase(s);
    if (text.textContent !== p.text) text.textContent = p.text;
    pct = p.pct == null ? null : Math.max(0, Math.min(100, p.pct));
    stat.textContent = s && s.progress && pct != null ? indexLine(s.progress) : "";
    sub.textContent = Date.now() - t0 > 8000 ? "Big shares take a few seconds per TB the first time. After that they open straight away." : "";
    draw();
  };
  draw();
  return el;
}

// indexLine: how far a share's index download is, in words ("1.2 GB of 2.9 GB · 24 MB/s · 1m 5s left")
function indexLine(pr) {
  return `${fmtBytes(pr.done)} of ${fmtBytes(pr.total)}` + (pr.rate > 0 ? ` · ${fmtRate(pr.rate)} · ${fmtEta((pr.total - pr.done) / pr.rate)} left` : "");
}

// sharePhase: what a share being opened is up to, in words (and how far, when that's known),
// from the latest line of its log.
function sharePhase(s) {
  const l = (((s && s.log) || []).slice(-1)[0] || "").replace(/^\[[^\]]*\]\s*/, "");
  const m = l.match(/\((\d+)%\)/);
  const pr = s && s.progress, pct = pr ? Math.min(100, Math.floor((100 * pr.done) / pr.total)) : m ? +m[1] : null;   // bytes of it, as they arrive
  if (/finishing the index file/.test(l)) return { text: "Saving its index" };
  if (s && s.fetching) return { text: "Fetching the rest of its index", pct };
  if (/articles fetched|shard \d+\/\d+/.test(l)) return { text: "Downloading its index", pct: pct ?? 0 };
  if (/^core index: \d+ (shards|part)/.test(l)) return { text: "Downloading its index", pct: pr ? pct : 0 };
  if (/converting/.test(l)) return { text: "Updating its saved index (only this once)" };
  if (/cached in|(opened|unzipped) the saved file list/.test(l)) return { text: "Opening its saved index" };   // not "could not unzip the saved file list"
  // after a saved index, only what's in it is left to work out (games, BIOS files), and only
  // the first time; after a fresh one, its folders are sorted out first
  const saved = () => s.log.some((x) => /cached in|(opened|unzipped) the saved file list/.test(x));   // only with a line in l: s.log has it
  if (/indexed in|pool entries/.test(l)) return { text: saved() ? "Working out what's in it" : "Sorting out its folders" };
  if (/folder tree:/.test(l)) return { text: "Working out what's in it" };
  if (/^share:|^signature:/.test(l)) return { text: "Checking who shared it" };
  if (/checking availability/.test(l)) return { text: "Nearly there" };
  return { text: "Finding the share on Usenet" };
}

// prepareShare opens a share for its download review, with a small progress dialog while
// its index loads; resolves the ready share, or null (cancelled, password, or a problem shown)
async function prepareShare(body, title) {
  if (needsProvider()) { noProviderDialog(); return null; }
  const s0 = await api("/shares/open", { body });
  if (body.link) store.set("link." + s0.id, body.link);
  if (s0.state === "ready") return s0;
  return new Promise((resolve) => {
    let done = false, t = null;
    const th = thinking();
    th.update(s0);
    const finish = (v) => { if (done) return; done = true; clearInterval(t); close(); resolve(v); };
    // Stop gives up its index download (closes the share); Close leaves it opening in the background
    const close = modal({ title: "Getting it ready", body: [h("div", { class: "muted" }, "Opening ", h("b", {}, title || s0.title || "the share"), "."), th,
      h("div", { class: "faint small" }, "It carries on if you close this.")],
      actions: [{ label: "Stop", run: () => api(`/shares/${s0.id}/close`, { body: {} }).catch(() => {}) }, { label: "Close", kind: "primary" }], onclose: () => finish(null) });
    t = setInterval(async () => {
      let s; try { s = await api("/shares/" + s0.id); } catch (e) { if (!done) fail(e); finish(null); return; }
      if (done) return;
      th.update(s);
      if (s.state === "loading") return;
      if (s.state === "ready") return finish(s);
      finish(null);
      if (s.state === "password") location.hash = "#/share/" + s.id;
      else if (s.error_code === "no_provider") noProviderDialog();
      else modal({ title: "Can't open this share", body: h("div", { class: "note bad" }, cap(s.error)), actions: [{ label: "Close", kind: "primary" }] });
    }, 700);
  });
}

// lookInside: opens catalog builds one at a time to learn what's in them (games and BIOS files,
// for Search and the catalog), then closes each again unless it was open already. The first
// time, each fetches its index from Usenet (about 100 MB per TB of build) and keeps it.
// onStep(i, n, entry) before each; stop() true stops after the current one. Resolves to how
// many it looked inside.
async function lookInside(entries, onStep, stop) {
  const wait = (ms) => new Promise((r) => setTimeout(r, ms));
  let open = new Set();
  try { open = new Set((await api("/shares")).map((s) => s.id)); } catch { /* none open */ }
  let n = 0;
  for (let i = 0; i < entries.length && !(stop && stop()); i++) {
    if (onStep) onStep(i, entries.length, entries[i]);
    let s;
    try { s = await api("/shares/open", { body: { catalog_id: entries[i].id } }); } catch { continue; }
    // until it's open and its availability checked (2 minutes at most for that); Stop stops waiting
    for (let t = 0; (s.state === "loading" && t < 3600) || (s.state === "ready" && s.checking && t < 120); t++) {
      if (stop && stop()) break;
      await wait(1000);
      try { s = await api("/shares/" + s.id); } catch { break; }
    }
    if (s.state === "ready") n++;
    if (!open.has(s.id)) await api(`/shares/${s.id}/close`, { body: {} }).catch(() => {});
  }
  return n;
}
// the index a build's first opening fetches: about 100 MB per TB
const indexGuess = (entries) => entries.reduce((a, e) => a + ((e.share && e.share.size) || e.listed_size || 0), 0) / 1e4;
const lookInsideText = (list) => { const idx = indexGuess(list);
  return `usnfetch opens ${list.length === 1 ? "the build" : `the ${list.length} builds`} one at a time to see what's in ${list.length === 1 ? "it" : "them"}. ` +
    `The first time, each fetches its index from Usenet${idx ? ` (about ${fmtBytes(idx)} in all)` : ""} and keeps it, so it opens in seconds from then on. Nothing goes to your download folder.`; };
// lookInsideDialog: lookInside with a dialog to follow it and stop it
async function lookInsideDialog(list, after) {
  if (needsProvider()) { noProviderDialog(); return; }
  if (!(await confirmBox("Look inside", lookInsideText(list), "Look inside"))) return;
  let stop = false;
  const line = h("div", {}, "Starting…");
  const close = modal({ title: "Looking inside", body: [h("div", { class: "note cover" }, h("span", { class: "spin" }), line),
    h("div", { class: "faint small" }, "It carries on if you close this.")], actions: [{ label: "Stop", run: () => { stop = true; } }, { label: "Close", kind: "primary" }] });
  const n = await lookInside(list, (i, all, e) => { line.textContent = `${i + 1} of ${all}: ${e.title}`; }, () => stop);
  close();
  toast(`Looked inside ${n} build${n === 1 ? "" : "s"}`, "ok");
  if (after) after();
}

// importDialog: paste or pick a list, see what it adds and what it would change, then import
function importDialog(after) {
  const name = h("input", { class: "input", placeholder: "Source name (optional)" });
  const text = h("textarea", { class: "input", rows: 9, placeholder: "Paste text with usn:// links, or pick a file above (a .txt list, CSV, saved web page…)" });
  const file = h("input", { type: "file", accept: ".txt,.csv,.html,.htm,.md,.json,text/*", onchange: async () => {
    const f = file.files[0]; if (!f) return; text.value = await f.text(); if (!name.value) name.value = f.name; preview = null; showPreview(); } });
  const pv = h("div", { class: "hidden" });
  const err = h("div", { class: "fstate bad hidden" });
  let preview = null, overwrite = false, go = null;
  text.addEventListener("input", () => { preview = null; showPreview(); });
  function showPreview() {
    err.classList.add("hidden");
    if (go) go.textContent = preview ? "Import" : "Next";
    pv.classList.toggle("hidden", !preview);
    if (!preview) return;
    const p = preview, ch = p.changes || [];
    const ow = h("input", { type: "checkbox", checked: overwrite, onchange: () => { overwrite = ow.checked; } });
    put(pv, h("div", { class: "note" }, h("b", {}, `${p.found.toLocaleString()} link${p.found === 1 ? "" : "s"}: `),
      `${p.added.toLocaleString()} new`, p.filled ? ` · ${p.filled.toLocaleString()} known ones get missing details filled in` : "",
      ch.length ? ` · ${ch.length.toLocaleString()} known one${ch.length === 1 ? " is" : "s are"} listed differently` : p.added ? "" : " · nothing new"),
      ch.length ? h("div", { class: "changes" }, ch.slice(0, 50).map((c) => h("div", { class: "chg" }, h("b", {}, c.title),
        c.fields.map((f) => h("div", { class: "muted small" }, `${f.field}: `, h("s", {}, f.from), " → ", f.to)))),
        ch.length > 50 ? h("div", { class: "faint small" }, `and ${ch.length - 50} more`) : null) : null,
      ch.length ? h("label", { class: "check" }, ow, `Use the new details for ${ch.length === 1 ? "that entry" : `those ${ch.length} entries`} (otherwise they stay as they are)`) : null);
  }
  modal({ title: "Import a link list", wide: true, body: [h("div", { class: "muted" }, "Any text with usn:// links works. The exported layout (SOURCE / title [size] / SKU / label / link) keeps titles, sizes and sources. Importing a list again adds what's new and never blanks out what the catalog knows."), file, text, name, err, pv],
    actions: [{ label: "Cancel" }, { label: "Next", kind: "primary", ref: (b) => { go = b; }, run: async () => {
      const body = { text: text.value, name: name.value || "import" };
      if (!preview) {
        try { preview = await api("/catalog/import", { body: { ...body, preview: true } }); }
        catch (e) { err.textContent = cap(e.message); err.classList.remove("hidden"); return false; }
        if (preview.changes.length || !preview.added) { showPreview(); return false; }   // something to look at first
      }
      const r = await api("/catalog/import", { body: { ...body, overwrite } });
      const parts = [`${r.added} new`, r.filled ? `${r.filled} filled in` : "", r.changed ? `${r.changed} changed` : "", r.kept ? `${r.kept} kept as they were` : ""].filter(Boolean);
      toast(`Imported ${r.found} link${r.found === 1 ? "" : "s"}: ${parts.join(", ")}`, "ok", r.undo ? { label: "Undo", run: async () => {
        try { await api("/catalog/undo", { body: {} }); toast("Import undone", "ok"); after && after(); } catch (e) { fail(e); }
      } } : null);
      after && after();
    } }] });
}

function openLinkDialog() {
  const link = h("textarea", { class: "input", rows: 4, placeholder: "usn://…" });
  const err = h("div", { class: "fstate bad hidden" });
  link.addEventListener("input", () => err.classList.add("hidden"));
  modal({ title: "Open a share link", body: [h("div", { class: "muted" }, "Browse a share, check that it is complete and pick what you want. You can add it to the catalog from its page."), link, err],
    actions: [{ label: "Cancel" }, { label: "Open", kind: "primary", run: async () => {
      const v = link.value.trim();
      if (!v) { err.textContent = "Paste a usn:// link first."; err.classList.remove("hidden"); return false; }
      try { await openShare({ link: v }); }
      catch (e) { err.textContent = cap(e.message); err.classList.remove("hidden"); return false; }
    } }] });
}

// spaceNote: what happens when a download is bigger than the free space. With Keep free on,
// downloads pause before the drive fills and carry on once there's room; with it off, the
// job fails when it starts. Bigger than the whole drive, it can't fit at all. listed: the
// size is only the list's (real one unknown yet); several: shares, each queued on its own.
const tooBig = (need, plan) => plan.total != null && need > plan.total;
function spaceNote(need, plan, listed, several) {
  const keep = plan.min_free_gb || 0, more = fmtBytes(need - plan.free);
  const by = listed ? "By the sizes in your list, that's" : "That's";
  if (tooBig(need, plan)) {
    const by2 = fmtBytes(need) === fmtBytes(plan.total) ? `: ${fmtBytes(need - plan.total)} too big` : "";   // a drive-sized disk image
    return h("div", { class: "note bad" }, `${by} ${fmtBytes(need)}${several ? " in all" : ""}, more than the whole drive ${plan.complete_dir} is on holds (${fmtBytes(plan.total)}${by2}), so ` +
      (several ? "they can't all be there at once. Queue fewer of them, or" : plan.files === 1 ? "it can't fit there. To download it," : "it can't fit there. Pick less of it on the build's page (Pick systems, or tick folders), or") +
      " set a download folder on a bigger drive in Settings → Downloads.");
  }
  return keep > 0
    ? h("div", { class: "note warn" }, `${by} ${more} more than the ${fmtBytes(plan.free)} free in ${plan.complete_dir}. It starts anyway: downloads pause when ${keep} GB is left and carry on once you make room.` +
        (listed ? " Each share's real size shows once it's opened or starts." : ""))
    : h("div", { class: "note bad" }, `${by} ${more} more than the ${fmtBytes(plan.free)} free in ${plan.complete_dir}. With Keep free off (Settings → Downloads), the job fails when it starts unless space is freed first.`);
}

// reviewShares: the review of whole shares (from the catalog, or pasted links), before they are
// queued: sizes against free space, folders, archives, files already there.
// src: { ids } (catalog entries) or { links }.
async function reviewShares(src, done) {
  const plan = src.ids ? await api("/catalog/plan", { body: { ids: src.ids } }) : await api("/jobs/plan", { body: { text: src.links.join("\n") } });
  const items = plan.items;
  if (!items.length) { toast("Nothing to queue"); return; }
  // gone: the share's manifest is at none of your providers (checked just now), so its download
  // would fail; those are left out
  const ok = items.filter((it) => !it.gone), goneN = items.length - ok.length;
  const size = ok.reduce((a, it) => a + (it.size || 0), 0), unknown = ok.filter((it) => it.size == null).length;
  let mode = plan.extract_default, existing = "skip";
  const list = h("div", { class: "rv-list" });
  const showList = () => put(list, items.map((it) => h("div", { class: "rv-item" },
    h("div", { class: "rv-t" }, h("b", {}, it.title),
      it.gone ? h("span", { class: "chip bad", title: "The share's manifest isn't at any of your providers any more, so it can't be downloaded. Left out." }, "gone from your provider") : null,
      it.active_jobs && it.active_jobs.length ? h("span", { class: "chip info" }, "already " + it.active_jobs[0].state) : null,
      it.folder_exists ? h("span", { class: "chip warn", title: it.out_dir }, "folder already there") : null),
    h("div", { class: "rv-s muted small" }, it.size != null ? (it.size_listed ? `listed as ${fmtBytes(it.size)}` : fmtBytes(it.size)) : "size known once it starts",
      " · ", h("span", { class: "mono" }, [plan.complete_dir, it.name_known ? safeSeg(it.name) : "<the share's folder name>"].join(plan.sep))))));
  showList();
  const over = plan.free != null && size > plan.free;
  const anyThere = items.some((it) => it.folder_exists);
  const choice = (name, cur, opts, set) => h("div", { class: "choices" }, opts.map(([v, label, help]) => h("label", { class: "choice" },
    h("input", { type: "radio", name, value: v, checked: v === cur, onchange: () => set(v) }),
    h("div", {}, h("div", { class: "cl" }, label, name === "xmode" && v === plan.extract_default ? h("span", { class: "chip plain" }, "default") : null), h("div", { class: "ch" }, help)))));
  const optSum = h("span", { class: "faint" });
  const showOpt = () => { optSum.textContent = [{ off: "archives kept as they are", sets: "RAR and multi-part sets extracted", all: "every archive extracted" }[mode],
    anyThere ? { skip: "files already there skipped", verify: "files already there checked", redownload: "files already there downloaded again" }[existing] : null].filter(Boolean).join(" · "); };
  showOpt();
  modal({ title: items.length === 1 ? "Download " + items[0].title : `Download ${items.length} shares`, wide: true, body: [
    goneN ? h("div", { class: "note bad" }, goneN === items.length
      ? (items.length === 1 ? "This share is gone from your provider (its manifest isn't there any more), so it can't be downloaded."
        : "All of these shares are gone from your provider (their manifests aren't there any more), so none can be downloaded.")
      : `${goneN} of these ${goneN === 1 ? "share is" : "shares are"} gone from your provider (the manifest isn't there any more) and will be left out.`) : null,
    h("div", { class: "facts" },
      h("div", {}, h("div", { class: "k" }, "Shares"), h("div", { class: "v" }, ok.length.toLocaleString())),
      h("div", {}, h("div", { class: "k" }, "Size"), h("div", { class: "v" }, size || !unknown ? fmtBytes(size) + (unknown ? " +" : "") : "—"),
        unknown ? h("div", { class: "faint small" }, `${unknown} not opened yet: their size shows once they start`) : null),
      h("div", {}, h("div", { class: "k" }, "Free space"), h("div", { class: "v" + (over ? " warn" : "") }, plan.free != null ? fmtBytes(plan.free) : "—"))),
    over ? spaceNote(size, plan, ok.some((it) => it.size_listed), ok.length > 1) : null,
    h("div", {}, h("div", { class: "k2" }, "Files go to"), list),
    // archives and files already there are rarely changed: under Options, which says what they're set to
    h("details", { class: "more opts" }, h("summary", {}, "Options · ", optSum),
      h("div", { class: "stack tight" },
        h("div", {}, h("div", { class: "k2" }, "Archives", h("span", { class: "muted" }, " · counted when each download starts")),
          choice("xmode", mode, [["off", "Don't extract", "Keep every file exactly as it was shared."],
            ["sets", "RAR and multi-part sets only", "Single .zip and .7z files stay zipped, so ROM, BIOS and asset packs keep working."],
            ["all", "Everything", "Also unpack every single .zip and .7z."]], (v) => { mode = v; showOpt(); })),
        anyThere ? h("div", {}, h("div", { class: "k2" }, "Files already there", h("span", { class: "muted" }, " · some of these folders exist in your download folder")),
          choice("xexist", existing, [["skip", "Skip them", "A file that's there counts as done. One that's changed since (a game list the front-end rewrote, settings you edited) is kept as it is."],
            ["verify", "Check them first", "Compare each one's SHA-256 with the share and download only what differs: a changed one is replaced."],
            ["redownload", "Download everything again", "Overwrite what is there."]], (v) => { existing = v; showOpt(); })) : null)),
  ], actions: !ok.length ? [{ label: "Close" }] : ok.length === 1 && !unknown && tooBig(size, plan) ? [{ label: "Close" }]
    : [{ label: "Cancel" }, { label: over && !plan.min_free_gb ? "Queue anyway" : ok.length === 1 ? "Queue download" : `Queue ${ok.length} downloads`, kind: "primary", run: async () => {
    const body = { extract: mode, existing };
    const r = src.ids ? await api("/catalog/download", { body: { ...body, ids: ok.map((it) => it.id) } }) : await api("/jobs", { body: { ...body, text: ok.map((it) => it.link).join("\n") } });
    toast(`Queued ${r.jobs.length} download${r.jobs.length === 1 ? "" : "s"}` + (r.errors.length ? ` · ${r.errors.length} not queued: ${r.errors[0]}` : ""), r.errors.length ? "" : "ok",
      { label: "View in Activity", href: "#/activity" });
    if (done) done(r);
  } }] });
}

// downloadEntries: everything goes through a review. One share: the full review (its index is
// opened for it); several: the review of whole shares.
async function downloadEntries(entries, done) {
  if (entries.length === 1) {
    const e = entries[0];
    const s = await prepareShare({ catalog_id: e.id }, e.title);
    if (s) await reviewDownload(s, null, done);
    return;
  }
  await reviewShares({ ids: entries.map((e) => e.id) }, done);
}

async function pageCatalog() {
  setTitle("Catalog");
  const f = { q: store.get("cat.q", ""), source: store.get("cat.source", ""), launcher: store.get("cat.launcher", ""), device: store.get("cat.device", ""),
    seen: store.get("cat.seen", ""), hide: store.get("cat.hide", false), sort: store.get("cat.sort", "title") };
  let data = { entries: [], sources: [], tags: { launchers: [], devices: [], groups: [] } };
  let groupOf = {}, deviceRank = {};   // device -> its group; device -> its place in the device list
  const sel = new Set();
  const view = $("#view");

  const q = h("input", { class: "input", placeholder: "Search titles, sources…", value: f.q, oninput: () => { f.q = q.value; store.set("cat.q", f.q); render(); } });
  const src = h("select", { class: "input", onchange: () => { f.source = src.value; store.set("cat.source", f.source); render(); } });
  // launcher (Batocera, RetroBat, LaunchBox…) and device (PC, Steam Deck, Raspberry Pi 5…), read
  // from the titles and labels by the server. Device values: a device, "g:<group>", or "-" (none named)
  const lsel = h("select", { class: "input", title: "What the build runs: Batocera, RetroBat, LaunchBox…", onchange: () => setTag("launcher", lsel.value) });
  const dsel = h("select", { class: "input", title: "What the build is for: PC, Steam Deck, ROG Ally, Raspberry Pi…", onchange: () => setTag("device", dsel.value) });
  function setTag(which, v) {
    f[which] = v; store.set("cat." + which, v);
    (which === "launcher" ? lsel : dsel).value = v;
    render();
  }
  // opened before or not: "opened" (browsed at some point), "cached" (its index is on disk, so it
  // opens in seconds), "new" (never opened)
  const seenSel = h("select", { class: "input adv", title: "Shares you have opened before, and those whose index is still cached", onchange: () => {
    f.seen = seenSel.value; store.set("cat.seen", f.seen); render();
  } });
  const sort = h("select", { class: "input adv", onchange: () => { f.sort = sort.value; store.set("cat.sort", f.sort); render(); } },
    [["title", "Title"], ["size-desc", "Size: largest"], ["size-asc", "Size: smallest"], ["added", "Recently added"], ["opened", "Recently opened"], ["health", "Health"], ["status", "Status"],
      ["launcher", "Launcher"], ["device", "Device"]]
      .map(([v, l]) => h("option", { value: v, selected: f.sort === v }, l)));
  const hide = h("input", { type: "checkbox", checked: f.hide, onchange: () => { f.hide = hide.checked; store.set("cat.hide", f.hide); render(); } });
  // the search box, and the rest behind Filters: chips under the toolbar say which are on
  const badge = h("span", { class: "badge hidden" });
  const filtersBtn = h("button", { class: "btn", "aria-haspopup": "dialog", title: "Launcher, device, what's queued or done…",
    onclick: () => popover(filtersBtn, h("div", { class: "form filters" },
      h("label", { class: "k" }, "Launcher"), lsel, h("label", { class: "k" }, "Device"), dsel,
      data.sources.length > 1 ? [h("label", { class: "k" }, "Source"), src] : null,
      h("label", { class: "k adv" }, "Opened"), seenSel, h("label", { class: "k adv" }, "Sort by"), sort,
      h("div", { class: "full" }, h("label", { class: "check", title: "Hide entries that are queued or downloaded in full" }, hide, "Hide queued / done")))) },
  icon("filter"), "Filters", badge);
  const searchBox = h("div", { class: "search" }, icon("search"), q);
  const filters = [searchBox, filtersBtn];
  // two things done now and then, under one button; it's the main one only while the catalog is empty
  const addBtn = h("button", { class: "btn", "aria-haspopup": "menu", onclick: () => menu(addBtn, [["Import a link list…", () => importDialog(load)], ["Open one link…", openLinkDialog]]) }, icon("plus"), "Add", icon("chevd"));
  toolbar(...filters, addBtn);
  const onChips = h("div", { class: "filter-chips" });
  // the filters that are on, each with a way to turn it off
  function showOn() {
    const optText = (el) => (el.selectedOptions[0] ? el.selectedOptions[0].textContent.replace(/ \(\d+\)$/, "") : "");
    const on = [f.launcher && ["Launcher: " + optText(lsel), () => setTag("launcher", "")], f.device && ["Device: " + optText(dsel), () => setTag("device", "")],
      f.source && ["Source: " + f.source, () => { f.source = ""; src.value = ""; store.set("cat.source", ""); render(); }],
      f.seen && [optText(seenSel), () => { f.seen = ""; seenSel.value = ""; store.set("cat.seen", ""); render(); }],
      f.hide && ["Hiding queued / done", () => { f.hide = false; hide.checked = false; store.set("cat.hide", false); render(); }]].filter(Boolean);
    badge.textContent = on.length; badge.classList.toggle("hidden", !on.length);
    put(onChips, on.map(([label, off]) => h("span", { class: "chip plain fchip" }, label,
      h("button", { type: "button", class: "x", title: "Turn this filter off", "aria-label": "Turn off: " + label, onclick: off }, icon("x")))));
  }

  const dock = h("div", { class: "selbar dock hidden" });
  const count = h("div", { class: "countline" });
  const tbody = h("tbody");
  const head = h("input", { type: "checkbox", title: "Select everything listed", onchange: () => { for (const e of visible()) head.checked ? sel.add(e.id) : sel.delete(e.id); render(); } });
  const sortHeads = [];
  function cth(label, key, cls = "") {   // a header that sorts; size toggles largest / smallest first
    const th = h("th", { class: "sortable " + cls, title: "Sort", onclick: () => {
      const v = key === "size" ? (f.sort === "size-desc" ? "size-asc" : "size-desc") : key;
      f.sort = v; sort.value = v; store.set("cat.sort", v); render();
    } }, label, h("span", { class: "arrow" }));
    sortHeads.push([th, key]);
    return th;
  }
  const thead = h("thead", {}, h("tr", {}, h("th", { class: "cb" }, head), cth("Title", "title"), cth("Size", "size", "right"),
    cth("Opened", "opened", "adv"), cth("State", "status"), h("th", { class: "act" }, "")));
  const table = h("div", { class: "tablewrap" }, h("table", { class: "t cardrows" }, thead, tbody));
  view.append(onChips, count, table, dock);
  api("/status").then((st) => {
    if (st.needs_setup) data.no_provider = true;
    if (st.needs_setup) view.prepend(h("div", { class: "note warn", style: { marginBottom: "14px" } }, "No Usenet provider yet. ",
      h("a", { href: "#/setup/providers" }, "Add your provider"), " so shares can be opened and downloaded."));
  }).catch(() => {});

  const size = (e) => (e.share && e.share.size) || e.listed_size || 0;
  const ACTIVE = new Set(["queued", "paused", "planning", "downloading", "extracting", "stopping"]);
  const active = (e) => e.job && ACTIVE.has(e.job.state);
  const complete = (e) => !!(e.got && e.got.complete);
  const done = (e) => active(e) || complete(e);
  const launchers = (e) => e.launchers || [], devices = (e) => e.devices || [];
  const opened = (e) => !!(e.opened_at || e.cached);
  // Health, best first: checked available, link found, partial, check failed, not checked, gone
  const HEALTH_RANK = { available: 6, link_ok: 5, partial: 4, error: 3, empty: 3, missing: 1, gone: 0 };
  const healthRank = (e) => (e.health && e.health.verdict in HEALTH_RANK ? HEALTH_RANK[e.health.verdict] : 2);
  async function checkLinks(ids) {
    try {
      const r = await api("/catalog/check", { body: { ids } });
      toast(r.queued ? `Checking ${r.queued} link${r.queued === 1 ? "" : "s"} at your provider…` : "Those links are being checked already");
      load();
    } catch (e) { fail(e); }
  }
  const seenOk = (e) => !f.seen || (f.seen === "opened" ? opened(e) : f.seen === "cached" ? e.cached : !opened(e));
  function tagOk(tags, want) {
    if (!want) return true;
    if (want === "-") return !tags.length;
    if (want.startsWith("g:")) return tags.some((t) => groupOf[t] === want.slice(2));
    return tags.includes(want);
  }
  function visible() {
    const words = f.q.toLowerCase().split(/\s+/).filter(Boolean);
    let out = data.entries.filter((e) => (!f.source || e.source === f.source) && !(f.hide && done(e)) &&
      tagOk(launchers(e), f.launcher) && tagOk(devices(e), f.device) && seenOk(e) &&
      words.every((w) => `${e.title} ${e.variant} ${e.listed} ${e.source} ${e.sku} ${e.name} ${(e.also || []).join(" ")} ${launchers(e).join(" ")} ${devices(e).join(" ")} ${(e.inside || []).map((x) => x.name).join(" ")}`.toLowerCase().includes(w)));
    const rank = (e) => (active(e) ? 3 : complete(e) ? 2 : e.got ? 1 : 0);
    const title = (a, b) => a.title.localeCompare(b.title);
    // grouped by the first launcher (A to Z) or device (in the device list's order); none named last
    const firstL = (e) => launchers(e)[0] || "\uffff", firstD = (e) => (devices(e).length ? deviceRank[devices(e)[0]] ?? 1e6 : 1e7);
    const by = { "size-desc": (a, b) => size(b) - size(a), "size-asc": (a, b) => size(a) - size(b), added: (a, b) => (b.added || 0) - (a.added || 0),
      status: (a, b) => rank(b) - rank(a) || healthRank(b) - healthRank(a) || title(a, b), title,
      launcher: (a, b) => firstL(a).localeCompare(firstL(b)) || title(a, b), device: (a, b) => firstD(a) - firstD(b) || title(a, b),
      health: (a, b) => healthRank(b) - healthRank(a) || title(a, b),
      // last opened first; cached but never opened to browse (a download's index) next; never opened last
      opened: (a, b) => (b.opened_at || (b.cached ? 1 : 0)) - (a.opened_at || (a.cached ? 1 : 0)) || title(a, b) }[f.sort] || title;
    return out.sort(by);
  }

  // the launcher and device chips of a row: a click shows only entries with that one (again: all)
  const tagChip = (which, t) => {
    const pick = () => setTag(which, f[which] === t ? "" : t);
    return h("span", { class: "chip tag " + which, role: "button", tabindex: "0",
      title: f[which] === t ? "Show every entry again" : `Show only ${which === "launcher" ? "builds running" : "builds for"} ${t}`,
      onclick: pick, onkeydown: (ev) => { if (ev.key === "Enter" || ev.key === " ") { ev.preventDefault(); pick(); } } }, t);
  };

  function fillTagMenus() {
    const tags = data.tags || { launchers: [], devices: [], groups: [] };
    groupOf = {}; deviceRank = {};
    tags.devices.forEach((d, i) => { groupOf[d.name] = d.group; deviceRank[d.name] = i; });
    const noneL = data.entries.filter((e) => !launchers(e).length).length, noneD = data.entries.filter((e) => !devices(e).length).length;
    const opt = (v, label, n, cur) => h("option", { value: v, selected: cur === v }, n == null ? label : `${label} (${n})`);
    lsel.replaceChildren(opt("", "All launchers", null, f.launcher), ...tags.launchers.map((l) => opt(l.name, l.name, l.count, f.launcher)),
      noneL ? opt("-", "None named", noneL, f.launcher) : null);
    const ANY = { "Handheld PCs": "Any handheld PC", "Raspberry Pi": "Any Raspberry Pi", "Retro handhelds": "Any retro handheld", "Other boards": "Any other board", Consoles: "Any console" };
    dsel.replaceChildren(opt("", "All devices", null, f.device), ...tags.groups.map((g) => {
      const ds = tags.devices.filter((d) => d.group === g);
      if (!ds.length) return null;
      const n = data.entries.filter((e) => devices(e).some((t) => groupOf[t] === g)).length;
      return h("optgroup", { label: g }, ds.length > 1 ? opt("g:" + g, ANY[g] || "Any " + g, n, f.device) : null, ...ds.map((d) => opt(d.name, d.name === g ? d.name + " (model not named)" : d.name, d.count, f.device)));
    }), noneD ? opt("-", "None named", noneD, f.device) : null);
    // a remembered choice the catalog no longer has: show everything rather than nothing
    for (const [which, el] of [["launcher", lsel], ["device", dsel]]) {
      if (f[which] && el.value !== f[which]) { f[which] = ""; store.set("cat." + which, ""); el.value = ""; }
    }
  }

  // status: a running job first; then whether the share is on disk in full or in part
  function statusCell(e) {
    const j = e.job, g = e.got;
    if (j && j.state === "downloading" && j.size) {
      const p = pct(j.bytes, j.size);
      return h("div", { class: "nowrap", title: j.picked ? "Downloading " + j.picked : "" }, h("span", { class: "bar mini" }, h("i", { style: { width: p + "%" } })), " ", h("span", { class: "muted" }, p.toFixed(1) + "%"));
    }
    if (j && ACTIVE.has(j.state)) return stateChip(j.state);
    if (j && j.state === "failed") return h("span", { title: j.detail || "" }, stateChip("failed"));   // the last try failed: say so first
    const showBtn = j && SESSION.local ? h("button", { class: "btn xs ghost icon", title: "Show in folder", onclick: () => revealJob(j.id) }, icon("folder")) : null;
    if (g && g.complete) return h("span", { class: "nowrap" }, h("span", { class: "chip ok", title: "Every file of this share has been downloaded" }, icon("check"), "downloaded"), showBtn);
    if (g && g.files) { const n = g.files.toLocaleString() + (g.more ? "+" : "");
      return h("span", { class: "nowrap" }, h("span", { class: "chip plain", title: "Part of this share is in your download folder" }, g.of ? `${n} of ${g.of.toLocaleString()} files on disk` : `${n} files on disk`), showBtn); }
    if (j) return h("span", { title: j.detail || "" }, stateChip(j.state));
    return h("span", { class: "faint" }, "—");
  }

  // opened before? when, and whether its index is still cached (then it opens in seconds)
  function openedCell(e) {
    const when = e.opened_at ? ago(e.opened_at) : "";
    if (e.cached) return h("div", { class: "nowrap", title: (when ? "Opened " + when + ". " : "") + "Its index is still cached, so it opens in seconds." },
      h("span", { class: "chip seen" }, icon("eye"), "cached"), when ? h("div", { class: "faint small" }, when) : null);
    if (e.opened_at) return h("div", { class: "nowrap", title: "Opened " + when + ". Its index has since been cleared from the cache, so opening it again fetches the index again." },
      h("span", { class: "muted" }, icon("eye"), " " + when), h("div", { class: "faint small" }, "not cached"));
    return h("span", { class: "faint", title: "Not opened yet" }, "—");
  }

  // health and status in one column: a download, what's on disk or a problem first; otherwise
  // the health, which app.css greys out when it's fine (Found, Verified)
  function stateCell(e) {
    const j = e.job, g = e.got, v = e.health && e.health.verdict;
    const bad = ["gone", "missing", "partial", "error"].includes(v);
    if (j || (g && (g.complete || g.files))) return h("span", { class: "nowrap" }, statusCell(e), bad ? [" ", healthChip(e.health)] : null);
    return e.health && e.health.verdict ? healthChip(e.health) : null;
  }

  function sizeCell(e) {   // one line: the share's own size once opened (files in the tooltip), else the list's
    return e.share ? h("span", { title: nOf(e.share.files, "file") + (e.listed ? ` · listed as ${e.listed}` : "") }, fmtBytes(e.share.size))
      : e.listed ? h("span", { class: "faint", title: "The size the list gives; the share's own size shows once it has been opened" }, e.listed) : null;
  }

  // the link check: how far it is, or an offer to check the entries nothing is known about
  function linkLine() {
    const lc = data.link_check;
    if (lc) return h("span", {}, h("span", { class: "spin" }), ` checking links ${lc.done} of ${lc.total}`);
    const gone = data.entries.filter((e) => e.health && e.health.verdict === "gone").length;
    const unchecked = data.entries.filter((e) => !e.health || !e.health.verdict);
    return [gone ? h("span", { class: "bad-text", title: "Their manifest is gone from your providers: they can't be opened" }, `${gone} gone`) : null,
      unchecked.length && !data.no_provider ? h("a", { href: "#", class: "adv", title: "Ask your provider whether each link's share is still there: one small request per link",
        onclick: (ev) => { ev.preventDefault(); checkLinks(unchecked.map((e) => e.id)); } }, `check ${unchecked.length} unchecked link${unchecked.length === 1 ? "" : "s"}`) : null];
  }

  function render(live) {   // live: the 4 s poll (putLive)
    const total = data.entries.length;
    lsel.classList.toggle("on", !!f.launcher); dsel.classList.toggle("on", !!f.device); seenSel.classList.toggle("on", !!f.seen);   // a filter is narrowing the list
    for (const el of filters) el.classList.toggle("hidden", !total);   // nothing to filter yet
    showOn();
    thead.classList.toggle("hidden", !total);
    const vis = visible();
    (live === true ? putLive : put)(tbody, ...vis.map((e) => {
      const cb = h("input", { type: "checkbox", checked: sel.has(e.id), onchange: () => { cb.checked ? sel.add(e.id) : sel.delete(e.id); render(); } });
      return h("tr", { class: (sel.has(e.id) ? "sel " : "") + (e.cached ? "seen" : "") },
        h("td", { class: "cb" }, cb),
        h("td", { class: "title-cell" }, h("a", { class: "t1", href: "#", title: "Browse this share", onclick: (ev) => { ev.preventDefault(); openShare({ catalog_id: e.id }).catch(fail); } }, e.title),
          h("div", { class: "t2" }, e.variant ? h("span", {}, e.variant) : null,
            launchers(e).map((t) => tagChip("launcher", t)), devices(e).map((t) => tagChip("device", t)),
            e.source && data.sources.length > 1 ? h("span", { class: "chip plain" }, e.source) : null,
            e.sku ? h("span", { class: "faint mono adv" }, e.sku) : null,
            webLink(e.info) ? h("a", { href: e.info, target: "_blank", rel: "noopener noreferrer", title: e.info }, icon("ext")) : null,
            insideShort(e.inside))),
        h("td", { class: "right nowrap" }, sizeCell(e)),
        h("td", { class: "adv" }, openedCell(e)),
        h("td", {}, stateCell(e)),
        h("td", { class: "act" },   // Browse says what the title does too, for anyone who wouldn't think to click it
          h("button", { class: "btn sm ghost", title: "Browse files, check availability, stream", onclick: () => openShare({ catalog_id: e.id }).catch(fail) }, icon("folder"), "Browse"), " ",
          h("button", { class: "btn sm ghost icon", title: "Download this share… (shows what it takes first)", onclick: () => downloadEntries([e], () => load()).catch(fail) }, icon("download"))));
    }));
    head.checked = vis.length > 0 && vis.every((e) => sel.has(e.id));
    for (const [th, key] of sortHeads) {
      const on = key === "size" ? f.sort.startsWith("size") : key === "status" ? f.sort === "status" || f.sort === "health" : f.sort === key;
      th.classList.toggle("sorted", on);
      th.querySelector(".arrow").textContent = on ? (f.sort === "size-asc" ? " ↑" : " ↓") : "";
    }
    const selected = data.entries.filter((e) => sel.has(e.id));
    const partial = data.entries.filter((e) => e.got && !e.got.complete).length;
    put(count, total ? [h("span", {}, `${vis.length} of ${total} entries`),
      h("span", {}, `${data.entries.filter(complete).length} downloaded`), partial ? h("span", {}, `${partial} in part`) : null,
      h("span", { class: "adv" }, `${data.entries.filter((e) => e.health && e.health.verdict === "available").length} verified`),
      h("span", { class: "adv" }, `${data.entries.filter(opened).length} opened · ${data.entries.filter((e) => e.cached).length} cached`),
      linkLine()] : null);
    dock.classList.toggle("hidden", !selected.length);
    addBtn.classList.toggle("primary", !total);   // the way in, while there's nothing yet
    if (selected.length) {
      put(dock, h("b", {}, `${selected.length} selected`), h("span", { class: "muted" }, fmtBytes(selected.reduce((a, e) => a + size(e), 0))),
        h("span", { class: "grow" }),
        h("button", { class: "btn ghost", onclick: () => {
          const was = [...sel]; sel.clear(); render();
          toast("Selection cleared", "", { label: "Undo", run: () => { was.forEach((id) => sel.add(id)); render(); } });
        } }, "Clear"),
        h("button", { class: "btn danger", onclick: async () => {
          if (!(await confirmBox("Remove from catalog", `Remove ${selected.length} entr${selected.length === 1 ? "y" : "ies"} from the catalog? Downloads are not touched.`, "Remove", "danger solid"))) return;
          await api("/catalog/remove", { body: { ids: [...sel] } }).catch(fail); sel.clear(); load();
        } }, icon("trash"), "Remove"),
        h("button", { class: "btn adv", title: "Ask your provider whether each selected share is still there (one small request per link)", onclick: () => checkLinks([...sel]) }, icon("pulse"), "Check links"),
        selected.some((e) => e.inside == null) ? h("button", { class: "btn", title: "Open each one to see what's in it, for Search and this list (fetches its index the first time)",
          onclick: () => lookInsideDialog(selected.filter((e) => e.inside == null), load) }, icon("eye"), "Look inside") : null,
        h("button", { class: "btn primary", onclick: () => downloadEntries(selected, () => { sel.clear(); load(); }).catch(fail) }, icon("download"), "Download selected…"));
    }
    if (!total) {
      tbody.replaceChildren(h("tr", {}, h("td", { colspan: 6 }, h("div", { class: "empty left" }, h("h3", {}, "No shares yet"),
        h("div", { class: "muted" }, "usnfetch doesn't come with any shares. Add the share links you have:"), addSharesHelp(true)))));
    }
  }

  async function load(live) {
    data = Object.assign(await api("/catalog"), { no_provider: data.no_provider });
    src.replaceChildren(h("option", { value: "" }, "All sources"), ...data.sources.map((s) => h("option", { value: s, selected: f.source === s }, s)));
    fillTagMenus();
    const n = (pred) => data.entries.filter(pred).length;
    seenSel.replaceChildren(...[["", "Opened or not", null], ["opened", "Opened before", n(opened)], ["cached", "Cached (opens fast)", n((e) => e.cached)],
      ["new", "Not opened yet", n((e) => !opened(e))]].map(([v, l, c]) => h("option", { value: v, selected: f.seen === v }, c == null ? l : `${l} (${c})`)));
    render(live);
  }
  await load();
  if (pendingCatalogAction) {
    const act = pendingCatalogAction; pendingCatalogAction = null;
    act === "import" ? importDialog(load) : openLinkDialog();
  }
  every(4000, () => { if (!document.hidden && !$(".modal-back")) load(true).catch(() => {}); });
}

// insideShort: a build's games in a catalog row, "7,628 games · 16 systems", the systems one by
// one in its tooltip
function insideShort(sys) {
  if (!sys || !sys.length) return null;
  const total = sys.reduce((a, x) => a + x.games, 0);
  return h("span", { class: "insd", title: sys.map((x) => `${x.name}: ${x.games.toLocaleString()}`).join("\n") },
    `${total.toLocaleString()} games · ${sys.length} system${sys.length === 1 ? "" : "s"}`);
}

// ---------------------------------------------------------------- search
// Search what's in every share opened before, games or BIOS files. Games: one row per game and
// system with the builds that have it ("mario 3": Super Mario Bros. 3 · NES · in 3 builds).
// BIOS files: by console and region ("ps1 bios usa": scph1001.bin, scph5501.bin…). Clicking
// a name downloads it in the browser when it is one file and not big; anything bigger goes to
// the download queue. Files and folders that match: on request, or when nothing else does.
const BROWSER_MAX = 1024 ** 3;   // a game bigger than this, or of more than one file, goes to the download queue
const pickBuild = (builds) => builds.find((b) => b.full) || builds[0];   // one whose index is cached starts right away
const openBody = (b) => (b.link ? { link: b.link } : { catalog_id: b.catalog_id || b.id });

// ensureFull: a share opened from its saved file list fetches the rest of its index first
// (streaming a file needs it), with a small dialog while it does; resolves the share, or null.
async function ensureFull(s, title) {
  if (!s.list_only) return s;
  try { s = await api(`/shares/${s.id}/fetch`, { body: {} }); } catch (e) { fail(e); return null; }
  if (!s.list_only) return s;
  return new Promise((resolve) => {
    let done = false, t = null;
    const finish = (v) => { if (done) return; done = true; clearInterval(t); close(); resolve(v); };
    const th = thinking();
    th.update(s);
    // Stop gives that fetch up; Close leaves it fetching in the background (no download then)
    const close = modal({ title: "One moment", body: [h("div", { class: "muted" }, "Only the file list of ", h("b", {}, title),
      " was saved, so the rest of its index comes first. The download starts by itself."), th],
      actions: [{ label: "Stop", run: () => api(`/shares/${s.id}/fetch/stop`, { body: {} }).catch(() => {}) }, { label: "Close", kind: "primary" }], onclose: () => finish(null) });
    t = setInterval(async () => {
      let x; try { x = await api("/shares/" + s.id); } catch (e) { if (!done) fail(e); finish(null); return; }
      if (done) return;
      th.update(x);
      if (x.fetching) return;
      finish(x.list_only ? null : x);
      if (x.list_only) modal({ title: "Couldn't fetch the index", body: h("div", { class: "note bad" }, cap(x.fetch_error || "it stopped")), actions: [{ label: "Close", kind: "primary" }] });
    }, 1200);
  });
}

// browserGet: hand one file of an open share to the browser's own downloads.
function browserGet(s, fid) {
  const a = h("a", { href: `/api/shares/${s.id}/file/${fid}?download=1`, download: "" });
  document.body.append(a); a.click(); a.remove();
}

async function pageSearch() {
  setTitle("Search");
  const hints = { games: "A game or series (\"mario 3\", \"smb3\", \"ff7\")", bios: "A console and region (\"ps1 bios usa\", \"saturn bios\", \"scph5501\")" };
  let mode = store.get("search.mode", "games") === "bios" ? "bios" : "games";
  const q = h("input", { class: "input", type: "search", placeholder: hints[mode], value: store.get("search.q", "") });
  const modeSel = h("select", { class: "input mode", title: "What to search for" },
    [["games", "Games"], ["bios", "BIOS"]].map(([v, l]) => h("option", { value: v, selected: v === mode }, l)));
  const note = h("div", { class: "countline" });
  const resultsBox = h("div", { class: "search-results" });
  const filesBox = h("div", { class: "search-results" });
  let timer = null, seq = 0;
  const go = (b, folder) => {
    if (b.link) store.set("link." + b.id, b.link);
    location.hash = `#/share/${b.id}` + (folder ? "/" + folder.split("/").map(encodeURIComponent).join("/") : "");
  };
  const short = (t, n = 38) => (t.length > n ? t.slice(0, n - 1) + "…" : t);
  const busy = async (el, f) => { el.classList.add("busy"); if ("disabled" in el) el.disabled = true; try { await f(); } catch (e) { fail(e); } finally { el.classList.remove("busy"); if ("disabled" in el) el.disabled = false; } };

  // ---- games
  // the download queue, through the usual review: everything of the game in that build
  // (its discs, tracks, regions)
  async function queueGame(g, b) {
    const s = await prepareShare(openBody(b), b.title);
    if (!s) return;
    const r = await api(`/shares/${s.id}/game?folder=${encodeURIComponent(b.folder)}&name=${encodeURIComponent(b.name)}`);
    const label = `${g.title} (${g.system})`;
    await reviewDownload(s, { paths: r.paths, folders: r.folders }, null, { label, title: "Download " + label,
      picked: r.items.map((it) => [it.path, { folder: it.folder, count: it.count, size: it.size }]) });
  }
  const small = (b) => (b.count || 1) === 1 && b.size <= BROWSER_MAX;
  // to the browser's own downloads: one file, not big (else the queue after all)
  async function getGame(g, b) {
    if (!small(b)) return queueGame(g, b);
    const s = await prepareShare(openBody(b), b.title);
    if (!s) return;
    const r = await api(`/shares/${s.id}/game?folder=${encodeURIComponent(b.folder)}&name=${encodeURIComponent(b.name)}`);
    const it = r.items[0];
    if (r.items.length !== 1 || it.folder || r.size > BROWSER_MAX) return queueGame(g, b);   // not one small file after all
    const full = await ensureFull(s, b.title);
    if (!full) return;
    browserGet(full, it.fid);
    toast(`Downloading ${it.name} (${fmtBytes(it.size)}) in your browser`, "ok");
  }

  // each result's Download button says where it goes. On the computer running usnfetch, one
  // file small enough goes to the browser's downloads; from another computer (usnfetch on a
  // NAS or a mini-PC) it goes to usnfetch's download folder. The other way is in the menu on
  // its arrow. Anything bigger goes to the download folder, through the review. A plain button:
  // a page of results isn't a page of main actions.
  const what = (count, size) => (count > 1 ? `${count.toLocaleString()} files · ` : "") + fmtBytes(size);
  function actions(o) {   // o: { browser: fn | null, queue: fn, what }
    const toBrowser = !!(o.browser && SESSION.local);
    // one action at a time: a second click (or the other way) while one runs does nothing
    const one = (el, fn) => { const bx = el.closest(".gm-act") || el; if (!bx.classList.contains("busy")) { bx.classList.add("busy"); busy(el, fn).finally(() => bx.classList.remove("busy")); } };
    const main = h("button", { class: "btn sm", onclick: () => one(main, toBrowser ? o.browser : o.queue) }, icon("download"), "Download");
    const there = libCount ? "a library or the download folder" : "the download folder";   // the review picks which
    const caret = o.browser ? h("button", { class: "btn sm caret", title: "Other ways to download", "aria-label": "Other ways to download",
      onclick: (ev) => menu(ev.currentTarget, [[toBrowser ? `To ${there}…` : "Save on this device", () => one(main, toBrowser ? o.queue : o.browser)]]) }, icon("chevd")) : null;
    return h("div", { class: "gm-act" }, h("div", { class: "splitbtn" }, main, caret),   // under it, how big and where it goes
      h("div", { class: "faint small nowrap" }, o.what + " · " + (toBrowser ? "to this browser" : libCount ? "to a library or folder" : "to the download folder")));
  }
  // which build it comes from (the one whose index is at hand first): its name opens it at this
  // folder; with more than one, a plain menu picks which, and a folder icon opens it
  function fromLine(builds, cur, pick, folder) {
    const openIt = (ev) => { ev.preventDefault(); go(cur(), folder(cur())); };
    // a link that says so, in every case: a grey build name alone doesn't look like something to click
    const openIc = () => h("a", { class: "openb", href: "#", title: "Open the build at this folder", onclick: openIt }, icon("folder"), "open it there");
    if (builds.length === 1) return h("div", { class: "gm-b faint small" }, "from ", h("a", { class: "bname", href: "#", title: "Open the build at this folder", onclick: openIt }, builds[0].title), openIc());
    const sel = h("select", { class: "input from bare", "aria-label": "Which build to download it from", onchange: () => pick(builds[+sel.value]) },
      builds.map((x, i) => h("option", { value: i, selected: x === cur() }, short(x.title, 44))));
    return h("div", { class: "gm-b faint small" }, "from ", sel, openIc(), h("span", {}, `${builds.length} builds have it`));
  }

  const gameRow = (g) => {
    let b = pickBuild(g.builds);
    const act = h("div");
    const show = () => put(act, actions({ browser: small(b) ? () => getGame(g, b) : null, queue: () => queueGame(g, b), what: what(b.count || 1, b.size) }));
    show();
    return h("div", { class: "gm-row" },
      h("div", { class: "gm-main" }, h("div", { class: "gm-t" }, h("span", { class: "gm-name" }, g.title), h("span", { class: "chip plain" }, g.system),
        (g.have || []).map((l) => h("span", { class: "chip ok", title: `${l} has it already (a file of this name in its ${g.system} folder)` }, icon("check"), "in " + l))),
        fromLine(g.builds, () => b, (x) => { b = x; show(); }, (x) => x.folder)),
      act);
  };

  // ---- BIOS files
  async function getBios(x, b) {
    const s = await prepareShare(openBody(b), b.title);
    if (!s) return;
    const r = await api(`/shares/${s.id}/fileid?path=${encodeURIComponent(b.path)}`);
    const full = await ensureFull(s, b.title);
    if (!full) return;
    browserGet(full, r.fid);
    toast(`Downloading ${r.name} (${fmtBytes(r.size)}) in your browser`, "ok");
  }
  async function queueBios(x, b) {
    const s = await prepareShare(openBody(b), b.title);
    if (!s) return;
    const label = x.label || x.name;
    await reviewDownload(s, { paths: [b.path] }, null, { label, title: "Download " + label, picked: [[b.path, { size: b.size }]] });
  }
  const biosRow = (x) => {
    let b = pickBuild(x.builds);
    const act = h("div");
    const show = () => put(act, actions({ browser: () => getBios(x, b), queue: () => queueBios(x, b), what: fmtBytes(x.size) }));
    show();
    return h("div", { class: "gm-row" },
      h("div", { class: "gm-main" },
        h("div", { class: "gm-t" }, h("span", { class: "gm-name" }, x.label || x.name), x.system ? h("span", { class: "chip plain" }, x.system) : null,
          x.region ? h("span", { class: "chip plain" }, x.region) : null, x.label ? h("span", { class: "faint small mono" }, x.name) : null),
        fromLine(x.builds, () => b, (y) => { b = y; show(); }, (y) => y.path.split("/").slice(0, -1).join("/"))),
      act);
  };

  // ---- builds Search doesn't know yet: it knows the games of the builds you've opened or
  // downloaded, so it says how many it hasn't seen and offers to look inside them
  let cat = null, looking = false, libCount = 0;
  api("/settings").then((st) => { libCount = (st.libraries || []).length; if (libCount) run(); }).catch(() => {});
  const cover = h("div");
  const loadCat = async () => { try { cat = (await api("/catalog")).entries; } catch { cat = []; } };
  function coverage() {
    if (!cat || looking) return;
    const todo = cat.filter((e) => e.inside == null && !(e.health && e.health.verdict === "gone"));
    if (!cat.length) return put(cover, h("div", { class: "note" }, "Search looks inside the builds in your catalog, and it's empty: ",
      h("a", { href: "#/catalog" }, "add your share links"), " first."));
    if (!todo.length) return put(cover);
    const none = todo.length === cat.length;
    put(cover, h("div", { class: "note cover" + (none ? " warn" : "") },
      h("span", {}, none ? `Search knows what's in the builds you've opened or downloaded, and none of your ${cat.length} has been yet. `
        : `${todo.length} of your ${cat.length} builds ${todo.length === 1 ? "hasn't" : "haven't"} been opened or downloaded, so Search doesn't know ${todo.length === 1 ? "its" : "their"} games yet. `),
      h("button", { class: "btn sm" + (none ? " primary" : ""), onclick: () => lookAll(todo) }, icon("eye"), todo.length === 1 ? "Look inside it" : `Look inside ${none ? "them" : "those " + todo.length}`)));
  }
  async function lookAll(list) {
    if (needsProvider()) { noProviderDialog(); return; }
    if (!(await confirmBox("Look inside", lookInsideText(list), "Look inside"))) return;
    looking = true;
    let stop = false;
    const line = h("span"), stopBtn = h("button", { class: "btn sm ghost", onclick: () => { stop = true; stopBtn.disabled = true; stopBtn.textContent = "Stopping after this one…"; } }, "Stop");
    put(cover, h("div", { class: "note cover" }, h("span", { class: "spin" }), line, stopBtn));
    const n = await lookInside(list, (i, all, e) => { line.textContent = `Looking inside ${i + 1} of ${all}: ${e.title}`; }, () => stop);
    looking = false;
    toast(`Looked inside ${n} build${n === 1 ? "" : "s"}`, "ok");
    await loadCat();
    run();
  }

  // ---- files and folders that match, share by share
  const card = (sh) => h("div", { class: "panel sr" },
    h("div", { class: "head" }, icon("folder"), h("h2", {}, h("a", { href: "#", onclick: (ev) => { ev.preventDefault(); go(sh, ""); } }, sh.title)), h("span", { class: "grow" }),
      h("span", { class: "muted small" }, `${sh.files.toLocaleString()} file${sh.files === 1 ? "" : "s"}` + (sh.folders ? ` · ${sh.folders.toLocaleString()} folder${sh.folders === 1 ? "" : "s"}` : ""))),
    h("div", { class: "body" }, sh.hits.map((x) => h("div", { class: "sr-hit" },
      h("a", { href: "#", title: "Open the share here", onclick: (ev) => { ev.preventDefault(); go(sh, x.folder ? x.path : x.in); } }, icon(x.folder ? "folder" : "file"), h("span", {}, x.name)),
      h("span", { class: "faint small mono path" }, x.folder ? x.path : x.in || "/"),
      h("span", { class: "muted small right nowrap" }, x.folder ? `${nOf(x.count, "file")} · ${fmtBytes(x.size)}` : fmtBytes(x.size)))),
      sh.files + sh.folders > sh.hits.length ? h("div", { class: "faint small", style: { marginTop: "6px" } },
        `…and ${(sh.files + sh.folders - sh.hits.length).toLocaleString()} more: `, h("a", { href: "#", onclick: (ev) => { ev.preventDefault(); go(sh, ""); } }, "open the share"), " and search there for all of them.") : null));

  async function searchFiles(v, my) {
    put(filesBox, h("div", { class: "countline" }, h("span", { class: "spin" }), " Searching the files of every opened share…"));
    let r;
    try { r = await api("/search?q=" + encodeURIComponent(v)); }
    catch (e) { if (my === seq) put(filesBox, h("div", { class: "countline bad-text" }, cap(e.message))); return; }
    if (my !== seq) return;
    const files = r.shares.reduce((a, x) => a + x.files, 0);
    put(filesBox, h("h3", { class: "sr-h" }, "Files and folders"),
      h("div", { class: "countline" }, r.shares.length ? `${files.toLocaleString()} file${files === 1 ? "" : "s"} in ${r.shares.length} of the ${r.searched} shares you've opened` : `No file or folder matches in the ${r.searched} share${r.searched === 1 ? "" : "s"} you've opened.`,
        h("span", { class: "faint adv" }, ` · ${(r.ms / 1000).toFixed(1)} s`), r.failed ? h("span", { class: "bad-text" }, ` · ${r.failed} couldn't be searched`) : null,
        r.timed_out ? h("span", { class: "bad-text" }, " · stopped after a minute: some shares weren't searched") : null),
      r.shares.map(card));
  }

  async function run() {
    const v = q.value.trim();
    store.set("search.q", v);
    const my = ++seq;
    coverage();
    put(filesBox);
    if ([...v].length < 2) {
      put(note, v ? "Type at least two letters." : mode === "bios"
        ? "Searches the BIOS folders of every build you've opened or downloaded, by console and region."
        : "Searches every build you've opened or downloaded, by name or abbreviation (\"smb3\", \"ff7\").");
      put(resultsBox); return;
    }
    put(note, h("span", { class: "spin" }), " Searching…");
    let r;
    try { r = await api(`/search/${mode}?q=` + encodeURIComponent(v)); }
    catch (e) { if (my === seq) put(note, h("span", { class: "bad-text" }, cap(e.message))); return; }
    if (my !== seq) return;
    const list = mode === "bios" ? r.bios : r.games;
    const what = mode === "bios" ? ["BIOS file", "BIOS files", "with BIOS files"] : ["game", "games", "with a game list"];
    const filesBtn = h("button", { class: "btn sm", onclick: () => { filesBtn.remove(); searchFiles(v, my); } }, icon("file"), "Search files and folders too");
    put(note, list.length ? `${r.total.toLocaleString()} ${r.total === 1 ? what[0] : what[1]} in the ${r.builds} build${r.builds === 1 ? "" : "s"} ${what[2]}` + (r.total > list.length ? ` (the best ${list.length} shown)` : "")
      : `No ${what[0]} matches in the ${r.builds} build${r.builds === 1 ? "" : "s"} ${what[2]}.`,
    h("span", { class: "faint adv" }, ` · ${r.ms} ms`));
    put(resultsBox, list.length ? [h("div", { class: "panel gm" }, h("div", { class: "body" }, list.map(mode === "bios" ? biosRow : gameRow))), h("div", {}, filesBtn)] : null);
    if (!list.length) searchFiles(v, my);   // nothing by name: maybe a document, a folder…
  }
  modeSel.addEventListener("change", () => { mode = modeSel.value; store.set("search.mode", mode); q.placeholder = hints[mode]; run(); q.focus(); });
  q.addEventListener("input", () => { clearTimeout(timer); timer = setTimeout(run, 350); });
  q.addEventListener("keydown", (ev) => { if (ev.key === "Enter") { clearTimeout(timer); run(); } });
  $("#view").append(h("div", { class: "search-page" }, h("div", { class: "search-bar" }, modeSel, h("div", { class: "search big" }, icon("search"), q)), cover, note, resultsBox, filesBox));
  q.focus();
  run();
  loadCat().then(coverage);
}

// ---------------------------------------------------------------- basket
// What you tick in share browsers, per share: kept in this browser while you move between
// folders and shares, until you queue it or clear it.
const shareTitle = (s) => (s.catalog && s.catalog.title) || s.title || "Share";
const basket = {
  all: store.get("basket", {}),        // sid -> { title, items: { path: { folder, size, count } } }
  save() { store.set("basket", this.all); renderBasket(); if (page.onBasket) page.onBasket(); },
  items(sid) { return (this.all[sid] && this.all[sid].items) || {}; },
  has(sid, p) { return Object.prototype.hasOwnProperty.call(this.items(sid), p); },
  coveredBy(sid, p) {                  // the selected folder above p, if any ("" = the whole share)
    const it = this.items(sid);
    if (p !== "" && it[""]) return "";
    for (let i = p.lastIndexOf("/"); i > 0; i = p.lastIndexOf("/", i - 1)) { const d = p.slice(0, i); if (it[d] && it[d].folder) return d; }
    return null;
  },
  add(s, p, meta, save = true) {
    const g = this.all[s.id] || (this.all[s.id] = { title: shareTitle(s), items: {} });
    if (meta.folder) for (const k of Object.keys(g.items)) if (p === "" || k.startsWith(p + "/")) delete g.items[k];
    g.items[p] = meta;
    if (save) this.save();
  },
  remove(sid, p, save = true) {
    const g = this.all[sid]; if (!g) return;
    delete g.items[p]; if (!Object.keys(g.items).length) delete this.all[sid];
    if (save) this.save();
  },
  clear(sid) { delete this.all[sid]; this.save(); },
  clearUndo(sid) {                      // clear, with a moment to take it back
    const was = this.all[sid]; if (!was) return;
    this.clear(sid);
    toast(`Selection in ${was.title || "this share"} cleared`, "", { label: "Undo", run: () => { this.all[sid] = was; this.save(); } });
  },
  list(sid) { return Object.entries(this.items(sid)).sort(([a], [b]) => a.localeCompare(b)); },
  totals(sid) {
    let n = 0, size = 0, files = 0;
    for (const v of Object.values(this.items(sid))) { n++; size += v.size || 0; files += v.folder ? v.count || 0 : 1; }
    return { n, size, files };
  },
  body(sid) { const it = this.items(sid), ks = Object.keys(it); return { paths: ks.filter((k) => !it[k].folder), folders: ks.filter((k) => it[k].folder) }; },
};

function renderBasket() {
  const el = $("#basket"); if (!el) return;
  const groups = Object.entries(basket.all);
  el.classList.toggle("hidden", !groups.length);
  const items = groups.reduce((a, [sid]) => a + basket.totals(sid).n, 0);
  put(el, h("button", { class: "bh", type: "button", title: "What you have ticked in share pages" }, icon("check"), h("span", { class: "lbl" }, "Selected"), h("span", { class: "count" }, items)),
    h("div", { class: "bl" }, groups.map(([sid, g]) => {
      const t = basket.totals(sid);
      return h("div", { class: "bg" },
        h("a", { href: "#/share/" + sid, title: g.title }, h("span", { class: "nm" }, g.title || "Share"),
          h("span", { class: "meta" }, `${t.n} item${t.n === 1 ? "" : "s"} · ${fmtBytes(t.size)}`)),
        h("button", { class: "btn ghost icon", title: "Clear this selection", onclick: () => basket.clearUndo(sid) }, icon("x")));
    })));
}

// ---------------------------------------------------------------- review before queueing
const safeSeg = (x) => String(x || "").replace(/[<>:"|?*\x00-\x1f]/g, "_").replace(/[ .]+$/, "") || "_";

// reviewDownload shows what a download will do -- size against free space, where the files
// land, what happens to archives -- and queues it. sel: null = the whole share. more (a
// download from elsewhere than the share page, like a game from Search): title, label (what
// the job shows as picked) and picked ([path, {folder, count, size}], instead of what
// is ticked in the share page).
async function reviewDownload(s, sel, done, more = {}) {
  // one copy per game: as it was last time for this share (a pick with one more system keeps it)
  const oneKey = "oneper." + s.id;
  let one = !!store.get(oneKey, false);
  let plan;
  try { plan = await api(`/shares/${s.id}/plan`, { body: { ...(sel || {}), one_per_game: one } }); }
  catch (e) {   // one copy per game leaves nothing of this (no games in your regions): all of it, and the box to choose again
    if (!one || e.code !== "empty") throw e;
    one = false;
    plan = await api(`/shares/${s.id}/plan`, { body: { ...(sel || {}), one_per_game: false } });
  }
  let mode = plan.extract_default;
  const name = h("input", { class: "input", value: plan.name });
  const dest = h("div", { class: "dest mono" });
  const showDest = () => { dest.textContent = [plan.complete_dir, safeSeg(name.value.trim() || plan.name)].join(plan.sep) + plan.sep + (plan.example || ""); };
  let existing = "skip";
  const haveLine = h("span", { class: "muted" }, " · checking…");
  const haveChoices = h("div", { class: "choices hidden" }, [
    ["skip", "Skip them", "A file that's there counts as done. One that's changed since (a game list the front-end rewrote, settings you edited) is kept as it is."],
    ["verify", "Check them first", "Compare each one's SHA-256 with the share and download only what differs: a changed or damaged copy is replaced. Reads every file."],
    ["redownload", "Download everything again", "Overwrite what is there."],
  ].map(([v, label, help]) => h("label", { class: "choice" },
    h("input", { type: "radio", name: "xexist", value: v, checked: v === existing, onchange: () => { existing = v; } }),
    h("div", {}, h("div", { class: "cl" }, label), h("div", { class: "ch" }, help)))));
  let haveTimer = null, haveSeq = 0, allThere = false, queueBtn = null;
  const nothingNote = h("div", { class: "note ok-note hidden" });
  // space: the size against free space, less what's already on disk once that's counted
  let haveBytes = 0, haveFiles = 0, over = false, cantFit = false;
  const spaceBox = h("div"), freeV = h("div", { class: "v" }, plan.free != null ? fmtBytes(plan.free) : "—");
  const showSpace = () => {
    const need = plan.size - (existing === "skip" ? haveBytes : 0);
    over = plan.free != null && need > plan.free;
    cantFit = tooBig(need, plan);
    put(spaceBox, over ? spaceNote(need, plan, false) : null);
    freeV.className = "v" + (over ? " warn" : "");
  };
  showSpace();
  function showQueue() {   // everything already there and skipped: nothing to queue
    showFacts();
    const nothing = allThere && existing === "skip";
    showOpt();
    if (nothing && optsBox) optsBox.open = true;   // the way to check or replace them
    nothingNote.classList.toggle("hidden", !nothing);
    showSpace();
    if (queueBtn && !lib) { queueBtn.disabled = nothing || cantFit; queueBtn.textContent = nothing ? "Nothing to download" : cantFit ? "Too big for this drive" : over && !plan.min_free_gb ? "Queue anyway" : "Queue download"; }
  }
  for (const r of haveChoices.querySelectorAll("input")) r.addEventListener("change", showQueue);
  async function countHave() {
    const seq = ++haveSeq;
    haveLine.textContent = " · checking…";
    let r;
    try { r = await api(`/shares/${s.id}/ondisk`, { body: { ...(sel || {}), name: name.value.trim(), one_per_game: one } }); }
    catch (e) {   // not known: nothing counts as there (the job finds out for itself)
      if (seq === haveSeq) { haveLine.textContent = ""; allThere = false; haveBytes = 0; haveFiles = 0; showQueue(); }
      return;
    }
    if (seq !== haveSeq) return;
    allThere = false; haveBytes = 0; haveFiles = 0;
    if (!r.counted) { haveLine.textContent = " · not counted for a selection this large"; haveChoices.classList.remove("hidden"); showQueue(); return; }
    const any = r.files > 0 || r.partial > 0;
    allThere = r.of > 0 && r.files >= r.of && !r.partial; haveBytes = r.bytes || 0; haveFiles = r.files || 0;
    nothingNote.textContent = `Nothing to download: all ${r.of.toLocaleString()} file${r.of === 1 ? " is" : "s are"} already in ${r.dir}. To check or replace them, choose under Options.`;
    haveChoices.classList.toggle("hidden", !any);
    haveLine.textContent = !any ? " · none of these files are there yet"
      : ` · ${r.files.toLocaleString()} of ${r.of.toLocaleString()} file${r.of === 1 ? "" : "s"} (${fmtBytes(r.bytes)}) already there` +
        (r.changed ? `, ${r.changed.toLocaleString()} changed since (kept as they are unless checked)` : "") +
        (r.partial ? `, ${r.partial.toLocaleString()} partly downloaded (those carry on)` : "") + ` · about ${fmtBytes(Math.max(0, plan.size - r.bytes))} left to download`;
    showQueue();
  }
  // (until it's counted again, nothing counts as there: a Queue meanwhile doesn't say what an
  // older count found)
  const recount = () => { clearTimeout(haveTimer); haveSeq++; haveBytes = 0; haveFiles = 0; allThere = false; haveTimer = setTimeout(countHave, 400); };
  name.oninput = () => { showDest(); recount(); }; showDest(); countHave();
  const a = plan.archives;
  const found = [a.single ? `${a.single.toLocaleString()} single .zip/.7z` : null, a.rar ? `${a.rar.toLocaleString()} RAR` : null,
    a.split ? `${a.split.toLocaleString()} multi-part set${a.split === 1 ? "" : "s"}` : null, a.empty ? `${a.empty} empty file${a.empty === 1 ? "" : "s"} named like archives` : null].filter(Boolean);
  const opts = [
    ["off", "Don't extract", "Keep every file exactly as it was shared."],
    ["sets", "RAR and multi-part sets only", "Single .zip and .7z files stay zipped, so ROM, BIOS and asset packs keep working."],
    ["all", "Everything", "Also unpack every single .zip and .7z" + (a.single ? ` (${a.single.toLocaleString()} in this selection)` : "") + "."],
  ];
  const choices = h("div", { class: "choices" }, opts.map(([v, label, help]) => h("label", { class: "choice" },
    h("input", { type: "radio", name: "xmode", value: v, checked: v === mode, onchange: () => { mode = v; } }),
    h("div", {}, h("div", { class: "cl" }, label, v === plan.extract_default ? h("span", { class: "chip plain" }, "default") : null), h("div", { class: "ch" }, help)))));
  // what is ticked, item by item (a selection kept while browsing is easy to lose track of)
  const picked = more.picked || (sel ? basket.list(s.id) : []);
  const pickedList = picked.length ? h("details", { class: "picklist" }, h("summary", {}, `Show the ${picked.length.toLocaleString()} selected item${picked.length === 1 ? "" : "s"}`),
    h("div", { class: "pl" }, picked.slice(0, 500).map(([p, m]) => h("div", { class: "pr" }, icon(m.folder ? "folder" : "file"), h("span", { class: "pp", title: p }, p || "All files"),
      h("span", { class: "faint" }, m.folder ? `${(m.count || 0).toLocaleString()} file${m.count === 1 ? "" : "s"} · ${fmtBytes(m.size)}` : fmtBytes(m.size)))),
    picked.length > 500 ? h("div", { class: "faint small" }, `and ${picked.length - 500} more`) : null)) : null;
  // Save to: the download folder, or one of your libraries (Settings → Libraries): there each
  // game goes into the device's folder for its system, BIOS files into its BIOS folder
  const libs = plan.libraries || [];
  let lib = libs.some((l) => l.id === store.get("dl.saveto", "")) ? store.get("dl.saveto", "") : "";
  let inst = null;
  // where the files go and how many are there already, in view; the folder's name, archives and
  // files already there (rarely changed) under Options, which says what they're set to
  const optSum = h("span", { class: "faint" });
  let optsBox = null;
  const showOpt = () => { optSum.textContent = [found.length ? { off: "archives kept as they are", sets: "RAR and multi-part sets extracted", all: "every archive extracted" }[mode] : null,
    haveChoices.classList.contains("hidden") ? null : { skip: "files already there skipped", verify: "files already there checked", redownload: "files already there downloaded again" }[existing]].filter(Boolean).join(" · ") || "folder name"; };
  const folderPart = h("div", { class: "stack tight" },
    h("div", {}, h("div", { class: "k2" }, "Files go to", haveLine), dest),
    nothingNote,
    optsBox = h("details", { class: "more opts", onchange: showOpt }, h("summary", {}, "Options · ", optSum),
      h("div", { class: "stack tight" },
        h("div", { class: "form tight" }, h("label", { class: "k" }, "Folder"), name),
        found.length ? h("div", {}, h("div", { class: "k2" }, "Archives", h("span", { class: "muted" }, " · this selection has " + found.join(", "))), choices,
          plan.delete_archives ? h("div", { class: "help" }, "Archives that extract cleanly are deleted afterwards (Settings → Downloads).") : null) : null,
        h("div", {}, h("div", { class: "k2 hv" }, "Files already there"), haveChoices))));
  showOpt();
  const libPart = h("div", { class: "stack tight hidden" });
  const saveTo = libs.length ? h("select", { class: "input", "aria-label": "Save to", onchange: () => { lib = saveTo.value; store.set("dl.saveto", lib); showTarget(); } },
    h("option", { value: "", selected: !lib }, "The download folder"), libs.map((l) => h("option", { value: l.id, selected: lib === l.id }, `${l.name} (${l.kind})`))) : null;
  function showInstall(x) {
    const n = (k, one, many) => `${k.toLocaleString()} ${k === 1 ? one : many}`;
    put(libPart,
      h("div", { class: "muted small" }, h("b", {}, x.kind), " · ", h("span", { class: "mono" }, x.path)),
      x.systems.length ? h("div", { class: "rv-list" }, x.systems.map((m) => h("div", { class: "rv-item" },
        h("div", { class: "rv-t" }, h("b", {}, m.system), h("span", { class: "faint small" }, n(m.files, "file", "files"))),
        h("div", { class: "rv-s muted small" }, h("span", { class: "mono" }, m.to), h("span", { class: "faint" }, "  ← " + m.from))))) : null,
      x.bios ? h("div", { class: "muted small" }, n(x.bios, "BIOS file", "BIOS files") + " into ", h("span", { class: "mono" }, x.bios_dir)) : null,
      x.media || x.lists ? h("div", { class: "muted small" }, [x.media ? `${n(x.media, "picture, video or manual", "pictures, videos and manuals")} go along with the games` : "",
        x.lists ? `${x.media ? "; their" : "Their"} entries go into the game list${x.lists === 1 ? "" : "s"}, so they show with their names and pictures` : ""].join("") + ".") : null,
      x.lists_note ? h("div", { class: "note" }, x.lists_note) : null,
      x.there ? h("div", { class: "note ok-note" }, `${n(x.there, "file is", "files are")} already there at the same size (${fmtBytes(x.there_bytes)}): they're skipped.`) : null,
      x.skipped ? h("div", { class: "note" }, `${n(x.skipped, "file has", "files have")} no place in a library, so ${x.skipped === 1 ? "it's" : "they're"} left out: only games in a system folder and BIOS files go in one (`,
        h("span", { class: "mono" }, x.skipped_examples.join(", ") + (x.skipped > x.skipped_examples.length ? ", …" : "")), ").") : null,
      x.too_many ? h("div", { class: "note bad" }, "That's too much to put into a library in one go: pick systems or games.")
        : !x.files ? h("div", { class: "note bad" }, "Nothing here has a place in this library.") : null);
  }
  // one copy per game: when the selection takes whole system folders, each game's best release only
  const filesV = h("div", { class: "v" }, plan.files.toLocaleString()), sizeV = h("div", { class: "v" }, fmtBytes(plan.size));
  // with what's there skipped: what it adds (a pick with one more system), the whole of it beside
  function showFacts() {   // (into a library: counted against the download folder, so not said)
    const add = existing === "skip" && haveFiles > 0 && !lib;
    put(filesV, add ? [Math.max(0, plan.files - haveFiles).toLocaleString(), h("span", { class: "faint small" }, ` new of ${plan.files.toLocaleString()}`)] : plan.files.toLocaleString());
    put(sizeV, add ? [fmtBytes(Math.max(0, plan.size - haveBytes)), h("span", { class: "faint small" }, ` of ${fmtBytes(plan.size)}`)] : fmtBytes(plan.size));
  }
  const oneWords = (r) => one && r.one ? ` · ${r.one.games.toLocaleString()} games, ${r.one.left_out.toLocaleString()} files of other ${plan.regions_only ? "releases and regions" : "releases"} left out` : "";
  const oneNote = h("span", { class: "faint small" }, oneWords(plan));
  const regions = (plan.regions || []).join(", ");
  const oneBox = plan.one_can ? h("label", { class: "check", title: "Of each game's regions, revisions and betas, only the best release (with all its discs)" +
      (plan.regions_only ? `. Games released in none of ${regions} are left out.` : "") },
    h("input", { type: "checkbox", checked: one, onchange: async (ev) => {
      const want = ev.target.checked;
      let r;
      ev.target.disabled = true;
      put(oneNote, " · ", h("span", { class: "spin" }), want ? " finding the best copy of each game…" : " counting it all again…");
      try { r = await api(`/shares/${s.id}/plan`, { body: { ...(sel || {}), one_per_game: want } }); }
      catch (e) { ev.target.checked = one; oneNote.textContent = oneWords(plan); fail(e); return; }   // as it was
      finally { ev.target.disabled = false; }
      one = want;
      store.set(oneKey, one);
      plan.files = r.files; plan.size = r.size; plan.one = r.one;
      haveBytes = 0; haveFiles = 0; allThere = false;   // counted again for this
      showFacts();
      oneNote.textContent = oneWords(r);
      countHave();
      showSpace();
      if (lib) showTarget();
    } }), `One copy per game (${regions} ${plan.regions_only ? "only" : "first"})`, oneNote) : null;
  async function showTarget() {
    folderPart.classList.toggle("hidden", !!lib); libPart.classList.toggle("hidden", !lib);
    inst = null;
    showFacts();
    if (queueBtn) queueBtn.disabled = !!lib;
    if (!lib) { freeV.textContent = plan.free != null ? fmtBytes(plan.free) : "—"; showQueue(); return; }
    put(libPart, h("div", { class: "muted" }, h("span", { class: "spin" }), " Working out where it all goes…"));
    const want = lib;
    let r;
    try { r = await api(`/shares/${s.id}/plan`, { body: { ...(sel || {}), library: lib, one_per_game: one } }); } catch (e) { put(libPart, h("div", { class: "note bad" }, cap(e.message))); return; }
    if (want !== lib) return;
    inst = r.install;
    showInstall(inst);
    freeV.textContent = inst.free != null ? fmtBytes(inst.free) : "—";
    if (queueBtn) { queueBtn.disabled = !inst.files || inst.too_many; queueBtn.textContent = "Queue into " + inst.name; }
  }
  modal({ title: more.title || "Download from " + shareTitle(s), body: [
    more.title ? h("div", { class: "muted" }, "From ", h("b", {}, shareTitle(s))) : null,
    h("div", { class: "facts" },
      h("div", {}, h("div", { class: "k" }, "Files"), filesV),
      h("div", {}, h("div", { class: "k" }, "Size"), sizeV),
      h("div", {}, h("div", { class: "k" }, "Free space"), freeV)),
    pickedList,
    oneBox,
    spaceBox,
    saveTo ? h("div", { class: "form tight" }, h("label", { class: "k" }, "Save to"), saveTo) : null,
    folderPart, libPart,
    plan.active_jobs && plan.active_jobs.length ? h("div", { class: "note" }, `Another download from this share is ${plan.active_jobs[0].state}: this one starts when it finishes.`) : null,
  ], actions: [{ label: "Cancel" }, { label: over && !plan.min_free_gb ? "Queue anyway" : "Queue download", kind: "primary", ref: (b) => { queueBtn = b; if (lib) showTarget(); else showQueue(); }, run: async () => {
    // what's there already is skipped: the job (and this) shows what it adds, not the whole pick again
    const skipped = !lib && existing === "skip" ? { already: haveBytes, already_files: haveFiles } : {};
    const body = lib ? { ...(sel || {}), library: lib, label: more.label, one_per_game: one } : { ...(sel || {}), name: name.value.trim(), extract: mode, existing, label: more.label, one_per_game: one, ...skipped };
    const was = queueBtn.textContent;
    put(queueBtn, h("span", { class: "spin" }), " Queueing…");
    let r;
    try { r = await api(`/shares/${s.id}/download`, { body }); } finally { queueBtn.textContent = was; }
    const nNew = Math.max(0, r.files - (r.already_files || 0)), there = r.already_files || 0;
    toast(`Queued ${there ? "the " : ""}${nNew.toLocaleString()} ${there ? "new " : ""}file${nNew === 1 ? "" : "s"} · ${fmtBytes(Math.max(0, r.size - (r.already || 0)))}${lib && inst ? " into " + inst.name : ""}` +
      (there ? ` (${there.toLocaleString()} already there)` : ""), "ok", { label: "View in Activity", href: "#/activity" });
    if (done) done(r);
  } }] });
}

// pickSystemsDialog: some of a build's systems, each with what goes with it (artwork, videos,
// manuals, its game list, the BIOS files it uses), the emulators they run with (ticked with
// them), the big folders that go with no system (each a tick), and the front-end itself;
// then the usual review (systems.go). The picks are kept for the share, for next time.
async function pickSystemsDialog(s) {
  const box = h("div", { class: "stack" }, h("div", { class: "muted" }, h("span", { class: "spin" }), " Working out what goes with each system…"));
  let go = null;
  const close = modal({ title: "Pick systems", wide: true, body: box, actions: [{ label: "Cancel" },
    { label: "Review & download…", kind: "primary", ref: (b) => { go = b; b.disabled = true; }, run: () => { review(); return false; } }] });
  let r;
  try { r = await api(`/shares/${s.id}/systems`); } catch (e) { close(); fail(e); return; }
  if (!r.systems.length) { put(box, h("div", { class: "note" }, "This build has no systems to pick from.")); return; }
  const systems = [...r.systems].sort((a, b) => a.name.localeCompare(b.name));
  const byFolder = Object.fromEntries(r.systems.map((x) => [x.folder, x]));
  // nothing is ticked when it opens: what was ticked here last time, else nothing
  const kept = store.get("pick." + s.id, null);
  const picked = new Set((kept && kept.systems || []).filter((f) => byFolder[f]));
  const emuOn = new Set((kept && kept.emulators || []).filter((f) => r.emulators.some((e) => e.folder === f)));
  const extras = r.extras || [];
  const bios = r.bios || [];   // BIOS files and folders: each comes with any picked system that uses it
  const biosOn = () => bios.filter((b) => b.systems.some((f) => picked.has(f)));
  const extraOn = new Set((kept && kept.extras_on || []).filter((f) => extras.some((x) => x.folder === f)));
  // what's left of a folder offered as the big folders in it (TeknoParrot's emulator) comes with any of them
  const inside = (f, p) => f === p || f.startsWith(p + "/");
  const withOn = () => (r.extra_with || []).filter((w) => [...extraOn].some((f) => inside(f, w.folder)));
  // the art of the platforms whose games are in a ticked emulator's folder comes with it (once, and not again with "no games here")
  const emuArt = () => { const m = new Map(); for (const e of r.emulators) if (emuOn.has(e.folder)) for (const a of e.also_art || []) m.set(a.name, a); return [...m.values()]; };
  const lo = r.left_out || null;   // what the front-end keeps for itself (LaunchBox's update installers): never part of a pick
  const leftWords = (folders) => {   // in words: "update installers, backups, logs and image cache"
    const w = [...new Set(folders.map((f) => ({ updates: "update installers", backups: "backups", logs: "logs" })[f.toLowerCase()] || (/cache/i.test(f) ? "image cache" : f)))];
    return w.length > 1 ? `${w.slice(0, -1).join(", ")} and ${w[w.length - 1]}` : w.join("");
  };
  // the art, videos and settings of systems with no games in the build (HyperSpin's menus of
  // games kept elsewhere): a tick of its own, off unless ticked here before
  const ng = r.no_games || null;
  let ngOn = !!(ng && kept && kept.no_games);
  // ticking a system ticks the emulator it runs with, when the build says: its default, or
  // each that can run it when none is; unticking it unticks those again, unless another
  // picked system has them or they were ticked by hand (auto: emulator -> the systems it's for)
  const auto = new Map(Object.entries((kept && kept.emu_auto) || {}).filter(([e]) => emuOn.has(e)).map(([e, l]) => [e, new Set(l)]));
  const runsOf = (f) => {
    if (!r.emulators_known) return [];
    const def = r.emulators.filter((e) => (e.runs || []).includes(f));
    return def.length ? def : r.emulators.filter((e) => (e.systems || []).includes(f));
  };
  function pickSystem(f, on) {
    if (!on) {
      picked.delete(f);
      for (const [e, l] of auto) { l.delete(f); if (!l.size) { auto.delete(e); emuOn.delete(e); } }
      return;
    }
    picked.add(f);
    for (const e of runsOf(f)) {
      if (emuOn.has(e.folder) && !auto.has(e.folder)) continue;   // ticked by hand: stays as it is
      emuOn.add(e.folder);
      if (!auto.has(e.folder)) auto.set(e.folder, new Set());
      auto.get(e.folder).add(f);
    }
  }
  const base = r.base ? r.base.split("/").pop() : "";
  const fe = r.frontend || base || "the build";
  // what always comes along: the front-end, by its name ("HyperSpin (its Arcade folder)")
  const feItself = r.frontend ? `${r.frontend} itself` + (base && base.toLowerCase() !== r.frontend.toLowerCase() ? ` (the ${base} folder)` : "") : `${base || "The build"} itself`;
  const names = (l) => l.length > 3 ? `${l.slice(0, 3).join(", ")} and ${l.length - 3} more` : l.join(", ");
  const usedBy = (e) => names(e.systems.map((f) => (byFolder[f] || {}).name || f.split("/").pop()).concat(e.also || []));
  const row = (on, onchange, name, sub, n, size, mark) => h("label", {}, h("input", { type: "checkbox", checked: on, onchange }),
    h("span", { class: "nm" }, name, mark || null, sub ? h("span", { class: "faint" }, sub) : null), n != null ? h("span", { class: "n" }, n) : null, h("span", { class: "n z" }, fmtBytes(size)));
  // a system already in the download folder (picked before): all of its games, or some
  const haveMark = (x) => x.local === "ok" ? h("span", { class: "chip ok plain", title: "Its games are in your download folder already: they're skipped" }, "on disk")
    : x.local === "some" ? h("span", { class: "chip plain", title: `${x.local_files.toLocaleString()} of its ${x.local_of.toLocaleString()} game files are in your download folder already: they're skipped` }, "partly on disk") : null;
  // what ticking it brings along that's big: the emulator it runs with, when that holds the games (RPCS3's PS3 games)
  // (one most systems use, RetroArch, isn't said on each of them)
  const brings = (f) => { const big = runsOf(f).filter((e) => e.size >= 1e9 && ((e.runs || []).length || e.systems.length) <= 3);
    return big.length ? "+" + fmtBytes(big.reduce((a, e) => a + e.size, 0)) + " with " + names(big.map((e) => e.name)) : ""; };

  const filt = h("input", { class: "input", type: "search", placeholder: "Filter systems…", oninput: () => drawSystems() });
  const sysBox = h("div", { class: "syspick" }), emuBox = h("div", { class: "syspick short" }), extraBox = h("div", { class: "syspick short" }), sums = h("div");
  const ownName = (x) => x.own || x.folder.split("/").pop();   // what the build calls it (not "Roms")
  const shown = () => { const w = filt.value.trim().toLowerCase(); return systems.filter((x) => !w || `${x.name} ${ownName(x)}`.toLowerCase().includes(w)); };
  const setAll = (on) => { for (const x of shown()) pickSystem(x.folder, on); changed(); };
  function drawSystems() {
    const list = shown();
    put(sysBox, list.length ? list.map((x) => {
      const own = ownName(x);   // a LaunchBox platform's or HyperSpin system's own name, when it's shown by another
      return row(picked.has(x.folder), (ev) => { pickSystem(x.folder, ev.target.checked); changed(false); },
        x.name, [own.toLowerCase() !== x.name.toLowerCase() ? own : "", brings(x.folder)].filter(Boolean).join(" · "), nOf(x.games, "game"), x.size, haveMark(x));
    }) : h("div", { class: "faint small", style: { padding: "8px 11px" } }, "No system matches that."));
  }
  // the ones the front-end uses first; then the rest (other versions, copies and spares), apart
  const usedEmu = (e) => !r.emulators_known || e.systems.length || (e.also || []).length;
  function drawEmus() {
    const emuRow = (e) => row(emuOn.has(e.folder), (ev) => { ev.target.checked ? emuOn.add(e.folder) : emuOn.delete(e.folder); auto.delete(e.folder); changed(false); },
      e.name, r.emulators_known && usedEmu(e) ? "for " + usedBy(e) : "", null, e.size);
    const spare = r.emulators.filter((e) => !usedEmu(e));
    put(emuBox, r.emulators.filter(usedEmu).map(emuRow),
      spare.length ? h("div", { class: "syspick-sub" }, `${fe} doesn't use these: other versions, copies and spares`) : null, spare.map(emuRow));
  }
  function drawExtras() {
    const ngNames = ng ? (ng.count > 3 ? `${ng.names.slice(0, 3).join(", ")} and ${(ng.count - 3).toLocaleString()} more` : ng.names.join(", ")) : "";
    put(extraBox, ng ? row(ngOn, (ev) => { ngOn = ev.target.checked; changed(false); }, "Systems with no games here", " · " + ngNames,
      `${ng.files.toLocaleString()} file${ng.files === 1 ? "" : "s"}`, ng.size) : null,
    extras.map((x) => row(extraOn.has(x.folder), (ev) => { ev.target.checked ? extraOn.add(x.folder) : extraOn.delete(x.folder); changed(false); },
      x.folder, "", `${x.files.toLocaleString()} file${x.files === 1 ? "" : "s"}`, x.size)));
  }
  function drawSums() {
    let sys = 0, emu = 0, extra = 0;
    for (const f of picked) sys += byFolder[f].size;
    for (const b of biosOn()) sys += b.size;
    for (const e of r.emulators) if (emuOn.has(e.folder)) emu += e.size;
    if (!ngOn) for (const a of emuArt()) emu += a.size;
    for (const x of extras) if (extraOn.has(x.folder)) extra += x.size;
    for (const w of withOn()) extra += w.size;
    if (ngOn) extra += ng.size;
    const dl = sys + emu + extra + r.rest;
    const fit = r.total != null && dl > r.total ? "bad" : r.free != null && dl > r.free ? "warn" : "";
    const cells = [
      h("div", {}, h("div", { class: "k" }, "Systems"), h("div", { class: "v" }, `${picked.size} of ${r.systems.length}`), h("div", { class: "s faint" }, fmtBytes(sys))),
      r.emulators.length ? h("div", {}, h("div", { class: "k" }, "Emulators"), h("div", { class: "v" }, `${emuOn.size} of ${r.emulators.length}`), h("div", { class: "s faint" }, fmtBytes(emu))) : null,
      extras.length || ng ? h("div", {}, h("div", { class: "k" }, "Big folders"), h("div", { class: "v" }, `${extraOn.size + (ngOn ? 1 : 0)} of ${extras.length + (ng ? 1 : 0)}`), h("div", { class: "s faint" }, fmtBytes(extra))) : null,
      h("div", {}, h("div", { class: "k" }, "Download"), h("div", { class: "v" + (fit ? " " + fit : "") }, fmtBytes(dl)),
        h("div", { class: "s faint" }, `of ${fmtBytes(r.size)}` + (r.free != null ? ` · ${fmtBytes(r.free)} free` : "")),
        fit ? h("div", { class: "s " + fit + "-text", title: "Files already in your download folder are skipped, so it may need less" }, fit === "bad" ? "more than the drive holds" : "more than is free") : null),
    ].filter(Boolean);
    put(sums, h("div", { class: cells.length > 3 ? "facts four" : "facts" }, ...cells));
    go.disabled = !picked.size;
    go.title = picked.size ? "" : "Tick the systems you want";
  }
  function changed(redraw = true) {   // the emulators are drawn again either way: a system's tick ticks some
    if (redraw) { drawSystems(); drawExtras(); }
    drawEmus(); drawSums();
    store.set("pick." + s.id, { systems: [...picked], emulators: [...emuOn], extras_on: [...extraOn], no_games: ngOn,
      emu_auto: Object.fromEntries([...auto].map(([e, l]) => [e, [...l]])) });
  }
  let reviewing = false;   // (the dialog's button comes back on as soon as run returns)
  function review() {
    if (reviewing) return;
    reviewing = true;
    const on = extras.filter((x) => extraOn.has(x.folder));
    const sel = { systems: [...picked], emulators: [...emuOn], extras: on.map((x) => x.folder), no_games: ngOn };
    const items = [...picked].map((f) => [byFolder[f].name, { folder: true, size: byFolder[f].size, count: byFolder[f].files }])
      .concat(r.emulators.filter((e) => emuOn.has(e.folder)).map((e) => [`${e.name} (emulator)`, { folder: true, size: e.size, count: e.files }]))
      .concat(on.map((x) => [x.folder, { folder: true, size: x.size, count: x.files }]))
      .concat(withOn().map((w) => [`The rest of ${w.folder}`, { folder: true, size: w.size, count: w.files }]))
      .concat(ngOn ? [["Systems with no games here", { folder: true, size: ng.size, count: ng.files }]]
        : emuArt().length ? [["Art of the platforms in those emulators", { folder: true, size: emuArt().reduce((a, x) => a + x.size, 0), count: emuArt().reduce((a, x) => a + x.files, 0) }]] : [])
      .concat(biosOn().length ? [["Their BIOS files", { folder: true, size: biosOn().reduce((a, b) => a + b.size, 0), count: biosOn().reduce((a, b) => a + b.files, 0) }]] : [])
      .concat([[`${feItself} and the rest`, { folder: true, size: r.rest, count: r.rest_files }]]);
    go.disabled = true;
    put(go, h("span", { class: "spin" }), " Working out the files…");
    reviewDownload(s, sel, () => close(), { picked: items }).catch(fail).finally(() => { reviewing = false; go.textContent = "Review & download…"; go.disabled = !picked.size; });
    setTimeout(() => { if (reviewing) go.disabled = true; });   // after modal() turns it back on
  }
  drawSystems(); drawEmus(); drawExtras();
  put(box,
    h("div", { class: "muted" }, `Each system comes with its games, artwork, videos, manuals and game list${bios.length ? ", and the BIOS files it uses" : ""}. `,
      `${feItself} and the rest (themes, playlists, ${bios.length ? "BIOS files not matched to a system" : "BIOS files"}: ${fmtBytes(r.rest)}) always come along. Nothing else does unless you tick it.`,
      lo ? h("div", { class: "faint small", style: { marginTop: "4px" }, title: lo.folders.join(", ") }, `Left out of every pick: ${fe}'s ${leftWords(lo.folders)} (${fmtBytes(lo.size)}). It doesn't need them.`) : null),
    sums,   // in view while ticking: the lists scroll in their own boxes
    h("div", { class: "syspick-head" }, filt, h("button", { class: "btn sm", type: "button", onclick: () => setAll(true) }, "All"), h("button", { class: "btn sm", type: "button", onclick: () => setAll(false) }, "None")),
    sysBox,
    r.emulators.length ? h("div", { class: "stack tight" }, h("div", { class: "k2" }, "Emulators"),
      h("div", { class: "help" }, r.emulators_known ? `Ticking a system ticks the emulator ${fe} runs it with. Each one says which systems can use it, from ${fe}'s settings.` : "The build doesn't say which systems use which, so tick the ones you need."),
      emuBox) : null,
    extras.length || ng ? h("div", { class: "stack tight" }, h("div", { class: "k2" }, "Big folders"),
      h("div", { class: "help" }, "These go with none of the systems: " + (ng ? `the art, videos and settings ${fe} has for systems with no games in this build, ` : "") +
        "other collections, a system named differently, strategy guides or playlists' videos, or texture packs in a BIOS folder." +
        ((r.extra_with || []).length ? ` What else is in ${names(r.extra_with.map((w) => w.folder))} comes with any of its folders.` : "")),
      extraBox) : null);
  drawSums();
  setTimeout(() => filt.focus(), 30);
}

// ---------------------------------------------------------------- share browser
const loneTop = new Map();   // share id -> its one top folder (a share that is a single folder starts inside it)

async function pageShare(parts) {
  const sid = parts[0];
  const path = decodeURIComponent(parts.slice(1).join("/"));
  const view = $("#view");
  setTitle("Opening share…", "Catalog", "#/catalog");
  if (needsProvider()) {
    view.replaceChildren(emptyState("server", "No Usenet provider yet", "usnfetch reads shares from your own Usenet account. Add your provider, then come back to this share.",
      h("p", {}, h("a", { class: "btn primary", href: "#/setup/providers" }, "Add a provider"))));
    setTitle("Share", "Catalog", "#/catalog");
    return;
  }
  let s;
  try { s = await api("/shares/" + sid); }
  catch (e) {
    if (e.code !== "not_open") throw e;
    const link = store.get("link." + sid, null);
    s = await api("/shares/open", { body: link ? { link } : { catalog_id: sid } });
  }

  // loading / error / password
  if (s.state !== "ready") {
    const th = thinking();
    const head = h("h2", {}, s.title || "Opening the share");
    // Stop: closing the share gives up its index download (the part fetched isn't kept)
    let stopped = false;
    const stopBtn = h("button", { class: "btn sm", title: "Stop downloading its index. Opening it again starts from the beginning.", onclick: async () => {
      stopped = true; stopBtn.disabled = true;
      await api(`/shares/${sid}/close`, { body: {} }).catch(() => {});
      page.stop.forEach((f) => f()); page.stop = [];
      setTitle(s.title || "Share", "Catalog", "#/catalog");
      view.replaceChildren(h("div", { class: "note" }, "Stopped. What it had fetched of the index isn't kept, so opening it again starts from the beginning."),
        h("p", { class: "row-btns" }, h("button", { class: "btn", onclick: () => openShare(store.get("link." + sid, null) ? { link: store.get("link." + sid) } : { catalog_id: sid }).then(route).catch(fail) }, icon("refresh"), "Open it again"),
          h("a", { class: "btn ghost", href: "#/catalog" }, "Back to the catalog")));
    } }, icon("x"), "Stop");
    const box = h("div", { class: "panel" }, h("div", { class: "head" }, head), h("div", { class: "body" }, th, h("p", { class: "row-btns" }, stopBtn)));
    th.update(s);
    view.replaceChildren(box);
    const mine = page;   // a tick that comes back after another page took over leaves that page alone
    await new Promise((resolve) => {
      every(900, async () => {
        if (page !== mine || stopped) return;
        try { s = await api("/shares/" + sid); }
        catch (e) {
          if (stopped) return;
          if (e.code !== "not_open") { fail(e); return; }
          try { const link = store.get("link." + sid, null); s = await api("/shares/open", { body: link ? { link } : { catalog_id: sid } }); }   // server restarted: start again
          catch (e2) { fail(e2); }
          return;
        }
        if (page !== mine || stopped) return;
        th.update(s);
        if (s.title) head.textContent = s.title;
        if (s.state !== "loading") { page.stop.forEach((f) => f()); page.stop = []; resolve(); }
      });
    });
    if (s.state === "password") return sharePassword(s);
    if (s.state === "error") {
      setTitle(s.title || "Share", "Catalog", "#/catalog");
      const again = h("button", { class: "btn", onclick: () => openShare(store.get("link." + sid, null) ? { link: store.get("link." + sid) } : { catalog_id: sid }).then(route).catch(fail) }, icon("refresh"), "Try again");
      view.replaceChildren(h("div", { class: "note bad" }, cap(s.error)),
        h("p", { class: "row-btns" }, s.error_code === "no_provider" ? h("a", { class: "btn primary", href: "#/setup/providers" }, "Add a provider") : null, again),
        h("p", { class: "faint small" }, "The details are in the log on the ", h("a", { href: "#/system" }, "System page"), "."));
      return;
    }
  }
  renderShare(s, path);
}

function sharePassword(s) {
  setTitle(s.title || "Share", "Catalog", "#/catalog");
  const pw = h("input", { class: "input", type: "password", placeholder: "Share password" });
  $("#view").replaceChildren(h("form", { class: "panel login", onsubmit: async (ev) => {
    ev.preventDefault(); try { await api("/shares/open", { body: { link: s.link, password: pw.value } }); route(); } catch (e) { fail(e); } } },
  h("h2", {}, "Password-protected share"), h("div", { class: "muted" }, s.error), pw, h("button", { class: "btn primary" }, "Open")));
}

async function renderShare(s, path) {
  const sid = s.id, info = s.info || {}, cat = s.catalog;
  const mine = page;   // this render's page: code resuming after another page took over does nothing
  setTitle(shareTitle(s), "Catalog", "#/catalog");
  if (basket.all[sid] && basket.all[sid].title !== shareTitle(s)) { basket.all[sid].title = shareTitle(s); basket.save(); }
  // the whole build is rarely what's wanted: a plain button; the dock's Review & download is the main one
  const allBtn = h("button", { class: "btn", onclick: () => reviewDownload(s, null).catch(fail) }, icon("download"), "Download all…");
  // a build of many systems: a few of them, with their artwork and emulators
  const pickBtn = (info.inside || []).length >= 2 ? h("button", { class: "btn", title: "Download some of this build's systems, with what goes with them",
    onclick: () => pickSystemsDialog(s).catch(fail) }, icon("check"), "Pick systems…") : null;
  const addBtn = cat ? null : h("button", { class: "btn", title: "Keep this share in the catalog", onclick: async () => {
    try { await api("/catalog/add", { body: { sid } }); toast("Added to the catalog", "ok"); addBtn.remove(); s = await api("/shares/" + sid); } catch (e) { fail(e); }
  } }, icon("plus"), "Add to catalog");
  toolbar(addBtn, h("button", { class: "btn adv", onclick: () => runCheck(64) }, icon("pulse"), "Check availability"), pickBtn, allBtn);

  const summary = h("div", { class: "sharesum" });
  const dock = h("div", { class: "selbar dock hidden" });
  const crumbs = h("div", { class: "crumbs" });
  const leaf = path ? path.split("/").pop() : "";
  let view = store.get("view." + sid, null), galleryKind = "";
  let hideHave = store.get("hidehave", false);
  const viewSw = h("div", { class: "seg hidden" },   // icons only: the tooltips name them
    h("button", { class: "btn sm", title: "List", "aria-label": "List", onclick: () => setView("list") }, icon("list")),
    h("button", { class: "btn sm", title: "Box art", "aria-label": "Box art", onclick: () => setView("gallery") }, icon("grid")));
  let ssort = store.get("share.sort", "name");
  const sortSel = h("select", { class: "input sm", title: "Sort", onchange: () => setSort(sortSel.value) },
    [["name", "Name"], ["size-desc", "Largest first"], ["size-asc", "Smallest first"]].map(([v, l]) => h("option", { value: v, selected: ssort === v }, l)));
  const thName = h("th", { class: "sortable", title: "Sort by name", onclick: () => setSort("name") }, "Name", h("span", { class: "arrow" }));
  const thSize = h("th", { class: "sortable right", title: "Sort by size", onclick: () => setSort(ssort === "size-desc" ? "size-asc" : "size-desc") }, "Size", h("span", { class: "arrow" }));
  let bestFirst = false;   // a Games or BIOS search: its results are the best matches first, whatever the sort
  function showSort() {
    sortSel.value = ssort;
    thName.classList.toggle("sorted", !bestFirst && ssort === "name"); thSize.classList.toggle("sorted", !bestFirst && ssort !== "name");
    thName.querySelector(".arrow").textContent = bestFirst ? "" : ssort === "name" ? " ↓" : "";
    thSize.querySelector(".arrow").textContent = bestFirst ? "" : ssort === "size-desc" ? " ↓" : ssort === "size-asc" ? " ↑" : "";
    thName.title = bestFirst ? "Best matches first" : "Sort by name";
  }
  function setSort(v) {
    ssort = v; store.set("share.sort", v); showSort();
    if (mode === "search") runSearch(); else load();
  }
  showSort();
  const hideBox = h("input", { type: "checkbox", checked: hideHave, onchange: () => { hideHave = hideBox.checked; store.set("hidehave", hideHave); showHide(); if (mode === "search") runSearch(); else load(); } });
  // Sort and "Hide what I have" under one View button; while hiding, a chip says so (and undoes it)
  const hideLbl = h("label", { class: "check", title: "Hide files that are already in your download folder" }, hideBox, "Hide what I have");
  const viewDot = h("span", { class: "badge hidden" }, "1");
  const viewBtn = h("button", { class: "btn sm", "aria-haspopup": "dialog", title: "Sort, and hide what you have",
    onclick: () => popover(viewBtn, h("div", { class: "form filters" }, h("label", { class: "k" }, "Sort by"), sortSel, h("div", { class: "full" }, hideLbl))) }, icon("filter"), "View", viewDot);
  const hideChip = h("span", { class: "chip plain fchip hidden" }, "Hiding what you have",
    h("button", { type: "button", class: "x", title: "Show everything", "aria-label": "Show what you have too", onclick: () => { hideBox.checked = false; hideBox.dispatchEvent(new Event("change")); } }, icon("x")));
  function showHide() { viewDot.classList.toggle("hidden", !hideHave); hideChip.classList.toggle("hidden", !hideHave); }
  showHide();
  let scopeAll = !path || path === loneTop.get(sid);   // at the share's start: search all of it
  let listAll = false;   // a kind was just picked with the box empty: list every one of them here
  const q = h("input", { class: "input", type: "search", placeholder: scopeAll ? "Search this share…" : `Search in ${leaf}…`, autocomplete: "off",
    oninput: () => { if (!q.value.trim()) listAll = false; schedule(); }, onkeydown: (ev) => {
      if (ev.key !== "Escape" || (!q.value && mode !== "search")) return;
      ev.stopPropagation(); q.value = ""; listAll = false; schedule(0);   // back to the folder
    } });
  // what the search looks for: any file, or one kind (games and BIOS files from the build's own
  // lists, as on the Search page; the rest by file type). It starts on the last one picked, or
  // Games when nothing has been: the same search as the Search page, when the build has a game
  // list. Picking a kind with the box empty lists every one of them here.
  const kindWord = { games: "games", bios: "BIOS files", video: "videos", picture: "pictures", music: "music", document: "documents", archive: "archives" };
  const kindPref = store.get("share.kind", "games");   // one the build doesn't have: All files
  const kindSel = h("select", { class: "input mode", "aria-label": "Search for", title: "What to search for",
    onchange: () => { store.set("share.kind", kindSel.value); listAll = !!kindSel.value && !q.value.trim(); q.placeholder = searchHint(); schedule(0); } },
    [["", "All files"], ...((info.inside || []).length ? [["games", "Games"]] : []),
      ...(info.bios_n > 0 || (info.bios_n == null && (info.inside || []).length) ? [["bios", "BIOS"]] : []),
      ["video", "Videos"], ["picture", "Pictures"], ["music", "Music"], ["document", "Documents"], ["archive", "Archives"]].map(([v, l]) => h("option", { value: v, selected: v === kindPref }, l)));
  q.placeholder = searchHint();
  function searchHint() {
    const w = kindWord[kindSel.value];
    return w ? `Search ${w} in ${scopeAll ? "this share" : leaf}…` : scopeAll ? "Search this share…" : `Search in ${leaf}…`;
  }
  const tbody = h("tbody");
  const head = h("input", { type: "checkbox", title: "Select everything listed" });
  const galAll = h("input", { type: "checkbox" });
  const galAllLbl = h("label", { class: "check hidden", title: "Select every game shown here" }, galAll, "Select all");
  const listing = h("div", { class: "tablewrap" }, h("table", { class: "t" }, h("thead", {}, h("tr", {}, h("th", { class: "cb" }, head), thName,
    thSize, h("th", {}, ""), h("th", { class: "act" }, ""))), tbody));
  const foot = h("div", { class: "countline", style: { marginTop: "10px" } });
  const grid = h("div", { class: "gallery hidden" });
  // the path on a line of its own; then what to search for and the words, as on the Search page;
  // the rest at the end
  $("#view").replaceChildren(summary, h("div", { class: "crumbrow" }, crumbs),
    h("div", { class: "browsebar b2" }, h("div", { class: "search-bar sb2" }, kindSel, h("div", { class: "search" }, icon("search"), q)),
      h("div", { class: "b2r" }, hideChip, galAllLbl, viewSw, viewBtn)), listing, grid, foot, dock);

  // ---- the share in one line; the rest under Details
  let detailsOpen = store.get("sharedetails", false);
  // opened from the saved file list: browsing works; the rest of the index is fetched for
  // previews, box art not seen yet and checks (by itself when one is asked for, or now)
  async function fetchNow() {
    try { s = await api(`/shares/${sid}/fetch`, { body: {} }); } catch (e) { fail(e); return; }
    renderSummary(); watchFetch();
  }
  let fetchWatch = null;
  function watchFetch() {
    if (fetchWatch) return;
    fetchWatch = setInterval(async () => {
      try { s = await api("/shares/" + sid); } catch { clearInterval(fetchWatch); fetchWatch = null; return; }
      renderSummary();
      if (s.fetching) return;
      clearInterval(fetchWatch); fetchWatch = null;
      if (!s.list_only) {
        toast("Ready: previews, box art and checks work now", "ok");
        load();
        if (s.checking) runCheck(0).catch(() => {});
      }
    }, 1500);
    page.stop.push(() => { if (fetchWatch) clearInterval(fetchWatch); fetchWatch = null; });
  }
  const fetching = (e) => { if (e && e.code === "fetching_index") { s.fetching = true; renderSummary(); watchFetch(); return true; } return false; };

  let insideAll = false;   // every system shown, not just the first dozen
  function renderSummary() {
    const ck = s.check;
    const fp = (info.owner_fingerprint || "").slice(0, 16);
    const avail = s.checking ? h("span", {}, h("span", { class: "spin" }), " checking availability…")
      : ck && ck.verdict ? h("span", { title: ck.checked_at ? `${ck.sampled} articles sampled · ${ago(ck.checked_at)}` : "" }, healthChip(ck))
      : h("span", { class: "faint" }, "availability not checked");
    const fact = (k, v, sub) => h("div", { class: "card" }, h("div", { class: "k" }, k), h("div", { class: "v" }, v), sub ? h("div", { class: "s" }, sub) : null);
    const listNote = s.fetching ? h("div", { class: "note" }, h("span", { class: "spin" }), " Fetching the rest of this share's index (what previews, box art and checks need). Browsing works meanwhile; big shares take a minute or two. ",
        h("button", { class: "btn sm", title: "Stop fetching it. What it had fetched isn't kept.", onclick: async (ev) => {
          ev.currentTarget.disabled = true;
          try { s = await api(`/shares/${sid}/fetch/stop`, { body: {} }); } catch (e) { fail(e); }
        } }, icon("x"), "Stop"))
      : s.list_only ? h("div", { class: "note" + (s.fetch_error ? " bad" : "") },
        s.fetch_error ? `Couldn't fetch the rest of the index: ${s.fetch_error}. ` : "Opened from the saved file list, so browsing is instant. Previews, box art you haven't seen yet and checks need the rest of the index. ",
        h("button", { class: "btn sm", onclick: fetchNow }, icon("download"), s.fetch_error ? "Try again" : "Fetch it now"))
      : null;
    const sys = info.inside || [];
    const sysChips = sys.length ? h("div", { class: "inside-chips" }, h("span", { class: "faint small" }, `${sys.reduce((a, x) => a + x.games, 0).toLocaleString()} games:`),
      (insideAll ? sys : sys.slice(0, 12)).map((x) => h("a", { class: "chip plain sys", title: `Open ${x.folder}`, href: `#/share/${sid}/${x.folder.split("/").map(encodeURIComponent).join("/")}` },
        x.name, h("span", { class: "faint" }, " " + x.games.toLocaleString()))),
      !insideAll && sys.length > 12 ? h("a", { class: "chip plain sys", href: "#", onclick: (ev) => { ev.preventDefault(); insideAll = true; renderSummary(); } }, `+${sys.length - 12} more`) : null) : null;
    const atTop = !path || !path.includes("/") || path === loneTop.get(sid);
    if (!atTop) return put(summary, listNote);   // in a folder: the folder is the subject
    put(summary, listNote, h("div", { class: "sum-line" },
      h("b", {}, fmtBytes(info.size)), cat && cat.listed ? h("span", { class: "faint" }, `(listed as ${cat.listed})`) : null,
      h("span", {}, nOf(info.files, "file")), avail, h("span", { class: "grow" }),
      h("button", { class: "btn sm ghost adv", "aria-expanded": detailsOpen ? "true" : "false", onclick: () => { detailsOpen = !detailsOpen; store.set("sharedetails", detailsOpen); renderSummary(); } }, icon("info"), detailsOpen ? "Hide details" : "Details")),
    sysChips,
    detailsOpen ? h("div", { class: "cards adv" },
      fact("Format", `v${info.version ?? "?"} · ${info.access || "?"}`, info.created_at ? `published ${new Date(info.created_at).toLocaleDateString()}` : ""),
      fact("Small files", (info.packed || 0).toLocaleString(), "packed several to an article"),
      h("div", { class: "card" }, h("div", { class: "k" }, "Uploader"), h("div", { class: "v mono", title: info.owner_fingerprint || "" }, fp || "—"), h("div", { class: "s" }, info.signature || "")),
      h("div", { class: "card wide" }, h("div", { class: "k" }, "Availability"), h("div", { class: "v" }, avail),
        ck && ck.accounts && ck.accounts.length ? h("div", { class: "acct-list" }, ck.accounts.map((a) => h("div", { class: "r" },
          h("span", {}, a.account, a.backup ? h("span", { class: "faint" }, ` (priority ${a.priority ?? 1})`) : ""),
          a.error ? h("span", { class: "chip bad", title: a.error }, "error") : h("b", {}, `${a.available}/${ck.sampled}`)))) : null,
        h("div", { class: "s" }, ck && ck.checked_at ? `${ck.sampled} articles sampled · ${ago(ck.checked_at)} · ` : "",
          h("a", { href: "#", onclick: (ev) => { ev.preventDefault(); runCheck(512); } }, "Check more thoroughly"))),
      h("div", { class: "card wide" }, h("div", { class: "k" }, "Start over"),
        h("div", { class: "s" }, "Delete this build's saved index, box art and search lists, and forget when it was opened and what's inside. Opening it again starts from scratch. Its health and your downloads stay."),
        h("div", {}, h("button", { class: "btn sm danger", style: { marginTop: "6px" }, onclick: forgetBuild }, icon("trash"), "Forget this build")))) : null);
  }

  async function forgetBuild() {
    if (!(await confirmBox("Forget this build", `${shareTitle(s)}: its saved index, box art and search lists are deleted, and what opening it learned is forgotten. Opening it again fetches its index from Usenet, like the first time.`, "Forget it", "danger solid"))) return;
    try {
      const r = await api("/shares/forget", { body: s.link ? { link: s.link } : { catalog_id: sid } });
      toast(`Forgotten: ${r.files.toLocaleString()} cached file${r.files === 1 ? "" : "s"} (${fmtBytes(r.bytes)})`, "ok");
      location.hash = "#/catalog";
    } catch (e) { fail(e); }
  }

  // sample 0: watch a check already running (opening the share starts one), without a toast.
  // One watch at a time: a second click (or "Check more thoroughly") hands its toast to it.
  let checkWatch = null, checkToast = false;
  async function runCheck(sample) {
    if (sample) {
      try { s = await api(`/shares/${sid}/check`, { body: { sample } }); renderSummary(); }
      catch (e) { if (!fetching(e)) fail(e); else toast("Fetching the rest of the index first: the check can run once it's here"); return; }
    }
    checkToast = checkToast || !!sample;
    if (checkWatch || page !== mine) return;
    checkWatch = setInterval(async () => {
      let now;
      try { now = await api("/shares/" + sid); } catch { clearInterval(checkWatch); checkWatch = null; return; }
      if (page !== mine || !checkWatch) return;
      s = now;
      renderSummary();
      if (!s.checking) {
        clearInterval(checkWatch); checkWatch = null;
        const v = (s.check || {}).verdict;
        if (checkToast || v !== "available") toast(`Availability: ${(VERDICT[v] || ["", v])[1]}`, v === "available" ? "ok" : v === "partial" ? "" : "bad");
        checkToast = false;
      }
    }, 1200);
    page.stop.push(() => { if (checkWatch) clearInterval(checkWatch); checkWatch = null; });
  }

  // ---- selection: rows bind to the basket
  let boxes = [];   // { cb, p, meta, note } of the rows / cards on screen
  function selBox(p, meta, note) {
    const cb = h("input", { type: "checkbox", onclick: (ev) => ev.stopPropagation(),
      onchange: () => { cb.checked ? basket.add(s, p, meta) : basket.remove(sid, p); } });
    boxes.push({ cb, p, meta, note });
    return cb;
  }
  // one box for a game of several files (its discs, tracks, regions): ticks or clears them all
  function selBoxAll(parts) {
    const cb = h("input", { type: "checkbox", onclick: (ev) => ev.stopPropagation(),
      onchange: () => { for (const x of parts) cb.checked ? basket.add(s, x.p, x.meta, false) : basket.remove(sid, x.p, false); basket.save(); } });
    boxes.push({ cb, p: parts[0].p, meta: parts[0].meta, parts });
    return cb;
  }
  const isIn = (p) => basket.coveredBy(sid, p) != null || basket.has(sid, p);
  const toggleSel = (p, meta) => { if (basket.coveredBy(sid, p) != null) return; basket.has(sid, p) ? basket.remove(sid, p) : basket.add(s, p, meta); };
  let drawer = false;
  function refreshSel() {
    const items = basket.items(sid), keys = Object.keys(items);
    for (const b of boxes) {
      if (b.parts) {   // a game of several files: ticked when all are in, part-ticked when some are
        const n = b.parts.filter((x) => isIn(x.p)).length;
        b.cb.checked = n === b.parts.length; b.cb.indeterminate = n > 0 && !b.cb.checked; b.cb.disabled = false; b.cb.title = "";
        const tr = b.cb.closest("tr"); if (tr) tr.classList.toggle("sel", b.cb.checked);
        continue;
      }
      const via = basket.coveredBy(sid, b.p);
      b.cb.checked = via != null || basket.has(sid, b.p);
      b.cb.disabled = via != null;
      b.cb.title = via == null ? "" : via === "" ? "Included: the whole share is selected" : `Included: folder ${via} is selected`;
      // a folder with ticked things inside it shows a part tick and how many
      const inside = b.meta.folder && !b.cb.checked ? keys.filter((k) => b.p === "" || k.startsWith(b.p + "/")).length : 0;
      b.cb.indeterminate = inside > 0;
      if (b.note) b.note.textContent = inside ? `${inside.toLocaleString()} selected inside` : "";
      const tr = b.cb.closest("tr, .gcard"); if (tr) tr.classList.toggle("sel", b.cb.checked);
    }
    const free = boxes.filter((b) => !b.cb.disabled);
    head.checked = boxes.length > 0 && boxes.every((b) => b.cb.checked);
    galAll.checked = free.length > 0 && free.every((b) => b.cb.checked) && boxes.length > 0;
    const t = basket.totals(sid);
    dock.classList.toggle("hidden", !t.n);
    if (!t.n) { drawer = false; return; }
    const nf = keys.filter((k) => items[k].folder).length, nx = t.n - nf;
    const what = [nf ? `${nf.toLocaleString()} folder${nf === 1 ? "" : "s"}` : "", nx ? `${nx.toLocaleString()} file${nx === 1 ? "" : "s"}` : ""].filter(Boolean).join(" and ");
    put(dock, h("div", { class: "dock-row" },
      h("button", { class: "btn ghost sm", "aria-expanded": drawer ? "true" : "false", title: "List what is selected", onclick: () => { drawer = !drawer; refreshSel(); } },
        icon(drawer ? "x" : "list"), h("b", {}, `${what} selected`)),
      h("span", { class: "muted" }, nf ? `${t.files.toLocaleString()} file${t.files === 1 ? "" : "s"} in all · ${fmtBytes(t.size)}` : fmtBytes(t.size)),
      h("span", { class: "faint dock-hint" }, "kept while you browse other folders"), h("span", { class: "grow" }),
      h("button", { class: "btn ghost", onclick: () => basket.clearUndo(sid) }, "Clear"),
      h("button", { class: "btn primary", onclick: () => reviewDownload(s, basket.body(sid), () => basket.clear(sid)).catch(fail) }, icon("download"), "Review & download…")),
    drawer ? h("div", { class: "drawer" }, basket.list(sid).map(([p, m]) => h("div", { class: "pr" }, icon(m.folder ? "folder" : "file"),
      h("a", { class: "pp", href: "#", title: p, onclick: (ev) => { ev.preventDefault(); goFolder(m.folder ? p : parentOf(p)); } }, p || "All files"),
      h("span", { class: "faint nowrap" }, m.folder ? `${(m.count || 0).toLocaleString()} file${m.count === 1 ? "" : "s"} · ${fmtBytes(m.size)}` : fmtBytes(m.size)),
      h("button", { class: "btn ghost icon sm", title: "Take out of the selection", onclick: () => basket.remove(sid, p) }, icon("x"))))) : null);
  }
  page.onBasket = refreshSel;
  head.onchange = () => {
    const on = head.checked;
    if (mode === "list" && lst.t && lst.t.truncated) {     // not every file is listed: take the folder itself
      on ? basket.add(s, path, { folder: true, size: lst.t.size, count: lst.t.count }) : basket.remove(sid, path);
      return;
    }
    for (const b of boxes) if (!b.cb.disabled) for (const x of b.parts || [{ p: b.p, meta: b.meta }]) on ? basket.add(s, x.p, x.meta, false) : basket.remove(sid, x.p, false);
    basket.save();
  };
  galAll.onchange = () => {
    const on = galAll.checked;
    for (const b of boxes) if (!b.cb.disabled && !b.meta.folder) on ? basket.add(s, b.p, b.meta, false) : basket.remove(sid, b.p, false);
    basket.save();
  };

  // ---- rows
  const fileUrl = (f, dl) => `/api/shares/${sid}/file/${f.fid}${dl ? "?download=1" : ""}`;
  // a link that streams a file: on a share opened from its file list, fetch the rest of the index first
  function needIndex(ev) {
    if (!s.list_only) return;
    ev.preventDefault();
    if (!s.fetching) fetchNow();
    toast("Fetching the rest of this share's index first; this works once it's here");
  }
  async function preview(f) {
    if (s.list_only && !f.mime.startsWith("image/")) {   // pictures may be in the art cache
      if (!s.fetching) fetchNow();
      toast("Fetching the rest of this share's index first; the preview works once it's here");
      return;
    }
    const url = fileUrl(f);
    let body;
    if (f.mime.startsWith("video/")) body = h("video", { src: url, controls: true, autoplay: true });
    else if (f.mime.startsWith("audio/")) body = h("audio", { src: url, controls: true, autoplay: true });
    else if (f.mime.startsWith("image/")) body = h("img", { src: url, alt: f.name });
    else {
      const pre = h("pre", {}, "loading…"); body = pre;
      fetch(url, { headers: { Range: "bytes=0-262143" }, credentials: "same-origin" }).then((r) => r.text())
        .then((t) => { pre.textContent = t + (f.size > 262144 ? "\n\n… (first 256 KB)" : ""); }).catch((e) => { pre.textContent = String(e); });
    }
    modal({ title: f.name, wide: true, body: [body, h("div", { class: "muted" }, `${fmtBytes(f.size)} · streamed from Usenet, nothing is saved`)],
      actions: [{ label: "Save to this computer", run: () => { location.href = fileUrl(f, true); } }, { label: "Close", kind: "primary" }] });
  }
  const previewable = (f) => /^(video|audio|image|text)\//.test(f.mime) || /\.(txt|nfo|xml|json|cfg|ini|md|log|csv|sh|bat|yml|yaml|dat)$/i.test(f.name);
  const goFolder = (p) => { location.hash = `#/share/${sid}/${p.split("/").map(encodeURIComponent).join("/")}`; };
  const parentOf = (p) => (p.includes("/") ? p.slice(0, p.lastIndexOf("/")) : "");
  const storage = (f) => (f.packed ? "stored with other small files in one article" : f.size === 0 ? "empty file" : `${f.segments.toLocaleString()} article${f.segments === 1 ? "" : "s"}`);

  function folderRow(d, inSearch) {
    const sub = inSearch && parentOf(d.path) ? h("div", { class: "sub" }, parentOf(d.path)) : null;
    const note = h("span", { class: "chip info plain insel" });
    return h("tr", { class: "folder-row", onclick: () => goFolder(d.path) },
      h("td", { class: "cb" }, selBox(d.path, { folder: true, size: d.size, count: d.count }, note)),
      h("td", {}, h("div", { class: "name-cell folder" }, icon("folder"), h("div", { class: "nmwrap" },
        h("a", { class: "nm", href: "#", onclick: (ev) => { ev.preventDefault(); ev.stopPropagation(); goFolder(d.path); } }, d.name), kindChip(d), sub))),
      h("td", { class: "right nowrap" }, fmtBytes(d.size)), h("td", { class: "muted nowrap" }, `${d.count.toLocaleString()} file${d.count === 1 ? "" : "s"}`,
        d.local ? [" ", folderChip(d)] : null, " ", note), h("td", { class: "act" }));
  }
  // how much of a folder is in the download folder: all of it, or how many of its files
  const folderChip = (d) => d.local === "ok" ? h("span", { class: "chip ok plain", title: "All of this folder's files are in your download folder" }, "on disk")
    : d.local === "some" ? h("span", { class: "chip plain", title: `${d.local_files.toLocaleString()}${d.local_more ? " or more" : ""} of its ${d.count.toLocaleString()} files are in your download folder` },
      `${d.local_files.toLocaleString()}${d.local_more ? "+" : ""} on disk`) : null;
  // in a Games or BIOS search: the game's console, or what the BIOS file is
  const kindChip = (x) => x.system || x.label ? h("span", { class: "chip plain kindchip" }, [x.label, x.system].filter(Boolean).join(" · ")) : null;
  function localChip(f) {
    if (f.local === "ok") return h("span", { class: "chip ok", title: "Already in your download folder" }, icon("check"), "on disk");
    if (f.local === "partial") return h("span", { class: "chip warn", title: "A download of this file is under way or was stopped part-way" }, "partial");
    if (f.local === "differs") return h("span", { class: "chip plain", title: "Your download folder has this file, changed since it was downloaded (a game list the front-end rewrote, settings you edited). A download keeps it as it is, unless you choose Check them first." }, "changed");
    return null;
  }
  // a game of several files (discs, tracks, regions) in a Games search: one row, one box for all
  function gameRow(g) {
    const parts = g.parts.map((x) => ({ p: x.path, meta: x.type === "folder" ? { folder: true, size: x.size, count: x.count } : { size: x.size } }));
    const names = g.parts.map((x) => x.name);
    return h("tr", {},
      h("td", { class: "cb" }, selBoxAll(parts)),
      h("td", {}, h("div", { class: "name-cell" }, icon("file"), h("div", { class: "nmwrap" },
        h("span", { class: "nm" }, g.name), kindChip(g),
        h("div", { class: "sub", title: names.join("\n") }, `${names.length} files: ${names.slice(0, 3).join(", ")}${names.length > 3 ? ", …" : ""}`),
        h("a", { class: "sub", href: "#", title: "Open this folder", onclick: (ev) => { ev.preventDefault(); goFolder(g.folder); } }, g.folder)))),
      h("td", { class: "right nowrap" }, fmtBytes(g.size)),
      h("td", { class: "nowrap" }, g.parts.every((x) => x.local === "ok") ? localChip({ local: "ok" }) : null),
      h("td", { class: "act" }));
  }
  function fileRow(f, inSearch) {
    const sub = inSearch ? h("a", { class: "sub", href: "#", title: "Open this folder", onclick: (ev) => { ev.preventDefault(); goFolder(f.folder || ""); } }, f.folder || "All files") : null;
    return h("tr", {},
      h("td", { class: "cb" }, selBox(f.path, { size: f.size })),
      h("td", {}, h("div", { class: "name-cell" }, icon("file"), h("div", { class: "nmwrap" },
        previewable(f) ? h("a", { class: "nm", href: "#", onclick: (ev) => { ev.preventDefault(); preview(f); } }, f.name) : h("span", { class: "nm" }, f.name), kindChip(f), sub))),
      h("td", { class: "right nowrap", title: storage(f) }, fmtBytes(f.size)),
      h("td", { class: "nowrap" }, localChip(f) || (f.size === 0 ? h("span", { class: "chip" }, "empty") : null)),
      h("td", { class: "act" },
        previewable(f) ? h("button", { class: "btn ghost icon", title: "Preview (streamed from Usenet)", onclick: () => preview(f) }, icon("eye")) : null,
        h("a", { class: "btn ghost icon adv", title: "Open in a new tab, straight from Usenet", href: fileUrl(f), target: "_blank", onclick: needIndex }, icon("ext")),
        h("a", { class: "btn ghost icon", title: "Save to this computer through the browser (not the download folder)", href: fileUrl(f, true), onclick: needIndex }, icon("save"))));
  }

  // ---- folder listing: one folder at a time, its files in pages of PAGE
  const PAGE = 1000;
  let mode = "list";
  let lst = { t: null, files: [] };
  function renderFoot() {
    const t = lst.t;
    put(foot, h("span", {}, `${t.folders.length.toLocaleString()} folder${t.folders.length === 1 ? "" : "s"}, ${t.file_total.toLocaleString()} file${t.file_total === 1 ? "" : "s"} here`),
      h("span", {}, `${fmtBytes(t.size)} in this folder (${nOf(t.count, "file")} in all)`),
      t.truncated ? [h("span", { class: "muted" }, `showing ${lst.files.length.toLocaleString()}`),
        h("button", { class: "btn sm", onclick: () => load(true) }, `Load ${Math.min(PAGE, t.file_total - lst.files.length).toLocaleString()} more`)] : null,
      lst.hidden ? h("span", { class: "muted" }, `${lst.hidden.toLocaleString()} you already have hidden`) : null,
      h("span", { class: "faint adv" }, "Preview and Save come straight from Usenet to this browser, not to your download folder."));
  }

  // ---- gallery: box art for game folders (LaunchBox, RetroBat / EmulationStation) and picture folders
  const showGallery = () => !!galleryKind && (view === "gallery" || (view == null && (galleryKind === "launchbox" || galleryKind === "es")));
  function setView(v) {
    view = v; store.set("view." + sid, v);
    if (mode === "search") { q.value = ""; listAll = false; mode = "list"; }
    load();
  }
  let gal = { next: 0, truncated: false, shown: 0, matched: 0, hidden: 0 };
  // each fresh listing (another folder, sort or view) starts a new turn, and an answer from an
  // older turn is dropped; "Load more" goes one at a time, each starting where the last ended
  let listTurn = 0, galTurn = 0, moreBusy = false;
  const initials = (t) => (t.match(/[\p{L}\p{N}]+/gu) || []).slice(0, 3).map((w) => w[0]).join("").toUpperCase();
  function card(it) {
    const f = it.file, meta = { size: f.size };
    const ph = () => h("div", { class: "ph" }, h("b", {}, initials(it.title) || "?"), h("span", {}, it.title));
    const art = it.art ? h("img", { loading: "lazy", decoding: "async", alt: it.title, src: `/api/shares/${sid}/file/${it.art}`, onerror: (ev) => ev.target.replaceWith(ph()) }) : ph();
    return h("div", { class: "gcard" },
      h("div", { class: "art", title: "Select (or take out)", onclick: () => toggleSel(f.path, meta) }, art, localChip(f),
        h("button", { class: "btn icon sm ginfo", title: "Details", onclick: (ev) => { ev.stopPropagation(); cardInfo(it); } }, icon("info"))),
      h("label", { class: "gmeta" }, selBox(f.path, meta), h("div", { class: "gt" }, h("div", { class: "nm", title: f.name }, it.title), h("div", { class: "sub" }, fmtBytes(f.size)))));
  }
  function cardInfo(it) {
    const f = it.file;
    const inSel = () => basket.has(sid, f.path) || basket.coveredBy(sid, f.path) != null;
    modal({ title: it.title, wide: false, body: [
      it.art ? h("img", { class: "cover", src: `/api/shares/${sid}/file/${it.art}`, alt: it.title }) : null,
      h("div", { class: "facts" },
        h("div", {}, h("div", { class: "k" }, "File"), h("div", { class: "v small", title: f.name }, f.name)),
        h("div", {}, h("div", { class: "k" }, "Size"), h("div", { class: "v" }, fmtBytes(f.size))),
        h("div", {}, h("div", { class: "k" }, "On disk"), h("div", { class: "v" }, f.local === "ok" ? "yes" : f.local || "no"))),
    ], actions: [
      { label: "Save to this computer", run: () => { location.href = fileUrl(f, true); } },
      { label: inSel() ? "Selected" : "Add to selection", kind: "primary", run: () => { if (!inSel()) basket.add(s, f.path, { size: f.size }); } },
    ] });
  }
  async function loadGallery(more = false) {
    let g;
    if (more && moreBusy) return;
    const turn = more ? galTurn : ++galTurn;
    if (!more) { put(grid, h("div", { class: "empty" }, h("span", { class: "spin" }), " finding box art…")); boxes = []; }
    if (more) moreBusy = true;
    try { g = await api(`/shares/${sid}/gallery?path=${encodeURIComponent(path)}&offset=${more ? gal.next : 0}&limit=300&sort=${ssort}`); }
    catch (e) { if (e.code === "not_open") { route(); return; } fail(e); return; }
    finally { if (more) moreBusy = false; }
    if (turn !== galTurn || mode !== "list" || !showGallery()) return;
    if (!more) {
      gal = { next: 0, truncated: false, shown: 0, matched: 0, hidden: 0 };
      grid.replaceChildren();
      if (g.folders.length) grid.append(h("div", { class: "gfolders" }, g.folders.map((d) => h("a", { class: "gfolder", href: "#", onclick: (ev) => { ev.preventDefault(); goFolder(d.path); } },
        icon("folder"), h("span", {}, d.name), h("span", { class: "faint" }, d.count.toLocaleString())))));
    }
    gal.next = g.next; gal.truncated = g.truncated; gal.matched += g.matched;
    const items = g.items.filter((it) => !(hideHave && it.file.local === "ok"));
    gal.hidden += g.items.length - items.length; gal.shown += items.length;
    grid.append(...items.map(card));
    if (!gal.shown && !g.folders.length) grid.append(emptyState(null, null, "Nothing to show here."));
    const kind = { launchbox: `LaunchBox art for ${g.platform}`, es: "art from the folders beside the games", images: "pictures in this folder" }[g.kind] || "";
    put(foot, h("span", {}, `${gal.shown.toLocaleString()} shown${kind ? " · " + kind : ""}`),
      g.kind !== "images" ? h("span", { class: "muted" }, `${gal.matched.toLocaleString()} with box art`) : null,
      gal.hidden ? h("span", { class: "muted" }, `${gal.hidden.toLocaleString()} you already have hidden`) : null,
      gal.truncated ? h("button", { class: "btn sm", onclick: () => loadGallery(true) }, "Load more") : null,
      h("span", { class: "faint" }, "Click a cover to select it. Covers stream from Usenet as you scroll."));
    refreshSel();
  }
  async function load(more = false) {
    let t;
    if (bestFirst) { bestFirst = false; showSort(); }   // a folder is in the order chosen
    if (more && moreBusy) return;
    const turn = more ? listTurn : ++listTurn;
    const offset = more ? lst.files.length : 0;
    if (more) moreBusy = true;
    try { t = await api(`/shares/${sid}/tree?path=${encodeURIComponent(path)}&offset=${offset}&limit=${PAGE}&sort=${ssort}`); }
    catch (e) { if (e.code === "not_open") { route(); return; } fail(e); return; }   // closed (idle or restart): re-open
    finally { if (more) moreBusy = false; }
    if (turn !== listTurn || mode !== "list") return;
    // a share that is one folder at the top: that folder is where it starts
    if (!more && !path && t.folders.length === 1 && !t.files.length) {
      loneTop.set(sid, t.folders[0].path);
      history.replaceState(null, "", `#/share/${sid}/${t.folders[0].path.split("/").map(encodeURIComponent).join("/")}`);
      route();
      return;
    }
    if (!more) {
      lst = { t, files: [] }; boxes = [];
      galleryKind = t.gallery || "";
      viewSw.classList.toggle("hidden", !galleryKind);
      const gview = showGallery();
      galAllLbl.classList.toggle("hidden", !gview);
      for (const [i, b] of [...viewSw.children].entries()) b.classList.toggle("on", (i === 1) === gview);
      if (gview) { listing.classList.add("hidden"); grid.classList.remove("hidden"); loadGallery(); return; }
      listing.classList.remove("hidden"); grid.classList.add("hidden");
    }
    lst.t.truncated = t.truncated;
    lst.files.push(...t.files);
    const rows = more ? [] : t.folders.map((d) => folderRow(d, false));
    let hidden = 0;
    for (const f of t.files) { if (hideHave && f.local === "ok") { hidden++; continue; } rows.push(fileRow(f, false)); }
    lst.hidden = (more ? lst.hidden || 0 : 0) + hidden;
    if (more) tbody.append(...rows);
    else {
      if (!rows.length) rows.push(h("tr", {}, h("td", { colspan: 5 }, emptyState(null, null, lst.hidden ? "You already have everything listed here." : "Empty folder"))));
      tbody.replaceChildren(...rows);
    }
    renderFoot(); refreshSel();
  }
  // the path from the share's start: "All files", or its lone top folder
  const segs = path ? path.split("/") : [];
  const top = loneTop.get(sid);
  const fromTop = top && (path === top || path.startsWith(top + "/")) ? 1 : 0;
  const href = (n) => `#/share/${sid}/${segs.slice(0, n).map(encodeURIComponent).join("/")}`;
  put(crumbs, fromTop ? h("a", { href: href(1), class: segs.length === 1 ? "cur" : "", title: "The top of this share" }, icon("folder"), " " + segs[0])
    : h("a", { href: `#/share/${sid}`, class: segs.length ? "" : "cur" }, icon("folder"), " All files"),
  ...segs.slice(fromTop).flatMap((p, i) => [h("span", { class: "sep" }, "›"), h("a", { href: href(fromTop + i + 1), class: fromTop + i === segs.length - 1 ? "cur" : "" }, p)]));

  // ---- search: words match anywhere in the path, at least one in the name itself
  let timer = null, ctl = null;
  function schedule(ms = 250) { clearTimeout(timer); timer = setTimeout(runSearch, ms); }
  page.stop.push(() => { clearTimeout(timer); if (ctl) ctl.abort(); });
  async function runSearch() {
    const raw = q.value.trim(), kind = kindSel.value;
    const text = raw.length < 2 ? "" : raw;   // one letter: not yet a search
    if (ctl) ctl.abort();
    if (!text && !(kind && listAll)) { if (mode !== "list") { mode = "list"; load(); } return; }
    mode = "search";
    galAllLbl.classList.add("hidden");
    ctl = new AbortController();
    const scope = scopeAll ? "" : path;
    put(foot, h("span", {}, h("span", { class: "spin" }), " searching…"));
    let r;
    try { r = await api(`/shares/${sid}/search?q=${encodeURIComponent(text)}&path=${encodeURIComponent(scope)}&limit=300&sort=${ssort}&kind=${kind}`, { signal: ctl.signal }); }
    catch (e) { if (e.name === "AbortError") return; if (e.code === "not_open") { route(); return; } fail(e); return; }
    if (!r || mode !== "search" || q.value.trim() !== raw || kindSel.value !== kind) return;
    boxes = [];
    listing.classList.remove("hidden"); grid.classList.add("hidden");
    const where = scope ? " in " + leaf : "";
    // what you already have: a file on disk, a folder there, a game with every file there
    const have = (x) => x.type === "game" ? x.parts.every(have) : x.local === "ok";
    const all = r.items ? r.items : [...r.folders.map((d) => ({ ...d, type: "folder" })), ...r.files.map((f) => ({ ...f, type: "file" }))];
    const showing = all.filter((x) => !(hideHave && have(x)));
    const rows = showing.map((x) => x.type === "game" ? gameRow(x) : x.type === "folder" ? folderRow(x, true) : fileRow(x, true));
    // the same words in every file: a manual or a video isn't in the game list
    const allFiles = (t) => h("a", { href: "#", onclick: (ev) => { ev.preventDefault(); kindSel.value = ""; listAll = false; q.placeholder = searchHint(); runSearch(); } }, t);
    if (!rows.length) rows.push(h("tr", {}, h("td", { colspan: 5 }, emptyState(null, null,
      all.length ? "You already have everything that matches here."
        : r.no_list ? `usnfetch hasn't found any ${kindWord[kind]} in this build.`
          : text ? (kind ? `No ${kindWord[kind]} ${kind === "music" ? "matches" : "match"} “${text}”${where}.` : `Nothing matches “${text}”${where}.`) : `No ${kindWord[kind]}${where}.`,
      kind && text && !all.length ? allFiles("Look in all files") : null))));
    tbody.replaceChildren(...rows);
    const n = (x, w) => `${x.toLocaleString()} ${w}${x === 1 ? "" : "s"}`;
    const ranked = kind === "games" || kind === "bios", shown = all.length;
    if (bestFirst !== ranked) { bestFirst = ranked; showSort(); }
    put(foot, h("span", {}, kind ? `${n(r.file_matches, kind === "games" ? "game" : kind === "bios" ? "BIOS file" : "file")}${text ? " match" : ""}${where}`
      : `${n(r.file_matches, "file")} and ${n(r.folder_matches, "folder")} match${where}`),
      ranked ? (shown < r.file_matches ? h("span", { class: "muted" }, `showing the best ${shown.toLocaleString()}`) : null)
        : r.files.length < r.file_matches || r.folders.length < r.folder_matches ? h("span", { class: "muted" }, ssort === "name" ? "showing the first ones by path: add words to narrow it down" : "showing the largest / smallest of the matches") : null,
      scope ? h("a", { href: "#", onclick: (ev) => { ev.preventDefault(); scopeAll = true; q.placeholder = searchHint(); runSearch(); } }, "search the whole share") : null,
      kind && text && all.length ? allFiles("look in all files") : null,
      h("span", { class: "faint" }, `${r.ms} ms`));
    refreshSel();
  }

  // a download of this share finished: its files are on disk now
  page.onJobDone = (j) => { if (j.share === sid) { if (mode === "search") runSearch(); else load(); } };

  renderSummary(); refreshSel(); await load();
  if (page !== mine) return;   // load() went on to the build's one top folder (route): that page does these
  if (s.checking) runCheck(0).catch(() => {});
  if (s.fetching) watchFetch();
}

// ---------------------------------------------------------------- activity
// addLinksDialog: paste links; the ones that can't be used are marked with the reason, and the
// rest go on to the review (one share: its full review; several: the review of whole shares)
function addLinksDialog() {
  const text = h("textarea", { class: "input", rows: 6, placeholder: "One or more usn:// links" });
  const out = h("div", { class: "hidden" });
  let checked = null, go = null;   // the checked links, while the text is unchanged
  text.addEventListener("input", () => { checked = null; out.classList.add("hidden"); if (go) go.textContent = "Next"; });
  modal({ title: "Add links", body: [h("div", { class: "muted" }, "Paste share links to download them whole. You'll see what they take before anything is queued."), text, out],
    actions: [{ label: "Cancel" }, { label: "Next", kind: "primary", ref: (b) => { go = b; }, run: async () => {
      if (!checked) {
        try { checked = await api("/jobs/plan", { body: { text: text.value } }); }
        catch (e) { put(out, h("div", { class: "fstate bad" }, e.code === "no_links" ? "No usn:// links in that text." : cap(e.message))); out.classList.remove("hidden"); return false; }
        if (checked.bad.length) {   // say which lines, and why, before going on
          const n = checked.items.length;
          put(out, h("div", { class: "note bad" }, h("b", {}, `${checked.bad.length} line${checked.bad.length === 1 ? "" : "s"} can't be used:`),
            checked.bad.map((b) => h("div", { class: "badline" }, h("span", { class: "mono" }, `line ${b.line}: ${b.text}`), h("div", {}, cap(b.reason))))),
            n ? h("div", { class: "muted small" }, `${n} link${n === 1 ? " is" : "s are"} fine.`) : null);
          out.classList.remove("hidden");
          if (!n) { checked = null; return false; }
          go.textContent = `Continue with ${n} link${n === 1 ? "" : "s"}`;
          return false;
        }
      }
      const links = checked.items.map((it) => it.link);
      if (links.length === 1) {
        setTimeout(async () => { const s = await prepareShare({ link: links[0] }, checked.items[0].title).catch((e) => { fail(e); return null; }); if (s) reviewDownload(s, null).catch(fail); }, 0);
      } else setTimeout(() => reviewShares({ links }).catch(fail), 0);
    } }] });
}

// pause / resume: from the Activity page, the status bar and the tray
const throttleText = (th) => !th ? "" : th.paused ? th.reason.charAt(0).toUpperCase() + th.reason.slice(1)
  : th.limit ? `Limited to ${fmtRate(th.limit)}` + (th.reason.startsWith("schedule") ? " by the schedule" : "") : "";
function pausePrompt() {
  modal({ title: "Pause downloads", body: h("div", { class: "muted" }, "Running downloads stop and wait in the queue. They carry on from where they were when downloads resume."),
    actions: [{ label: "30 minutes", run: () => pauseFor(30) }, { label: "1 hour", run: () => pauseFor(60) }, { label: "3 hours", run: () => pauseFor(180) },
      { label: "Until I resume", kind: "primary", run: () => pauseFor(0) }] });
  return Promise.resolve();
}
async function pauseFor(min) {
  await api("/queue/pause", { body: { minutes: min } });
  toast(min ? `Paused for ${min >= 60 ? min / 60 + " h" : min + " min"}` : "Paused until you resume", "ok");
  pollStatus(); if (page.onThrottle) page.onThrottle();
}
async function resumeAll() {
  await api("/queue/resume", { body: {} });
  toast("Downloads resumed", "ok");
  pollStatus(); if (page.onThrottle) page.onThrottle();
}

// a job that failed for a provider reason: where to fix it
const providerTrouble = (d) => /username or password|can't find the server|refused the connection|no answer from|SSL|did not greet|turned the connection away|Usenet provider/i.test(d || "");

let pendingActivityAction = null;   // "add": open Add links once the page is shown
async function pageActivity() {
  setTitle("Activity");
  // (Pause and the speed limit are in the status bar, on every page)
  toolbar(h("button", { class: "btn primary", onclick: addLinksDialog }, icon("plus"), "Add links"));
  const banner = h("div", { class: "hidden" });
  const qbox = h("div", { class: "panel" }), hbox = h("div", { class: "tablewrap" });
  const qsum = h("span", { class: "muted small" });   // the queue in all: jobs, what's left, speed and ETA
  const hacts = h("span", { class: "hacts" });          // Retry failed, Clear completed
  $("#view").append(h("div", { class: "stack" }, banner, h("div", {}, h("div", { class: "qhead" }, h("h2", {}, "Queue"), qsum), qbox),
    h("div", {}, h("div", { class: "qhead hhead" }, h("h2", {}, "History"), h("span", { class: "grow" }), hacts), hbox)));
  const retryFailed = async () => {
    const r = await api("/jobs/retry-failed", { body: {} });
    toast(`${nOf(r.n, "download")} back in the queue`, "ok");
  };
  const clearCompleted = (n) => async () => {
    if (!await confirmBox("Clear completed", `Take ${nOf(n, "completed download")} out of History? Their files stay on disk.`, "Clear", "primary")) return;
    const r = await api("/jobs/clear-completed", { body: {} });
    toast(`${nOf(r.n, "completed download")} cleared from History`, "ok");
  };

  function renderThrottle(th) {
    th = th || {};
    banner.classList.toggle("hidden", !th.paused);   // paused: why nothing moves, and the way back
    put(banner, th.paused
      ? h("div", { class: "note warn bar-note" }, icon("pause"), h("span", { class: "grow" }, `${throttleText(th)}. Downloads wait in the queue and carry on when resumed.`),
        h("button", { class: "btn sm", onclick: () => resumeAll().catch(fail) }, icon("play"), "Resume now"))
      : null);
  }

  const act = (fn) => async () => { try { await fn(); refresh(); } catch (e) { fail(e); } };
  let dragging = null, moved = null;
  const commitOrder = () => api("/jobs/reorder", { body: { ids: [...qbox.querySelectorAll(".job")].map((e) => e.dataset.id) } }).then(refresh).catch(fail);
  async function refresh(live) {   // live: the 1.5 s poll (putLive)
    if (dragging) return;   // a re-render would drop the row being dragged
    let d; try { d = await api("/jobs"); } catch { return; }
    if (dragging) return;
    renderThrottle(d.throttle);
    const held = !!(d.throttle && d.throttle.paused);   // all downloads paused: the rows needn't offer Pause
    const leftOf = (js) => js.reduce((a, j) => a + Math.max(0, (j.size || 0) - (j.bytes || 0)), 0);
    const going = d.queue.filter((j) => j.state !== "paused");   // paused one by one: not in the ETA
    const left = leftOf(d.queue), unknownN = going.filter((j) => !j.size).length;
    const speed = d.queue.reduce((a, j) => a + (j.rate || 0), 0);
    const paint = live === true ? putLive : put;
    paint(qsum, d.queue.length ? [`${d.queue.length} job${d.queue.length === 1 ? "" : "s"}`, left || unknownN ? ` · ${fmtBytes(left)}${unknownN ? "+" : ""} left` : "",
      held ? " · paused" : speed > 0 ? [" · ", h("b", {}, fmtRate(speed)), unknownN ? "" : [" · ETA ", h("b", {}, fmtEta(leftOf(going) / speed))]] : ""] : null);
    const ids = d.queue.map((x) => x.job_id);
    paint(qbox, ...(d.queue.length ? d.queue.map((j, idx) => {
      const p = pct(j.bytes, j.size);
      const waiting = j.state === "queued" || j.state === "paused";
      const fp = j.file_pos && j.file_pos[1] > 1 ? `file ${j.file_pos[0]}/${j.file_pos[1]}` : "";
      const row = h("div", { class: "job" + (moved === j.job_id ? " moved" : ""), draggable: "true", "data-id": j.job_id,
        ondragstart: (ev) => { dragging = row; ev.dataTransfer.effectAllowed = "move"; ev.dataTransfer.setData("text/plain", j.job_id); setTimeout(() => row.classList.add("dragging"), 0); },
        ondragend: () => { row.classList.remove("dragging"); if (dragging) { dragging = null; moved = j.job_id; setTimeout(() => { moved = null; }, 2500); commitOrder(); } },
        ondragover: (ev) => {
          if (!dragging || dragging === row) return;
          ev.preventDefault();
          const r = row.getBoundingClientRect();
          qbox.insertBefore(dragging, ev.clientY > r.top + r.height / 2 ? row.nextSibling : row);
        },
        ondrop: (ev) => ev.preventDefault() },
        h("div", { class: "l1" }, h("span", { class: "handle", title: "Drag to change the order" }, icon("drag")), stateChip(j.state),
          h("span", { class: "nm", title: jobLabel(j) }, j.name, j.picked ? h("span", { class: "picked" }, " — " + j.picked) : null),
          h("span", { class: "grow" }),
          idx > 0 ? h("button", { class: "btn sm ghost icon", title: "Move to the top of the queue", onclick: act(() => { moved = j.job_id; setTimeout(() => { moved = null; }, 2500); return api("/jobs/reorder", { body: { ids: [j.job_id, ...ids.filter((x) => x !== j.job_id)] } }); }) }, icon("up")) : null,
          j.state === "paused" ? h("button", { class: "btn sm", title: "Let this download carry on", onclick: act(() => api(`/jobs/${j.job_id}/resume`, { body: {} })) }, icon("play"), "Resume")
            : j.state !== "stopping" && !held ? h("button", { class: "btn sm", title: "Hold this download in the queue; it carries on from where it was when resumed", onclick: act(() => api(`/jobs/${j.job_id}/pause`, { body: {} })) }, icon("pause"), "Pause") : null,
          h("button", { class: "btn sm ghost icon", title: "More", onclick: (ev) => menu(ev.currentTarget, [
            SESSION.local && j.out_dir ? ["Show in folder", () => revealJob(j.job_id)] : null,
            ["Stop and move to History", act(() => api(`/jobs/${j.job_id}/stop`, { body: {} }))],
            ["Delete (files stay)", act(async () => { if (await confirmBox("Delete job", `Delete “${jobLabel(j)}”? Downloaded files stay on disk.`, "Delete", "danger solid")) await api(`/jobs/${j.job_id}`, { method: "DELETE" }); }), "danger"],
          ]) }, icon("more"))),
        waiting ? h("div", { class: "l3" }, h("span", {}, j.state === "paused" ? "Paused" : held ? "Waiting · paused with the rest" : idx === 0 ? "Next up" : "Waiting"),
            j.size ? h("span", {}, h("b", {}, fmtBytes(j.size)), j.bytes ? ` · ${fmtBytes(j.bytes)} already done` : "") : h("span", { class: "faint" }, "size known once it starts"),
            j.detail && j.detail !== "paused" ? h("span", { class: "faint" }, j.detail) : null)
          : j.index ? [h("div", { class: "bar" }, h("i", { style: { width: pct(j.index.done, j.index.total) + "%" } })),   // its share's index first
            h("div", { class: "l3" }, j.index.saving ? h("span", {}, "Saving its index", h("span", { class: "faint" }, ` · ${fmtBytes(j.index.total)}`))   // all of it arrived
              : [h("span", {}, "Downloading its index: ", h("b", {}, pct(j.index.done, j.index.total).toFixed(1) + "%"),
                ` · ${fmtBytes(j.index.done)} of ${fmtBytes(j.index.total)}`), h("span", {}, h("b", {}, fmtRate(j.index.rate))),
                h("span", {}, "ETA ", h("b", {}, fmtEta(j.index.rate > 0 ? (j.index.total - j.index.done) / j.index.rate : 0)))])]
          : [h("div", { class: "bar" + (p >= 100 ? " done" : "") }, h("i", { style: { width: p + "%" } })),
            h("div", { class: "l3" }, h("span", {}, h("b", {}, p.toFixed(1) + "%"), ` · ${fmtBytes(j.bytes)} of ${fmtBytes(j.size)}`),
              h("span", {}, h("b", {}, fmtRate(j.rate))), h("span", {}, "ETA ", h("b", {}, fmtEta(j.eta))),
              j.phase && j.phase !== j.state ? h("span", { class: "adv" }, j.phase) : null, fp ? h("span", { class: "adv" }, fp) : null,
              j.current ? h("span", { class: "faint adv", title: j.current }, j.current) : null,
              j.missing ? h("span", { class: "chip warn" }, `${j.missing} missing`) : null, j.detail ? h("span", { class: "faint" }, j.detail) : null)]);
      return row;
    }) : [emptyState("activity", "Nothing downloading", "Queue shares from the catalog, a share page, or Add links.")]));
    paint(hacts, d.failed ? h("button", { class: "btn sm", title: "Try every failed download again: files already done are kept", onclick: act(retryFailed) },
        icon("play"), "Retry failed", h("span", { class: "badge" }, d.failed)) : null,
      d.completed ? h("button", { class: "btn sm ghost", title: "Take the completed downloads out of History. Their files stay on disk.", onclick: act(clearCompleted(d.completed)) },
        icon("trash"), "Clear completed") : null);
    paint(hbox, d.history.length ? h("table", { class: "t cardrows" },
      h("thead", {}, h("tr", {}, h("th", {}, "Name"), h("th", {}, "State"), h("th", {}, "Detail"), h("th", { class: "right" }, "Size"), h("th", {}, "Finished"), h("th", { class: "act" }, ""))),
      h("tbody", {}, d.history.map((j) => h("tr", {},
        h("td", { class: "title-cell" }, h("div", { class: "t1" }, j.name, j.picked ? h("span", { class: "picked" }, " — " + j.picked) : null),
          h("div", { class: "t2" },
            j.out_dir ? h("a", { class: "faint mono path", href: "#", title: "Copy the folder path: " + j.out_dir, onclick: (ev) => { ev.preventDefault(); copyText(j.out_dir); } }, j.out_dir) : null)),
        h("td", { class: "nowrap" }, stateChip(j.state), j.warnings && j.warnings.length ? [" ", h("span", { class: "chip warn", title: j.warnings.join("\n") }, `${j.warnings.length} warning${j.warnings.length === 1 ? "" : "s"}`)] : null),
        h("td", { class: "muted", style: { maxWidth: "380px" } }, j.detail || "",
          j.state === "failed" && providerTrouble(j.detail) ? h("div", {}, h("a", { href: "#/settings" }, "Check your Usenet provider settings"), ", then Retry.") : null),
        h("td", { class: "right nowrap" }, j.size ? fmtBytes(j.size) : h("span", { class: "faint", title: "Not known: the download stopped before its size was" }, "—")), h("td", { class: "nowrap muted" }, ago(j.finished)),
        h("td", { class: "act" },
          j.state !== "completed" ? h("button", { class: "btn sm", title: j.state === "failed" ? "Try again: files already done are kept" : "Carry on from where it stopped", onclick: act(() => api(`/jobs/${j.job_id}/resume`, { body: {} })) }, icon("play"), j.state === "failed" ? "Retry" : "Resume")
            : SESSION.local && j.out_dir ? h("button", { class: "btn sm", title: "Open " + j.out_dir + " in Explorer", onclick: () => revealJob(j.job_id) }, icon("folder"), "Show") : null,
          " ", h("button", { class: "btn sm ghost icon", title: "More", onclick: (ev) => menu(ev.currentTarget, [
            SESSION.local && j.out_dir ? ["Show in folder", () => revealJob(j.job_id)] : null,
            j.out_dir ? ["Copy folder path", () => copyText(j.out_dir)] : null,
            ["Remove from history (files stay)", act(() => api(`/jobs/${j.job_id}`, { method: "DELETE" }))],
            j.library ? null : ["Delete the files too…", act(async () => {
              // every download of a share lands in one folder: it goes with the last job that has it
              const same = (o) => o.job_id !== j.job_id && o.out_dir && j.out_dir && o.out_dir.toLowerCase() === j.out_dir.toLowerCase();
              const shared = [...d.queue, ...d.history].some(same);
              const msg = shared ? `Another job downloads to ${j.out_dir} too, so the folder stays until that job is deleted with its files. Remove “${jobLabel(j)}” from History now?`
                : `Delete “${jobLabel(j)}” and its folder${j.out_dir ? " " + j.out_dir : ""}? This can't be undone.`;
              if (await confirmBox("Delete files", msg, shared ? "Remove" : "Delete files", "danger solid")) await api(`/jobs/${j.job_id}?files=1`, { method: "DELETE" });
            }), "danger"],
          ]) }, icon("more"))))))) : emptyState(null, null, "No finished jobs yet"));
  }
  page.onThrottle = refresh;
  page.onJobDone = () => refresh();
  every(1500, () => { if (!document.hidden && !$(".modal-back") && !$(".popmenu")) refresh(true); });
  if (pendingActivityAction) { pendingActivityAction = null; addLinksDialog(); }
}

// ---------------------------------------------------------------- Usenet providers (Settings and setup)
const PRIORITY_HELP = "0 is the highest. Providers with the same priority download together, each up to its own connection count. A provider with a lower priority (a higher number) is only asked for articles the ones above it don't have: use that for a block account.";
const sw = (checked) => { const i = h("input", { type: "checkbox", checked }); return [i, h("label", { class: "switch" }, i, h("span"))]; };
let fieldN = 0;
// the data folder: where it is and what chose it, read only (it's set when usnfetch starts).
// d: the settings or setup answer (data_from, program, data_usual, index_elsewhere).
function dataFolderHelp(d) {
  const prog = d.program || "usnfetch";   // usnfetch.exe on Windows, usnfetch elsewhere
  const holds = d.index_elsewhere ? "Settings, the catalog and the job list (share indexes are in the Share index folder). " : "Settings, the catalog, the job list and share indexes. ";
  return holds + ({
    flag: "Set when usnfetch starts, with --data (in its shortcut or on the command line). To move it, close usnfetch, move the folder, then change --data.",
    env: "Set by the USNFETCH_DATA environment variable. To move it, close usnfetch, move the folder, then change that variable.",
    portable: `Beside ${prog}, because there's a file called portable next to it. To move it, close usnfetch and move the whole folder ${prog} is in.`,
    beside: `Beside ${prog}, where an older version kept its settings.` + (d.data_usual ? ` To keep it in the usual place for your user instead, close usnfetch and move usnfetch's files from here (usnfetch_gui.json, usnfetch.db and its folders) to ${d.data_usual}.` : ""),
    exe: `Beside ${prog}: there's no folder for your user's data on this computer. To keep it somewhere else, start usnfetch with --data <folder>.`,
  }[d.data_from] || `The usual place for your user. To keep it somewhere else, close usnfetch and move this folder, then start usnfetch with --data <folder>. For a portable copy, move what's in it next to ${prog} and add an empty file called portable there.`);
}
const dataFolderPath = (dir) => h("div", { class: "mono", style: { wordBreak: "break-all", padding: "6px 0" } }, dir);

// field: a label, its input and help for a .form grid. The label is tied to the input (the
// first one inside, for a switch or a row of controls), and the help is read out with it.
const field = (label, input, help) => {
  const ctl = input instanceof Element ? (input.matches("input,select,textarea") ? input : input.querySelector("input,select,textarea")) : null;
  let helpEl = null;
  if (help) helpEl = h("div", { class: "help" }, help);
  if (ctl) {
    if (!ctl.id) ctl.id = "fld" + ++fieldN;
    if (helpEl) { helpEl.id = ctl.id + "-help"; ctl.setAttribute("aria-describedby", helpEl.id); }
  }
  return [h("label", { class: "k", for: ctl ? ctl.id : null }, label), input, helpEl];
};
// advField: a setting only shown in advanced mode. why: "changed" (it differs from its default:
// shown anyway, tagged so) or "warn" (something about it needs seeing: shown anyway).
const advField = (label, input, help, why) => {
  const els = field(label, input, help).filter(Boolean);
  const tag = h("span", { class: "adv-tag" });
  els[0].append(tag);
  // mark(why): shown anyway when why is "changed" or "warn"; again after each save
  const mark = (w) => { for (const el of els) { el.classList.add("adv"); el.classList.toggle("changed", !!w); } tag.textContent = w === "changed" ? "changed" : "advanced"; };
  mark(why);
  els.mark = mark;
  return els;
};
// folderNote: what /setup/folder says about a folder: fine, what's wrong, or (amber) that its
// drive has little room, with the roomiest drive to use instead (use(path) puts that in)
function folderNote(out, r, use) {
  out.className = "fstate " + (!r.ok ? "bad" : r.low ? "warn" : "ok");
  put(out, r.ok ? `${r.exists ? "Folder exists" : "Will be created"}${r.free != null ? " · " + fmtBytes(r.free) + " free" : ""}` : cap(r.error),
    r.ok && r.low ? ": little room for builds of hundreds of GB to several TB" : null,
    r.ok && r.roomier && use ? [" ", h("button", { class: "btn xs", type: "button", onclick: () => use(r.roomier.path) }, `Use ${r.roomier.path} (${fmtBytes(r.roomier.free)} free)`)] : null);
}
const checkFolder = (path) => api("/setup/folder", { body: { path } }).catch((e) => ({ ok: false, error: e.message }));
const testMsg = (r) => cap(r.message || "");

const LIB_KINDS = { retrobat: "RetroBat", batocera: "Batocera", esde: "ES-DE / EmuDeck", launchbox: "LaunchBox" };
const LIB_HELP = {
  retrobat: ["RetroBat's folder", "D:\\RetroBat", "The one with roms and bios in it."],
  batocera: ["Batocera's share", "\\\\BATOCERA\\share", "Its network share (or the drive it's on). The one with roms and bios in it."],
  esde: ["ROMs folder", "D:\\Emulation\\roms", "The folder with a folder per system (EmuDeck: Emulation\\roms)."],
  launchbox: ["LaunchBox's folder", "D:\\LaunchBox", "The one with Games, Data and Images in it."],
};
// libraryDialog edits one library (l = null: a new one); onSave(library) stores it.
function libraryDialog(l, onSave) {
  const isNew = !l;
  l = l || { kind: "retrobat", name: "", path: "", data: "", refresh: null };
  // where its games go (kind and folders): only on the usnfetch machine
  const kind = h("select", { class: "input", ...hereOnly() }, Object.entries(LIB_KINDS).map(([v, n]) => h("option", { value: v, selected: v === l.kind }, n)));
  const name = h("input", { class: "input", value: l.name, placeholder: "e.g. Living room PC" });
  const path = h("input", { class: "input", value: l.path, ...hereOnly() });
  const data = h("input", { class: "input", value: l.data || "", placeholder: "e.g. D:\\Emulation\\tools\\downloaded_media", ...hereOnly() });
  const refresh = h("input", { class: "input", value: l.refresh || "", placeholder: "none" });
  let refreshTouched = !isNew;
  refresh.addEventListener("input", () => { refreshTouched = true; });
  const pathLabel = h("label", { class: "k" }), pathHelp = h("div", { class: "help" });
  const dataRow = [h("label", { class: "k" }, "Media folder"), h("div", { class: "inline nowrap-row" }, data, browseBtn(data)),
    h("div", { class: "help" }, "ES-DE's downloaded_media, where its pictures, videos and manuals go (EmuDeck: Emulation\\tools\\downloaded_media, or Emulation\\storage\\downloaded_media on Windows). Without it, games go in without them.")];
  const result = h("div", { class: "muted" });
  let t = null;
  const check = async () => {
    const r = await api("/libraries/check", { body: collect(true) }).catch((e) => ({ ok: false, error: e.message }));
    if (!refreshTouched && r.default_refresh !== undefined) refresh.value = r.default_refresh;
    if (kind.value === "esde" && !data.value.trim() && r.media_guess && SESSION.local) data.value = r.media_guess;
    result.className = r.ok ? (r.warn ? "note warn" : "note ok-note") : "note bad";
    result.textContent = r.ok ? (r.warn ? cap(r.warn) : `Found ${r.systems} system folder${r.systems === 1 ? "" : "s"} in ${r.roms}.`) : cap(r.error);
    return r.ok;
  };
  const showKind = () => {
    const [lbl, ph, help] = LIB_HELP[kind.value];
    pathLabel.textContent = lbl; path.placeholder = ph; pathHelp.textContent = help;
    for (const el of dataRow) el.classList.toggle("hidden", kind.value !== "esde");
    if (!refreshTouched) refresh.value = { retrobat: "http://127.0.0.1:1234/reloadgames", batocera: "http://batocera:1234/reloadgames" }[kind.value] || "";
  };
  kind.addEventListener("change", () => { showKind(); check(); });
  path.addEventListener("input", () => { clearTimeout(t); t = setTimeout(check, 400); });
  data.addEventListener("input", () => { clearTimeout(t); t = setTimeout(check, 400); });
  const collect = (forCheck) => {
    const x = { id: l.id, kind: kind.value, name: name.value.trim(), path: path.value.trim(), data: kind.value === "esde" ? data.value.trim() : "" };
    if (refreshTouched || !forCheck) x.refresh = refresh.value.trim();
    if (!refreshTouched && !forCheck) delete x.refresh;   // the server fills in the usual one
    return x;
  };
  showKind();
  if (!isNew) check();
  modal({ title: isNew ? "Add a library" : `Edit ${l.name}`, wide: true, body: h("div", { class: "form" },
    ...field("Kind", kind), ...field("Name", name, "How it shows in the download review."),
    pathLabel, h("div", { class: "inline nowrap-row" }, path, browseBtn(path)), pathHelp,
    ...dataRow,
    ...field("Reload address", refresh, "usnfetch calls it after adding games, so EmulationStation reloads its game lists (Batocera's and RetroBat's answer on port 1234). From another computer, Batocera only answers with System settings → Frontend developer options → Enable public web API access on. Empty: none."),
    h("div", { class: "full" }, result)),
  actions: [{ label: "Check", run: async () => { await check(); return false; } }, { label: "Cancel" }, { label: isNew ? "Add" : "Save", kind: "primary", run: async () => {
    if (!path.value.trim()) { result.className = "note bad"; result.textContent = "Give its folder."; return false; }
    if (!(await onSave(collect(false)))) return false;   // refused: the dialog stays, with what was typed
  } }] });
}

// providerDialog edits one provider (a = null: a new one); onSave(provider, isNew) stores it.
function providerDialog(a, onSave) {
  const isNew = !a;
  a = a || { name: "", server: "", port: 563, ssl: true, username: "", connections: 20, enabled: true, priority: 0 };
  const f = { name: h("input", { class: "input", value: a.name || "", placeholder: "optional, e.g. the provider's name" }),
    server: h("input", { class: "input", value: a.server, placeholder: "news.example.com", autocomplete: "off" }),
    port: h("input", { class: "input", type: "number", value: a.port, style: { width: "110px" } }),
    username: h("input", { class: "input", value: a.username || "", autocomplete: "off" }),
    password: h("input", { class: "input", type: "password", placeholder: a.has_password ? "unchanged" : "", autocomplete: "new-password" }),
    connections: h("input", { class: "input", type: "number", min: 1, max: 200, value: a.connections, style: { width: "110px" } }),
    priority: h("input", { class: "input", type: "number", min: 0, max: 99, value: a.priority ?? 0, style: { width: "110px" } }) };
  const [ssl, sslSw] = sw(a.ssl), [en, enSw] = sw(a.enabled);
  ssl.addEventListener("change", () => { if (+f.port.value === 563 || +f.port.value === 119) f.port.value = ssl.checked ? 563 : 119; });
  const result = h("div", { class: "muted" });
  // a saved password stays with its server: a new server name needs it typed again
  const moved = () => !isNew && a.has_password && f.server.value.trim().toLowerCase() !== (a.server || "").toLowerCase();
  f.server.addEventListener("input", () => { f.password.placeholder = !a.has_password ? "" : moved() ? "type it again for the new server" : "unchanged"; });
  const collect = () => ({ ...a, name: f.name.value.trim(), server: f.server.value.trim(), port: +f.port.value || 563, username: f.username.value.trim(),
    password: f.password.value, connections: +f.connections.value || 1, ssl: ssl.checked, enabled: en.checked, priority: Math.max(0, +f.priority.value || 0) });
  // the first provider needs only the basics; priority, name and on/off are there for more
  const more = h("details", { class: "more full", open: !isNew }, h("summary", {}, "More options: priority, name, on / off"),
    h("div", { class: "form" }, field("Priority", f.priority, PRIORITY_HELP), field("Name", f.name), field("Enabled", enSw)));
  modal({ title: isNew ? "Add a Usenet provider" : `Edit ${a.name || a.server}`, body: h("div", { class: "form" },
    field("Server", f.server), field("Port", f.port), field("SSL", sslSw, "Encrypted connection; most providers use port 563 for it."),
    field("Username", f.username), field("Password", f.password), field("Connections", f.connections, "As many as your plan allows (Easynews: 60). usnfetch never opens more than this at once, across every download, preview and check: downloads use them all and hand a few back while you preview or check something."),
    more, h("div", { class: "full" }, result)),
  actions: [{ label: "Test connection", run: async () => {
    if (moved() && !f.password.value) { result.textContent = "Type the password again: a saved password is never sent to a different server."; result.className = "note bad"; f.password.focus(); return false; }
    result.textContent = "connecting…"; result.className = "muted";
    const r = await api("/settings/test-account", { body: collect() }).catch((e) => ({ ok: false, message: e.message }));
    result.textContent = testMsg(r); result.className = r.ok ? "note ok-note" : "note bad"; return false;
  } }, { label: "Cancel" }, { label: isNew ? "Add" : "Save", kind: "primary", run: async () => {
    const p = collect();
    if (!p.server) { result.textContent = "Enter the server name."; result.className = "note bad"; return false; }
    if (moved() && !p.password) { result.textContent = "Type the password again: a saved password is never sent to a different server."; result.className = "note bad"; f.password.focus(); return false; }
    await onSave(p, isNew);
  } }] });
}

const prioChip = (a, list) => {
  const top = Math.min(...list.filter((x) => x.enabled).map((x) => x.priority || 0));
  const p = a.priority || 0;
  return h("span", { class: "chip " + (a.enabled && p === top ? "info" : ""), title: p === top ? "Downloads with the other providers of this priority" : "Asked only for articles the providers above it lack" },
    `${p}`, p === top ? " · main" : " · fill-in");
};

// providersTable lists providers with test / edit / remove; status holds test results by id.
function providersTable(list, { onEdit, onRemove, onToggle, status = {} }) {
  const sorted = [...list].sort((x, y) => (x.priority || 0) - (y.priority || 0));
  const pc = list.length > 1 ? "" : "adv";   // priorities only matter with more than one provider
  return h("div", { class: "tablewrap" }, h("table", { class: "t cardrows" },
    h("thead", {}, h("tr", {}, h("th", {}, "Provider"), h("th", {}, "User"), h("th", { class: "right" }, "Conns"), h("th", { class: pc }, "Priority"), h("th", {}, "Enabled"), h("th", { class: "act" }, ""))),
    h("tbody", {}, sorted.map((a) => {
      const [en, enSw] = sw(a.enabled);
      en.onchange = () => onToggle(a, en.checked);
      const st = status[a.id];
      return h("tr", {},
        h("td", { class: "title-cell" }, h("div", { class: "t1", style: { fontWeight: 600 } }, a.name || a.server),
          h("div", { class: "faint mono" }, `${a.server}:${a.port}${a.ssl ? " · SSL" : ""}`),
          st ? h("div", { class: st.ok ? "test ok" : st.ok === false ? "test bad" : "test" }, testMsg(st)) : null),
        h("td", {}, a.username || h("span", { class: "faint" }, "—")), h("td", { class: "right" }, a.connections),
        h("td", { class: pc }, prioChip(a, list)), h("td", {}, enSw),
        h("td", { class: "act" }, h("button", { class: "btn sm", onclick: async () => {
          status[a.id] = { message: "connecting…" }; onToggle(a, a.enabled, true);
          status[a.id] = await testProvider(a); onToggle(a, a.enabled, true);
        } }, "Test"), " ",
        h("button", { class: "btn sm ghost icon", title: "Edit", onclick: () => onEdit(a) }, icon("edit")),
        h("button", { class: "btn sm ghost icon danger", title: "Remove", onclick: () => onRemove(a) }, icon("trash"))));
    }))));
}
const testProvider = (a) => api("/settings/test-account", { body: a }).catch((e) => ({ ok: false, message: e.message }));

function providersSummary(list) {
  const on = list.filter((a) => a.enabled);
  if (!on.length) return "";
  const top = Math.min(...on.map((a) => a.priority || 0));
  const main = on.filter((a) => (a.priority || 0) === top), fill = on.filter((a) => (a.priority || 0) !== top);
  return `Downloads use ${main.reduce((n, a) => n + a.connections, 0)} connections across ${main.length} provider${main.length === 1 ? "" : "s"} at priority ${top}` +
    (fill.length ? `; ${fill.length} lower-priority provider${fill.length === 1 ? " is" : "s are"} asked only for articles those lack.` : ".");
}

function sabImportDialog(path, after) {
  const p = h("input", { class: "input", value: path || "", placeholder: "path to sabnzbd.ini" });
  modal({ title: "Import providers from SABnzbd", body: [h("div", { class: "muted" }, "Reads the news servers from SABnzbd's settings file, with their passwords, connections and priorities, and adds the ones not here yet."), p],
    actions: [{ label: "Cancel" }, { label: "Import", kind: "primary", run: async () => {
      const r = await api("/settings/import-sab", { body: { path: p.value } });
      toast(`${r.found} server${r.found === 1 ? "" : "s"} found, ${r.added} added`, "ok"); after(r.settings);
    } }] });
}

// folderPicker: browse this machine's folders (on the machine running usnfetch) and pick one
function folderPicker(start, onPick) {
  const pathIn = h("input", { class: "input mono", value: start || "", placeholder: "a full path, or pick below", onkeydown: (ev) => { if (ev.key === "Enter") { ev.preventDefault(); ev.stopPropagation(); go(pathIn.value.trim()); } } });
  const list = h("div", { class: "fpick" }), err = h("div", { class: "fstate bad hidden" });
  let cur = "", useBtn = null;
  async function go(p) {
    let r;
    try { r = await api("/fs/folders?path=" + encodeURIComponent(p || "")); }
    catch (e) { err.textContent = cap(e.message); err.classList.remove("hidden"); if (p) return go(""); return; }
    err.classList.add("hidden");
    cur = r.path; pathIn.value = r.path;
    if (useBtn) useBtn.disabled = !cur;
    put(list, r.path ? h("button", { class: "fi up", type: "button", onclick: () => go(r.parent || "") }, icon("up"), r.parent ? "Up to " + r.parent : "All drives") : null,
      r.folders.map((d) => h("button", { class: "fi", type: "button", onclick: () => go(d.path) }, icon(r.path ? "folder" : "server"), d.name)),
      !r.folders.length ? h("div", { class: "faint small", style: { padding: "8px" } }, "No folders in here.") : null,
      r.free != null ? h("div", { class: "faint small fifree" }, fmtBytes(r.free) + " free on this drive") : null);
  }
  modal({ title: "Choose a folder", body: [pathIn, err, list], actions: [{ label: "Cancel" },
    { label: "Use this folder", kind: "primary", ref: (b) => { useBtn = b; }, run: () => { if (!cur) return false; onPick(cur); } }] });
  go(start || "");
}
const browseBtn = (input, after) => h("button", { class: "btn", type: "button", ...hereOnly(), onclick:() => folderPicker(input.value.trim(), (p) => { input.value = p; input.dispatchEvent(new Event("input")); input.dispatchEvent(new Event("change")); after && after(p); }) }, icon("folder"), "Browse…");

// how shares get into usnfetch: the setup's last step and the empty catalog
let pendingCatalogAction = null;   // "import" | "link": opened by the catalog once it is shown
function addSharesHelp(compact) {
  const item = (ic, title, text, btn) => h("div", { class: "howto" }, h("div", { class: "hi" }, icon(ic)),
    h("div", {}, h("div", { class: "ht" }, title), h("div", { class: "muted" }, text), btn || null));
  const goCatalog = (what) => () => { pendingCatalogAction = what; if (location.hash === "#/catalog") route(); else location.hash = "#/catalog"; };
  return h("div", { class: "howtos" + (compact ? " compact" : "") },
    item("upload", "Import a link list", "Catalog → Add → Import a link list. Choose a file or paste text: any text with usn:// links works, such as a plain list, a CSV, or a web page you saved. Exported lists also give each share its title, listed size and source.",
      h("button", { class: "btn primary sm", onclick: goCatalog("import") }, icon("upload"), "Import a list")),
    item("link", "Open one link", "Catalog → Add → Open one link. Paste a usn:// link to browse that share, check that it is complete, and pick the files you want.",
      h("button", { class: "btn sm", onclick: goCatalog("link") }, icon("link"), "Open a link")),
    item("download", "Download links straight away", "Activity → Add links downloads one or more shares in full, without browsing them first.",
      h("button", { class: "btn sm", onclick: () => { pendingActivityAction = "add"; if (location.hash === "#/activity") route(); else location.hash = "#/activity"; } }, icon("plus"), "Add links")));
}

// ---------------------------------------------------------------- first-run setup
const SETUP_STEPS = [["welcome", "Welcome"], ["providers", "Usenet provider"], ["folders", "Folders"], ["done", "Add shares"]];
async function pageSetup(parts) {
  setTitle("Set up usnfetch");
  let info = await api("/setup");
  const step = SETUP_STEPS.some(([id]) => id === parts[0]) ? parts[0] : "welcome";
  const at = SETUP_STEPS.findIndex(([id]) => id === step);
  const go = (id) => { location.hash = "#/setup/" + id; };
  const later = async () => { await api("/setup/skip", { body: {} }); location.hash = "#/catalog"; };
  const card = h("div", { class: "panel setup" });
  $("#view").append(h("div", { class: "setup-wrap" },
    h("ol", { class: "steps" }, SETUP_STEPS.map(([id, label], i) => h("li", { class: i === at ? "on" : i < at ? "done" : "" }, h("span", { class: "n" }, i < at ? icon("check") : i + 1), label))),
    card));
  const foot = (...btns) => h("div", { class: "setup-foot" }, ...btns);

  if (step === "welcome") {
    put(card, h("div", { class: "body" }, h("h2", {}, "Welcome to usnfetch"),
      h("p", { class: "muted" }, "usnfetch downloads usn:// shares straight from your own Usenet provider, decrypting and checking every file as it lands. Setting it up takes a minute:"),
      h("ol", { class: "plan" }, h("li", {}, h("b", {}, "Your Usenet provider"), " — server, username and password, or import them from SABnzbd."),
        h("li", {}, h("b", {}, "Folders"), " — where downloads go."), h("li", {}, h("b", {}, "Adding shares"), " — how to bring in the links you have.")),
      // the moment to go portable: nothing is saved yet, so there's nothing to move
      info.data_from === "default" ? h("p", { class: "faint small" },
        `Settings and share indexes go in ${info.data_dir}, so a new version finds them wherever you put it. To keep everything next to ${info.program || "usnfetch"} instead (on a USB drive, say), close usnfetch now, put an empty file called portable there and start it again.`) : null,
      foot(h("button", { class: "btn ghost", onclick: () => later().catch(fail) }, "Set up later"), h("span", { class: "grow" }),
        h("button", { class: "btn primary", onclick: () => go("providers") }, "Start"))));
    return;
  }

  if (step === "providers") {
    const status = {};
    const listBox = h("div"), hint = h("span", { class: "faint small" });
    const next = h("button", { class: "btn primary", onclick: async () => {
      const bad = info.accounts.filter((a) => a.enabled && status[a.id] && status[a.id].ok === false);
      const why = bad.map((a) => testMsg(status[a.id]).replace(/\.?$/, ".")).join(" ");
      if (bad.length && !(await confirmBox("The connection test failed", `${why} Downloads will fail until that is fixed. Continue anyway?`, "Continue anyway"))) return;
      go("folders");
    } }, "Next");
    const turn = inTurn();   // quick toggles one after another, each with the list as it was clicked
    const save = (accounts) => turn(async () => {
      const sv = await api("/settings", { method: "PUT", body: { accounts } });
      if (turn.last()) { info.accounts = sv.accounts; render(); }
      return sv.accounts;
    });
    const testNew = async (a) => {
      status[a.id] = { message: "connecting…" }; render();
      status[a.id] = await testProvider(a); render();
    };
    const sabCallout = !!info.sab_ini && !info.accounts.length;
    const help = h("div", { class: "help" }, h("b", {}, "Priority: "), PRIORITY_HELP);
    function render() {
      const list = info.accounts;
      next.disabled = !list.some((a) => a.enabled);
      hint.textContent = next.disabled ? (list.length ? "Turn on a provider to continue" : "Add a provider to continue, or set up later") : "";
      help.classList.toggle("hidden", list.length < 2);
      put(listBox, list.length
        ? [providersTable(list, {
            status,
            onEdit: (a) => providerDialog(a, async (p) => { await save(list.map((x) => (x.id === a.id ? p : x))); testNew(info.accounts.find((x) => x.id === a.id)); }),
            onRemove: async (a) => { if (await confirmBox("Remove provider", `Remove ${a.name || a.server}?`, "Remove", "danger solid")) save(list.filter((x) => x.id !== a.id)).catch(fail); },
            onToggle: (a, on, redraw) => { if (redraw) return render(); info.accounts = info.accounts.map((x) => (x.id === a.id ? { ...x, enabled: on } : x)); save(info.accounts).catch(fail); } }),
          h("div", { class: "muted small", style: { marginTop: "8px" } }, providersSummary(list))]
        : emptyState("server", null, "No provider yet."));
    }
    render();
    // tested each time this step opens: a failed test isn't forgotten by going back or reloading
    for (const a of info.accounts) if (a.enabled) testNew(a);
    // imported here, on this page (a route() would leave the connection tests painting a page gone)
    const callout = sabCallout ? h("div", { class: "note callout" }, icon("server"),
      h("span", { class: "grow" }, "SABnzbd is set up on this computer. Import its servers, with their passwords and priorities?"),
      h("button", { class: "btn primary sm", onclick: async () => {
        try {
          const r = await api("/settings/import-sab", { body: { path: info.sab_ini } });
          info.accounts = r.settings.accounts; toast(`${r.added} provider${r.added === 1 ? "" : "s"} imported`, "ok");
          callout.remove(); render(); for (const a of info.accounts) testNew(a);
        } catch (e) { fail(e); }
      } }, "Import from SABnzbd")) : null;
    put(card, h("div", { class: "body" }, h("h2", {}, "Your Usenet provider"),
      h("p", { class: "muted" }, "usnfetch downloads from your own Usenet account, the way SABnzbd does. Add the provider you use; add more if you have them, for example a block account at a lower priority."),
      callout,
      listBox,
      h("div", { class: "row-btns" },
        h("button", { class: "btn", onclick: () => providerDialog(null, async (p) => { const before = new Set(info.accounts.map((a) => a.id)); const all = await save([...info.accounts, p]); const added = all.find((a) => !before.has(a.id)); if (added) testNew(added); }) }, icon("plus"), "Add a provider"),
        sabCallout ? null : h("button", { class: "btn ghost", onclick: () => sabImportDialog(info.sab_ini, (sv) => { info.accounts = sv.accounts; render(); for (const a of info.accounts) if (!status[a.id]) testNew(a); }) }, "Import from SABnzbd…")),
      help,
      foot(h("button", { class: "btn ghost", onclick: () => go("welcome") }, icon("back"), "Back"), h("button", { class: "btn ghost", onclick: () => later().catch(fail) }, "Set up later"),
        h("span", { class: "grow" }), hint, next)));
    return;
  }

  if (step === "folders") {
    const dl = h("input", { class: "input", value: info.complete_dir || "", ...hereOnly() });
    const ix = h("input", { class: "input", value: info.index_dir || "", ...hereOnly() });
    const dlState = h("div", { class: "fstate" }), ixState = h("div", { class: "fstate" });
    const finish = h("button", { class: "btn primary" }, "Finish setup");
    const check = async (input, out, optional) => {
      const v = input.value.trim();
      if (!v && optional) { out.className = "fstate"; out.textContent = "Empty: kept in the data folder, " + info.index_dir_default; return true; }
      const r = await checkFolder(v);
      folderNote(out, r, optional || !SESSION.local ? null : (p) => { input.value = p; check(input, out); });
      return r.ok;
    };
    let t1 = null, t2 = null;
    dl.oninput = () => { clearTimeout(t1); t1 = setTimeout(() => check(dl, dlState), 350); };
    ix.oninput = () => { clearTimeout(t2); t2 = setTimeout(() => check(ix, ixState, true), 350); };
    check(dl, dlState); check(ix, ixState, true);
    finish.onclick = async () => {
      finish.disabled = true;
      try {
        if (!(await check(dl, dlState)) || !(await check(ix, ixState, true))) return;
        await api("/setup/finish", { body: { complete_dir: dl.value.trim(), index_dir: ix.value.trim() } });
        go("done");
      } catch (e) { fail(e); } finally { finish.disabled = false; }
    };
    put(card, h("div", { class: "body" }, h("h2", {}, "Folders"),
      SESSION.local ? null : h("div", { class: "note" }, "Folders can only be changed on the machine running usnfetch. Finish with these, and change them there later in Settings if you need to."),
      h("div", { class: "form" }, h("label", { class: "k" }, "Download folder"), h("div", {}, h("div", { class: "inline nowrap-row" }, dl, browseBtn(dl)), dlState),
        h("div", { class: "help" }, "Each download gets a folder of its own in here, named after the share. Shares can be very large, so pick a drive with room.")),
      info.data_dir ? h("div", { class: "form" }, h("label", { class: "k" }, "Data folder"), dataFolderPath(info.data_dir),
        h("div", { class: "help" }, dataFolderHelp(info))) : null,
      h("details", { class: "more" + (info.index_dir ? "" : " adv") }, h("summary", {}, "Advanced: where share indexes are kept"),
        h("div", { class: "form" }, h("label", { class: "k" }, "Share index folder"), h("div", {}, h("div", { class: "inline nowrap-row" }, ix, browseBtn(ix)), ixState),
          h("div", { class: "help" }, "Each share's index, about 100 MB per TB of share, kept so it opens in seconds next time. Leave it empty to keep them in the data folder."))),
      foot(h("button", { class: "btn ghost", onclick: () => go("providers") }, icon("back"), "Back"), h("span", { class: "grow" }), finish)));
    return;
  }

  // done
  put(card, h("div", { class: "body" }, h("h2", {}, "All set: now add some shares"),
    h("p", { class: "muted" }, "usnfetch doesn't come with any shares. It opens the usn:// share links you already have:"),
    addSharesHelp(false),
    h("p", { class: "muted small" }, "Providers, the download folder and the rest can be changed later in Settings. The data folder is set when usnfetch starts (see Settings)."),
    foot(h("span", { class: "grow" }), h("button", { class: "btn", onclick: () => { location.hash = "#/catalog"; } }, "Go to the catalog"))));
}

// ---------------------------------------------------------------- settings
// Settings save as they change (no Save buttons to forget); each panel says when it saved.
async function pageSettings() {
  setTitle("Settings");
  let s = await api("/settings");
  const view = $("#view");
  const [advIn, advSw] = sw(UI.advanced);
  advIn.addEventListener("change", () => setUI("advanced", advIn.checked));
  toolbar(h("label", { class: "check adv-toggle", title: "Show the settings and details most people never need" }, advSw, "Show advanced"),
    h("a", { class: "btn adv", href: "#/setup" }, "Run setup again"));
  const def = s.defaults || {};
  const chg = (k) => (k in def && (s[k] || "") !== (def[k] || "") ? "changed" : "");   // differs from its default
  const panel = (id, ic, title, extra, ...body) => {
    const st = h("span", { class: "saved faint" });
    const p = h("div", { class: "panel", id: "set-" + id }, h("div", { class: "head" }, icon(ic), h("h2", {}, title), h("span", { class: "grow" }), st, extra), h("div", { class: "body" }, ...body));
    p.saved = st;
    return p;
  };
  // saveOn: save some settings now, and say so in the panel
  async function saveOn(p, body) {
    p.saved.textContent = "saving…"; p.saved.className = "saved faint";
    try {
      s = await api("/settings", { method: "PUT", body });
      p.saved.textContent = "✓ saved"; p.saved.className = "saved ok";
      clearTimeout(p.savedT); p.savedT = setTimeout(() => { p.saved.textContent = ""; }, 2500);
      return true;
    } catch (e) { p.saved.textContent = "not saved"; p.saved.className = "saved bad"; fail(e); return false; }
  }

  // Usenet providers: edits are tested as soon as they are saved
  const accBody = h("div");
  const accStatus = {};
  const accTurn = inTurn();   // provider changes reach the server in order (quick toggles)
  const saveAccounts = (accounts, test) => accTurn(() => saveAccountsNow(accounts, test));
  async function saveAccountsNow(accounts, test) {   // test: the id of an edited provider, or "new"
    const before = new Set(s.accounts.map((x) => x.id));
    const sv = await api("/settings", { method: "PUT", body: { accounts } });
    if (!accTurn.last()) return;   // more changes wait behind this one: the screen already shows them
    s = sv; renderAccounts();
    const a = test === "new" ? s.accounts.find((x) => !before.has(x.id)) : test ? s.accounts.find((x) => x.id === test) : null;
    if (a) { accStatus[a.id] = { message: "testing the connection…" }; renderAccounts(); accStatus[a.id] = await testProvider(a); renderAccounts(); }
  }
  function renderAccounts() {
    put(accBody, s.accounts.length
      ? [providersTable(s.accounts, { status: accStatus,
          onEdit: (a) => providerDialog(a, (p) => saveAccounts(s.accounts.map((x) => (x.id === a.id ? p : x)), a.id)),
          onRemove: async (a) => { if (await confirmBox("Remove provider", `Remove ${a.name || a.server}?`, "Remove", "danger solid")) saveAccounts(s.accounts.filter((x) => x.id !== a.id)).catch(fail); },
          onToggle: (a, on, redraw) => { if (redraw) return renderAccounts(); s.accounts = s.accounts.map((x) => (x.id === a.id ? { ...x, enabled: on } : x)); saveAccounts(s.accounts).catch(fail); } }),
        h("div", { class: "muted", style: { marginTop: "10px", fontSize: "12.5px" } }, providersSummary(s.accounts))]
      : h("div", { class: "note warn" }, "No Usenet provider yet: add one, import them from SABnzbd, or ", h("a", { href: "#/setup/providers" }, "run the setup"), "."));
  }
  const accounts = panel("providers", "server", "Usenet providers", [
    h("button", { class: "btn" + (s.accounts.length ? " adv" : ""), onclick: () => sabImportDialog(s.sab_ini, (sv) => { s = sv; renderAccounts(); }) }, "Import from SABnzbd"),   // once there's a provider: rarely
    h("button", { class: "btn", onclick: () => providerDialog(null, (p) => saveAccounts([...s.accounts, p], "new")) }, icon("plus"), "Add provider")],
    accBody, h("div", { class: "help" + (s.accounts.length > 1 ? "" : " adv"), style: { marginTop: "10px" } }, h("b", {}, "Priority: "), PRIORITY_HELP));

  // downloads
  const d = { complete_dir: h("input", { class: "input", value: s.complete_dir, ...hereOnly() }),
    missing_retries: h("input", { class: "input", type: "number", min: 0, max: 10, value: s.missing_retries, style: { width: "110px" } }),
    max_parallel_jobs: h("input", { class: "input", type: "number", min: 1, max: 8, value: s.max_parallel_jobs, style: { width: "110px" } }),
    stream_connections: h("input", { class: "input", type: "number", min: 1, max: 64, value: s.stream_connections, style: { width: "110px" } }),
    min_free_gb: h("input", { class: "input", type: "number", min: 0, max: 10000, value: s.min_free_gb ?? 5, style: { width: "110px" } }),
    index_cache_gb: h("input", { class: "input", type: "number", min: 0, max: 10000, value: s.index_cache_gb ?? 20, style: { width: "110px" } }),
    index_dir: h("input", { class: "input", value: s.index_dir || "", placeholder: "empty: index_cache in the data folder", ...hereOnly() }),
    // they pick a program to run, so only the machine running usnfetch can change them
    sevenzip_path: h("input", { class: "input", value: s.sevenzip_path || "", placeholder: "empty: found by itself", ...hereOnly() }),
    unrar_path: h("input", { class: "input", value: s.unrar_path || "", placeholder: "empty: found by itself", ...hereOnly() }) };
  const sws = { verify: sw(s.verify), extract: sw(s.extract), delete_archives: sw(s.delete_archives), extract_standalone: sw(s.extract_standalone), notify: sw(s.notify),
    regions_only: sw(s.regions_only) };
  const toolLine = () => h("div", { class: "help tool" });
  const tools = { sevenzip_path: toolLine(), unrar_path: toolLine() };
  const showTools = () => {
    const t = s.tools || {};
    tools.sevenzip_path.replaceChildren(t.sevenzip ? h("span", { class: "ok-text" }, "Found: " + t.sevenzip) : h("span", { class: "bad-text" }, "Not found: .zip / .7z sets can't be extracted. Install 7-Zip or give its path."));
    tools.unrar_path.replaceChildren(t.unrar ? h("span", { class: "ok-text" }, "Found: " + t.unrar) : h("span", { class: "faint" }, "Not found: 7-Zip is used for RAR archives instead."));
  };
  showTools();
  // the advanced ones: shown anyway while they differ from their default (7-Zip: while it's not found)
  const advWhy = (k) => chg(k) || (k === "sevenzip_path" && !(s.tools || {}).sevenzip ? "warn" : "");
  const advSet = {};
  const adv = (k, label, input, help) => (advSet[k] = advField(label, input, help, advWhy(k)));
  const remark = () => { for (const [k, els] of Object.entries(advSet)) els.mark(advWhy(k)); };
  const regionsIn = h("input", { class: "input", value: (s.regions || []).join(", "), placeholder: "USA, World, Europe, Japan" });
  regionsIn.addEventListener("change", async () => {
    if (await saveOn(downloads, { regions: regionsIn.value.split(",").map((x) => x.trim()).filter(Boolean) })) regionsIn.value = s.regions.join(", ");
  });
  // the download folder is checked as it's typed: whether it can be used, and how much room it has
  const dlState = h("div", { class: "fstate" });
  let dlT = null;
  const checkDl = async () => folderNote(dlState, await checkFolder(d.complete_dir.value.trim()), SESSION.local ? (p) => { d.complete_dir.value = p; d.complete_dir.dispatchEvent(new Event("change")); checkDl(); } : null);
  d.complete_dir.addEventListener("input", () => { clearTimeout(dlT); dlT = setTimeout(checkDl, 400); });
  checkDl();
  const downloads = panel("downloads", "download", "Downloads", null,
    h("div", { class: "form" },
      h("label", { class: "k" }, "Download folder"), h("div", {}, h("div", { class: "inline nowrap-row" }, d.complete_dir, browseBtn(d.complete_dir)), dlState),
      h("div", { class: "help" }, "Each download gets a folder of its own in here, named after the share." + (SESSION.local ? "" : " It can only be changed on the machine running usnfetch.")),
      ...field("Extract archives", sws.extract[1], "RAR archives and multi-part sets (.z01, .zip.001, .7z.001). Each download can choose otherwise when you queue it."),
      ...field("Also single .zip / .7z", sws.extract_standalone[1], "Off keeps them zipped: ROM, BIOS and asset packs are meant to stay that way."),
      ...field("Delete archives after", sws.delete_archives[1], "Only for sets that extracted cleanly."),
      ...field("Keep free (GB)", d.min_free_gb, "Downloads pause when the download drive gets this full, and carry on by themselves once there's room again. 0 turns it off."),
      ...field("Preferred regions", regionsIn, "For “One copy per game”: of each game's releases, the first region here that it has, best first. Separate them with commas."),
      ...field("Only these regions", sws.regions_only[1], "“One copy per game” leaves out games that came out in none of them. Games with no region in their name (arcade sets, most disc images) stay."),
      ...field("Windows notifications", sws.notify[1], "From the tray icon when a download finishes or fails, or the disk fills up."),
      ...adv("verify", "Verify SHA-256", sws.verify[1], "Hash each file against the share's index when it completes."),
      ...adv("max_parallel_jobs", "Parallel jobs", d.max_parallel_jobs, "How many downloads run at once."),
      ...adv("missing_retries", "Missing-article retries", d.missing_retries, "Retry passes (1, 2, 3… minutes apart) for articles missing on every account."),
      ...adv("stream_connections", "Streaming connections", d.stream_connections, "At most this many of the provider's connections play files straight from Usenet in the browser; downloads hand them over while you watch."),
      ...(s.data_dir ? field("Data folder", dataFolderPath(s.data_dir), dataFolderHelp(s)) : []),
      ...adv("index_dir", "Share index folder", h("div", { class: "inline nowrap-row" }, d.index_dir, browseBtn(d.index_dir)), "Where each share's index is kept once opened. Shares don't change, so nothing here expires by age."),
      ...adv("index_cache_gb", "Full indexes, up to (GB)", d.index_cache_gb, "Downloads, previews and checks use a share's full index (about 100 MB per TB of share). Past this much, the ones used least recently are cut down to their file list, which is zipped and kept, so browsing stays instant; the rest is fetched again when needed. 0 keeps only file lists for shares not in use."),
      ...adv("sevenzip_path", "7-Zip", d.sevenzip_path, tools.sevenzip_path),
      ...adv("unrar_path", "UnRAR", d.unrar_path, tools.unrar_path)));
  const nums = new Set(["missing_retries", "max_parallel_jobs", "stream_connections", "index_cache_gb", "min_free_gb"]);
  for (const [k, el] of Object.entries(d)) el.addEventListener("change", async () => {
    if (await saveOn(downloads, { [k]: nums.has(k) ? +el.value : el.value })) {
      if (k === "sevenzip_path" || k === "unrar_path") showTools();
      remark();
    }
  });
  for (const [k, [el]] of Object.entries(sws)) el.addEventListener("change", async () => { if (await saveOn(downloads, { [k]: el.checked })) remark(); });

  // libraries: the devices' game collections a download can go into
  const libBody = h("div");
  const saveLibs = async (list) => { const ok = await saveOn(libraries, { libraries: list }); if (ok) renderLibs(); return ok; };
  function renderLibs() {
    put(libBody, s.libraries.length
      ? h("div", { class: "tablewrap" }, h("table", { class: "t cardrows" },
          h("thead", {}, h("tr", {}, h("th", {}, "Library"), h("th", {}, "Kind"), h("th", { class: "adv" }, "Reloads"), h("th", { class: "act" }, ""))),
          h("tbody", {}, s.libraries.map((l) => h("tr", {},
            h("td", { class: "title-cell" }, h("div", { class: "t1", style: { fontWeight: 600 } }, l.name), h("div", { class: "faint mono" }, l.path)),
            h("td", {}, LIB_KINDS[l.kind] || l.kind),
            h("td", { class: "muted small adv" }, l.refresh ? h("span", { class: "mono", title: "usnfetch calls this after adding games, so the front-end reloads its game lists" }, l.refresh) : "—"),
            h("td", { class: "act" },
              h("button", { class: "btn sm ghost icon", title: "Edit", onclick: () => libraryDialog(l, (x) => saveLibs(s.libraries.map((y) => (y.id === l.id ? x : y)))) }, icon("edit")),
              h("button", { class: "btn sm ghost icon danger", title: "Remove (its games stay)", onclick: async () => {
                if (await confirmBox("Remove library", `Remove ${l.name} from usnfetch? Nothing in ${l.path} is touched.`, "Remove", "danger solid")) saveLibs(s.libraries.filter((y) => y.id !== l.id));
              } }, icon("trash"))))))))
      : h("div", { class: "muted" }, "None yet. Add the RetroBat, Batocera, ES-DE or LaunchBox you play on, and downloads can go straight into it: each game into its system's folder, BIOS files into its BIOS folder."));
  }
  const libraries = panel("libraries", "folder", "Libraries", h("button", { class: "btn", ...hereOnly(), onclick: () => libraryDialog(null, (x) => saveLibs([...s.libraries, x])) }, icon("plus"), "Add library"), libBody);
  renderLibs();

  // web access
  const cur = h("input", { class: "input", type: "password", autocomplete: "current-password", placeholder: "Current password" });
  const nw = h("input", { class: "input", type: "password", autocomplete: "new-password", placeholder: "New password (8+ characters)" });
  const nw2 = h("input", { class: "input", type: "password", autocomplete: "new-password", placeholder: "New password again" });
  const port = location.port || (location.protocol === "https:" ? "443" : "80");
  const web = panel("web", "shield", "Web access", s.web.has_password ? h("span", { class: "chip ok" }, "password set") : h("span", { class: "chip warn" }, "no password"),
    h("div", { class: "form" },
      h("div", { class: "full note" }, s.web.has_password ? "Other computers can log in with this password." : ["Without a password only this machine can use the web app. Set one to reach it from other computers.",
        h("span", { class: "adv" }, " Then start it with ", h("span", { class: "mono" }, "usnfetch serve --host 0.0.0.0"), ` and open http://<this machine>:${port}/ there.`)]),
      s.web.has_password ? field("Current password", cur) : null, field("New password", nw), field("Confirm", nw2),
      h("div", {}), h("div", {}, h("button", { class: "btn", onclick: async () => {
        if (nw.value !== nw2.value) return toast("The new passwords differ", "bad");
        try { await api("/settings/web-password", { body: { current: cur.value, new: nw.value } }); toast(nw.value ? "Password set" : "Password removed", "ok"); route(); } catch (e) { fail(e); }
      } }, s.web.has_password ? "Change password" : "Set password"))));

  // speed limit and schedule: saved as they change
  const limit = h("input", { class: "input", type: "number", min: 0, step: "0.5", value: s.speed_limit_mbps || "", placeholder: "no limit", style: { width: "140px" } });
  let rules = (s.schedule || []).map((r) => ({ ...r, days: [...(r.days || [])] }));
  const rulesBox = h("div", { class: "rules" });
  const DAYS = [[1, "Mo"], [2, "Tu"], [3, "We"], [4, "Th"], [5, "Fr"], [6, "Sa"], [0, "Su"]];
  let ruleT = null;
  const saveRules = () => { clearTimeout(ruleT); ruleT = setTimeout(async () => { if (await saveOn(speed, { schedule: rules })) pollStatus(); }, 500); };
  function ruleRow(r, i) {
    const [en, enSw] = sw(r.enabled); en.onchange = () => { r.enabled = en.checked; saveRules(); };
    const from = h("input", { class: "input", type: "time", value: r.from, onchange: () => { r.from = from.value; saveRules(); } });
    const to = h("input", { class: "input", type: "time", value: r.to, onchange: () => { r.to = to.value; saveRules(); } });
    const action = h("select", { class: "input", onchange: () => { r.action = action.value; renderRules(); saveRules(); } },
      h("option", { value: "limit", selected: r.action === "limit" }, "Limit to"), h("option", { value: "pause", selected: r.action === "pause" }, "Pause"));
    const mb = h("input", { class: "input", type: "number", min: "0.5", step: "0.5", value: r.limit_mbps || 10, style: { width: "84px" }, onchange: () => { r.limit_mbps = +mb.value; saveRules(); } });
    return h("div", { class: "rule" }, enSw,
      h("div", { class: "days", title: "No day picked = every day" }, DAYS.map(([d, n]) => h("button", { class: "day" + (r.days.includes(d) ? " on" : ""), "aria-pressed": r.days.includes(d) ? "true" : "false",
        onclick: () => { r.days = r.days.includes(d) ? r.days.filter((x) => x !== d) : [...r.days, d]; renderRules(); saveRules(); } }, n))),
      from, h("span", { class: "muted" }, "to"), to, action, r.action === "limit" ? [mb, h("span", { class: "muted" }, "MB/s")] : null,
      h("span", { class: "grow" }),
      h("button", { class: "btn ghost icon danger", title: "Remove this rule", onclick: () => { rules.splice(i, 1); renderRules(); saveRules(); } }, icon("trash")));
  }
  function renderRules() {
    put(rulesBox, rules.length ? rules.map(ruleRow) : h("div", { class: "faint" }, "No schedule: downloads use the limit above all the time."),
      h("div", {}, h("button", { class: "btn sm", onclick: () => { rules.push({ enabled: true, days: [1, 2, 3, 4, 5], from: "08:00", to: "18:00", action: "limit", limit_mbps: 10 }); renderRules(); saveRules(); } }, icon("plus"), "Add a rule")));
  }
  const speed = panel("speed", "gauge", "Speed & schedule", null,
    h("div", { class: "form" },
      h("label", { class: "k" }, "Speed limit"), h("div", { class: "inline" }, limit, h("span", { class: "muted" }, "MB/s for downloads (empty = as fast as the connections go)")),
      h("div", { class: "help" }, "Opening files in the browser is not limited."),
      h("label", { class: "k" }, "Schedule"), h("div", {}, h("div", { class: "muted", style: { fontSize: "12.5px", marginBottom: "8px" } }, "The first rule that covers the current time wins. A rule from 23:00 to 07:00 runs past midnight."), rulesBox)));
  limit.addEventListener("change", async () => { if (await saveOn(speed, { speed_limit_mbps: +limit.value || 0 })) pollStatus(); });
  renderRules();

  // appearance: saved in this browser, applied at once
  const appearance = h("div", { class: "panel", id: "set-appearance" });
  function renderAppearance() {
    const group = (key, label, options) => [h("label", { class: "k" }, label), h("div", { class: "tiles" }, options.map(([v, name, pv]) =>
      h("button", { class: "tile" + (UI[key] === v ? " on" : ""), type: "button", "aria-pressed": UI[key] === v ? "true" : "false",
        onclick: () => { setUI(key, v); renderAppearance(); } }, pv, h("span", {}, name))))];
    // a theme's tile: a small menu and page in that theme's own colours
    const themePv = (t) => h("div", { class: "pv theme", "data-theme": t }, h("i", { class: "n" }), h("i", { class: "m" }, h("b"), h("b"), h("b")));
    put(appearance, h("div", { class: "head" }, icon("grid"), h("h2", {}, "Appearance"), h("span", { class: "grow" }), h("span", { class: "faint", style: { fontSize: "12.5px" } }, "Saved in this browser")),
      h("div", { class: "body" }, h("div", { class: "form" },
        ...group("theme", "Theme", [["dark", "Dark", themePv("dark")], ["light", "Light", themePv("light")], ["system", "Match the system", h("div", { class: "pv sw system" })]]),
        ...group("theme", "Console colours", THEMES.slice(2).map(([v, name]) => [v, name, themePv(v)])),
        ...(canBrowserNotify() ? [h("label", { class: "k" }, "Browser notifications"), h("div", {},
          h("label", { class: "check" }, h("input", { type: "checkbox", checked: store.get("ui.notify", false) && Notification.permission === "granted", onchange: async (ev) => {
            const on = ev.target.checked;
            if (on && Notification.permission !== "granted" && (await Notification.requestPermission()) !== "granted") { ev.target.checked = false; toast("The browser said no to notifications", "bad"); return; }
            store.set("ui.notify", on);
          } }), "Notify in this browser when a download finishes or fails"),
          h("div", { class: "help" }, SESSION.tray_notify ? "usnfetch already notifies from the Windows tray, so this only adds something when it isn't running there." : "While this tab is open, even in the background."))] : []),
        ...group("density", "Density", [["comfortable", "Comfortable", h("div", { class: "pv lines" }, h("b"), h("b"), h("b"))], ["compact", "Compact", h("div", { class: "pv lines tight" }, h("b"), h("b"), h("b"), h("b"), h("b"))]]))));
  }
  renderAppearance();
  const jump = h("nav", { class: "jumps" }, [["providers", "Usenet providers"], ["downloads", "Downloads"], ["libraries", "Libraries"], ["speed", "Speed & schedule"], ["web", "Web access"], ["appearance", "Appearance"]]
    .map(([id, label]) => h("a", { href: "#", onclick: (ev) => { ev.preventDefault(); $("#set-" + id).scrollIntoView({ behavior: "smooth", block: "start" }); } }, label)));
  view.append(jump, h("div", { class: "stack" }, accounts, downloads, libraries, speed, web, appearance));
  renderAccounts();
}

// ---------------------------------------------------------------- system
async function pageSystem() {
  setTitle("System");
  const cards = h("div", { class: "cards" });
  const logs = h("div", { class: "loglines tall" });
  const follow = h("input", { type: "checkbox", checked: true });
  let all = [];   // the log lines so far (the box shows those matching the filter)
  const filter = h("input", { class: "input", type: "search", placeholder: "Filter the log…", oninput: () => showLogs(true) });
  const showLogs = (redo, add) => {
    const f = filter.value.trim().toLowerCase();
    const pick = (ls) => (f ? ls.filter((l) => l.toLowerCase().includes(f)) : ls);
    if (redo) logs.textContent = pick(all).join("\n");
    else if (add && add.length) { const ls = pick(add); if (ls.length) logs.append(document.createTextNode((logs.textContent ? "\n" : "") + ls.join("\n"))); }
    if (follow.checked) logs.scrollTop = logs.scrollHeight;
  };
  const restartBtn = h("button", { class: "btn hidden", title: "Stop and start usnfetch again; downloads carry on where they were", onclick: async () => {
    if (!(await confirmBox("Restart usnfetch", "usnfetch stops and starts again. Downloads pause for a moment and carry on where they were.", "Restart"))) return;
    try { await api("/system/restart", { body: {} }); } catch (e) { fail(e); return; }
    toast("Restarting…");
    await backAgain();
  } }, icon("refresh"), "Restart");
  const resetBtn = h("button", { class: "btn", title: "Wipe caches, history, the catalog or settings", onclick: () => resetDialog().catch(fail) }, icon("trash"), "Reset…");
  toolbar(resetBtn, restartBtn);
  // the log: always there in advanced mode, behind Show log otherwise (Copy works either way)
  const logParts = [h("div", { class: "search adv" }, icon("search"), filter), h("label", { class: "check adv" }, follow, "Follow"), h("div", { class: "body adv" }, logs)];
  const showLog = h("button", { class: "btn sm simple-only", "aria-expanded": "false", onclick: () => {
    const on = !logParts[0].classList.contains("changed");
    for (const el of logParts) el.classList.toggle("changed", on);
    showLog.textContent = on ? "Hide log" : "Show log"; showLog.setAttribute("aria-expanded", on ? "true" : "false");
    if (on && follow.checked) logs.scrollTop = logs.scrollHeight;
  } }, "Show log");
  $("#view").append(cards, h("div", { class: "panel" }, h("div", { class: "head" }, icon("system"), h("h2", {}, "Log"), h("span", { class: "grow" }),
    logParts[0], logParts[1], showLog,
    h("button", { class: "btn sm", title: "Copy the lines shown", onclick: () => copyText(logs.textContent) }, icon("copy"), "Copy")),
  logParts[2]));
  let seq = 0, ticking = false;   // one tick at a time: two asking for the same log lines would show them twice
  every(2000, async () => {
    if (ticking) return;
    ticking = true;
    try {
      const st = await api("/status");
      const mem = await api("/debug/memory").catch(() => null);
      const ic = await api("/system/index-cache").catch(() => null);
      restartBtn.classList.toggle("hidden", !st.can_restart);
      putLive(cards,
        h("div", { class: "card" }, h("div", { class: "k" }, "Version"), h("div", { class: "v" }, st.version), h("div", { class: "s" }, st.runtime || ("Python " + st.python)),
          h("div", { class: "s credit" }, "Made by ", h("a", { href: "https://github.com/dothiggity", target: "_blank", rel: "noopener" }, "dothiggity"))),
        h("div", { class: "card" }, h("div", { class: "k" }, "Free space"), h("div", { class: "v" }, fmtBytes(st.disk.free)), h("div", { class: "s", title: st.disk.path }, st.disk.path)),
        h("div", { class: "card" }, h("div", { class: "k" }, "Jobs"), h("div", { class: "v" }, `${st.running} running`), h("div", { class: "s" }, `${st.active} in the queue · ${nOf(st.open_shares, "share")} open`)),
        h("div", { class: "card adv", title: "Go: usnfetch's own data. SQLite & other: the share indexes' working memory and the rest." },
          h("div", { class: "k" }, "Memory"), h("div", { class: "v" }, mem && mem.private ? fmtBytes(mem.private) : "—"),
          h("div", { class: "s" }, mem && mem.private ? `Go ${fmtBytes(mem.go_heap_in_use)} · SQLite & other ${fmtBytes(mem.other || 0)}` : "")),
        ic ? h("div", { class: "card adv", title: ic.path + "\nFull indexes: what downloads, previews and checks use, kept by last use up to the limit in Settings.\nFile lists: what browsing uses, zipped while idle." + (ic.art ? `\nBox art shown so far: ${ic.art} pictures.` : "") },
          h("div", { class: "k" }, "Share index cache"), h("div", { class: "v" }, fmtBytes(ic.on_disk + (ic.art_disk || 0))),
          h("div", { class: "s" }, `${ic.full} full (${fmtBytes(ic.full_disk)} of ${fmtBytes(ic.limit)}) · ${ic.lists} file list${ic.lists === 1 ? "" : "s"} (${fmtBytes(ic.lists_disk)})` + (ic.art ? ` · box art ${fmtBytes(ic.art_disk)}` : ""))) : null,
        h("div", { class: "card wide" }, h("div", { class: "k" }, "Usenet providers"), h("div", { class: "v", style: { fontSize: "14px", whiteSpace: "normal" } }, st.accounts || "none yet")),
        // where it all lives: settings, catalog, jobs and share indexes (Open: on this computer only)
        st.data_dir ? h("div", { class: "card wide" }, h("div", { class: "k" }, "Data folder"),
          h("div", { class: "v mono", style: { fontSize: "13px", whiteSpace: "normal", wordBreak: "break-all" } }, st.data_dir,
            SESSION.local ? h("button", { class: "btn sm ghost", style: { marginLeft: "8px" }, title: "Open it in the file manager",
              onclick: () => api("/system/reveal-data", { body: {} }).catch(fail) }, icon("folder"), "Open") : null),
          h("div", { class: "s" }, st.index_elsewhere ? `Settings, the catalog and the job list. Share indexes: ${st.index_where}` : "Settings, the catalog, the job list and share indexes")) : null);
      const l = await api("/logs?after=" + seq);
      if (l.lines.length) {
        all.push(...l.lines);
        if (all.length > 6000) { all = all.slice(-4000); showLogs(true); } else showLogs(false, l.lines);
      }
      seq = l.seq;
    } catch { /* ignore */ } finally { ticking = false; }
  });
}

// backAgain: wait for usnfetch to be back after a restart, then load the web app afresh.
async function backAgain(to) {
  await new Promise((r) => setTimeout(r, 2500));
  for (let i = 0; i < 60; i++) {
    try { const r = await fetch("/api/session", { credentials: "same-origin" }); if (r.ok) { if (to) location.hash = to; location.reload(); return; } } catch { /* not yet */ }
    await new Promise((r) => setTimeout(r, 750));
  }
  toast("usnfetch has not come back yet; check the tray icon", "bad");
}

// resetDialog: System → Reset. Pick what to wipe; it happens as usnfetch starts again, before
// anything has the files open. Downloaded files are never touched.
async function resetDialog() {
  const r = await api("/system/reset");
  const n = (x, one, many) => `${x.toLocaleString()} ${x === 1 ? one : many}`;
  const opts = [
    ["caches", true, "Caches", `Share indexes, box art, game and BIOS search lists: ${n(r.caches.indexes, "index", "indexes")}, ${n(r.caches.art, "picture", "pictures")}, ${fmtBytes(r.caches.bytes)}. Each build's index is fetched again the first time you open it.`],
    ["opened", true, "What opening shares learned", `For the ${n(r.opened, "share", "shares")} you've opened or downloaded: when, the details and what's inside. The catalog looks never-opened.`],
    ["health", false, "Health checks", `Found, Verified, Gone and the rest, for ${n(r.health, "share", "shares")}. They're checked again as shares are opened.`],
    ["catalog", false, "The catalog", `The ${n(r.catalog, "link", "links")} in it. Import your list again afterwards.`],
    ["jobs", false, "Download queue and history", `${n(r.jobs, "download", "downloads")}. The downloaded files stay where they are.`],
    ["settings", false, "Settings", "Back to their defaults: download folder, speed, schedule, extracting, everything. Your web password stays."],
  ];
  const boxes = {};
  const keep = h("input", { type: "checkbox", checked: true });
  const keepRow = h("label", { class: "check reset-keep" }, keep, `Keep my Usenet provider${r.providers === 1 ? "" : "s"} (${r.providers}). Untick for the first-run setup.`);
  const btn = { el: null };
  const sync = () => {
    keepRow.classList.toggle("hidden", !boxes.settings.checked);
    if (btn.el) btn.el.disabled = r.downloading || !Object.values(boxes).some((b) => b.checked);
  };
  const rows = opts.map(([k, on, label, help]) => {
    boxes[k] = h("input", { type: "checkbox", checked: on, onchange: sync });
    return h("label", { class: "choice" }, boxes[k], h("div", {}, h("div", { class: "cl" }, label), h("div", { class: "ch" }, help)));
  });
  const preset = (keys) => { for (const [k, b] of Object.entries(boxes)) b.checked = keys.includes(k); sync(); };
  const CLEAR = ["caches", "opened"], ALL = ["caches", "opened", "health", "catalog", "jobs", "settings"];
  // without advanced mode: two choices; with it, every box
  const simple = h("div", { class: "choices simple-only" }, [
    ["caches", "Clear caches", "Share indexes, box art, the search lists and what opening builds learned. Each build fetches its index again the first time you open it.", CLEAR],
    ["over", "Start over", "Everything back to the first start: the catalog, the queue and history, health checks and settings. Your Usenet providers stay.", ALL],
  ].map(([v, label, help, keys]) => h("label", { class: "choice" }, h("input", { type: "radio", name: "rmode", checked: v === "caches", onchange: () => { preset(keys); keep.checked = true; } }),
    h("div", {}, h("div", { class: "cl" }, label), h("div", { class: "ch" }, help)))));
  modal({ title: "Reset usnfetch", wide: true, body: [
    h("div", { class: "muted" }, "Pick what to wipe. It happens as usnfetch restarts, and your downloaded files in ",
      h("span", { class: "mono" }, r.complete_dir), " are never touched."),
    simple,
    h("div", { class: "row-btns adv" }, h("span", { class: "faint small" }, "Quick picks:"),
      h("button", { class: "btn sm", onclick: () => preset(CLEAR) }, "Clear caches"),
      h("button", { class: "btn sm", onclick: () => preset(ALL) }, "Everything")),
    h("div", { class: "choices adv" }, rows), h("div", { class: "adv" }, keepRow),
    r.downloading ? h("div", { class: "note bad" }, "A download is running: pause it or let it finish first.") : null,
    r.can_restart ? null : h("div", { class: "note" }, "This usnfetch can't restart itself (it runs in a terminal), so the reset happens the next time you start it."),
  ], actions: [{ label: "Cancel" }, { label: r.can_restart ? "Reset and restart" : "Reset at the next start", kind: "danger solid", ref: (b) => { btn.el = b; sync(); }, run: async () => {
    const body = { keep_providers: keep.checked };
    for (const [k, b] of Object.entries(boxes)) body[k] = b.checked;
    const res = await api("/system/reset", { body });
    if (!res.restart) { toast("The reset happens the next time usnfetch starts", "ok"); return; }
    toast("Resetting and restarting…");
    await backAgain(body.catalog || body.opened ? "#/catalog" : null);
  } }] });
  sync();
}

// ---------------------------------------------------------------- boot
async function boot() {
  let sess;
  try { sess = await (await fetch("/api/session", { credentials: "same-origin" })).json(); } catch { sess = {}; }
  SESSION = sess;
  if (sess.remote_blocked) {
    buildNav("");
    setTitle("Web password needed");
    $("#view").replaceChildren(h("div", { class: "center" }, h("div", { class: "panel login" }, h("h2", {}, "Set a password first"),
      h("div", { class: "muted" }, "This usnfetch has no web password, so it only accepts the machine it runs on. Open it there (http://localhost:" + location.port + "/), go to Settings → Web access and set a password, or run ", h("span", { class: "mono" }, "usnfetch set-password"), "."))));
    return;
  }
  // where to start: the login, the first-run setup, or the page in the address bar
  let start = null;
  if (sess.auth_required && !sess.logged_in) { if (!location.hash.startsWith("#/login")) start = "#/login"; }
  else {
    try { const st = await api("/status"); if (st.setup_done === false && !location.hash.startsWith("#/setup")) start = "#/setup"; } catch { /* offline */ }
  }
  window.addEventListener("hashchange", route);
  $("#statusbar").addEventListener("click", (ev) => { if (!ev.target.closest("a, button")) location.hash = "#/activity"; });   // its link goes where it says
  (function poll() {   // every 1.5 s while something runs, every 3 s otherwise
    const notifying = document.hidden && store.get("ui.notify", false) && !SESSION.tray_notify;   // keep listening for finished downloads
    setTimeout(async () => { if (!document.hidden || notifying) await pollStatus(); poll(); }, document.hidden ? 15000 : lastStatus && (lastStatus.running > 0 || (lastStatus.opening || []).length) ? 1500 : 3000);
  })();
  document.addEventListener("visibilitychange", () => { if (!document.hidden) pollStatus(); });   // back to the tab: up to date right away
  await pollStatus(); renderBasket();   // the first status before the first page (it says whether a provider is set up)
  window.addEventListener("storage", (ev) => { if (ev.key === "usnf.basket") { basket.all = store.get("basket", {}); renderBasket(); if (page.onBasket) page.onBasket(); } });
  if (start) location.hash = start;   // its hashchange routes, once
  else await route();
}
boot();
