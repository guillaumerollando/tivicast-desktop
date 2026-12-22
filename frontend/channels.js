"use strict";
// « Chaînes » : les chaînes de télé du téléphone, reçues toutes seules, comme sur lui (ChannelBrowser) : « Regardées
// récemment », les favorites, puis toutes ; « En ce moment » (ce qui passe sur chacune, d'après le guide des programmes) ;
// le clic droit pour la mettre en favori, la masquer, la renommer. Ce qui est choisi ici part aussi au téléphone.
// En bas : « Zapper » pour l'écran « En cours » (tv.js), et la grille des programmes d'une chaîne.

const STEP = 24; // cartes ajoutées à la fois : assez peu pour ne pas gêner le défilement
const C = { key: "", all: [], list: [], query: "", group: "", shown: 0, root: null, grid: null, timer: 0, busy: false,
  now: false, epg: {}, epgFor: "", epgBusy: false, epgTick: 0, castFor: "", castId: "" };

// Les listes de chaînes nomment leurs catégories en anglais, à peu près toujours les mêmes : elles s'affichent dans la langue choisie.
const GROUPS = { cars: "auto", classics: "classic", undefined: "other", "": "", legislative: "politics", sport: "sports", movie: "movies", religion: "religious", shopping: "shop", outdoors: "outdoor", children: "kids", tv: "general" };
const channelGroups = c => [...new Set((c.group || "").split(";").map(g => {
  const k = g.trim().toLowerCase(), id = Object.hasOwn(GROUPS, k) ? GROUPS[k] : k;
  return Object.hasOwn(T.channelGroups, id) ? T.channelGroups[id] : Object.hasOwn(T.genres, id) ? T.genres[id] : g.trim();
}).filter(Boolean))];

async function loadChannels(any) {
  if (C.busy) return;
  C.busy = true;
  try {
    while ((any || view === "channels" || view === "home") && C.key !== S.channelsKey) {
      const key = S.channelsKey, r = await fetch("/api/channels");
      if (!r.ok) throw new Error(r.status);
      C.all = (await r.json()).map(c => ({ ...c, groups: channelGroups(c), search: fold(c.label ? c.label + " " + c.name : c.name) }));
      C.key = key;
      any = false;
      if (view === "channels") arrangeChannels(true);
      else if (view === "home") arrange(true);
      if (typeof drawZap === "function") drawZap();
    }
  } catch {
    toast(T.error);
  } finally {
    C.busy = false;
  }
}

// reloadChannels : après un choix fait ici (favori, masquée…), la liste est relue tout de suite.
function reloadChannels() {
  C.key = "";
  loadChannels(true);
}

// watchChannel lance une chaîne (here : sur ce PC même si une télé est choisie).
async function watchChannel(c, here) {
  toast(T.opening(channelName(c))); // le serveur de la chaîne peut mettre quelques secondes à répondre
  const r = await send("POST", "/api/channels/" + c.id + "/watch" + (here ? "?here" : ""), undefined, { lecteur_absent: () => ask(T.noPlayer, T.getVlc, getVlc) });
  opened(r, channelName(c));
}

// channelName : le nom donné à la chaîne (« Renommer »), sinon celui de sa liste.
const channelName = c => c.label || c.name;

// suit choisit le fond du logo, comme l'appli : sa propre couleur s'il est plein, un fond clair si son dessin est sombre.
function suit(box, img) {
  const n = 32, g = Object.assign(suit.canvas ||= document.createElement("canvas"), { width: n, height: n }).getContext("2d", { willReadFrequently: true });
  let d;
  try {
    g.drawImage(img, 0, 0, n, n);
    d = g.getImageData(0, 0, n, n).data;
  } catch { return; } // image sans taille : le fond habituel convient
  const edge = new Map();
  let ink = 0, seen = 0, rim = 0;
  for (let y = 0; y < n; y++) for (let x = 0; x < n; x++) {
    const i = (y * n + x) * 4, [r, v, b, a] = d.subarray(i, i + 4), side = !x || !y || x === n - 1 || y === n - 1;
    if (side) rim++;
    if (a < 128) continue;
    ink += (.2126 * r + .7152 * v + .0722 * b) / 255;
    seen++;
    if (side && a > 220) {
      const k = [r >> 4, v >> 4, b >> 4].join();
      edge.set(k, [(edge.get(k) || [0])[0] + 1, `rgb(${r} ${v} ${b})`]);
    }
  }
  const top = [...edge.values()].sort((a, b) => b[0] - a[0])[0];
  if (top && top[0] > rim * .7) box.style.background = top[1];
  else if (seen && ink / seen < .3) box.classList.add("light");
}

// channelArt : le logo de la chaîne sur son fond, ou son nom.
function channelArt(c, name = c.name) {
  const box = el("span", { class: "art" }, el("span", { class: "blank" }, el("span", { dir: "auto" }, name)));
  if (c.logo) {
    const img = picture(`/api/channels/${c.id}/logo`);
    img.addEventListener("load", () => { box.classList.add("has-logo"); suit(box, img); });
    box.append(img);
  }
  return box;
}

function channelCard(c) {
  const node = el("button", { class: "tile channel", type: "button", title: c.name, onclick: () => watchChannel(c) }, channelArt(c),
    c.logo ? el("span", { class: "tile-name", dir: "auto" }, c.name) : null);
  node.setAttribute("aria-label", c.name);
  return node;
}

// channelTile : une chaîne avec son clic droit (menu.js, channelMenu). where : « recent » pour une chaîne regardée,
// « fav » dans la rangée des favorites.
function channelTile(c, where) {
  const name = where === "fav" ? favName(c) : where ? channelName(c) : c.name;
  return withContext(channelCard({ ...c, name }), () => channelMenu(c, where));
}
const favHidden = key => !!(H.prefs && H.prefs.hidden.includes(key));
const isFavChannel = c => c.fav && !favHidden("c:" + c.id);
const favName = c => homeStyle("c:" + c.id).name || channelName(c);

// ---------------------------------------------------------------- choix, aussitôt repris par le téléphone

async function setChannelFav(c, on) {
  if (await send("POST", `/api/channels/${c.id}/fav`, { on })) {
    reloadChannels();
    loadHome(true);
  }
}

// hideChannel : « Chaîne masquée · Annuler », quelques secondes, comme le téléphone.
async function hideChannel(c) {
  if (!await send("POST", `/api/channels/${c.id}/hide`, { on: true })) return;
  reloadChannels();
  snack(T.ch.hiddenDone, T.ch.undo, () => unhideChannel(c));
}
async function unhideChannel(c) {
  if (await send("POST", `/api/channels/${c.id}/hide`, { on: false })) reloadChannels();
}

async function forgetChannel(c) {
  if (await send("POST", `/api/channels/${c.id}/forget`)) reloadChannels();
}

// renameChannel : le nom d'une chaîne favorite (celui de « Mes favoris ») ou regardée.
function renameChannel(c, where) {
  if (where === "fav" || where !== "recent" && isFavChannel(c)) {
    renameDialog(favName(c), name => setStyle("c:" + c.id, { name }));
    return;
  }
  renameDialog(channelName(c), async name => {
    if (await send("POST", `/api/channels/${c.id}/rename`, { name })) reloadChannels();
  });
}

// snack : un message en bas, avec son action (« Annuler »), qui s'en va seul.
function snack(text, label, act) {
  let s = $("snack");
  if (!s) {
    s = el("div", { id: "snack" });
    s.setAttribute("role", "status");
    document.body.append(s);
  }
  clearTimeout(snack.timer);
  const b = button(label, () => { s.classList.remove("on"); act(); }, "quiet");
  s.replaceChildren(el("span", {}, text), b);
  s.classList.add("on");
  snack.timer = setTimeout(() => s.classList.remove("on"), 5000);
}

// ---------------------------------------------------------------- la mosaïque

// recentChannels : les chaînes qu'on regarde, la dernière d'abord, sans les masquées (comme le téléphone : 12).
const recentChannels = () => C.all.filter(c => c.seen && !c.hidden).sort((a, b) => b.seen - a.seen).slice(0, 12);

// seenChannels : la rangée « Chaînes » de l'accueil, les dernières regardées (les favorites sont dans « Mes favoris »).
function seenChannels() {
  if (kidNow()) return ""; // profil enfant : sans chaînes
  const seen = C.all.filter(c => c.seen && !c.fav).sort((a, b) => b.seen - a.seen);
  return seen.length ? shelf("seen", T.channels, seen.slice(0, 20).map(c => withContext(channelCard({ ...c, name: channelName(c) }), () => channelMenu(c, "home"))),
    () => go("channels"), "channels") : "";
}

function arrangeChannels(keep) {
  if (!C.root) return;
  const top = $("main").scrollTop, had = keep ? C.shown : 0;
  const c = abc();
  const visible = C.all.filter(x => !x.hidden);
  const groups = [...new Set(visible.flatMap(x => x.groups))].sort(c.compare);
  if (!groups.includes(C.group)) C.group = "";
  const hidden = C.all.filter(x => x.hidden);
  const now = button(T.ch.now, () => { C.now = !C.now; arrangeChannels(); }, "chip");
  now.prepend(icon(CLOCK));
  now.setAttribute("aria-pressed", C.now);
  $("groups").replaceChildren(now,
    groups.length > 1 ? picker(T.channels, [["", T.allChannels], ...groups.map(g => [g, g])], C.group, v => { C.group = v; arrangeChannels(); }, "chip") : "",
    hidden.length ? button(T.ch.hiddenTitle + " (" + hidden.length + ")", hiddenDialog, "quiet") : "");
  const words = fold(C.query).split(/\s+/).filter(Boolean), plain = !words.length && !C.group;
  // Favorites : celles du téléphone et d'ici, sauf celles retirées sur ce PC.
  const favs = plain ? visible.filter(isFavChannel) : [];
  const recent = plain ? recentChannels() : [];
  C.list = visible.filter(x => words.every(w => x.search.includes(w)) && (!C.group || x.groups.includes(C.group)) && !favs.includes(x));
  if (C.now) return arrangeNow(plain ? [...new Set([...recent, ...favs, ...C.list])] : C.list, keep, top);
  const nodes = [];
  if (recent.length) nodes.push(el("section", { class: "shelf" }, titled(T.ch.recent), el("div", { class: "grid channels" }, ...recent.map(x => channelTile(x, "recent")))));
  if (favs.length) nodes.push(el("section", { class: "shelf" }, titled(T.favorites), el("div", { class: "grid channels" }, ...favs.map(x => channelTile(x, "fav")))));
  if (!C.list.length && !favs.length) nodes.push(el("p", { class: "soft empty" }, C.key ? T.noMatch(C.query) : ""));
  C.grid = el("div", { class: "grid channels" });
  C.root.replaceChildren(...nodes, el("section", { class: "shelf" }, (favs.length || recent.length) && C.list.length ? titled(T.allChannels) : null, C.grid));
  C.shown = 0;
  do moreChannels(); while (C.shown < Math.min(had, C.list.length));
  $("main").scrollTop = keep ? top : 0;
  fillChannels();
}

function moreChannels() {
  if (!C.grid) return;
  C.grid.append(...C.list.slice(C.shown, C.shown + STEP).map(x => channelTile(x)));
  C.shown = Math.min(C.shown + STEP, C.list.length);
}

function fillChannels() {
  const m = $("main");
  while (view === "channels" && C.root && !C.now && C.shown < C.list.length && m.scrollHeight - m.scrollTop - m.clientHeight < 900) moreChannels();
}

// ---------------------------------------------------------------- « En ce moment »

const CLOCK = "M12 2a10 10 0 1 0 0 20 10 10 0 0 0 0-20zm0 18a8 8 0 1 1 0-16 8 8 0 0 1 0 16zm.5-13H11v6l5.200 3.200.800-1.300-4.500-2.700z";
const GRID = "M4 5h16v3H4zm0 5.500h16v3H4zM4 16h16v3H4z";
const clockText = t => new Intl.DateTimeFormat(S.lang, { hour: "2-digit", minute: "2-digit" }).format(new Date(t));

// progBar : la progression du programme en cours, fine barre ambrée (la même partout).
function progBar(p) {
  const bar = el("span", { class: "prog" }, el("span", {}));
  bar.firstChild.style.width = Math.max(0, Math.min(100, (Date.now() - p.start) / Math.max(1, p.stop - p.start) * 100)) + "%";
  return bar;
}

// loadNow demande ce qui passe sur ces chaînes (une fois par minute, ou quand un programme se termine).
async function loadNow(list) {
  const ids = list.slice(0, 3000).map(c => c.id), key = ids.join();
  const stale = Object.values(C.epg).some(x => x.now && x.now.stop <= Date.now());
  if (C.epgBusy || key === C.epgFor && !stale && Date.now() - C.epgTick < 60000) return;
  C.epgBusy = true;
  try {
    const r = await send("POST", "/api/channels/now", { ids });
    if (r) C.epg = r;
  } finally {
    C.epgBusy = false;
    C.epgFor = key; // même en échec : pas de nouvelle demande avant la minute suivante
    C.epgTick = Date.now();
  }
  if (view === "channels" && C.now) arrangeChannels(true);
}

// arrangeNow : chaque chaîne avec son programme en cours, sa progression et ce qui suit. Un clic lance la chaîne ;
// le bouton à droite ouvre la grille de la chaîne. Seules les chaînes dont un guide connaît le programme.
function arrangeNow(list, keep, top) {
  C.grid = null;
  const asked = C.epgFor === list.slice(0, 3000).map(c => c.id).join();
  loadNow(list);
  const seen = new Set(), rows = [];
  for (const c of list) {
    const x = C.epg[c.id], k = fold(c.name).replace(/[^a-z0-9]/g, "");
    if (!x || !x.now || seen.has(k) || x.now.stop <= Date.now()) continue;
    seen.add(k);
    rows.push(nowRow(c, x));
  }
  if (!rows.length) {
    C.root.replaceChildren(asked && !C.epgBusy ? el("p", { class: "soft empty" }, T.ch.none) : el("div", { class: "now-wait" }, el("span", {})));
  } else C.root.replaceChildren(el("div", { class: "now-list" }, ...rows));
  $("main").scrollTop = keep ? top : 0;
  clearInterval(C.timerNow);
  C.timerNow = setInterval(() => { if (view === "channels" && C.now && !document.hidden) arrangeChannels(true); else clearInterval(C.timerNow); }, 60000);
}

function nowRow(c, x) {
  const guide = el("button", { type: "button", class: "tool now-guide", title: T.ch.schedule, onclick: e => { e.stopPropagation(); scheduleDialog(c); } }, icon(GRID));
  guide.setAttribute("aria-label", T.ch.schedule);
  const row = el("div", { class: "now-row", tabIndex: 0, title: c.name, onclick: () => watchChannel(c),
    onkeydown: e => { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); watchChannel(c); } } },
  el("span", { class: "channel now-art" }, channelArt(c)),
  el("div", { class: "now-text" },
    el("p", { class: "now-title", dir: "auto" }, x.now.title), progBar(x.now),
    x.next ? el("p", { class: "small soft now-next", dir: "auto" }, clockText(x.next.start) + "  " + x.next.title) : null),
  guide);
  row.setAttribute("role", "button");
  row.setAttribute("aria-label", c.name + ", " + x.now.title);
  return withContext(row, () => [[T.ch.schedule, () => scheduleDialog(c)], "-", ...channelMenu(c)]);
}

// ---------------------------------------------------------------- grille des programmes d'une chaîne

function dayOffset(t) {
  const d = x => { const a = new Date(x); a.setHours(12, 0, 0, 0); return a.getTime(); };
  return Math.round((d(t) - d(Date.now())) / 86400000);
}
function dayLabel(t) {
  const n = dayOffset(t);
  if (n === 0) return T.ch.today;
  if (n === 1) return T.ch.tomorrow;
  if (n === -1) return T.ch.yesterday;
  const s = new Intl.DateTimeFormat(S.lang, { weekday: "long", day: "numeric", month: "long" }).format(new Date(t));
  return s.charAt(0).toLocaleUpperCase(S.lang) + s.slice(1);
}

// scheduleDialog : d'hier soir à demain, ouverte sur le programme en cours ; les programmes passés estompés.
async function scheduleDialog(c) {
  const list = el("div", { class: "sched-list" }, el("div", { class: "now-wait" }, el("span", {})));
  const close = button(T.nowPlaying.close, () => d.close(), "quiet");
  const d = el("dialog", { class: "sched", onclose: () => d.remove() },
    el("div", { class: "sched-head" }, el("span", { class: "channel sched-art" }, channelArt(c)),
      el("div", {}, el("h2", { dir: "auto" }, channelName(c)), el("p", { class: "small soft" }, T.ch.schedule)), close),
    list);
  document.body.append(d);
  d.showModal();
  const progs = await send("GET", `/api/channels/${c.id}/schedule`) || [];
  if (!d.isConnected) return;
  if (!progs.length) return list.replaceChildren(el("p", { class: "soft" }, T.ch.noneChannel));
  const now = Date.now(), rows = [];
  let day = null, live = null;
  for (const p of progs) {
    const n = dayOffset(p.start);
    if (n !== day) { day = n; rows.push(el("h3", { class: "sched-day" }, dayLabel(p.start))); }
    const on = now >= p.start && now < p.stop;
    const r = el("div", { class: "sched-row" + (on ? " on-air" : p.stop <= now ? " past" : "") },
      el("span", { class: "sched-time" }, clockText(p.start)),
      el("div", {}, on ? el("p", { class: "sched-now" }, T.ch.now.toLocaleUpperCase(S.lang)) : null, el("p", { class: "sched-title", dir: "auto" }, p.title), on ? progBar(p) : null));
    if (on) live = rows.length;
    rows.push(r);
  }
  list.replaceChildren(...rows);
  // Le programme précédent en haut, sous le titre de son jour.
  const at = live === null ? null : rows[Math.max(0, live - 1)];
  if (at) list.scrollTop = at.offsetTop - 44;
}

// ---------------------------------------------------------------- chaînes masquées

function hiddenDialog() {
  const body = el("div", { class: "hidden-list" });
  const d = el("dialog", { class: "hidden-dialog", onclose: () => d.remove() }, el("h2", {}, T.ch.hiddenTitle), body,
    el("div", { class: "head" }, el("span", { class: "grow" }), button(T.nowPlaying.close, () => d.close(), "quiet"),
      button(T.ch.unhideAll, async () => {
        d.close();
        await Promise.all(C.all.filter(x => x.hidden).map(x => send("POST", `/api/channels/${x.id}/hide`, { on: false })));
        reloadChannels();
      }, "main")));
  const fill = () => {
    const list = C.all.filter(x => x.hidden);
    if (!list.length) return d.close();
    body.replaceChildren(...list.map(x => el("div", { class: "hidden-row" }, el("span", { class: "channel hidden-art" }, channelArt(x)),
      el("p", { class: "grow", dir: "auto" }, x.name),
      button(T.ch.unhide, async () => { if (await send("POST", `/api/channels/${x.id}/hide`, { on: false })) { x.hidden = false; fill(); reloadChannels(); } }, "quiet"))));
  };
  fill();
  document.body.append(d);
  d.showModal();
}

// ---------------------------------------------------------------- écran « Chaînes »

function renderChannels(force) {
  if (kidNow()) { // profil enfant : sans chaînes, comme la télé
    if (force || drawn !== "channels-kid" + S.lang) {
      drawn = "channels-kid" + S.lang;
      C.root = null;
      const bar = $("findbar");
      if (bar) bar.remove();
      $("main").replaceChildren(el("div", { class: "page-wide" }, el("h1", { class: "page-title" }, ...logoTitle(T.head.channels)), el("p", { class: "soft empty" }, T.profiles.kidSub)));
    }
    return;
  }
  if (force || drawn !== "channels" + S.lang) {
    drawn = "channels" + S.lang;
    for (const c of C.all) c.groups = channelGroups(c);
    headerSearch(T.head.channels, T.searchChannel, C.query, q => {
      clearTimeout(C.timer);
      C.timer = setTimeout(() => { C.query = q; arrangeChannels(); }, 120);
    });
    C.root = el("div", { class: "library" });
    // Pas encore de chaîne : comme le téléphone, on propose tout de suite d'ajouter une liste (Listes TV, sources.js).
    const empty = !S.channels ? el("div", { class: "empty channels-empty" }, el("p", { class: "soft" }, T.sources.intro),
      button(T.sources.add, () => openLists(), "main")) : "";
    $("main").replaceChildren(el("div", { class: "page-wide" }, el("div", { class: "tools" }, el("div", { id: "groups", class: "chips" })), empty, C.root));
    arrangeChannels();
    loadHome(true); // les favoris retirés sur ce PC
  }
  loadChannels();
}

// ---------------------------------------------------------------- « Zapper », sous l'écran « En cours » d'un direct

// liveChannel : la chaîne en cours sur la télé, si c'est une des chaînes : demandée au moteur pour une chaîne lancée
// d'ici, sinon retrouvée par son nom (lancée du téléphone).
function liveChannel(c = S.cast) {
  if (!c || !c.live) return null;
  if (!C.all.length && !C.busy) loadChannels(true);
  if (C.castFor !== c.key) {
    C.castFor = c.key;
    C.castId = "";
    send("GET", "/api/channels/cast").then(r => { if (r && C.castFor === c.key && r.id) { C.castId = r.id; drawZap(); } });
  }
  const t = fold(c.title || "");
  return C.all.find(x => x.id === C.castId) || C.all.find(x => fold(channelName(x)) === t || fold(x.name) === t) || null;
}

// zapList : les chaînes où zapper, dans l'ordre de la mosaïque (favorites d'abord), sans les masquées ni celles d'un site.
const zapList = () => C.all.filter(x => !x.hidden);

// zapStep : chaîne suivante (d = 1) ou précédente (d = -1), sur la même télé.
function zapStep(d) {
  const cur = liveChannel(), list = zapList();
  if (!cur || list.length < 2) return false;
  const i = list.findIndex(x => x.id === cur.id);
  watchChannel(list[((i < 0 ? 0 : i) + d + list.length) % list.length]);
  return true;
}

// zapSuggestions : comme le téléphone (ZapSection), la même catégorie à partir de la chaîne en cours, sinon les
// voisines ; les chaînes regardées récemment passent devant.
function zapSuggestions(cur) {
  const ok = zapList().filter(x => x.id !== cur.id);
  if (!ok.length) return [];
  const same = cur.group ? ok.filter(x => x.group === cur.group) : [];
  const base = same.length ? same : ok, at = C.all.indexOf(cur);
  const after = [...base.filter(x => C.all.indexOf(x) > at), ...base.filter(x => C.all.indexOf(x) <= at)];
  return [...after.filter(x => x.seen), ...after.filter(x => !x.seen)].slice(0, 12);
}

// zapKey : au clavier sur l'écran « En cours » d'un direct, Page précédente / suivante (ou flèches haut et bas) zappent.
function zapKey(e) {
  if (!liveChannel()) return false;
  const d = { PageUp: -1, ArrowUp: -1, PageDown: 1, ArrowDown: 1 }[e.key];
  return d ? zapStep(d) : false;
}

// nowNextBlock : « En ce moment » et « Ensuite » pour la chaîne en cours ; un clic ouvre la grille. Rien si aucun guide.
function nowNextBlock(cur) {
  const box = el("div", { class: "zap-now", hidden: true });
  send("GET", `/api/channels/${cur.id}/now`).then(x => {
    if (!x || !x.now) return;
    const b = el("button", { type: "button", class: "zap-now-btn", title: T.ch.schedule, onclick: () => scheduleDialog(cur) },
      el("span", { class: "zap-now-label" }, T.ch.now.toLocaleUpperCase(S.lang), icon(GRID)),
      el("span", { class: "zap-now-title", dir: "auto" }, x.now.title), progBar(x.now),
      x.next ? el("span", { class: "small soft zap-now-next", dir: "auto" }, T.ch.next + " · " + clockText(x.next.start) + "  " + x.next.title) : null);
    box.replaceChildren(b);
    box.hidden = false;
  });
  return box;
}

// zapSection : sous l'écran « En cours » d'un direct, ce qui passe et de quoi zapper sans repasser par la liste :
// chaîne précédente et suivante, les chaînes proches, une chaîne au hasard, toutes les chaînes. Vide sinon.
function zapSection(c = S.cast) {
  const cur = liveChannel(c);
  const box = el("div", { class: "zap" });
  box.dataset.zap = c && c.key || "";
  if (!cur) return box;
  box.dataset.channel = cur.id;
  const all = button(T.allChannels, () => { if (typeof closePlaying === "function") closePlaying(); go("channels"); }, "quiet");
  const step = (d, text, path) => { const b = button("", () => zapStep(d), "outline zap-step"); b.append(icon(path), el("span", {}, text)); return b; };
  const list = zapSuggestions(cur);
  box.append(nowNextBlock(cur),
    titled(T.ch.zap, all),
    el("div", { class: "zap-steps" }, step(-1, T.ch.prevChannel, ICONS.prev), step(1, T.ch.nextChannel, ICONS.next),
      list.length ? button(T.ch.random, () => { const ok = zapList().filter(x => x.id !== cur.id); watchChannel(ok[Math.floor(Math.random() * ok.length)]); }, "quiet") : ""),
    list.length ? stripBox(el("div", { class: "strip channels zap-strip" }, ...list.map(x => channelTile(x)))) : "");
  return box;
}

// drawZap : quand la liste des chaînes arrive après l'ouverture de l'écran, « Zapper » s'y ajoute.
function drawZap() {
  const z = document.querySelector(".zap[data-zap]"), cur = liveChannel();
  if (z && cur && z.dataset.channel !== cur.id) z.replaceWith(zapSection());
}
