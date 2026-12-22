"use strict";
// L'accueil, avec tout ce qu'a celui du téléphone : « Mes favoris » (dossiers du réseau, chaînes, sites, ambiances, dans un
// seul ordre, le dernier ajouté à gauche), « Caster autre chose » (Album, Ambiance, Réseau, Lien, Listes TV, Fichiers),
// « À découvrir », et l'accueil du nouveau venu tant qu'il n'y a encore rien. library.js (homeRows) les place.

const H = { prefs: null, sites: null, starters: [], dismissed: [], presets: [], at: 0, busy: false, key: "", all: false, glow: false };

// La palette du téléphone (Palette) et la couleur de chaque façon de caster (ActionColors), la même partout.
const HUE = { red: "#E53950", orange: "#F08A24", yellow: "#F2C230", green: "#13A86F", teal: "#16A3B8", blue: "#2F7BF5", violet: "#7C4DFF", pink: "#E0457B", slate: "#4E7396" };
const ACTION_HUE = { web: HUE.blue, album: HUE.pink, network: HUE.green, link: HUE.orange, lists: HUE.violet, movies: HUE.red, ambiance: HUE.teal };

// Icônes Material Symbols (arrondies) de l'appli du téléphone.
const HOME_ICONS = {
  album: "M22 16V4a2 2 0 0 0-2-2H8a2 2 0 0 0-2 2v12a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2zm-11-4 2.030 2.710L16 11l4 5H8zM2 6v14a2 2 0 0 0 2 2h14v-2H4V6z",
  ambiance: "m19 9 1.250-2.750L23 5l-2.750-1.250L19 1l-1.250 2.750L15 5l2.750 1.250zm-7.500.500L9 4 6.500 9.500 1 12l5.500 2.500L9 20l2.500-5.500L17 12zM19 15l-1.250 2.750L15 19l2.750 1.250L19 23l1.250-2.750L23 19l-2.750-1.250z",
  network: "M13 22h8v-7h-3v-4h-5V9h3V2H8v7h3v2H6v4H3v7h8v-7H8v-2h8v2h-3z",
  link: "M3.900 12c0-1.710 1.390-3.100 3.100-3.100h4V7H7a5 5 0 0 0 0 10h4v-1.900H7A3.100 3.100 0 0 1 3.900 12zM8 13h8v-2H8zm9-6h-4v1.900h4a3.100 3.100 0 0 1 0 6.200h-4V17h4a5 5 0 0 0 0-10z",
  lists: "M21 6h-7.590l3.290-3.290L16 2l-4 4-4-4-.710.710L10.590 6H3a2 2 0 0 0-2 2v12a2 2 0 0 0 2 2h18a2 2 0 0 0 2-2V8a2 2 0 0 0-2-2zm0 14H3V8h18zM9 10v8l7-4z",
  nas: "M19 13H5a1 1 0 0 0-1 1v6a1 1 0 0 0 1 1h14a1 1 0 0 0 1-1v-6a1 1 0 0 0-1-1zM7 19a2 2 0 1 1 0-4 2 2 0 0 1 0 4zM19 3H5a1 1 0 0 0-1 1v6a1 1 0 0 0 1 1h14a1 1 0 0 0 1-1V4a1 1 0 0 0-1-1zM7 9a2 2 0 1 1 0-4 2 2 0 0 1 0 4z",
  folder: "M10 4H4a2 2 0 0 0-2 2v12a2 2 0 0 0 2 2h16a2 2 0 0 0 2-2V8a2 2 0 0 0-2-2h-8z",
  movie: "M18 4l2 4h-3l-2-4h-2l2 4h-3l-2-4H8l2 4H7L5 4H4a2 2 0 0 0-2 2v12a2 2 0 0 0 2 2h16a2 2 0 0 0 2-2V4z",
  videos: "M4 6H2v14a2 2 0 0 0 2 2h14v-2H4zm16-4H8a2 2 0 0 0-2 2v12a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V4a2 2 0 0 0-2-2zm-8 12.500v-9l6 4.500z",
  kids: "M14.500 10.500a1 1 0 1 0 0-2 1 1 0 0 0 0 2zm-5 0a1 1 0 1 0 0-2 1 1 0 0 0 0 2zM12 17c2 0 3.700-1.300 4.400-3H7.600c.7 1.700 2.400 3 4.400 3zm10.900-5a3 3 0 0 0-2-2.800A9 9 0 0 0 12 3a9 9 0 0 0-8.900 6.200 3 3 0 0 0 0 5.600A9 9 0 0 0 12 21a9 9 0 0 0 8.900-6.200 3 3 0 0 0 2-2.800zM19 13l-.1-.1-.2.6A7 7 0 0 1 12 19a7 7 0 0 1-6.700-5.500L5.100 13 5 13a1 1 0 0 1 0-2l.1.1.2-.6A7 7 0 0 1 10 5.300c.1 1.500 1.300 2.700 2.800 2.700.5 0 1-.1 1.400-.4l-.8-1.200c-.2.100-.4.100-.6.100a1.300 1.300 0 0 1 0-2.500 7 7 0 0 1 5.900 5.500l.2.600.1-.1a1 1 0 0 1 0 2z",
  music: "M12 3v10.600A4 4 0 1 0 14 17V7h4V3z",
  photo: "M21 19V5a2 2 0 0 0-2-2H5a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h14a2 2 0 0 0 2-2zM8.500 13.500l2.500 3 3.500-4.500 4.500 6H5z",
  sport: "M12 2a10 10 0 1 0 0 20 10 10 0 0 0 0-20zm1 3.300 1.400-1A8 8 0 0 1 18.700 7l-.4 1.300-1.400.5L13 6.100zm-3.400-1 1.400 1v.8L7.100 8.800l-1.400-.5L5.300 7a8 8 0 0 1 4.300-2.700zM7.100 17.100l-1.200.1A8 8 0 0 1 4 12l1-.9 1.400.5 1.500 4.300zm7.400 2.600a8 8 0 0 1-5 0l-.7-1.200.7-1.200h4.500l.7 1.200zm.4-4.700h-3.800l-1.200-3.600L12 9l3.100 2.400zm3.200 2.200-1.200-.1-.7-1.200 1.500-4.300 1.400-.5 1 .9a8 8 0 0 1-2 5.200z",
  star: "M12 17.300 18.200 21l-1.600-7L22 9.200l-7.200-.6L12 2 9.200 8.600 2 9.200 7.500 14l-1.700 7z",
  globe: "M12 2a10 10 0 1 0 0 20 10 10 0 0 0 0-20zm6.900 6h-2.900a15.700 15.700 0 0 0-1.400-3.600A8 8 0 0 1 18.900 8zM12 4c.8 1.200 1.500 2.500 1.900 4h-3.800c.4-1.500 1.100-2.800 1.900-4zM4.300 14a8.200 8.200 0 0 1 0-4h3.400a16.500 16.500 0 0 0 0 4zm.8 2h2.900c.3 1.300.8 2.500 1.400 3.600A8 8 0 0 1 5.100 16zM8 8H5.100a8 8 0 0 1 4.300-3.600C8.800 5.500 8.400 6.700 8 8zm4 12c-.8-1.200-1.500-2.500-1.900-4h3.800c-.4 1.500-1.100 2.800-1.900 4zm2.300-6H9.700a14.700 14.700 0 0 1 0-4h4.700a14.700 14.700 0 0 1 0 4zm.3 5.600c.6-1.100 1.100-2.300 1.400-3.600h2.900a8 8 0 0 1-4.300 3.600zm1.800-5.600a16.500 16.500 0 0 0 0-4h3.400a8.200 8.200 0 0 1 0 4z",
  logo: "M21 3H3a2 2 0 0 0-2 2v3h2V5h18v14h-7v2h7a2 2 0 0 0 2-2V5a2 2 0 0 0-2-2zM1 18v3h3a3 3 0 0 0-3-3zm0-4v2a5 5 0 0 1 5 5h2a7 7 0 0 0-7-7zm0-4v2a9 9 0 0 1 9 9h2A11 11 0 0 0 1 10z",
};
// Icônes qu'on peut choisir pour un favori (FolderStyle.icons du téléphone).
const STYLE_ICONS = ["folder", "movie", "series", "videos", "kids", "music", "photo", "sport", "star", "ambiance"];
const styleIcon = k => k === "series" ? HOME_ICONS.lists : HOME_ICONS[k];
const exists = name => typeof globalThis[name] === "function";

// ---------------------------------------------------------------- données

// loadHome relit les favoris (sites du navigateur, réglages de l'accueil, ambiances) ; l'accueil se redessine s'ils ont changé.
async function loadHome(now) {
  if (H.busy || !now && Date.now() - H.at < 4000) return;
  H.busy = true;
  H.at = Date.now();
  try {
    const [prefs, web, presets] = await Promise.all([
      send("GET", "/api/home"), send("GET", "/api/browser/home"),
      exists("ambiancePresets") ? Promise.resolve(ambiancePresets()).catch(() => []) : [],
    ]);
    if (!prefs) return;
    const sites = web && web.favorites || [];
    Object.assign(H, { prefs, sites, starters: web && web.starters || [], dismissed: web && web.dismissed || [], presets: presets || [] });
    const key = JSON.stringify([prefs, sites, H.starters, H.dismissed, H.presets]);
    if (key !== H.key) {
      H.key = key;
      if (view === "home" && !L.query) arrange(true);
    }
  } finally {
    H.busy = false;
  }
}

const homeStyle = k => H.prefs && H.prefs.styles[k] || {};
async function savePrefs() {
  if (await send("POST", "/api/home", H.prefs)) loadHome(true);
}

// favorites : « Mes favoris » dans leur ordre (orderedFavorites du téléphone). Les nouveaux à gauche, puis l'ordre gardé.
function favorites() {
  if (!H.prefs) return [];
  const hidden = new Set(H.prefs.hidden);
  const folders = exists("networkFavorites") ? networkFavorites() : L.remoteFolders;
  const raw = [
    ...folders.map(f => ["f:" + f.id, "folder", f]),
    ...C.all.filter(c => c.fav).map(c => ["c:" + c.id, "channel", c]),
    ...(H.sites || []).filter(f => isSitePage(f.url)).map(f => ["s:" + f.url, "site", f]),
    ...H.presets.map(p => ["a:" + p.id, "preset", p]),
  ].filter(x => !hidden.has(x[0]));
  const order = H.prefs.order;
  const list = !order.length ? raw : [...raw.filter(x => !order.includes(x[0])).reverse(), ...raw.filter(x => order.includes(x[0])).sort((a, b) => order.indexOf(a[0]) - order.indexOf(b[0]))];
  const keys = list.map(x => x[0]);
  if (keys.length && JSON.stringify(keys) !== JSON.stringify(order.filter(k => keys.includes(k)))) {
    H.prefs.order = [...keys, ...order.filter(k => !keys.includes(k))]; // ceux absents un moment (disque éteint) gardent leur place
    send("POST", "/api/home", H.prefs);
  }
  return list;
}
const hasFavorites = () => favorites().length > 0;

function moveFavorite(list, i, d) {
  const keys = list.map(x => x[0]);
  [keys[i], keys[i + d]] = [keys[i + d], keys[i]];
  H.prefs.order = [...keys, ...H.prefs.order.filter(k => !keys.includes(k))];
  savePrefs();
}

// ---------------------------------------------------------------- Mes favoris

function favoritesRow() {
  if (kidNow()) return ""; // profil enfant : sans favoris (chaînes, sites, réseau), comme le téléphone
  loadHome();
  const list = favorites();
  if (!list.length) return "";
  const t = T.home, onlySites = list.every(x => x[1] === "site");
  const tiles = list.map((x, i) => favoriteTile(list, i));
  const title = onlySites ? t.sites : t.favorites;
  if (H.all) { // « Tout voir » : tous les favoris en grille, mêmes tuiles
    return el("section", { class: "shelf home-favs" }, titled(title, button(T.photos.close, () => { H.all = false; arrange(true); }, "quiet")),
      el("div", { class: "grid home-tiles" }, ...tiles));
  }
  const all = list.length > ROW ? () => { H.all = true; arrange(true); } : null;
  return shelf("home-favs", title, tiles.slice(0, ROW), all, "home-tiles");
}

// favoriteTile : la tuile d'un favori et son menu (clic droit ou « ⋮ ») : renommer ou personnaliser, déplacer, retirer.
function favoriteTile(list, i) {
  const [key, kind, x] = list[i], t = T.home, st = homeStyle(key);
  const moves = [i > 0 && [t.moveLeft, () => moveFavorite(list, i, -1)], i < list.length - 1 && [t.moveRight, () => moveFavorite(list, i, 1)]].filter(Boolean);
  let tile, menu;
  if (kind === "channel") {
    // La chaîne telle quelle : son logo sur son fond, comme dans « Chaînes ».
    tile = channelCard({ ...x, name: st.name || channelName(x) });
    menu = [...playActions(here => watchChannel(x, here)), "-", [t.rename, () => renameDialog(st.name || channelName(x), name => setStyle(key, { name }))], ...moves,
      [t.remove, () => setChannelFav(x, false)]];
  } else if (kind === "site") {
    const host = hostOf(x.url), name = shortTitle(x.title, host);
    tile = homeTile(name, siteBrush(siteColor(host)), siteLogo(host, 26), () => openBrowser(x.url));
    menu = [[t.rename, () => renameDialog(name, async v => { if (await send("POST", "/api/browser/favorites", { URL: x.url, Title: v, Rename: true })) loadHome(true); })],
      ...moves, [t.remove, async () => { if (await send("POST", "/api/browser/favorites", { URL: x.url, Remove: true })) loadHome(true); }]];
  } else if (kind === "folder") {
    const name = st.name || x.name;
    tile = homeTile(name, siteBrush(st.color || "var(--amber)"), icon(st.icon ? styleIcon(st.icon) : HOME_ICONS.nas, "icon fav-icon"), () => openNetworkFavorite(x));
    menu = [[t.customize, () => styleDialog(key, x.name, HOME_ICONS.nas)], ...moves, [t.remove, () => exists("removeNetworkFavorite") ? removeNetworkFavorite(x) : hideFavorite(key)]];
  } else {
    const name = st.name || x.name;
    tile = homeTile(name, siteBrush(st.color || x.color || ACTION_HUE.ambiance), icon(styleIcon(st.icon || x.icon) || HOME_ICONS.ambiance, "icon fav-icon small"),
      () => openAmbiance(x), "two");
    menu = [[t.customize, () => exists("customizeAmbiancePreset") ? customizeAmbiancePreset(x) : styleDialog(key, x.name, HOME_ICONS.ambiance)], ...moves,
      [t.remove, () => exists("deleteAmbiancePreset") ? Promise.resolve(deleteAmbiancePreset(x)).then(() => loadHome(true)) : hideFavorite(key)]];
  }
  const box = withMenu(tile, menu);
  draggable(box, list, i);
  return box;
}

// homeTile : tuile 16:10 à la couleur du favori ou de l'action, son icône au milieu, son nom en bas (FavTileFrame).
function homeTile(name, background, art, onclick, cls = "") {
  const b = el("button", { type: "button", class: "home-tile " + cls, title: name, style: `background:${background}`, onclick },
    el("span", { class: "home-art" }, art), el("span", { class: "home-name" }, name));
  b.setAttribute("aria-label", name);
  return b;
}

// Glisser une tuile la déplace aussi (en plus de « Déplacer à gauche / à droite »).
function draggable(box, list, i) {
  box.draggable = true;
  box.addEventListener("dragstart", e => { H.drag = i; e.dataTransfer.effectAllowed = "move"; box.classList.add("dragging"); });
  box.addEventListener("dragend", () => { H.drag = null; box.classList.remove("dragging"); });
  box.addEventListener("dragover", e => { if (H.drag !== null && H.drag !== undefined) { e.preventDefault(); box.classList.add("drop"); } });
  box.addEventListener("dragleave", () => box.classList.remove("drop"));
  box.addEventListener("drop", e => {
    e.preventDefault();
    box.classList.remove("drop");
    const from = H.drag;
    H.drag = null;
    if (from === null || from === undefined || from === i) return;
    const keys = list.map(x => x[0]), [k] = keys.splice(from, 1);
    keys.splice(i, 0, k);
    H.prefs.order = [...keys, ...H.prefs.order.filter(x => !keys.includes(x))];
    savePrefs();
  });
}

function setStyle(key, change) {
  const st = { ...homeStyle(key), ...change };
  for (const k of Object.keys(st)) if (!st[k]) delete st[k];
  H.prefs.styles[key] = st;
  savePrefs();
}
function hideFavorite(key) {
  if (!H.prefs.hidden.includes(key)) H.prefs.hidden.push(key);
  H.prefs.order = H.prefs.order.filter(k => k !== key);
  savePrefs();
}

// openNetworkFavorite : le disque ou le dossier du réseau, ouvert directement.
function openNetworkFavorite(f) {
  if (exists("openNetworkFolder")) return openNetworkFolder(f);
  go("folders");
  L.place = { folder: f.id, dir: f.dir || "" };
  arrange();
}

function renameDialog(name, save) {
  const input = el("input", { type: "text", value: name, maxLength: 120 });
  input.setAttribute("aria-label", T.home.name);
  const d = el("dialog", { onclose: () => d.remove() },
    el("form", { method: "dialog", class: "rename", onsubmit: e => { e.preventDefault(); d.close(); if (input.value.trim()) save(input.value.trim()); } },
      el("h2", {}, T.home.rename), input,
      el("div", { class: "head" }, el("span", { class: "grow" }), button(T.cancel, () => d.close(), "quiet"), el("button", { type: "submit", class: "main" }, T.home.save))));
  document.body.append(d);
  d.showModal();
  input.select();
}

// styleDialog : « Personnaliser » (StyleDialog du téléphone) : le nom, une icône, une couleur ; tout reste facultatif.
function styleDialog(key, original, defaultIcon) {
  const st = homeStyle(key), t = T.home;
  let chosenIcon = st.icon || "", chosenColor = st.color || "";
  const input = el("input", { type: "text", value: st.name || original, maxLength: 120 });
  input.setAttribute("aria-label", t.name);
  const pick = (list, now, set) => {
    const box = el("div", { class: "style-choices" });
    const fill = () => box.replaceChildren(...list.map(([v, node, label]) => {
      const b = el("button", { type: "button", class: "style-choice" + (v === now() ? " on" : ""), onclick: () => { set(v); fill(); } }, node());
      b.setAttribute("aria-label", label);
      b.setAttribute("aria-pressed", v === now());
      b.title = label;
      return b;
    }));
    fill();
    return box;
  };
  const icons = pick([["", () => icon(defaultIcon), original], ...STYLE_ICONS.map(k => [k, () => icon(styleIcon(k)), t["icon_" + k] || k])], () => chosenIcon, v => { chosenIcon = v; });
  const colors = pick([["", () => el("span", { class: "swatch", style: "background:var(--amber)" }), t.color], ...Object.values(HUE).map(c => [c, () => el("span", { class: "swatch", style: `background:${c}` }), c])],
    () => chosenColor, v => { chosenColor = v; });
  const d = el("dialog", { class: "style-dialog", onclose: () => d.remove() },
    el("form", { method: "dialog", class: "rename", onsubmit: e => {
      e.preventDefault();
      d.close();
      const name = input.value.trim();
      setStyle(key, { name: name && name !== original ? name : "", icon: chosenIcon, color: chosenColor });
    } },
      el("h2", {}, t.customizeTitle), el("label", { class: "field" }, el("span", { class: "small soft" }, t.name), input),
      el("span", { class: "small soft" }, t.icon), icons, el("span", { class: "small soft" }, t.color), colors,
      el("div", { class: "head" }, el("span", { class: "grow" }), button(T.cancel, () => d.close(), "quiet"), el("button", { type: "submit", class: "main" }, t.save))));
  document.body.append(d);
  d.showModal();
}

// ---------------------------------------------------------------- Caster autre chose

// actions : les façons de caster, dans l'ordre du téléphone. Celles que ce PC ne sait pas encore faire n'y sont pas.
function actions(showLists) {
  const t = T.home;
  return [
    ["album", t.album, HOME_ICONS.album, openAlbum],
    exists("openAmbiance") && ["ambiance", t.ambiance, HOME_ICONS.ambiance, () => openAmbiance()],
    exists("openNetwork") && ["network", t.network, HOME_ICONS.network, () => openNetwork()],
    ["link", t.link, HOME_ICONS.link, () => linkDialog()],
    showLists && exists("openLists") && ["lists", t.lists, HOME_ICONS.lists, () => openLists()],
  ].filter(Boolean);
}

function actionTile([id, name, d, act]) {
  const b = homeTile(name, siteBrush(ACTION_HUE[id]), icon(d, "icon fav-icon"), act, "action " + id);
  if (id === "link" && H.glow) b.classList.add("glow");
  return b;
}

function castMoreRow() {
  // « Listes TV » seulement tant qu'aucune chaîne n'a été regardée (sinon « Chaînes » y mène déjà).
  const tiles = actions(!C.all.some(c => c.seen)).map(actionTile);
  return el("section", { class: "shelf", id: "cast-more" }, titled(T.home.castMore), stripBox(el("div", { class: "strip home-tiles" }, ...tiles), "cast-more"));
}

// showLinkTile : « C'est ici » : l'accueil remonte jusqu'à la tuile « Lien » et la fait briller (comme le téléphone).
function showLinkTile() {
  H.glow = true;
  arrange(true);
  const tile = document.querySelector(".home-tile.link");
  if (tile) tile.scrollIntoView({ behavior: "smooth", block: "center", inline: "nearest" });
  clearTimeout(H.glowTimer);
  H.glowTimer = setTimeout(() => { H.glow = false; document.querySelectorAll(".home-tile.glow").forEach(b => b.classList.remove("glow")); }, 3200);
}

// ---------------------------------------------------------------- Lien

// linkDialog : « Colle un lien » : une vidéo, un direct ou une liste de chaînes. Avec une télé choisie : sur la télé ou ici.
function linkDialog(value = "") {
  const t = T.home;
  const input = el("input", { type: "url", value, placeholder: "https://…", spellcheck: false, autocomplete: "off" });
  input.setAttribute("aria-label", t.linkTitle);
  const note = el("p", { class: "small soft link-note" }, t.linkNote);
  const tv = chosenTV();
  const submit = async here => {
    const url = input.value.trim();
    if (!/^https?:\/\//i.test(url)) return input.focus();
    for (const b of d.querySelectorAll("button")) b.disabled = true;
    note.className = "small soft link-note";
    note.textContent = t.linkBusy;
    const r = await send("POST", "/api/home/link", { URL: url, Here: here }, {
      lecteur_absent: () => ask(T.noPlayer, T.getVlc, getVlc), adresse_refusee: () => {},
    });
    for (const b of d.querySelectorAll("button")) b.disabled = false;
    if (!r) { note.className = "small link-note bad"; note.textContent = t.linkError; return; }
    d.close();
    if (r.list) return importList(url);
    if (r.page) return openBrowser(url);
    opened(r, url.split(/[?#]/)[0].split("/").pop() || url);
  };
  const ok = tv ? [button(T.browser.playHere, () => submit(true), "glass"), el("button", { type: "submit", class: "main" }, icon(CAST), T.browser.playTV)]
    : [el("button", { type: "submit", class: "main" }, t.open)];
  const d = el("dialog", { class: "link-dialog", onclose: () => d.remove() },
    el("form", { method: "dialog", class: "rename", onsubmit: e => { e.preventDefault(); submit(false); } },
      el("h2", {}, t.linkTitle), input, note,
      el("div", { class: "head" }, el("span", { class: "grow" }), button(T.cancel, () => d.close(), "quiet"), ...ok)));
  document.body.append(d);
  d.showModal();
  input.focus();
  // Un lien déjà copié est proposé tout de suite (si le système le permet).
  if (!value && navigator.clipboard && navigator.clipboard.readText) navigator.clipboard.readText().then(s => {
    s = (s || "").trim();
    if (!input.value && /^https?:\/\/\S+$/i.test(s)) { input.value = s; input.select(); }
  }, () => {});
}

// importList : une liste de chaînes collée s'importe (comme le téléphone), puis l'écran des listes s'ouvre (sources.js).
async function importList(url) {
  if (!exists("openLists")) return toast(T.home.listLater);
  toast(T.home.linkBusy);
  if (await send("POST", "/api/sources/lists", { url })) openLists();
}

// playFile lit un fichier du PC (une seule vidéo choisie pour l'album) : sur la télé choisie (ou ici, au choix), sinon dans le lecteur du PC.
function playFile(path) {
  const name = path.split(/[\\/]/).pop().replace(/\.[^.]+$/, "");
  const play = async here => {
    toast(T.opening(name));
    opened(await send("POST", "/api/home/file", { Path: path, Here: here }, { lecteur_absent: () => ask(T.noPlayer, T.getVlc, getVlc) }), name);
  };
  const tv = chosenTV();
  if (!tv) return play(true);
  // Une télé est choisie : sur la télé (comme partout), ou ici.
  const d = el("dialog", { class: "link-dialog", onclose: () => d.remove() }, el("h2", {}, name),
    el("div", { class: "head" }, el("span", { class: "grow" }), button(T.cancel, () => d.close(), "quiet"),
      button(T.browser.playHere, () => { d.close(); play(true); }, "glass"),
      el("button", { type: "button", class: "main", onclick: () => { d.close(); play(false); } }, icon(CAST), T.browser.playTV)));
  document.body.append(d);
  d.showModal();
}

// ---------------------------------------------------------------- À découvrir

// La liste des chaînes gratuites du pays (celle du téléphone), sinon celle de la langue.
function freeTvList() {
  const base = "https://guillaumerollando.github.io/tivicast-chaines";
  const cc = [...countries()][0];
  if (cc) return `${base}/countries/${cc === "GB" ? "uk" : cc.toLowerCase()}.m3u`;
  const iso = { fr: "fra", en: "eng", es: "spa", de: "deu", it: "ita", nl: "nld", pt: "por", cs: "ces", id: "ind", pl: "pol", ro: "ron", sv: "swe", tr: "tur", vi: "vie",
    ru: "rus", uk: "ukr", ar: "ara", hi: "hin", th: "tha", ja: "jpn", ko: "kor", "zh-CN": "zho", "zh-TW": "zho" };
  return `${base}/languages/${iso[S.lang] || "eng"}.m3u`;
}

function startCard(title, desc, color, head, onclick, dismissId) {
  const b = el("button", { type: "button", class: "starter", style: `background:${siteBrush(color)}`, onclick },
    el("span", { class: "starter-head" }, head, el("b", {}, title)), el("span", { class: "starter-desc" }, desc));
  return withMenu(b, [[T.browser.dismiss, () => dismissStart(dismissId)]]);
}
async function dismissStart(id) {
  if (id.includes(".")) { if (await send("POST", "/api/browser/dismiss", { Host: id })) loadHome(true); return; }
  if (!H.prefs.dismissed.includes(id)) H.prefs.dismissed.push(id);
  savePrefs();
}

// phoneBand : en haut de l'accueil, ce qui reste à mettre en place, une chose à la fois (retour de Guillaume du 22/12 : il
// ne savait pas comment relier le PC). Aucun téléphone : « Relie ton téléphone ». Un téléphone mais aucun dossier : « Partage
// tes films », dans l'autre sens. « Pas maintenant » l'écarte pour de bon (on ne le repropose plus, il reste dans Partage).
// Un téléphone relié dont rien n'est arrivé (ni favoris ni chaînes) et qui ne répond pas : comment le retrouver, plutôt
// qu'un accueil vide sans raison.
function phoneBand() {
  if (kidNow() || !H.prefs) return "";
  const t = T.home, devices = S.devices || [];
  const band = (d, title, text, ...buttons) => el("section", { class: "phone-band" }, icon(d, "icon phone-icon"),
    el("div", { class: "grow" }, el("p", { class: "name" }, title), el("p", { class: "small soft" }, text)), ...buttons);
  if (!devices.length) {
    if (setupSkipped("pair")) return "";
    return band(PHONE_ICON, t.pairTitle, t.pairText, button(T.addPhone, startPairing, "main"), button(T.welcome.notNow, () => skipSetup("pair"), "quiet"));
  }
  if (!S.folders.length && !setupSkipped("folders"))
    return band(ICONS.folder, T.welcome.folderTitle, T.welcome.folderText, button(T.choose, pickFolder, "main"), button(T.welcome.notNow, () => skipSetup("folders"), "quiet"));
  if (devices.some(d => d.online) || hasFavorites() || C.all.length) return "";
  const last = devices.reduce((a, b) => (b.lastSeen > a.lastSeen ? b : a));
  return band(PHONE_ICON, t.phoneAway(last.name), T.seen(ago(last.lastSeen)) + " · " + t.phoneAwayText, button(T.phones, () => go("sharing"), "quiet"));
}

// setupSkipped : « Pas maintenant » choisi pour le dossier (« folders ») ou le téléphone (« pair »), gardé sur ce PC.
const setupSkipped = id => !!(H.prefs && H.prefs.dismissed.includes(id));
function skipSetup(id) {
  dismissStart(id);
  toast(T.welcome.skipped);
  render();
}

// setupSteps : les deux choses à mettre en place, en deux étapes numérotées : partager un dossier, relier le téléphone.
// Dans n'importe quel ordre ; une étape faite se coche, une étape écartée (« Pas maintenant ») disparaît. Plus rien à
// proposer : rien.
function setupSteps() {
  const s = T.welcome, devices = S.devices || [];
  const folderDone = S.folders.length > 0, phoneDone = devices.length > 0;
  const steps = [];
  if (folderDone || !setupSkipped("folders"))
    steps.push({ done: folderDone, d: ICONS.folder, title: s.folderTitle,
      text: folderDone ? s.folderDone(S.folders.map(f => f.name).join(", ")) : s.folderText + (S.os === "windows" ? " " + T.welcomeWindows : ""),
      go: [T.choose, pickFolder], skip: "folders" });
  if (phoneDone || !setupSkipped("pair"))
    steps.push({ done: phoneDone, d: PHONE_ICON, title: T.home.pairTitle,
      text: phoneDone ? T.paired(devices[0].name) : T.home.pairText, go: [T.addPhone, startPairing], skip: "pair" });
  if (!steps.some(x => !x.done)) return "";
  let main = true;
  return el("ol", { class: "setup" }, ...steps.map((x, i) => {
    const lead = !x.done && main;
    if (lead) main = false;
    return el("li", { class: "setup-step" + (x.done ? " is-done" : "") },
      el("span", { class: "setup-mark" }, x.done ? "✓" : String(i + 1)),
      el("div", { class: "grow" }, el("p", { class: "name" }, x.title), el("p", { class: "small" }, x.text)),
      x.done ? "" : el("div", { class: "actions" }, button(x.go[0], x.go[1], lead ? "main" : "glass"), button(s.notNow, () => skipSetup(x.skip), "quiet")));
  }));
}

// startRow : « À découvrir » : les chaînes gratuites, les vidéos libres, des sites gratuits et légaux, tant qu'on en a peu.
function startRow() {
  if (kidNow()) return ""; // profil enfant : pas de chaînes ni de services à découvrir
  loadHome();
  if (!H.prefs) return "";
  const t = T.home, off = new Set(H.prefs.dismissed), cards = [];
  if (!C.all.length && !off.has("free-tv") && exists("openLists"))
    cards.push(startCard(t.tvTitle, t.tvSub, ACTION_HUE.lists, icon(HOME_ICONS.lists), freeTvDialog, "free-tv"));
  if (!S.free && !(L.svc.on || []).length && !off.has("free-films") && exists("openSources"))
    cards.push(startCard(t.sourcesCard, t.sourcesSub, ACTION_HUE.movies, icon(HOME_ICONS.movie), () => openSources(), "free-films"));
  const sites = (H.sites || []).filter(f => isSitePage(f.url));
  if (sites.length < 6) {
    const known = sites.map(f => hostOf(f.url)), where = countries(), dismissed = new Set(H.dismissed);
    for (const s of H.starters.filter(s => !dismissed.has(s.host) && !known.some(k => k.endsWith(s.host)) && (!s.countries || s.countries.some(c => where.has(c))))
      .sort((a, b) => !a.countries - !b.countries))
      cards.push(startCard(s.name, T.browser[s.desc] || "", siteColor(s.host), siteLogo(s.host, 24), () => openBrowser(s.url), s.host));
  }
  if (!cards.length) return "";
  return el("section", { class: "shelf" }, titled(t.startTitle), stripBox(el("div", { class: "strip home-start" }, ...cards), "start"));
}

// freeTvDialog : le lien des chaînes gratuites, à copier puis coller dans « Lien » : on apprend le geste.
function freeTvDialog() {
  const t = T.home, link = freeTvList();
  const copyButton = button(t.copy, async () => { if (await copy(link)) copyButton.textContent = t.copied; }, "glass");
  const d = el("dialog", { class: "link-dialog", onclose: () => d.remove() },
    el("h2", {}, t.tvTitle), el("p", {}, t.tvSub), el("code", { class: "free-link" }, link), el("p", { class: "small soft" }, t.tvSteps),
    el("div", { class: "head" }, el("span", { class: "grow" }), copyButton, button(t.paste, () => { d.close(); showLinkTile(); }, "main")));
  document.body.append(d);
  d.showModal();
}

// ---------------------------------------------------------------- nouveau venu

// newcomer : rien à reprendre, aucune source : la présentation, les quatre façons de caster en grandes tuiles, les autres
// sources, du contenu gratuit pour essayer tout de suite (NewcomerHome du téléphone). Et ce que seul le PC fait :
// partager ses films avec le téléphone, en deux étapes (setupSteps).
function newcomer() {
  loadHome();
  const t = T.home;
  const big = (id, title, sub, d, act) => {
    const b = el("button", { type: "button", class: "big-action " + id, style: `background:${siteBrush(ACTION_HUE[id])}`, onclick: act },
      el("span", { class: "badge" }, icon(d)), el("span", { class: "big-text" }, el("b", {}, title), el("span", {}, sub)));
    if (id === "link" && H.glow) b.classList.add("glow");
    return b;
  };
  const four = [
    big("web", t.browse, t.browseShort, HOME_ICONS.globe, () => openBrowser()),
    big("album", t.album, t.photosShort, HOME_ICONS.album, openAlbum),
    exists("openNetwork") && big("network", t.network, t.networkShort, HOME_ICONS.network, () => openNetwork()),
    big("link", t.paste, t.linkShort, HOME_ICONS.link, () => linkDialog()),
  ].filter(Boolean);
  const others = actions(true).filter(a => ["lists", "ambiance"].includes(a[0]))
    .sort((a, b) => ["lists", "ambiance"].indexOf(a[0]) - ["lists", "ambiance"].indexOf(b[0])).map(actionTile);
  return el("div", { class: "newcomer" },
    el("section", { class: "hello" }, icon(HOME_ICONS.logo, "icon logo"), el("h2", { class: "display" }, t.title), el("p", {}, t.subtitle),
      setupSteps()),
    el("div", { class: "big-actions" }, ...four),
    others.length ? stripBox(el("div", { class: "strip home-tiles" }, ...others)) : "",
    startRow());
}

// ---------------------------------------------------------------- Album

// openAlbum : comme le téléphone, la case Album ouvre tout de suite le choix des photos et vidéos du système, puis
// l'album (photos.js) : sur la télé choisie, en diaporama dès qu'il y en a plusieurs. Une seule vidéo choisie se lit
// comme une vidéo, pas en album.
async function openAlbum(ev) {
  const b = ev && ev.currentTarget;
  if (b) b.disabled = true;
  try {
    const q = "?title=" + encodeURIComponent(T.home.albumTitle) + "&filter=" + encodeURIComponent(T.home.albumFilter);
    const { paths } = await (await fetch("/window/pick-photos" + q, { method: "POST" })).json();
    if (!paths || !paths.length) return;
    const list = await send("POST", "/api/photos/selection", { paths });
    if (!list) return;
    if (!list.length) return toast(T.home.albumEmpty);
    if (list.length === 1 && list[0].video) return playFile(paths.find(p => p.split(/[\\/]/).pop() === list[0].name) || paths[0]);
    P.photos = list;
    openViewer(0, list.length > 1);
  } catch {
    toast(T.error);
  } finally {
    if (b) b.disabled = false;
  }
}
