"use strict";
// « Chaînes » : les chaînes de télé du téléphone, reçues toutes seules. Les favorites d'abord ; un clic lance la chaîne.

const STEP = 24; // cartes ajoutées à la fois : assez peu pour ne pas gêner le défilement
const C = { key: "", all: [], list: [], query: "", group: "", shown: 0, root: null, grid: null, timer: 0, busy: false };

// Les listes de chaînes nomment leurs catégories en anglais, à peu près toujours les mêmes : elles s'affichent dans la langue choisie.
const GROUPS = { cars: "auto", classics: "classic", undefined: "other", "": "", legislative: "politics", sport: "sports", movie: "movies", religion: "religious", shopping: "shop", outdoors: "outdoor", children: "kids", tv: "general" };
const channelGroups = c => [...new Set((c.group || "").split(";").map(g => {
  const k = g.trim().toLowerCase(), id = Object.hasOwn(GROUPS, k) ? GROUPS[k] : k;
  return Object.hasOwn(T.channelGroups, id) ? T.channelGroups[id] : Object.hasOwn(T.genres, id) ? T.genres[id] : g.trim();
}).filter(Boolean))];

async function loadChannels() {
  if (C.busy) return;
  C.busy = true;
  try {
    while ((view === "channels" || view === "home") && C.key !== S.channelsKey) {
      const key = S.channelsKey, r = await fetch("/api/channels");
      if (!r.ok) throw new Error(r.status);
      C.all = (await r.json()).map(c => ({ ...c, groups: channelGroups(c), search: fold(c.name) }));
      C.key = key;
      if (view === "channels") arrangeChannels(true);
      else if (view === "home") arrange(true);
    }
  } catch {
    toast(T.error);
  } finally {
    C.busy = false;
  }
}

// watchChannel lance une chaîne (here : sur ce PC même si une télé est choisie).
async function watchChannel(c, here) {
  toast(T.opening(c.name)); // le serveur de la chaîne peut mettre quelques secondes à répondre
  const r = await send("POST", "/api/channels/" + c.id + "/watch" + (here ? "?here" : ""), undefined, { lecteur_absent: () => ask(T.noPlayer, T.getVlc, getVlc) });
  opened(r, c.name);
}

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

function channelCard(c) {
  const box = el("span", { class: "art" }, el("span", { class: "blank" }, el("span", { dir: "auto" }, c.name)));
  if (c.logo) {
    const img = picture(`/api/channels/${c.id}/logo`);
    img.addEventListener("load", () => { box.classList.add("has-logo"); suit(box, img); });
    box.append(img);
  }
  const node = el("button", { class: "tile channel", type: "button", title: c.name, onclick: () => watchChannel(c) }, box,
    c.logo ? el("span", { class: "tile-name", dir: "auto" }, c.name) : null);
  node.setAttribute("aria-label", c.name);
  return node;
}

// channelTile : une chaîne avec son clic droit (où la lire, la retirer des favoris). Les favoris de l'accueil ont leur
// propre menu (home.js), qui reprend ces actions.
const channelTile = c => withContext(channelCard(c), () => channelActions(c));
function channelActions(c) {
  const key = "c:" + c.id, fav = c.fav && H.prefs && !favHidden(key);
  const remove = () => { hideFavorite(key); if (view === "channels") arrangeChannels(true); };
  return [...playActions(here => watchChannel(c, here)), fav ? "-" : null, fav ? [T.home.remove, remove] : null];
}
const favHidden = key => !!(H.prefs && H.prefs.hidden.includes(key));

// seenChannels : les chaînes regardées, la dernière d'abord (les favorites sont dans « Mes favoris », home.js).
function seenChannels() {
  if (kidNow()) return ""; // profil enfant : sans chaînes
  const seen = C.all.filter(c => c.seen && !c.fav).sort((a, b) => b.seen - a.seen);
  return seen.length ? shelf("seen", T.channels, seen.slice(0, 20).map(channelTile), () => go("channels"), "channels") : "";
}

function arrangeChannels(keep) {
  if (!C.root) return;
  const top = $("main").scrollTop, had = keep ? C.shown : 0;
  const c = abc();
  const groups = [...new Set(C.all.flatMap(x => x.groups))].sort(c.compare);
  if (!groups.includes(C.group)) C.group = "";
  $("groups").replaceChildren(groups.length > 1 ? picker(T.channels, [["", T.allChannels], ...groups.map(g => [g, g])], C.group, v => { C.group = v; arrangeChannels(); }, "chip") : "");
  const words = fold(C.query).split(/\s+/).filter(Boolean);
  // Favorites : celles du téléphone, sauf celles retirées sur ce PC (« Retirer des favoris », envoyé aussi au téléphone).
  const favs = words.length || C.group ? [] : C.all.filter(x => x.fav && !favHidden("c:" + x.id));
  C.list = C.all.filter(x => words.every(w => x.search.includes(w)) && (!C.group || x.groups.includes(C.group)) && !favs.includes(x));
  const nodes = [];
  if (favs.length) nodes.push(el("section", { class: "shelf" }, titled(T.favorites), el("div", { class: "grid channels" }, ...favs.map(channelTile))));
  if (!C.list.length && !favs.length) nodes.push(el("p", { class: "soft empty" }, C.key ? T.noMatch(C.query) : ""));
  C.grid = el("div", { class: "grid channels" });
  C.root.replaceChildren(...nodes, el("section", { class: "shelf" }, favs.length && C.list.length ? titled(T.allChannels) : null, C.grid));
  C.shown = 0;
  do moreChannels(); while (C.shown < Math.min(had, C.list.length));
  $("main").scrollTop = keep ? top : 0;
  fillChannels();
}

function moreChannels() {
  C.grid.append(...C.list.slice(C.shown, C.shown + STEP).map(channelTile));
  C.shown = Math.min(C.shown + STEP, C.list.length);
}

function fillChannels() {
  const m = $("main");
  while (view === "channels" && C.root && C.shown < C.list.length && m.scrollHeight - m.scrollTop - m.clientHeight < 900) moreChannels();
}

function renderChannels(force) {
  if (kidNow()) { // profil enfant : sans chaînes, comme la télé
    if (force || drawn !== "channels-kid" + S.lang) {
      drawn = "channels-kid" + S.lang;
      C.root = null;
      const bar = $("findbar");
      if (bar) bar.remove();
      $("main").replaceChildren(el("div", { class: "page-wide" }, el("h1", { class: "page-title" }, T.channels), el("p", { class: "soft empty" }, T.profiles.kidSub)));
    }
    return;
  }
  if (force || drawn !== "channels" + S.lang) {
    drawn = "channels" + S.lang;
    for (const c of C.all) c.groups = channelGroups(c);
    headerSearch(T.channels, T.searchChannel, C.query, q => {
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
