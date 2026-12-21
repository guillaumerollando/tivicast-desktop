"use strict";
// Toute la fenêtre : elle attend l'état du programme (sans l'interroger en boucle) et redessine ce qui a changé.

const LANGS = [["en", "English"], ["fr", "Français"], ["es", "Español"], ["de", "Deutsch"], ["it", "Italiano"], ["nl", "Nederlands"], ["pt", "Português (Brasil)"],
  ["cs", "Čeština"], ["id", "Bahasa Indonesia"], ["pl", "Polski"], ["ro", "Română"], ["sv", "Svenska"], ["tr", "Türkçe"], ["vi", "Tiếng Việt"], ["ru", "Русский"],
  ["uk", "Українська"], ["ar", "العربية"], ["hi", "हिन्दी"], ["th", "ไทย"], ["ja", "日本語"], ["ko", "한국어"], ["zh-CN", "简体中文"], ["zh-TW", "繁體中文"]];

// texts prépare les phrases d'une langue (internal/lang) : « {0} » attend une valeur, un objet attend un nombre.
function texts(json, lang) {
  const rule = new Intl.PluralRules(lang), out = {};
  const put = (s, v) => s.replace(/\{(\d)\}/g, (_, i) => v[i] ?? "");
  for (const [k, v] of Object.entries(json)) {
    const t = typeof v === "object" ? n => put(n === 0 && v.zero || v[rule.select(n)] || v.other, [n]) : /\{\d\}/.test(v) ? (...x) => put(v, x) : v;
    const [a, b] = k.split(".");
    if (b) (out[a] ||= {})[b] = t; else out[k] = t;
  }
  return out;
}

let S = null;          // dernier état reçu
let T = null;         // phrases de la langue choisie
let spoken = "";
let view = "home";     // home, library, channels, pair, paired, settings
let known = null;      // appareils connus à l'ouverture de l'écran « Relier »
let back = "home";     // écran à retrouver en quittant les réglages
let newPhone = "";
let drawn = "";
const $ = id => document.getElementById(id);

// el fabrique un élément ; les textes passent toujours par textContent, jamais interprétés comme du code.
function el(tag, props = {}, ...children) {
  const e = document.createElement(tag);
  for (const [k, v] of Object.entries(props)) {
    if (k === "class") e.className = v;
    else if (k.startsWith("on")) e.addEventListener(k.slice(2), v);
    else e[k] = v;
  }
  e.append(...children.filter(c => c !== null && c !== undefined && c !== ""));
  return e;
}
const button = (text, onclick, cls = "") => el("button", { class: cls, onclick, type: "button" }, text);

function toast(text) {
  const t = $("toast");
  t.textContent = text;
  t.classList.add("on");
  clearTimeout(toast.timer);
  toast.timer = setTimeout(() => t.classList.remove("on"), Math.max(3500, text.length * 70));
}

// ask demande confirmation avant une action qui coupe quelque chose.
function ask(text, yes, action) {
  const d = el("dialog", { onclose: () => d.remove() },
    el("p", {}, text),
    el("div", { class: "head" }, el("span", { class: "grow" }),
      button(T.cancel, () => d.close(), "quiet"), button(yes, () => { d.close(); action(); }, "main")));
  document.body.append(d);
  d.showModal();
}

// picker : liste de choix, dans le style de l'appli (celle du système jure avec le reste). Clavier : flèches, lettres, Entrée, Échap.
function picker(label, options, value, change, cls = "") {
  const text = el("span", { class: "picker-text" });
  const b = el("button", { class: "picker " + cls, type: "button" }, text, icon("M7 9.500l5 5 5-5z"));
  b.setAttribute("aria-haspopup", "listbox");
  b.set = (list, v) => {
    options = list;
    b.value = options.some(o => o[0] === v) ? v : options[0][0];
    text.textContent = options.find(o => o[0] === b.value)[1];
    b.setAttribute("aria-label", `${label} : ${text.textContent}`);
  };
  b.set(options, value);
  b.addEventListener("click", () => {
    if (picker.close) { const mine = picker.owner === b; picker.close(); if (mine) return; }
    const items = options.map(([v, t]) => {
      const o = el("button", { type: "button", tabIndex: -1, onclick: () => { close(true); if (v !== b.value) { b.set(options, v); change(v); } } }, el("span", {}, t), icon("M9.500 16.200 5.300 12l-1.400 1.400 5.600 5.600 12-12-1.400-1.400z", "icon tick"));
      o.setAttribute("role", "option");
      o.setAttribute("aria-selected", v === b.value);
      return o;
    });
    const box = el("div", { class: "options" }, ...items);
    box.setAttribute("role", "listbox");
    box.setAttribute("aria-label", label);
    document.body.append(box);
    const r = b.getBoundingClientRect(), below = innerHeight - r.bottom - 16, above = r.top - 16;
    const up = below < Math.min(box.scrollHeight, 240) && above > below;
    box.style.maxHeight = Math.min(360, up ? above : below) + "px";
    box.style.minWidth = r.width + "px";
    box.style[up ? "bottom" : "top"] = (up ? innerHeight - r.top : r.bottom) + 6 + "px";
    box.style.left = Math.max(8, Math.min(document.documentElement.dir === "rtl" || cls.includes("end") ? r.right - box.offsetWidth : r.left, innerWidth - box.offsetWidth - 8)) + "px";
    const now = Math.max(0, options.findIndex(o => o[0] === b.value));
    items[now].focus({ preventScroll: true });
    box.scrollTop = items[now].offsetTop - box.clientHeight / 2 + 20;
    const outside = e => { if (!box.contains(e.target) && !b.contains(e.target)) close(); };
    function close(back) {
      box.remove();
      removeEventListener("pointerdown", outside, true);
      removeEventListener("resize", close);
      $("main").removeEventListener("scroll", close);
      b.setAttribute("aria-expanded", "false");
      picker.close = picker.owner = null;
      if (back) b.focus({ preventScroll: true });
    }
    let typed = "", timer;
    box.addEventListener("keydown", e => {
      const i = items.indexOf(document.activeElement), last = items.length - 1;
      const to = { ArrowDown: Math.min(last, i + 1), ArrowUp: Math.max(0, i - 1), Home: 0, End: last }[e.key];
      if (to !== undefined) { e.preventDefault(); items[to].focus(); }
      else if (e.key === "Escape" || e.key === "Tab") { e.preventDefault(); e.stopPropagation(); close(true); }
      else if (e.key.length === 1 && e.key !== " " && !e.ctrlKey && !e.metaKey) {
        clearTimeout(timer);
        timer = setTimeout(() => { typed = ""; }, 700);
        typed += e.key;
        const n = options.findIndex(o => fold(o[1]).startsWith(fold(typed)));
        if (n >= 0) items[n].focus();
      }
    });
    addEventListener("pointerdown", outside, true);
    addEventListener("resize", close);
    $("main").addEventListener("scroll", close, { passive: true });
    b.setAttribute("aria-expanded", "true");
    picker.close = close;
    picker.owner = b;
  });
  b.addEventListener("keydown", e => { if (e.key === "ArrowDown" || e.key === "ArrowUp") { e.preventDefault(); b.click(); } });
  return b;
}

async function copy(text) {
  try {
    await navigator.clipboard.writeText(text);
    return true;
  } catch { // la page n'a pas toujours droit au presse-papiers selon le système
    const t = el("textarea", { value: text, class: "offscreen" });
    document.body.append(t);
    t.select();
    const ok = document.execCommand("copy");
    t.remove();
    return ok;
  }
}

// send envoie un ordre. on : ce qu'il faut faire pour certaines erreurs, au lieu de les afficher.
async function send(method, path, body, on = {}) {
  try {
    const r = await fetch(path, { method, body: body === undefined ? undefined : JSON.stringify(body) });
    if (r.ok) return r.status === 204 ? true : await r.json();
    const e = await r.json().catch(() => ({}));
    const code = e.error && e.error.code;
    if (on[code]) on[code]();
    else toast(T.errors[code] || T.error);
  } catch {
    if (T) toast(T.error);
  }
  return false;
}

async function players() {
  try {
    const r = await fetch("/api/players");
    if (r.ok) return await r.json();
  } catch { /* la liste reste vide */ }
  return { current: "", players: [] };
}

async function pickFolder(ev) {
  const b = ev.currentTarget;
  b.disabled = true;
  try {
    const r = await fetch("/window/pick?title=" + encodeURIComponent(T.pickTitle), { method: "POST" });
    const { path } = await r.json();
    const first = S.folders.length === 0;
    if (path && await send("POST", "/api/folders", { path }) && first && S.devices.length === 0) startPairing();
  } finally {
    b.disabled = false;
  }
}

function startPairing() {
  known = new Set(S.devices.map(d => d.id));
  view = "pair";
  send("POST", "/api/pairing");
  render();
}

function go(v) {
  if (view === "pair" && v !== "pair") send("DELETE", "/api/pairing");
  const moved = view !== v;
  if (picker.close) picker.close();
  view = v;
  render(true);
  if (moved && !matchMedia("(prefers-reduced-motion: reduce)").matches)
    $("main").animate([{ opacity: 0, transform: "translateY(8px)" }, { opacity: 1, transform: "none" }], { duration: 220, easing: "ease-out" });
}

function ago(ms) {
  const min = Math.round((ms - Date.now()) / 60000);
  const f = new Intl.RelativeTimeFormat(S.lang, { numeric: "auto" });
  if (min > -60) return f.format(min, "minute");
  if (min > -1440) return f.format(Math.round(min / 60), "hour");
  return f.format(Math.round(min / 1440), "day");
}

function welcome() {
  return el("section", { class: "hero" },
    el("h2", {}, T.welcome),
    el("p", { class: "soft" }, T.welcomeText),
    S.os === "windows" ? el("p", { class: "soft" }, T.welcomeWindows) : null,
    button(T.choose, pickFolder, "main big"));
}

function home() {
  const folders = S.folders.map(f => el("div", { class: "row" },
    el("div", {},
      el("p", { class: "name", title: f.path }, f.name),
      !f.available ? el("p", { class: "small warn" }, T.errors[f.code] || T.error)
        : el("p", { class: "small soft" }, f.scanning && f.items === 0 ? T.scanning : T.videos(f.items))),
    button(T.stopSharing, () => ask(T.confirmFolder(f.name), T.stopSharing, () => send("DELETE", "/api/folders/" + encodeURIComponent(f.id))), "quiet danger")));
  const phones = S.devices.map(d => el("div", { class: "row" },
    el("div", {},
      el("p", { class: "name" }, d.name),
      d.online ? el("p", { class: "small live" }, T.online) : el("p", { class: "small soft" }, T.seen(ago(d.lastSeen)))),
    button(T.remove, () => ask(T.confirmPhone(d.name), T.remove, () => send("DELETE", "/api/devices/" + encodeURIComponent(d.id))), "quiet danger")));
  return el("div", {},
    ...S.playing.slice(0, 1).map(n => el("p", { class: "playing" }, T.playing(n))),
    el("div", { class: "columns" },
      el("section", { class: "card" },
        el("div", { class: "head" }, el("h2", { class: "grow" }, T.folders), button(T.addFolder, pickFolder)),
        el("div", {}, ...folders)),
      el("section", { class: "card" },
        el("div", { class: "head" }, el("h2", { class: "grow" }, T.phones), button(T.addPhone, startPairing, phones.length ? "" : "main")),
        phones.length ? el("div", {}, ...phones) : el("p", { class: "soft" }, T.noPhone))));
}

function qr(p) {
  const ns = "http://www.w3.org/2000/svg", q = 3;
  const s = document.createElementNS(ns, "svg");
  s.setAttribute("viewBox", `${-q} ${-q} ${p.size + 2 * q} ${p.size + 2 * q}`);
  s.setAttribute("class", "qr");
  s.setAttribute("shape-rendering", "crispEdges");
  s.setAttribute("role", "img");
  s.setAttribute("aria-label", "QR code");
  const d = document.createElementNS(ns, "path");
  d.setAttribute("d", p.path);
  s.append(d);
  return s;
}

function pairing() {
  if (!S.pairing) return el("section", { class: "hero" });
  return el("section", { class: "pair" },
    qr(S.pairing),
    el("div", {},
      el("h2", {}, T.pairTitle),
      el("ol", {}, el("li", {}, T.pair1), el("li", {}, T.pair2), el("li", {}, T.pair3)),
      el("p", { class: "soft small" }, T.pairCode),
      el("p", { class: "code select" }, S.pairing.code),
      button(S.devices.length ? T.cancel : T.later, () => go("home"))));
}

function paired() {
  return el("section", { class: "hero" },
    el("div", { class: "done" }, "✓"),
    el("h2", {}, T.paired(newPhone)),
    el("p", { class: "soft" }, T.pairedText + (S.tray ? "" : " " + T.noTray)),
    button(T.finish, () => go("home"), "main big"));
}

function settings() {
  const line = (title, text, control, tag = "div") => el(tag, { class: "row" },
    el("div", {}, el("p", { class: "name" }, title), text ? el("p", { class: "small soft" }, text) : null), control);
  const name = el("input", { type: "text", value: S.name, maxLength: 40, onchange: () => send("POST", "/api/settings", { name: name.value }) });
  const lang = picker(T.language, [["", `${T.playerAuto} (${LANGS.find(l => l[0] === S.detected)[1]})`], ...LANGS], S.chosen, v => send("POST", "/api/settings", { lang: v }), "end");
  const auto = el("input", { type: "checkbox", checked: S.autostart, onchange: () => send("POST", "/api/settings", { autostart: auto.checked }) });
  const posters = el("input", { type: "checkbox", checked: S.posters, onchange: () => { L.epoch = ""; send("POST", "/api/settings", { posters: posters.checked }); } });
  const player = picker(T.player, [["", T.playerAuto]], "", v => send("POST", "/api/settings", { player: v }), "end");
  players().then(p => player.set([["", T.playerAuto], ...p.players.map(x => [x.id, x.name || T.playerSystem])], p.current));
  const share = async () => toast(await copy(T.shareMessage) ? T.shared : T.error);
  return el("div", { class: "settings" },
    el("section", { class: "card" },
      line(T.autostart, T.autostartText, auto, "label"),
      line(T.posters, T.postersText, posters, "label"),
      line(T.player, T.playerText, player),
      line(T.pcName, T.pcNameText, name, "label"),
      line(T.language, "", lang)),
    el("section", { class: "card" },
      line(T.share, T.shareText, button(T.share, share)),
      line(T.bug, T.bugText, el("span", {}, button(T.journal, () => send("POST", "/api/open/journal"), "quiet"), button(T.bug, () => send("POST", "/api/open/bug")))),
      line(T.quit, T.quitText, button(T.quit, () => send("POST", "/api/quit"), "danger"))),
    el("div", { class: "studio" },
      el("p", { class: "small soft" }, `${T.title} · ${T.version(S.app)}`),
      el("p", { class: "small soft" }, T.by),
      el("img", { src: "rollando.svg", alt: "Rollando Studio" }),
      button(T.site, () => send("POST", "/api/open/site"), "quiet"),
      el("p", { class: "small soft credit" }, T.tmdb),
      button("themoviedb.org", () => send("POST", "/api/open/tmdb"), "quiet")));
}

function render(force) {
  document.documentElement.lang = S.lang;
  document.documentElement.dir = S.lang === "ar" ? "rtl" : "ltr";
  const setup = S.status === "setup";
  if (setup && view !== "settings" || view === "channels" && !S.channels) view = "home";
  $("title").setAttribute("aria-label", T.title);
  $("status").textContent = setup ? "" : T[S.status];
  $("status").className = S.status;
  // Les chaînes viennent du téléphone : sans elles, pas d'onglet vide.
  const list = [["tab-home", "home", T.sharing], ["tab-library", "library", T.library], ["tab-channels", "channels", T.channels]];
  const shown = list.filter(([, v]) => v !== "channels" || S.channels > 0);
  const tabs = list.some(([, v]) => v === view);
  $("tabs").hidden = setup || !tabs;
  $("tab-channels").hidden = shown.length < list.length;
  $("tabs").style.setProperty("--count", shown.length);
  if (tabs) $("tabs").style.setProperty("--at", shown.findIndex(([, v]) => v === view));
  for (const [id, v, text] of list) {
    $(id).textContent = text;
    $(id).setAttribute("aria-current", view === v ? "page" : "false");
  }
  $("pause").hidden = setup || !tabs;
  $("pause").textContent = S.status === "paused" ? T.resume : T.pause;
  $("settings").hidden = view === "pair" || view === "paired";
  $("settings").textContent = view === "settings" ? T.back : T.settings;
  const note = S.status === "no_network" ? T.noticeNetwork : S.status === "blocked" ? T.noticeBlocked
    : S.firewall === "maybe" && !setup && S.devices.length === 0 && S.os !== "windows" ? T.noticeMaybe : "";
  $("notice").hidden = !note;
  $("notice").textContent = note;

  if (picker.close && !picker.owner.isConnected) picker.close();
  if (view !== "channels") C.root = null;
  if (view === "library") return renderLibrary(force);
  L.root = null;
  closeSheet();
  if (view === "channels") return renderChannels(force);

  // Ne redessine que si quelque chose de visible a changé : pas de clignotement, et la saisie en cours reste.
  const { version, catalog, titles, channels, channelsKey, ...rest } = S;
  const key = view + JSON.stringify(rest);
  if (key === drawn && !force) return;
  if (!force && view === "settings" && document.activeElement && document.activeElement.type === "text") return;
  drawn = key;
  if (picker.close) picker.close();
  $("main").replaceChildren(
    view === "settings" ? settings() : setup ? welcome() : view === "pair" ? pairing() : view === "paired" ? paired() : home());
}

function onState(s) {
  const before = S;
  S = s;
  // « Relier un téléphone » choisi dans le menu de l'icône.
  if (S.pairing && view !== "pair" && (!before || !before.pairing) && view !== "paired") {
    known = new Set(S.devices.map(d => d.id));
    view = "pair";
  }
  if (view === "pair" && known) {
    const d = S.devices.find(d => !known.has(d.id));
    if (d) { newPhone = d.name; view = "paired"; known = null; }
    else if (before && before.pairing && !S.pairing) send("POST", "/api/pairing"); // trop d'essais ratés : nouveau code
  }
  if (S.settings) { // demandés par le menu de l'icône
    send("DELETE", "/api/view");
    S.settings = false;
    if (view !== "settings") return go("settings");
  }
  clearTimeout(onState.timer);
  if (view === "pair" && S.pairing) {
    // Un code neuf remplace le code expiré tant que l'écran est ouvert.
    onState.timer = setTimeout(() => view === "pair" && send("POST", "/api/pairing"), Math.max(1000, S.pairing.expires - Date.now() - 5000));
  }
  render();
}

async function listen() {
  let after = -1;
  for (;;) {
    try {
      const r = await fetch("/api/state?after=" + after);
      if (!r.ok) throw new Error(r.status);
      const s = await r.json();
      if (s.lang !== spoken) {
        const l = await fetch("/api/lang/" + s.lang);
        if (!l.ok) throw new Error(l.status);
        T = texts(await l.json(), s.lang);
        spoken = s.lang;
      }
      after = s.version;
      onState(s);
    } catch {
      await new Promise(ok => setTimeout(ok, 1000));
      after = -1;
    }
  }
}

$("pause").addEventListener("click", () => send("POST", S.status === "paused" ? "/api/resume" : "/api/pause"));
$("settings").addEventListener("click", () => {
  if (view === "settings") return go(back);
  back = view;
  go("settings");
});
$("tab-home").addEventListener("click", () => view !== "home" && go("home"));
$("tab-library").addEventListener("click", () => view !== "library" && go("library"));
$("tab-channels").addEventListener("click", () => view !== "channels" && go("channels"));
for (const f of [fill, fillChannels]) {
  $("main").addEventListener("scroll", f, { passive: true });
  addEventListener("resize", f);
}
addEventListener("keydown", e => {
  if ((e.ctrlKey || e.metaKey) && e.key === "f" && (view === "library" || view === "channels")) { e.preventDefault(); $("search").select(); }
});
send("POST", "/api/verify");
listen();
