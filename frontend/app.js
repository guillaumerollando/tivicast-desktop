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
let view = "home";     // home, search, channels, folders, photos, browser, sharing, pair, paired, settings
let known = null;      // appareils connus à l'ouverture de l'écran « Relier »
let newPhone = "";
let justShared = "";  // le dossier qu'on vient de partager, rappelé en haut de l'écran « Relier »
let drawn = "";
const GEAR = "M19.100 12.900a7 7 0 0 0 0-1.900l2-1.600a.5.5 0 0 0 .1-.6l-1.900-3.300a.5.5 0 0 0-.6-.2l-2.400 1a7 7 0 0 0-1.600-1l-.4-2.500a.5.5 0 0 0-.5-.4h-3.800a.5.5 0 0 0-.5.4l-.4 2.500a7 7 0 0 0-1.600 1l-2.400-1a.5.5 0 0 0-.6.2L2.700 8.800a.5.5 0 0 0 .1.6l2 1.600a7 7 0 0 0 0 1.900l-2 1.600a.5.5 0 0 0-.1.6l1.900 3.300c.1.2.4.3.6.2l2.400-1a7 7 0 0 0 1.600 1l.4 2.500c0 .2.200.4.500.4h3.800c.2 0 .5-.2.500-.4l.4-2.500a7 7 0 0 0 1.600-1l2.400 1c.2.1.5 0 .6-.2l1.900-3.300a.5.5 0 0 0-.1-.6zM12 15.500a3.500 3.500 0 1 1 0-7 3.500 3.500 0 0 1 0 7z";
const CLOSE = "M19 6.410 17.590 5 12 10.590 6.410 5 5 6.410 10.590 12 5 17.590 6.410 19 12 13.410 17.590 19 19 17.590 13.410 12z"; // croix centrée sur 12,12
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
// logoTitle : le titre d'un écran à la façon du logo, « Tivi » puis « cast » en couleur d'accent (h1 span, style.css).
// La coupe vient des fichiers de langue (« head.* » : « Recher|cher ») ; sans « | », tout le titre garde la couleur du texte.
const logoTitle = text => { const [a, ...b] = String(text).split("|"); return b.length ? [a, el("span", {}, b.join(""))] : [a]; };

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
    // Dans une fenêtre ouverte par-dessus (règles de rangement…), la liste va dans cette fenêtre : sinon elle passe dessous.
    (b.closest("dialog[open]") || document.body).append(box);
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
    const scrolled = e => { if (!box.contains(e.target)) close(); }; // la page ou la fenêtre du dessus défile : la liste se ferme
    function close(back) {
      box.remove();
      removeEventListener("pointerdown", outside, true);
      removeEventListener("resize", close);
      removeEventListener("scroll", scrolled, true);
      b.setAttribute("aria-expanded", "false");
      picker.close = picker.owner = null;
      if (back) b.focus({ preventScroll: true });
      if (render.later) { render.later = false; setTimeout(render); }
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
    addEventListener("scroll", scrolled, { capture: true, passive: true });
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
    else if (code !== "tele_echec_montre") toast(T.errors[code] || T.error); // sinon l'écran « En cours » dit pourquoi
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
    const first = S.folders.length === 0, name = path && path.split(/[\\/]/).filter(Boolean).pop() || path;
    if (!path || !await send("POST", "/api/folders", { path })) return;
    // Dans les deux sens : dossier puis téléphone (l'écran « Relier » s'ouvre, sauf « Pas maintenant » choisi pour le
    // téléphone), ou téléphone puis dossier (depuis « … est relié » : retour à l'accueil, le téléphone le voit déjà).
    if (first && !S.devices.length && !setupSkipped("pair")) {
      justShared = name;
      startPairing();
    } else {
      if (view === "paired") go("home");
      toast(S.devices.length ? T.welcome.sharedPhone(name) : T.welcome.shared(name));
    }
  } finally {
    b.disabled = false;
  }
}

function startPairing(ev) {
  if (ev && ev.type) justShared = ""; // ouvert d'un bouton : pas au sortir du choix d'un dossier
  known = new Set(S.devices.map(d => d.id));
  view = "pair";
  send("POST", "/api/pairing");
  render();
}

function go(v) {
  if (view === "pair" && v !== "pair") send("DELETE", "/api/pairing");
  if (v !== "pair") justShared = "";
  const moved = view !== v;
  if (picker.close) picker.close();
  closeTVMenu();
  closeCtx();
  L.query = C.query = "";
  L.genre = "";
  L.place = null;
  view = v;
  document.body.classList.remove("scrolled");
  if (moved) { $("main").scrollTop = 0; document.body.style.setProperty("--head-fade", "0"); } // un autre écran s'ouvre en haut, pas au défilement du précédent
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

// sharing : ce que ce PC partage, et avec quels téléphones.
function sharing() {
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
    phoneProfile(d),
    button(T.remove, () => ask(T.confirmPhone(d.name), T.remove, () => send("DELETE", "/api/devices/" + encodeURIComponent(d.id))), "quiet danger")));
  return el("div", { class: "sharing" },
    ...S.playing.slice(0, 1).map(n => el("p", { class: "playing" }, T.playing(n))),
    el("div", { class: "columns" },
      el("section", { class: "card" },
        titled(T.folders, button(folders.length ? T.addFolder : T.choose, pickFolder, folders.length ? "quiet" : "main")),
        folders.length ? el("div", {}, ...folders, el("p", { class: "small soft keep-on" }, keepOn())) : el("p", { class: "soft" }, T.welcome.folderText)),
      el("section", { class: "card" },
        titled(T.phones, button(T.addPhone, startPairing, phones.length ? "quiet" : "main")),
        phones.length ? el("div", {}, ...phones) : el("p", { class: "soft" }, T.phoneHint))));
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

// keepOn : ce que partager veut dire, dit franchement : les vidéos restent sur ce PC, visibles tant qu'il est allumé, d'où le
// lancement avec l'ordinateur (réglé tout seul au premier dossier, control.firstAutostart).
const keepOn = () => S.autostart ? T.welcome.keepOn : T.welcome.keepOnOff;

function pairing() {
  if (!S.pairing) return el("section", { class: "hero" });
  return el("section", { class: "pair" },
    qr(S.pairing),
    el("div", {},
      justShared ? el("div", { class: "pair-shared" }, el("p", { class: "name" }, "✓ " + T.welcome.shared(justShared)), el("p", { class: "small soft" }, keepOn())) : null,
      el("h2", {}, T.pairTitle),
      el("ol", {}, el("li", {}, T.pair1), el("li", {}, T.pair2), el("li", {}, T.pair3)),
      el("p", { class: "soft small" }, T.pairCode),
      el("p", { class: "code select" }, S.pairing.code),
      button(S.devices.length ? T.cancel : T.later, () => go("home"))));
}

// paired : le téléphone est relié. Avec un dossier partagé : ses vidéos y sont. Sans dossier (téléphone relié d'abord) :
// ce qui arrive tout seul, puis l'autre sens proposé une fois : partager un dossier, ou « Pas maintenant ».
function paired() {
  const offer = !S.folders.length && !setupSkipped("folders"), tray = S.tray ? "" : " " + T.noTray;
  return el("section", { class: "hero" },
    el("div", { class: "done" }, "✓"),
    el("h2", {}, T.paired(newPhone)),
    el("p", { class: "soft" }, (S.folders.length ? T.pairedText : T.welcome.pairedNoFolder) + tray),
    offer ? el("div", { class: "pair-next" },
      el("p", { class: "name" }, T.welcome.askFolder),
      el("p", { class: "small soft" }, T.welcome.folderText),
      el("div", { class: "actions" }, button(T.choose, pickFolder, "main big"), button(T.welcome.notNow, () => { skipSetup("folders"); go("home"); }, "quiet")))
      : button(T.finish, () => go("home"), "main big"));
}

function settings() {
  const line = (title, text, control, tag = "div") => el(tag, { class: "row" },
    el("div", {}, el("p", { class: "name" }, title), text ? el("p", { class: "small soft" }, text) : null), control);
  const name = el("input", { type: "text", value: S.name, maxLength: 40, onchange: () => send("POST", "/api/settings", { name: name.value }) });
  const lang = picker(T.language, [["", `${T.playerAuto} (${LANGS.find(l => l[0] === S.detected)[1]})`], ...LANGS], S.chosen, v => send("POST", "/api/settings", { lang: v }), "end");
  const auto = el("input", { type: "checkbox", checked: S.autostart, onchange: () => send("POST", "/api/settings", { autostart: auto.checked }) });
  const embed = el("input", { type: "checkbox", checked: S.embed, onchange: () => send("POST", "/api/settings", { embed: embed.checked }) });
  const smooth = el("input", { type: "checkbox", checked: S.smooth, onchange: () => send("POST", "/api/settings", { smooth: smooth.checked }) });
  const posters = el("input", { type: "checkbox", checked: S.posters, onchange: () => { L.epoch = ""; send("POST", "/api/settings", { posters: posters.checked }); } });
  const player = picker(T.player, [["", T.playerAuto]], "", v => send("POST", "/api/settings", { player: v }), "end");
  players().then(p => player.set([["", T.playerAuto], ...p.players.map(x => [x.id, x.name || T.playerSystem])], p.current));
  const share = async () => toast(await copy(T.shareMessage) ? T.shared : T.error);
  return el("div", { class: "settings" },
    profilesCard(),
    lookCard(),
    el("section", { class: "card" },
      line(T.autostart, T.autostartText, auto, "label"),
      line(T.posters, T.postersText, posters, "label"),
      line(T.svc.title, T.svc.settings, button(T.svc.button, openSources)),
      line(T.embed, T.embedText, embed, "label"),
      line(T.smooth, T.smoothText, smooth, "label"),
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
      button("themoviedb.org", () => send("POST", "/api/open/tmdb"), "quiet"),
      // FFmpeg réduit livré pour l'Ambiance (Windows, macOS) : sa licence, FFMPEG-LICENCE.txt, est à côté du programme.
      S.os === "windows" || S.os === "darwin" ? el("p", { class: "small soft credit" }, "FFmpeg (LGPL 2.1+) · ffmpeg.org") : null));
}

// Le menu de gauche, comme sur la télé : des icônes, le nom au survol.
const RAIL = [
  ["home", "M10 20v-6h4v6h5v-8h3L12 3 2 12h3v8z", () => T.all],
  ["search", "M15.500 14h-.8l-.3-.3A6.500 6.500 0 1 0 9.500 16a6.500 6.500 0 0 0 4.200-1.600l.3.3v.8l5 5 1.500-1.500zm-6 0a4.500 4.500 0 1 1 0-9 4.500 4.500 0 0 1 0 9z", () => T.find],
  ["channels", "M21 6h-7.600l3.300-3.300L16 2l-4 4-4-4-.7.7L10.600 6H3a2 2 0 0 0-2 2v12a2 2 0 0 0 2 2h18a2 2 0 0 0 2-2V8a2 2 0 0 0-2-2zm0 14H3V8h18zM9 10v8l7-4z", () => T.channels],
  ["folders", ICONS.folder, () => T.byFolder],
  ["browser", "M12 2a10 10 0 1 0 0 20 10 10 0 0 0 0-20zm6.900 6h-2.900a15.700 15.700 0 0 0-1.400-3.600A8 8 0 0 1 18.900 8zM12 4c.8 1.200 1.500 2.500 1.900 4h-3.800c.4-1.500 1.100-2.800 1.900-4zM4.300 14a8.200 8.200 0 0 1 0-4h3.400a16.500 16.500 0 0 0 0 4zm.8 2h2.900c.3 1.300.8 2.500 1.400 3.600A8 8 0 0 1 5.100 16zM8 8H5.100a8 8 0 0 1 4.300-3.600C8.800 5.500 8.400 6.700 8 8zm4 12c-.8-1.200-1.500-2.500-1.900-4h3.800c-.4 1.500-1.100 2.800-1.900 4zm2.300-6H9.700a14.700 14.700 0 0 1 0-4h4.700a14.700 14.700 0 0 1 0 4zm.3 5.600c.6-1.100 1.100-2.300 1.400-3.600h2.900a8 8 0 0 1-4.300 3.600zm1.800-5.600a16.500 16.500 0 0 0 0-4h3.400a8.200 8.200 0 0 1 0 4z", () => T.browser && T.browser.title || "Navigateur"],
];
const LISTS = ["home", "search", "folders"]; // écrans de library.js

function drawRail() {
  const box = $("rail"), key = S.lang + typeof openBrowser + kidNow();
  if (box.key !== key) {
    box.key = key;
    const entry = (v, d, text, end) => {
      const b = el("button", { type: "button", class: "rail-item" + (end ? " end" : ""), onclick: () => v === "browser" ? openBrowser() : view === v && !L.query ? toTop() : go(v) }, icon(d), el("span", { class: "rail-label" }, text));
      b.setAttribute("aria-label", text);
      b.view = v;
      return b;
    };
    const usable = ([v]) => v !== "browser" || typeof openBrowser === "function" && !kidNow(); // profil enfant : sans navigateur, comme le téléphone
    box.replaceChildren(...RAIL.filter(usable).map(([v, d, text]) => entry(v, d, text())), entry("settings", GEAR, T.settings, true));
  }
  const here = view === "sharing" || view === "pair" || view === "paired" ? "" : view;
  for (const b of box.children) {
    b.setAttribute("aria-current", b.view === here ? "page" : "false");
    // Navigateur : le site couvre la bulle du rail (style.css) ; la bulle du système passe au-dessus.
    if (b.view || b.id === "profile-rail") b.title = view === "browser" ? b.getAttribute("aria-label") : "";
  }
}
const toTop = () => $("main").scrollTo({ top: 0, behavior: "smooth" });

// Personnalisation (pack soutien), comme le téléphone (Theme.kt, Look.kt) : la couleur d'accent et le noir intégral.
// Sans le pack, l'ambre et le fond d'origine, sans rien effacer du choix.
const LOOK_COLORS = { amber: "#ffb86b", coral: "#ff8f7a", mint: "#7fe0b8", azure: "#7eb8ff", lavender: "#c4a8ff", rose: "#ff8ac6", flame: "#ff6e4a", turquoise: "#3fd6e0", gold: "#ffd23f" };
function applyLook() {
  const l = S.look || {}, on = !!l.pack, accent = on && LOOK_COLORS[l.accent] && l.accent !== "amber" ? LOOK_COLORS[l.accent] : "";
  const key = accent + (on && l.oled ? "+oled" : "");
  const root = document.documentElement;
  if (root.dataset.look === key) return;
  root.dataset.look = key;
  const set = (k, v) => v ? root.style.setProperty(k, v) : root.style.removeProperty(k);
  set("--amber", accent);
  // Le texte posé sur l'accent : l'accent mêlé de noir, comme onPrimary sur le téléphone.
  set("--on-amber", accent && `color-mix(in srgb, ${accent} 22%, #000)`);
  // Les teintes tirées de l'ambre (survol, fond d'un bouton choisi, texte clair) suivent la couleur choisie.
  set("--amber-hover", accent && `color-mix(in srgb, ${accent} 78%, #fff)`);
  set("--amber-deep", accent && `color-mix(in srgb, ${accent} 32%, #0f1115)`);
  set("--amber-deep-hover", accent && `color-mix(in srgb, ${accent} 40%, #0f1115)`);
  set("--amber-pale", accent && `color-mix(in srgb, ${accent} 50%, #fff)`);
  set("--amber-ink", accent && `color-mix(in srgb, ${accent} 50%, #000)`);
  // Noir intégral : toutes les surfaces de la fenêtre (style.css, « :root.oled »).
  root.classList.toggle("oled", !!(on && l.oled));
}

// lookCard : la personnalisation dans les réglages ; sans le pack, grisée avec « Pack soutien » et où le prendre.
function lookCard() {
  const l = S.look || {}, st = T.style, chosen = LOOK_COLORS[l.accent] ? l.accent : "amber";
  const swatch = name => {
    const b = el("button", { type: "button", class: "look-swatch" + (name === chosen ? " on" : ""), style: `background:${LOOK_COLORS[name]}`,
      onclick: () => send("POST", "/api/settings", { accent: name }) });
    b.setAttribute("role", "radio");
    b.setAttribute("aria-checked", name === chosen);
    b.setAttribute("aria-label", name);
    return b;
  };
  const oled = el("input", { type: "checkbox", checked: !!l.oled, onchange: () => send("POST", "/api/settings", { oled: oled.checked }) });
  const card = el("section", { class: "card look-card" },
    el("div", { class: "amb-card-head" }, el("h3", {}, st.title)),
    el("p", { class: "small soft" }, st.shared),
    el("p", { class: "name" }, st.color),
    el("div", { class: "look-swatches", role: "radiogroup" }, ...Object.keys(LOOK_COLORS).map(swatch)),
    el("label", { class: "row" }, el("div", {}, el("p", { class: "name" }, st.oled), el("p", { class: "small soft" }, st.oledText)), oled));
  return l.pack ? card : ambLock(card);
}

// drawTitle : l'en-tête dit où l'on est. « Tivicast » seulement sur l'accueil ; ailleurs le nom de l'écran, à la façon du
// logo (Rechercher, Chaînes, Dossiers et Navigateur ont leur propre barre, headerSearch et browser.js).
const HEADS = { settings: "settings", sharing: "sharing", pair: "sharing", paired: "sharing", ambiance: "ambiance" };
function drawTitle() {
  const h = $("title"), key = S.lang + (HEADS[view] || "home");
  if (h.key === key) return;
  h.key = key;
  if (HEADS[view]) { h.replaceChildren(...logoTitle(T.head[HEADS[view]])); h.removeAttribute("aria-label"); }
  else { h.replaceChildren("Tivi", el("span", {}, "cast")); h.setAttribute("aria-label", T.title); }
}

// links : sur l'accueil, dans l'en-tête, ce que ce PC partage et le téléphone relié, en deux pastilles qui mènent à la page
// du partage (ou qui invitent à choisir un dossier, à relier un téléphone, sauf après « Pas maintenant »). Retirées le 22/12 à midi, remises le soir
// même : Guillaume ne retrouvait plus son téléphone ni ses dossiers partagés sur l'accueil.
function links() {
  const n = S.folders.reduce((a, f) => a + f.items, 0), bad = S.folders.find(f => !f.available), on = S.devices.filter(d => d.online);
  const names = l => new Intl.ListFormat(S.lang, { type: "unit", style: "short" }).format(l.map(x => x.name));
  const chip = (d, title, text, cls, act) => {
    const b = el("button", { class: "link", type: "button", onclick: act }, icon(d, "icon mark"),
      el("span", { class: "link-text" }, el("span", { class: "name", dir: "auto" }, title), el("span", { class: "small " + (cls || "soft") }, text)));
    b.title = `${title} · ${text}`;
    return b;
  };
  return [
    S.folders.length ? chip(ICONS.folder, names(S.folders), S.playing.length ? T.playing(S.playing[0]) : bad ? T.errors[bad.code] || T.error : S.pausedShare ? T.paused
      : S.folders.some(f => f.scanning) && !n ? T.scanning : T.videos(n), S.playing.length ? "live" : bad ? "warn" : "", () => go("sharing"))
      : setupSkipped("folders") ? "" : chip(ICONS.folder, T.folders, T.choose, "", pickFolder),
    S.devices.length ? chip(PHONE_ICON, names(on.length ? on : S.devices), on.length ? T.online : T.seen(ago(Math.max(...S.devices.map(d => d.lastSeen)))), on.length ? "live" : "", () => go("sharing"))
      : setupSkipped("pair") ? "" : chip(PHONE_ICON, T.addPhone, T.link, "", startPairing),
  ].filter(Boolean);
}
function drawLinks() {
  const box = $("links"), home = view === "home" && !kidNow();
  const key = home && JSON.stringify([S.lang, S.folders, S.devices, H.prefs && H.prefs.dismissed, S.playing, S.pausedShare, Math.floor(Date.now() / 60000)]);
  if (box.key === key) return;
  box.key = key;
  box.replaceChildren(...(home ? links() : []));
}

// drawUpdate : une nouvelle version publiée (internal/update), en petit dans le coin ; « Télécharger » ouvre la page du
// projet, la croix ferme le message, qui ne revient qu'à la version suivante.
function drawUpdate() {
  let box = $("update");
  const key = S.update && [S.update, S.lang].join();
  if (box && box.key === key) return;
  if (!S.update) { if (box) box.remove(); return; }
  if (!box) document.body.append(box = el("div", { id: "update", role: "status" }));
  box.key = key;
  const close = el("button", { class: "close", type: "button", title: T.update.close, onclick: () => {
    box.remove();
    send("POST", "/api/update/dismiss", { version: S.update });
  } }, icon(CLOSE));
  close.setAttribute("aria-label", T.update.close);
  box.replaceChildren(el("p", {}, T.update.text(S.update)), button(T.update.get, () => send("POST", "/api/open/update"), "main"), close);
}

function render(force) {
  document.documentElement.lang = S.lang;
  document.documentElement.dir = S.lang === "ar" ? "rtl" : "ltr";
  document.body.dataset.view = view;
  drawTitle();
  drawLinks();
  drawFrame(frame.last);
  drawRail();
  drawProfiles();
  drawTVButton();
  drawHelpButton();
  fillHelp();
  applyLook();
  drawBar();
  // Partage : son nom ouvre la page du partage (dossiers partagés, téléphones reliés, « Relier un téléphone »),
  // l'interrupteur le coupe ou le remet. Un dossier partagé injoignable le met en rouge, la raison au survol.
  const share = $("sharing"), name = share.firstElementChild, box = share.lastElementChild;
  const bad = S.folders.find(f => !f.available);
  name.textContent = T.sharing;
  name.title = bad ? `${bad.name} · ${T.errors[bad.code] || T.error}` : S.folders.length ? (S.pausedShare ? T.paused : T.ready) : T.foldersHint;
  name.classList.toggle("warn", !!bad);
  box.hidden = !S.folders.length;
  box.setAttribute("aria-label", T.sharing);
  if (!share.busy) box.checked = !S.pausedShare;
  const note = S.status === "no_network" ? T.noticeNetwork : S.status === "blocked" ? T.noticeBlocked
    : S.firewall === "maybe" && S.folders.length && S.devices.length === 0 && S.os !== "windows" ? T.noticeMaybe : "";
  $("notice").hidden = !note;
  $("notice").textContent = note;
  drawUpdate();

  if (picker.close && !picker.owner.isConnected) picker.close();
  if (view !== "channels") C.root = null;
  // La barre de recherche de l'en-tête n'existe que sur Rechercher, Chaînes et Dossiers (headerSearch, library.js).
  if (view !== "search" && view !== "channels" && view !== "folders" && $("findbar")) $("findbar").remove();
  if (LISTS.includes(view)) return renderLibrary(force);
  L.root = null;
  closeSheet();
  if (view === "channels") return renderChannels(force);
  if (view === "browser" && kidNow()) return go("home"); // profil enfant : sans navigateur
  if (view === "browser" && typeof renderBrowser === "function") return renderBrowser(force);
  if (view === "ambiance" && typeof renderAmbiance === "function") return renderAmbiance(force);

  // Ne redessine que si quelque chose de visible a changé : pas de clignotement, et la saisie en cours reste.
  const { version, catalog, titles, channels, channelsKey, online, history, tvs, tv, tvSearching, cast, update, ...rest } = S;
  const key = view + JSON.stringify(rest);
  if (key === drawn && !force) return;
  if (!force && view === "settings" && document.activeElement && document.activeElement.type === "text") return;
  // Une liste de choix ouverte dans la page (profil d'un téléphone, langue…) : redessiner la fermerait sous le curseur.
  if (!force && picker.close && $("main").contains(picker.owner)) { render.later = true; return; }
  drawn = key;
  if (picker.close) picker.close();
  $("main").replaceChildren(view === "settings" ? settings() : view === "pair" ? pairing() : view === "paired" ? paired() : sharing());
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

$("sharing").firstElementChild.addEventListener("click", () => go("sharing"));
$("sharing").lastElementChild.addEventListener("change", async e => {
  const share = $("sharing");
  share.busy = true;
  const ok = await send("POST", e.target.checked ? "/api/resume" : "/api/pause");
  share.busy = false;
  if (!ok) e.target.checked = !e.target.checked;
  else toast(e.target.checked ? T.shareOn : T.shareOff);
});
$("tv").addEventListener("click", tvMenu);
$("help").addEventListener("click", openHelp);
// L'en-tête prend un fond dès que la page défile sous lui.
$("main").addEventListener("scroll", () => {
  const top = $("main").scrollTop;
  document.body.classList.toggle("scrolled", top > 8);
  document.body.style.setProperty("--head-fade", Math.min(1, top / 240).toFixed(3)); // fond de l'en-tête sur le film du jour
}, { passive: true });
for (const f of [fill, fillChannels]) {
  $("main").addEventListener("scroll", f, { passive: true });
  addEventListener("resize", f);
}
addEventListener("keydown", e => {
  // Ctrl+F : la barre de recherche de l'écran (Rechercher, Chaînes, Dossiers), sinon l'écran Rechercher (pas dans le navigateur :
  // la recherche y est celle du site).
  if ((e.ctrlKey || e.metaKey) && e.key === "f" && !e.defaultPrevented && view !== "browser" && !document.querySelector("dialog[open]")) {
    e.preventDefault();
    if ($("search")) $("search").select();
    else { if (typeof srcClose === "function") srcClose(); go("search"); }
  }
  if (e.key === "Escape" && TV.menu) closeTVMenu();
});

// Haut de la fenêtre (cmd/tivicast-window/frame.go) : sous Linux et Windows, nos boutons réduire / agrandir / fermer.
const MAXIMISE = "M6.500 6.500h11v11h-11z", RESTORE = "M8.500 8.500h9v9h-9zM6 15V6h9";
function drawFrame(f) {
  if (!f) return;
  const ctl = $("winctl");
  document.documentElement.dataset.os = f.os;
  document.documentElement.classList.toggle("maximised", f.maximised);
  ctl.hidden = f.os !== "linux" && f.os !== "windows";
  ctl.querySelector("[data-win=maximise] path").setAttribute("d", f.maximised ? RESTORE : MAXIMISE);
  for (const b of ctl.children) {
    b.title = (T && T.browser && T.browser[b.dataset.win === "maximise" && f.maximised ? "restore" : b.dataset.win]) || "";
    b.setAttribute("aria-label", b.title);
  }
}
async function frame(what) {
  try {
    const r = await fetch("/window/" + (what || "frame"), { method: what ? "POST" : "GET" });
    if (r.ok) drawFrame(frame.last = await r.json());
  } catch {}
}
$("winctl").addEventListener("click", e => { const b = e.target.closest("[data-win]"); if (b) frame(b.dataset.win); });
// Double-clic sur l'en-tête : agrandir ou rendre sa taille (macOS : le système s'en charge).
addEventListener("dblclick", e => {
  if (frame.last && frame.last.os !== "darwin" && e.button === 0 &&
    getComputedStyle(e.target).getPropertyValue("--wails-draggable").trim() === "drag") frame("maximise");
});
addEventListener("resize", () => { clearTimeout(frame.timer); frame.timer = setTimeout(frame, 250); });
// Tirer la bande du bord droit (style.css) redimensionne la fenêtre sans sélectionner la page au passage.
addEventListener("mousedown", e => { if (e.target === document.documentElement) e.preventDefault(); });
frame();
send("POST", "/api/verify");
listen();
