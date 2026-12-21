"use strict";
// « Ma collection » : comme l'accueil de l'appli. Des affiches, des films et des séries rangés, une fiche par titre.
// Relue seulement quand elle est à l'écran, et seulement ce qui a changé.

const L = {
  epoch: "", seq: 0, items: new Map(), metas: new Map(), titlesSeq: 0, titlesKey: "", pending: false, offline: false, lang: "",
  tab: "home", query: "", sort: "added", genre: "", movies: [], shows: [], others: [],
  list: [], place: null, shown: 0, root: null, busy: false, folders: "", cards: new Map(), sheet: null,
};
const BATCH = 60; // cartes ajoutées à la fois : même avec 20 000 vidéos, la fenêtre reste légère
const ROW = 20;   // au-delà, « Tout voir »

const fold = s => s.normalize("NFD").replace(/\p{M}/gu, "").toLowerCase();
const art = (size, name) => name ? `/api/art/${size}/${name}` : "";
const thumb = it => `/api/thumbs/${encodeURIComponent(it.id)}?v=${it.modified}`;
const size = n => new Intl.NumberFormat(S.lang, { style: "unit", unit: n >= 1e9 ? "gigabyte" : "megabyte", maximumFractionDigits: n >= 1e9 ? 1 : 0 }).format(Math.max(1, n / (n >= 1e9 ? 1e9 : 1e6)));
const note = r => new Intl.NumberFormat(S.lang, { minimumFractionDigits: 1, maximumFractionDigits: 1 }).format(r);
const minutes = m => m < 60 ? `${m} min` : `${Math.floor(m / 60)} h ${String(m % 60).padStart(2, "0")}`;

function icon(d, cls = "icon") {
  const ns = "http://www.w3.org/2000/svg", s = document.createElementNS(ns, "svg"), p = document.createElementNS(ns, "path");
  s.setAttribute("viewBox", "0 0 24 24");
  s.setAttribute("class", cls);
  s.setAttribute("aria-hidden", "true");
  p.setAttribute("d", d);
  s.append(p);
  return s;
}
const ICONS = {
  play: "M8 5.6v12.8a1 1 0 0 0 1.5.9l10.2-6.4a1 1 0 0 0 0-1.7L9.5 4.700A1 1 0 0 0 8 5.600z",
  back: "M20 11H7.800l5.6-5.600L12 4l-8 8 8 8 1.4-1.400L7.8 13H20z",
  next: "M9.3 6.7 14.6 12l-5.3 5.3 1.4 1.400L17.4 12l-6.7-6.700z",
  prev: "M14.7 6.7 9.4 12l5.3 5.3-1.4 1.400L6.6 12l6.7-6.700z",
  star: "M12 17.3 18.2 21l-1.6-7L22 9.200l-7.2-.6L12 2 9.2 8.6 2 9.2 7.5 14l-1.7 7z",
  folder: "M10 4H4a2 2 0 0 0-2 2v12a2 2 0 0 0 2 2h16a2 2 0 0 0 2-2V8a2 2 0 0 0-2-2h-8z",
  dice: "M19 3H5a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h14a2 2 0 0 0 2-2V5a2 2 0 0 0-2-2zM7.500 18a1.500 1.500 0 1 1 0-3 1.500 1.500 0 0 1 0 3zm0-9a1.500 1.500 0 1 1 0-3 1.500 1.500 0 0 1 0 3zm4.500 4.500a1.500 1.500 0 1 1 0-3 1.500 1.500 0 0 1 0 3zm4.500 4.500a1.500 1.500 0 1 1 0-3 1.500 1.500 0 0 1 0 3zm0-9a1.500 1.500 0 1 1 0-3 1.500 1.500 0 0 1 0 3z",
  movie: "M18 4l2 4h-3l-2-4h-2l2 4h-3l-2-4H8l2 4H7L5 4H4a2 2 0 0 0-2 2v12a2 2 0 0 0 2 2h16a2 2 0 0 0 2-2V4z",
  series: "M4 6H2v14a2 2 0 0 0 2 2h14v-2H4zm16-4H8a2 2 0 0 0-2 2v12a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V4a2 2 0 0 0-2-2zm-8 12.500v-9l6 4.500z",
};

// picture : une image qui apparaît en fondu, et s'efface si elle manque.
function picture(src, cls = "", missing) {
  const img = el("img", { alt: "", decoding: "async", loading: "lazy", class: cls });
  img.addEventListener("load", () => img.classList.add("on"));
  img.addEventListener("error", () => { img.remove(); if (missing) missing(); });
  img.src = src;
  return img;
}
const rating = r => el("span", { class: "rating" }, icon(ICONS.star), note(r));

function describe(it, guess) {
  const cut = it.path.lastIndexOf("/");
  let name = it.path.slice(cut + 1).replace(/\.[^.]+$/, "");
  if (!name.includes(" ")) name = name.replace(/[._]+/g, " ").trim() || name;
  return { ...it, guess, name, dir: cut < 0 ? "" : it.path.slice(0, cut), key: fold(it.path + " " + name) };
}

// ---------------------------------------------------------------- lecture

async function loadLibrary() {
  if (L.lang !== S.lang) { // autres titres, autres affiches
    Object.assign(L, { lang: S.lang, epoch: "", titlesSeq: 0, titlesKey: "" });
    L.metas.clear();
  }
  if (L.busy) return;
  L.busy = true;
  try {
    while (view === "library" && (L.seq < S.catalog || !L.epoch || L.titlesKey !== S.titles)) {
      let changed = false;
      if (L.seq < S.catalog || !L.epoch) {
        const r = await fetch(`/api/catalog?epoch=${encodeURIComponent(L.epoch)}&since=${L.seq}`);
        if (!r.ok) throw new Error(r.status);
        const p = await r.json();
        changed = p.full || p.items.length || p.removed.length;
        if (p.full) L.items.clear();
        for (const id of p.removed) L.items.delete(id);
        for (const it of p.items) L.items.set(it.id, describe(it, p.guesses[it.id]));
        L.epoch = p.epoch;
        L.seq = p.seq;
      }
      L.titlesKey = S.titles;
      const r = await fetch(`/api/titles?since=${L.titlesSeq}`);
      if (!r.ok) throw new Error(r.status);
      const p = await r.json();
      const found = Object.entries(p.titles);
      changed = changed || found.length || p.pending !== L.pending || p.offline !== L.offline;
      for (const [k, m] of found) L.metas.set(k, m);
      L.titlesSeq = p.seq;
      L.pending = p.pending;
      L.offline = p.offline;
      if (changed && view === "library") arrange(true);
    }
  } catch {
    toast(T.error);
  } finally {
    L.busy = false;
  }
}

// ---------------------------------------------------------------- rangement

// build regroupe les fichiers : un film et ses versions, une série et ses épisodes, le reste en « Autres vidéos ».
function build() {
  const on = new Map(S.folders.map((f, i) => [f.id, { ...f, rank: i }]));
  const groups = new Map();
  L.waiting = 0;
  for (const it of L.items.values()) {
    const f = on.get(it.folder), g = it.guess;
    if (!f) continue;
    it.off = !f.available;
    const m = L.metas.get(g.key);
    if (!m && L.pending) L.waiting++;
    let type = "video", key = "v" + it.id;
    if (m && m.id) [type, key] = m.series ? ["show", "s" + m.id] : ["movie", "m" + m.id];
    else if (g.series && g.sure) [type, key] = ["show", g.key];
    let t = groups.get(key);
    if (!t) {
      const known = m && m.id ? m : null;
      t = { key, type, meta: known, items: [], keys: new Set(), date: 0, search: "" };
      t.title = known ? m.title : type === "show" ? g.title : it.name;
      t.year = known ? m.year : type === "show" ? g.year : 0;
      t.waiting = !m && L.pending;
      groups.set(key, t);
    }
    t.items.push(it);
    t.keys.add(g.key);
    t.date = Math.max(t.date, it.modified);
    t.search += " " + it.key;
  }
  const c = new Intl.Collator(S.lang, { numeric: true, sensitivity: "base" });
  L.movies = []; L.shows = []; L.others = [];
  for (const t of groups.values()) {
    t.search += " " + fold(t.title);
    t.off = t.items.every(i => i.off);
    if (t.type === "show") t.items.sort((a, b) => a.guess.season - b.guess.season || a.guess.episode - b.guess.episode || c.compare(a.name, b.name));
    else t.items.sort((a, b) => a.off - b.off || b.size - a.size); // la meilleure version d'abord
    (t.type === "movie" ? L.movies : t.type === "show" ? L.shows : L.others).push(t);
  }
}

const SORTS = {
  added: (a, b) => b.date - a.date,
  title: (a, b) => new Intl.Collator(S.lang, { numeric: true, sensitivity: "base" }).compare(a.title, b.title),
  rating: (a, b) => ((b.meta && b.meta.rating) || 0) - ((a.meta && a.meta.rating) || 0) || b.date - a.date,
  year: (a, b) => (b.year || 0) - (a.year || 0) || b.date - a.date,
};

// arrange range tout, puis redessine. keep : garder la place dans la page (un film ou une affiche vient d'arriver).
function arrange(keep) {
  if (!L.root) return;
  build();
  const top = $("main").scrollTop, had = keep ? L.shown : 0;
  L.shown = 0;
  L.grid = null;
  L.dir = null;
  $("searching").textContent = L.waiting ? T.searching : L.offline ? T.titlesOffline : "";
  drawTools();
  const words = fold(L.query).split(/\s+/).filter(Boolean);
  const all = [...L.movies, ...L.shows, ...L.others];
  const nodes = [];
  if (!all.length) {
    nodes.push(el("p", { class: "soft empty" }, !L.epoch || S.folders.some(f => f.scanning) ? T.scanning : T.empty));
    L.list = [];
  } else if (words.length) {
    L.list = all.filter(t => words.every(w => t.search.includes(w))).sort(SORTS.title);
    if (!L.list.length) nodes.push(el("p", { class: "soft empty" }, T.noMatch(L.query)));
  } else if (L.tab === "home") {
    L.list = [];
    nodes.push(...homeRows());
  } else if (L.tab === "folders") {
    nodes.push(...browse(all));
  } else {
    const l = L.tab === "movies" ? L.movies : L.tab === "shows" ? L.shows : L.others;
    L.list = l.filter(t => !L.genre || (t.meta && t.meta.genres || []).includes(L.genre)).sort(SORTS[L.sort] || SORTS.added);
  }
  L.root.replaceChildren(...nodes);
  if (L.list.length) do more(); while (L.shown < Math.min(had, L.list.length));
  $("main").scrollTop = keep ? top : 0;
  fill();
}

function homeRows() {
  const known = [...L.movies, ...L.shows].filter(t => t.meta);
  const rows = [];
  const add = (id, title, list, tab, genre) => list.length && rows.push(row(id, title, list, tab, genre));
  add("recent", T.recent, [...known].sort(SORTS.added).slice(0, 30));
  add("movies", T.movies, [...L.movies].sort(SORTS.rating), "movies");
  add("shows", T.shows, [...L.shows].sort(SORTS.rating), "shows");
  const count = new Map();
  for (const t of L.movies) for (const g of t.meta.genres || []) count.set(g, (count.get(g) || 0) + 1);
  for (const [g] of [...count].filter(([, n]) => n >= 6).sort((a, b) => b[1] - a[1]).slice(0, 3))
    add("g-" + g, T.genres[g], L.movies.filter(t => (t.meta.genres || []).includes(g)).sort(SORTS.added), "movies", g);
  add("others", T.others, L.others.filter(t => !t.waiting).sort(SORTS.added), "others");
  const day = Math.floor(Date.now() / 86400000);
  const stars = known.filter(t => t.meta.backdrop && !t.off).sort((a, b) => a.key < b.key ? -1 : 1);
  return stars.length ? [hero(stars[day % stars.length]), ...rows] : rows;
}

// ---------------------------------------------------------------- dossiers

// browse montre un dossier comme il est sur le disque : le chemin, ses sous-dossiers, puis ses vidéos.
function browse(all) {
  const c = new Intl.Collator(S.lang, { numeric: true, sensitivity: "base" });
  const files = all.flatMap(t => t.items.map(it => ({ ...t, file: it }))).sort((a, b) => c.compare(a.file.name, b.file.name));
  const inside = (f, p) => f.file.folder === p.folder && (!p.dir || f.file.dir === p.dir || f.file.dir.startsWith(p.dir + "/"));
  // Le dossier ouvert a pu disparaître : on remonte jusqu'à un dossier qui existe.
  while (L.place && !files.some(f => inside(f, L.place))) L.place = L.place.dir ? { ...L.place, dir: L.place.dir.split("/").slice(0, -1).join("/") } : null;
  const only = S.folders.length === 1;
  const at = L.place || (only ? { folder: S.folders[0].id, dir: "" } : null);
  const open = p => { L.place = p; arrange(); };
  const subs = new Map();
  L.list = [];
  if (!at) for (const f of S.folders) subs.set(f.id, { name: f.name, place: { folder: f.id, dir: "" }, files: files.filter(x => x.file.folder === f.id) });
  else for (const f of files) {
    if (!inside(f, at)) continue;
    const rest = at.dir ? f.file.dir.slice(at.dir.length + 1) : f.file.dir;
    if (!rest) { L.list.push(f); continue; }
    const name = rest.split("/")[0];
    if (!subs.has(name)) subs.set(name, { name, place: { folder: at.folder, dir: at.dir ? at.dir + "/" + name : name }, files: [] });
    subs.get(name).files.push(f);
  }
  const steps = only ? [] : [[T.byFolder, null]];
  if (at) {
    steps.push([S.folders.find(f => f.id === at.folder).name, { folder: at.folder, dir: "" }]);
    const parts = at.dir.split("/").filter(Boolean);
    parts.forEach((p, i) => steps.push([p, { folder: at.folder, dir: parts.slice(0, i + 1).join("/") }]));
  }
  const path = el("nav", { class: "path" }, ...steps.flatMap(([name, p], i) => {
    const last = i === steps.length - 1;
    return [i ? icon(ICONS.next) : "", last ? el("span", { class: "name" }, name) : button(name, () => open(p), "quiet")];
  }));
  const out = [el("div", { class: "place" }, path, at ? button(T.openFolder, () => send("POST", "/api/reveal", at)) : "")];
  if (subs.size) out.push(el("div", { class: "grid wide" }, ...[...subs.values()].filter(s => s.files.length).sort((a, b) => at ? c.compare(a.name, b.name) : 0).map(s => {
    const covers = [...new Map(s.files.filter(f => f.meta && f.meta.poster).map(f => [f.meta.poster, f])).values()].slice(0, 3);
    return el("button", { class: "tile wide folder" + (s.files.every(f => f.file.off) ? " off" : ""), type: "button", title: s.name, onclick: () => open(s.place) },
      el("span", { class: "art" }, covers.length ? el("span", { class: "covers" }, ...covers.map(f => el("span", {}, picture(art("w185", f.meta.poster))))) : el("span", { class: "blank" }, icon(ICONS.folder))),
      el("span", { class: "folder-name" }, icon(ICONS.folder), el("span", {}, s.name)), el("span", { class: "small soft" }, T.videos(s.files.length)));
  })));
  return out;
}

// ---------------------------------------------------------------- cartes

function card(t, place) {
  const wide = t.type === "video" || !!t.file;
  const sig = [t.title, t.off, t.meta && t.meta.poster + t.meta.backdrop, t.items[0].modified, S.lang].join("|");
  const id = place + "|" + t.key + (t.file ? t.file.id : "");
  const old = L.cards.get(id);
  if (old && old.sig === sig) { old.tile.now = t; return old.node; }
  const tile = { now: t };
  const poster = !wide && t.meta && t.meta.poster;
  const box = el("span", { class: "art" }, el("span", { class: "blank" }, icon(t.type === "show" ? ICONS.series : ICONS.movie), wide ? "" : el("span", {}, t.title)));
  const still = () => box.append(picture(thumb(t.file || t.items[0])));
  if (poster) box.append(picture(art("w342", poster)));
  else if (t.file && t.type === "movie" && t.meta.backdrop) box.append(picture(art("w300", t.meta.backdrop), "", still));
  else if (wide || !L.pending) still();
  const node = el("button", { class: "tile" + (wide ? " wide" : "") + (t.off ? " off" : ""), type: "button", title: t.file ? t.file.path : t.title, onclick: () => openSheet(tile.now) }, box,
    wide ? el("span", { class: "tile-name" }, t.file ? t.file.name : t.title) : null);
  node.setAttribute("aria-label", t.file ? t.file.name : t.title);
  L.cards.set(id, { sig, node, tile });
  return node;
}

function row(id, title, list, tab, genre) {
  const all = () => { L.tab = tab; L.genre = genre || ""; arrange(); };
  const strip = el("div", { class: "strip" }, ...list.slice(0, ROW).map(t => card(t, id)));
  const move = dir => strip.scrollBy({ left: dir * strip.clientWidth * .85, behavior: "smooth" });
  const arrow = (dir, d) => {
    const b = el("button", { class: "arrow " + (dir < 0 ? "left" : "right"), type: "button", tabIndex: -1, onclick: () => move(dir) }, icon(d));
    b.setAttribute("aria-hidden", "true");
    return b;
  };
  const left = arrow(-1, ICONS.prev), right = arrow(1, ICONS.next);
  const edges = () => {
    const at = Math.abs(strip.scrollLeft), first = at < 8, last = at + strip.clientWidth > strip.scrollWidth - 8;
    const rtl = document.documentElement.dir === "rtl";
    left.hidden = rtl ? last : first;
    right.hidden = rtl ? first : last;
  };
  strip.addEventListener("scroll", edges, { passive: true });
  requestAnimationFrame(() => { strip.scrollLeft = row.at.get(id) || 0; edges(); strip.addEventListener("scroll", () => row.at.set(id, strip.scrollLeft), { passive: true }); });
  return el("section", { class: "shelf" },
    el("div", { class: "head" }, el("h2", { class: "section" }, title), tab ? button(T.seeAll, all, "quiet") : null),
    el("div", { class: "strip-box" }, strip, left, right));
}
row.at = new Map(); // place de chaque rangée, gardée quand une affiche arrive

function more() {
  for (const t of L.list.slice(L.shown, L.shown + BATCH)) {
    const wide = t.type === "video" || !!t.file;
    const dir = t.file ? t.file.folder + "/" + t.file.dir : wide ? "wide" : "";
    if (!L.grid || dir !== L.dir) {
      L.dir = dir;
      L.grid = el("div", { class: "grid" + (wide ? " wide" : "") });
      L.root.append(L.grid);
    }
    L.grid.append(card(t, t.file ? "file" : "grid"));
  }
  L.shown = Math.min(L.shown + BATCH, L.list.length);
}

// fill ajoute des cartes tant que le bas de la page est proche.
function fill() {
  const m = $("main");
  while (view === "library" && L.root && L.shown < L.list.length && m.scrollHeight - m.scrollTop - m.clientHeight < 900) more();
}

// ---------------------------------------------------------------- titre mis en avant et fiche

const kindOf = t => t.type === "show" ? "tv" : "movie";
async function detail(t) {
  if (!t.meta) return null;
  try {
    const r = await fetch(`/api/titles/${kindOf(t)}/${t.meta.id}`);
    return r.ok ? await r.json() : null;
  } catch { return null; }
}

function facts(t, d) {
  const m = d || t.meta || {};
  const list = [];
  if (t.year) list.push(String(t.year));
  if (t.type === "show") {
    const seasons = new Set(t.items.map(i => i.guess.season)).size, n = t.items.length;
    list.push(T.seasons(d && d.seasons || seasons));
    list.push(T.episodes(d && d.episodes > n ? d.episodes : n) + (d && d.episodes > n ? ` (${T.here(n)})` : ""));
  } else if (d && d.runtime) list.push(minutes(d.runtime));
  const g = (m.genres || []).slice(0, 3).map(x => T.genres[x]).filter(Boolean).join(", ");
  if (g) list.push(g);
  return el("p", { class: "facts" }, m.rating ? rating(m.rating) : null, el("span", {}, list.join("  ·  ")), d && d.age ? el("span", { class: "age" }, d.age) : null);
}

function heading(t, d, tag) {
  const h = el(tag, { class: "display" }, t.title);
  if (!d || !d.logo) return h;
  // Le logo du film remplace le titre écrit une fois arrivé ; le titre reste pour les lecteurs d'écran.
  const img = picture(art("w500", d.logo), "logo");
  img.loading = "eager";
  img.addEventListener("load", () => h.classList.add("has-logo"));
  h.replaceChildren(el("span", {}, t.title), img);
  return h;
}

function hero(t) {
  const id = "hero" + t.key + S.lang, old = L.cards.get(id);
  if (old) { old.tile.now = t; return old.node; }
  const tile = { now: t };
  const text = el("div", { class: "hero-text" });
  const draw = d => text.replaceChildren(heading(t, d, "h2"), facts(t, d), d && d.overview ? el("p", { class: "plot", dir: "auto" }, d.overview) : "",
    el("div", { class: "actions" }, playButton(t, t.items[0]), button(T.more, () => openSheet(tile.now), "glass")));
  draw(null);
  const bg = picture(art("w1280", t.meta.backdrop), "backdrop");
  bg.loading = "eager";
  const node = el("section", { class: "star" }, bg, text);
  L.cards.set(id, { sig: "", node, tile });
  detail(t).then(d => d && draw(d));
  return node;
}

async function watchFile(t, it) {
  const title = t.type === "show" ? `${t.title} ${T.ep(it.guess.season, it.guess.episode)}` : t.title;
  const r = await send("POST", "/api/watch/" + encodeURIComponent(it.id), undefined, {
    lecteur_a_choisir: () => openWith(t, it, true),
    lecteur_absent: () => ask(T.noPlayer, T.getVlc, getVlc),
  });
  if (r) toast(r.player ? T.openingIn(title, r.player) : T.opening(title));
}

// openWith : choisir un autre lecteur, gardé pour la suite. unsure : le programme par défaut n'est pas un lecteur reconnu.
async function openWith(t, it, unsure) {
  const { players: list } = await players();
  const real = list.some(p => p.name);
  const d = el("dialog", { onclose: () => d.remove() },
    el("h2", { class: "section" }, T.openWith),
    unsure ? el("p", { class: "soft choose-why" }, T.chooseText) : null,
    el("div", { class: "choices" }, ...list.map(p => button(p.name || T.playerSystem, async () => {
      d.close();
      if (await send("POST", "/api/settings", { player: p.id })) watchFile(t, it);
    })), real ? null : button(T.getVlc, getVlc)),
    el("p", { class: "small soft" }, T.openWithText),
    el("div", { class: "head" }, el("span", { class: "grow" }), button(T.cancel, () => d.close(), "quiet")));
  document.body.append(d);
  d.showModal();
}
const getVlc = () => send("POST", "/api/open/vlc");

function playButton(t, it) {
  const b = el("button", { class: "main play", type: "button", disabled: t.off, onclick: () => watchFile(t, it) }, icon(ICONS.play),
    t.type === "show" ? T.playEp(it.guess.season, it.guess.episode) : T.play);
  return b;
}

function openButton(t, it) {
  const b = button(T.openWith, () => openWith(t, it), "glass");
  b.disabled = t.off;
  return b;
}

function closeSheet() {
  if (!L.sheet) return;
  L.sheet.node.remove();
  document.body.classList.remove("sheet-open");
  const from = L.sheet.from;
  L.sheet = null;
  if (from && from.isConnected) from.focus({ preventScroll: true });
}

function openSheet(t) {
  const from = L.sheet ? L.sheet.from : document.activeElement;
  closeSheet();
  const text = el("div", { class: "sheet-text" }), extra = el("div", { class: "sheet-extra" });
  const back = el("button", { class: "round", type: "button", onclick: closeSheet }, icon(ICONS.back));
  back.setAttribute("aria-label", T.back);
  const node = el("div", { class: "sheet" }, el("div", { class: "sheet-top" }, back), text, extra);
  node.setAttribute("role", "dialog");
  node.setAttribute("aria-label", t.title);
  const mine = L.sheet = { node, from, t };
  document.body.append(node);
  document.body.classList.add("sheet-open");
  back.focus();
  const bg = src => { const i = picture(src, "backdrop"); i.loading = "eager"; node.prepend(i); };
  if (!t.meta) bg(thumb(t.items[0]));
  else if (t.meta.backdrop) bg(art("w1280", t.meta.backdrop));

  const draw = d => {
    const it = t.file || t.items[0];
    text.replaceChildren(heading(t, d, "h1"), facts(t, d),
      d && d.tagline ? el("p", { class: "tagline" }, d.tagline) : "",
      d && d.overview ? el("p", { class: "plot full select", dir: "auto" }, d.overview) : "",
      t.off ? el("p", { class: "warn" }, T.errors.disque_absent) : "",
      el("div", { class: "actions" }, playButton(t, it), openButton(t, it),
        S.posters ? button(t.meta ? T.wrong : T.identify, () => fixDialog(t), "glass") : ""));
    const cast = (d && d.cast || []).map(p => el("div", { class: "person" },
      el("span", { class: "face" }, el("span", { class: "initial" }, p.name.slice(0, 1)), p.photo ? picture(art("w185", p.photo)) : ""),
      el("span", { class: "person-name" }, p.name), el("span", { class: "small soft" }, p.job ? T.jobs[p.job] : p.role || "")));
    extra.replaceChildren(t.type === "show" ? seasons(t, d) : "",
      cast.length ? el("section", {}, el("h2", { class: "section" }, T.cast), el("div", { class: "cast" }, ...cast)) : "",
      t.type === "show" ? "" : files(t));
  };
  draw(null);
  detail(t).then(d => {
    if (L.sheet !== mine || !d) return;
    if (!t.meta.backdrop && d.backdrop) bg(art("w1280", d.backdrop));
    draw(d);
  });
}

function files(t) {
  const names = new Map(S.folders.map(f => [f.id, f.name]));
  return el("section", {}, el("h2", { class: "section" }, t.items.length > 1 ? T.versions : T.file),
    ...t.items.map(it => el("div", { class: "row" },
      el("div", {}, el("p", { class: "name", title: it.path }, it.path.slice(it.path.lastIndexOf("/") + 1)),
        el("p", { class: "small soft" }, [size(it.size), [names.get(it.folder), ...it.dir.split("/").filter(Boolean)].join(" › ")].join("  ·  "))),
      el("span", { class: "row-buttons" }, button(T.showFile, () => send("POST", "/api/reveal", { id: it.id }), "quiet"),
        t.items.length > 1 ? button(T.play, () => watchFile(t, it)) : ""))));
}

function seasons(t, d) {
  const list = [...new Set(t.items.map(i => i.guess.season))];
  const box = el("div", { class: "episodes" });
  const tabs = list.map(n => button(n ? T.season(n) : T.specials, () => show(n), "chip"));
  let current = -1;
  function show(n) {
    current = n;
    list.forEach((x, i) => tabs[i].setAttribute("aria-pressed", x === n));
    const draw = eps => box.replaceChildren(...t.items.filter(i => i.guess.season === n).map(it => {
      const e = eps.find(e => e.number === it.guess.episode) || {};
      const frame = el("span", { class: "art" }, el("span", { class: "blank" }, icon(ICONS.series)));
      const own = () => frame.append(picture(thumb(it)));
      if (e.still) frame.append(picture(art("w300", e.still), "", own)); else if (!t.meta || eps.asked) own();
      const b = el("button", { class: "episode" + (it.off ? " off" : ""), type: "button", title: it.path, onclick: () => watchFile(t, it) }, frame,
        el("span", { class: "episode-text" },
          el("span", { class: "episode-head" }, el("span", { class: "name" }, `${it.guess.episode}. ${e.name || T.episode(it.guess.episode)}`), el("span", { class: "small soft" }, e.runtime ? minutes(e.runtime) : size(it.size))),
          e.overview ? el("span", { class: "small soft clip" }, e.overview) : null));
      return b;
    }));
    draw([]);
    const done = eps => { if (current === n && box.isConnected) draw(Object.assign(eps, { asked: true })); };
    if (t.meta) fetch(`/api/titles/tv/${t.meta.id}/${n}`).then(r => r.ok ? r.json() : []).then(done, () => done([]));
  }
  show(t.file ? t.file.guess.season : list.find(n => n > 0) ?? list[0]);
  return el("section", {}, el("h2", { class: "section" }, T.episodesTitle), list.length > 1 ? el("div", { class: "chips" }, ...tabs) : null, box);
}

// fixDialog corrige une vidéo mal reconnue, ou reconnaît une vidéo que TMDB n'a pas trouvée seule.
function fixDialog(t) {
  const series = t.type === "show";
  const results = el("div", { class: "results" });
  const input = el("input", { type: "search", value: t.type === "video" ? t.items[0].guess.title : t.title, placeholder: T.search });
  input.setAttribute("aria-label", T.search);
  const d = el("dialog", { class: "fix", onclose: () => d.remove() },
    el("h2", { class: "section" }, series ? T.fixShow : T.fixMovie), input, results,
    el("div", { class: "head" }, t.meta ? button(series ? T.notShow : T.notMovie, () => choose(0), "quiet") : null, el("span", { class: "grow" }), button(T.cancel, () => d.close(), "quiet")));
  async function choose(id) {
    for (const key of t.keys) if (!await send("POST", "/api/fix", { key, series, id })) return;
    d.close();
    closeSheet();
    toast(T.fixed);
  }
  let turn = 0;
  async function look() {
    const q = input.value.trim(), mine = ++turn;
    if (!q) return results.replaceChildren();
    let list = null;
    try {
      const r = await fetch(`/api/search?series=${series}&q=${encodeURIComponent(q)}`);
      if (r.ok) list = await r.json();
    } catch { /* hors ligne : dit juste après */ }
    if (mine !== turn) return;
    results.replaceChildren(...(list && list.length ? list.map(m => el("button", { class: "tile", type: "button", onclick: () => choose(m.id) },
      el("span", { class: "art" }, el("span", { class: "blank" }, icon(ICONS.movie)), m.poster ? picture(art("w185", m.poster)) : ""),
      el("span", { class: "tile-name" }, m.title), el("span", { class: "small soft" }, m.year || ""))) : [el("p", { class: "soft" }, list ? T.noMatch(q) : T.titlesOffline)]));
  }
  input.addEventListener("input", () => { clearTimeout(look.timer); look.timer = setTimeout(look, 350); });
  document.body.append(d);
  d.showModal();
  input.select();
  look();
}

// ---------------------------------------------------------------- au hasard

// pool : ce que « Au hasard » peut tirer. Comme dans l'appli : parmi ce qui est affiché, donc le genre choisi compte.
function pool() {
  const l = L.tab === "shows" ? L.shows : L.movies.filter(t => !L.genre || (t.meta.genres || []).includes(L.genre));
  return l.filter(t => t.meta && !t.off);
}

// surprise tire un titre pour les indécis : les affiches défilent, ralentissent, et une seule reste.
function surprise() {
  const box = el("div", { class: "draw" }), text = el("div", { class: "draw-text" });
  const frame = el("span", { class: "art" });
  const stop = () => { clearTimeout(surprise.timer); d.remove(); };
  const again = button(T.another, () => roll(), "glass");
  const d = el("dialog", { class: "surprise", onclose: stop }, box);
  const x = el("button", { class: "round close", type: "button", onclick: () => d.close() }, icon("M18.300 5.710 12 12l6.300 6.290-1.410 1.410L10.590 13.410 4.300 19.700 2.890 18.290 9.170 12 2.890 5.710 4.300 4.300l6.290 6.300 6.300-6.300z"));
  x.setAttribute("aria-label", T.cancel);
  box.append(frame, text, x);
  d.addEventListener("click", e => { if (e.target === d) d.close(); });
  document.body.append(d);
  d.showModal();
  const face = t => {
    const img = t.meta.poster ? picture(art("w342", t.meta.poster)) : el("span", { class: "blank" }, icon(ICONS.movie), el("span", {}, t.title));
    img.loading = "eager";
    frame.append(img);
    while (frame.children.length > 2) frame.firstChild.remove();
  };
  function roll() {
    const all = pool();
    if (!all.length) return d.close();
    // Pas deux fois le même tant que tout n'est pas passé.
    let left = all.filter(t => !surprise.seen.has(t.key));
    if (!left.length) { surprise.seen.clear(); left = all; }
    const t = left[Math.floor(Math.random() * left.length)];
    surprise.seen.add(t.key);
    const others = all.filter(o => o !== t && o.meta.poster).sort(() => Math.random() - .5).slice(0, 9);
    const steps = matchMedia("(prefers-reduced-motion: reduce)").matches || others.length < 3 ? [] : others;
    frame.classList.remove("won");
    text.replaceChildren(el("p", { class: "soft" }, T.randomWait));
    let i = 0;
    (function next() {
      if (i < steps.length) {
        face(steps[i]);
        surprise.timer = setTimeout(next, 70 + 14 * i * i / 4 + 10 * i);
        i++;
        return;
      }
      face(t);
      frame.classList.add("won");
      const show = r => {
        const play = playButton(t, t.items[0]);
        play.addEventListener("click", () => d.close());
        text.replaceChildren(el("p", { class: "soft" }, T.randomTitle), el("h2", { class: "display" }, t.title), facts(t, r),
          r && r.overview ? el("p", { class: "plot", dir: "auto" }, r.overview) : "",
          el("div", { class: "actions" }, play, again, button(T.more, () => { d.close(); openSheet(t); }, "glass")));
        return play;
      };
      show(null).focus();
      detail(t).then(r => { if (r && d.isConnected && frame.classList.contains("won") && surprise.now === t) show(r).focus(); });
      surprise.now = t;
    })();
  }
  roll();
}
surprise.seen = new Set();

// ---------------------------------------------------------------- écran

function drawTools() {
  const tabs = [["home", T.all], ["movies", T.movies, L.movies.length], ["shows", T.shows, L.shows.length], ["others", T.others, L.others.length], ["folders", T.byFolder, L.items.size]]
    .filter(([, , n]) => n !== 0);
  if (!tabs.some(([k]) => k === L.tab)) L.tab = "home";
  const genres = [...new Set(L.movies.flatMap(t => t.meta.genres || []))].filter(g => T.genres[g]).sort((a, b) => T.genres[a].localeCompare(T.genres[b], S.lang));
  const listing = !L.query && ["movies", "shows", "others"].includes(L.tab);
  if (L.tab !== "movies") L.genre = "";
  $("random").hidden = L.query !== "" || !["home", "movies", "shows"].includes(L.tab) || pool().length < 2;
  const key = JSON.stringify([S.lang, L.tab, L.genre, L.sort, L.query !== "", tabs, genres]);
  if (key === L.tools && $("sections").children.length) return;
  L.tools = key;
  const pickOne = (label, value, options, change) => picker(label, options, value, v => { change(v); arrange(); }, "chip");
  $("sections").replaceChildren(...tabs.map(([k, text]) => {
    const b = button(text, () => { L.tab = k; L.place = null; L.genre = ""; L.query = $("search").value = ""; arrange(); }, "chip");
    b.setAttribute("aria-pressed", !L.query && L.tab === k);
    return b;
  }));
  $("filters").hidden = !listing;
  $("filters").replaceChildren(
    listing && L.tab === "movies" && genres.length ? pickOne(T.genre, L.genre, [["", T.allGenres], ...genres.map(g => [g, T.genres[g]])], v => { L.genre = v; }) : "",
    listing ? pickOne(T.sort, L.sort, [["added", T.byDate], ["title", T.byName], ...(L.tab === "others" ? [] : [["rating", T.byRating], ["year", T.byYear]])], v => { L.sort = v; }) : "");
}

function library() {
  const search = el("input", { type: "search", id: "search", placeholder: T.search, value: L.query, oninput: () => {
    clearTimeout(L.timer);
    L.timer = setTimeout(() => { L.query = search.value.trim(); arrange(); }, 120);
  } });
  search.setAttribute("aria-label", T.search);
  const random = el("button", { id: "random", class: "chip dice", type: "button", hidden: true, onclick: surprise }, icon(ICONS.dice), T.random);
  L.root = el("div", { class: "library" });
  L.tools = "";
  return el("div", {}, el("div", { class: "tools" }, el("div", { id: "sections", class: "chips" }), el("span", { id: "searching", class: "soft small", role: "status" }), random, search, el("div", { id: "filters", class: "chips", hidden: true })), L.root);
}

function renderLibrary(force) {
  // La liste ne dépend que des dossiers, du catalogue et des affiches : le reste de l'état ne la redessine pas.
  const folders = JSON.stringify([S.lang, S.folders.map(f => [f.id, f.name, f.available, f.scanning && !f.items])]);
  if (force || drawn !== "library" + S.lang) {
    drawn = "library" + S.lang;
    closeSheet();
    $("main").replaceChildren(library());
    arrange();
  } else if (folders !== L.folders) arrange(true);
  L.folders = folders;
  loadLibrary();
}

addEventListener("keydown", e => {
  if (e.key === "Escape" && L.sheet && !document.querySelector("dialog[open]")) closeSheet();
});
