"use strict";
// Les films et les séries : ceux des dossiers de ce PC, des disques réseau, des abonnements, et les films libres. Des affiches
// rangées, une fiche par titre, et partout où l'on en était. Relu seulement à l'écran, et seulement ce qui a changé.

const L = {
  epoch: "", seq: 0, items: new Map(), metas: new Map(), titlesSeq: 0, titlesKey: "", pending: false, offline: false, lang: "",
  // hideSeen : « Masquer les vus », comme le téléphone (Rechercher et dossiers), retenu d'une fois sur l'autre.
  hideSeen: localStorage.getItem("hideSeen") === "1",
  query: "", kind: "", sort: "added", genre: "", source: null, others: false, movies: [], shows: [], videos: [], byItem: new Map(), dirty: true,
  online: "", titles: [], files: [], remoteFolders: [], loading: false, histKey: "", hist: new Map(), histList: [],
  list: [], place: null, shown: 0, root: null, busy: false, folders: "", cards: new Map(), sheet: null,
  web: new Map(), webEps: new Map(), // vidéos vues dans le navigateur (buildWeb), épisodes des séries par sid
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

const stale = () => L.seq < S.catalog || !L.epoch || L.titlesKey !== S.titles || L.online !== S.online || L.histKey !== S.history;

async function loadLibrary() {
  if (L.lang !== S.lang) { // autres titres, autres affiches
    Object.assign(L, { lang: S.lang, epoch: "", titlesSeq: 0, titlesKey: "", dirty: true });
    L.metas.clear();
  }
  if (L.busy) return;
  L.busy = true;
  const get = async path => {
    const r = await fetch(path);
    if (!r.ok) throw new Error(r.status);
    return r.json();
  };
  try {
    while (LISTS.includes(view) && stale()) {
      let changed = false;
      if (L.seq < S.catalog || !L.epoch) {
        const p = await get(`/api/catalog?epoch=${encodeURIComponent(L.epoch)}&since=${L.seq}`);
        changed = p.full || p.items.length || p.removed.length;
        if (p.full) L.items.clear();
        for (const id of p.removed) L.items.delete(id);
        for (const it of p.items) L.items.set(it.id, describe(it, p.guesses[it.id]));
        L.epoch = p.epoch;
        L.seq = p.seq;
      }
      if (L.histKey !== S.history) {
        const key = S.history;
        L.histList = await get("/api/history");
        L.hist = new Map(L.histList.map(h => [h.id, h]));
        L.histKey = key;
        changed = true;
      }
      if (L.online !== S.online) {
        const key = S.online, p = await get("/api/online");
        L.titles = (p.titles || []).map(onlineTitle);
        L.files = (p.files || []).map(f => ({ ...describe(f, f.guess), remote: true }));
        L.remoteFolders = p.folders || [];
        L.loading = p.loading;
        L.online = key;
        changed = true;
      }
      L.titlesKey = S.titles;
      const p = await get(`/api/titles?since=${L.titlesSeq}`);
      const found = Object.entries(p.titles);
      changed = changed || found.length || p.pending !== L.pending || p.offline !== L.offline;
      for (const [k, m] of found) L.metas.set(k, m);
      L.titlesSeq = p.seq;
      L.pending = p.pending;
      L.offline = p.offline;
      if (changed) L.dirty = true;
      if (changed && LISTS.includes(view)) { arrange(true); if (L.sheet) L.sheet.again(); }
    }
  } catch {
    toast(T.error);
  } finally {
    L.busy = false;
  }
}

// onlineTitle : un film ou une série qui n'est pas un fichier de la maison.
function onlineTitle(o) {
  const free = o.free && Object.hasOwn(T.genres, o.cat) ? [o.cat] : [];
  return { ...o, name: o.title, fold: fold(o.title), genres: free, cat: o.free ? "" : o.cat || "", online: true };
}

// ---------------------------------------------------------------- rangement

const allFolders = () => [...S.folders, ...L.remoteFolders];
const abc = () => abc.lang === S.lang ? abc.is : (abc.lang = S.lang, abc.is = new Intl.Collator(S.lang, { numeric: true, sensitivity: "base" }));

// build regroupe les fichiers : un film et ses versions, une série et ses épisodes, le reste en « Autres vidéos ». Puis y
// ajoute ce qui vient d'ailleurs ; un film qu'on a déjà devient une version de plus.
function build() {
  if (!L.dirty) return;
  L.dirty = false;
  const on = new Map(allFolders().map(f => [f.id, f]));
  const groups = new Map();
  L.waiting = 0;
  for (const it of [...L.items.values(), ...L.files]) {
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
      t = { key, type, meta: known, items: [], keys: new Set(), date: 0, search: "", source: "mine", cats: [], genres: known && known.genres || [], rating: known && known.rating || 0 };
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
  L.movies = []; L.shows = []; L.videos = []; L.byItem = new Map();
  const same = new Map(); // « titre|année » d'un film, pour réunir ses versions
  for (const t of groups.values()) {
    const name = fold(t.title);
    t.search += " " + name;
    t.off = t.items.every(i => i.off);
    if (t.type === "show") t.items.sort((a, b) => a.guess.season - b.guess.season || a.guess.episode - b.guess.episode || abc().compare(a.name, b.name));
    else t.items.sort((a, b) => a.off - b.off || b.size - a.size); // la meilleure version d'abord
    if (!allowed(t)) continue; // profil enfant : seulement ce qui est de son âge (profiles.js)
    (t.type === "movie" ? L.movies : t.type === "show" ? L.shows : L.videos).push(t);
    if (t.type === "movie") same.set(name + "|" + t.year, t);
    for (const it of t.items) L.byItem.set(it.id, t);
  }
  for (const o of kidNow() ? [] : L.titles) { // profil enfant : ni abonnements, ni films libres
    const known = o.guess && L.metas.get(o.guess.key), m = known && known.id && !known.series ? known : null;
    const name = m ? fold(m.title) : o.fold, year = m ? m.year : o.year || 0;
    const twin = o.type === "movie" && same.get(name + "|" + year);
    if (twin) {
      twin.items.push(o);
      if (o.cat && !twin.cats.includes(o.cat)) twin.cats.push(o.cat);
      if (o.cat) twin.sub = true;
      L.byItem.set(o.id, twin);
      continue;
    }
    const t = { key: o.id, type: o.type, meta: m, online: o, items: o.type === "show" ? o.parts || [] : [o], keys: new Set(), date: o.added || 0, search: name + " " + o.fold,
      source: o.free ? "free" : "sub", sub: !o.free, cats: o.cat ? [o.cat] : [], genres: m && m.genres && m.genres.length ? m.genres : o.genres, rating: o.rating || m && m.rating || 0,
      title: m ? m.title : o.title, year, off: false };
    (t.type === "show" ? L.shows : L.movies).push(t);
    if (t.type === "movie") same.set(name + "|" + year, t);
    L.byItem.set(o.id, t);
  }
  buildWeb();
  for (const list of [L.movies, L.shows, L.videos]) for (const t of list) progress(t);
}

// buildWeb : les vidéos vues dans le navigateur, une carte par page, une série par site et nom (comme le téléphone).
// Ses épisodes : ceux déjà lancés, le suivant une fois l'un fini, et ceux que ses pages montrent (fiche ouverte).
function buildWeb() {
  L.web = new Map();
  if (kidNow()) return; // profil enfant : sans navigateur, comme le téléphone
  const add = (t, it) => { if (!t.items.some(x => x.id === it.id)) { t.items.push(it); L.byItem.set(it.id, t); } };
  for (const h of L.histList) {
    if (!h.web) continue;
    const key = h.sid ? "w:" + h.sid : h.id;
    let t = L.web.get(key);
    if (!t) L.web.set(key, t = { key, type: h.sid ? "show" : "video", web: true, sid: h.sid || "", title: h.series || h.title || hostOf(h.page), items: [], keys: new Set(),
      date: h.at, search: "", source: "web", cats: [], genres: [], rating: 0, off: false, meta: null, poster: h.poster ? `/api/online/${h.id}/poster` : "" });
    if (!t.poster && h.poster) t.poster = `/api/online/${h.id}/poster`;
    add(t, { id: h.id, web: h.page, name: h.title || "", guess: { season: h.season || 0, episode: h.ep || 0 } });
    if (h.next) add(t, { id: h.next.id, web: h.next.url, name: h.next.title || "", guess: { season: h.next.season || 0, episode: h.next.ep } });
  }
  for (const t of L.web.values()) {
    for (const e of t.sid && L.webEps.get(t.sid) || []) add(t, { id: e.id, web: e.url, name: e.title || "", guess: { season: e.season || 0, episode: e.ep } });
    if (t.type === "show") t.items.sort((a, b) => a.guess.season - b.guess.season || a.guess.episode - b.guess.episode);
    progress(t);
  }
}

// webDetail : la fiche d'une série vue dans le navigateur ; ses épisodes sont demandés à son ouverture.
async function webDetail(t) {
  if (!t.sid) return {};
  try {
    const r = await fetch("/api/browser/episodes?sid=" + encodeURIComponent(t.sid));
    if (r.ok) {
      L.webEps.set(t.sid, await r.json());
      L.dirty = true;
      build();
      const now = L.web.get(t.key);
      if (now) Object.assign(t, now); // la fiche ouverte montre la liste
    }
  } catch {}
  return {};
}

// progress : où l'on en est d'un titre. next : ce que « Lire » lance ; pour une série, le premier épisode pas encore vu.
function progress(t) {
  t.seen = t.items.length > 0 && t.items.every(i => (L.hist.get(i.id) || {}).done) || t.type !== "show" && t.items.some(i => (L.hist.get(i.id) || {}).done);
  t.last = null;
  for (const it of t.items) {
    const h = L.hist.get(it.id);
    if (h && (!t.last || h.at > t.last.h.at)) t.last = { it, h };
  }
  if (t.type === "show" && !t.items.length && t.online) for (const h of L.histList) if (h.id.startsWith(t.key + ".")) { t.last = { it: { id: h.id, online: true, name: h.title }, h }; break; }
  t.next = t.items[0] || null;
  if (!t.last) return;
  if (t.last.h.resume || t.type !== "show") t.next = t.last.h.done && t.type !== "show" ? t.items[0] : t.last.it;
  else {
    const i = t.items.indexOf(t.last.it);
    t.next = t.last.h.done ? t.items.slice(i + 1).find(x => !(L.hist.get(x.id) || {}).done) || t.items[0] || null : t.last.it;
  }
}
const resumeOf = it => (it && L.hist.get(it.id) || {}).resume || 0;
const part = it => { const h = it && L.hist.get(it.id); return h && h.resume && h.dur ? h.pos / h.dur : 0; };

const SORTS = {
  added: (a, b) => b.date - a.date,
  title: (a, b) => abc().compare(a.title, b.title),
  rating: (a, b) => b.rating - a.rating || b.date - a.date,
  year: (a, b) => (b.year || 0) - (a.year || 0) || b.date - a.date,
};

// ofKind : les titres de la pastille choisie, comme le téléphone : Tous (films et séries), Films ou Séries.
const ofKind = () => L.kind === "shows" ? L.shows : L.kind === "movies" ? L.movies : [...L.movies, ...L.shows];

// Provenance : montrée seulement s'il y a un choix à faire.
function sources() {
  const all = ofKind().filter(shown), own = all.some(t => t.source === "mine"), sub = all.some(t => t.sub), free = all.some(t => t.source === "free");
  const list = [own && ["mine", T.mine], sub && ["sub", T.subscription], free && ["free", T.free]].filter(Boolean);
  if (list.length > 1) list.push(["", T.allSources]);
  let now = list.some(o => o[0] === L.source) ? L.source : own && sub ? "" : own ? "mine" : sub ? "sub" : "";
  if (list.length === 1) now = "";
  return { list, now };
}
const from = (t, s) => !s || (s === "sub" ? t.sub : t.source === s);

// arrange range tout, puis redessine. keep : garder la place dans la page (un film ou une affiche vient d'arriver).
function arrange(keep) {
  if (!L.root) return;
  build();
  const top = $("main").scrollTop, had = keep ? L.shown : 0;
  L.shown = 0;
  L.grid = null;
  L.dir = null;
  if ($("searching")) $("searching").textContent = L.waiting ? T.searching : L.offline && S.posters ? T.titlesOffline : "";
  const words = fold(L.query).split(/\s+/).filter(Boolean);
  const nodes = [];
  L.list = [];
  if (words.length && view === "folders") {
    // Dossiers : les fichiers de ce PC et des dossiers réseau dont le nom, le titre ou le dossier contient les mots.
    const c = abc();
    L.list = [...L.movies, ...L.shows, ...L.videos].filter(t => t.source === "mine").flatMap(t => t.items.filter(it => it.path
      && !(L.hideSeen && (L.hist.get(it.id) || {}).done) && words.every(w => (fold(it.name + " " + (it.dir || "")) + t.search).includes(w)))
      .map(it => ({ ...t, file: it }))).sort((a, b) => c.compare(a.file.name, b.file.name));
    if (!L.list.length) nodes.push(el("p", { class: "soft empty" }, T.noMatch(L.query)));
  } else if (words.length) {
    L.list = [...L.movies, ...L.shows, ...L.videos].filter(t => shown(t) && words.every(w => t.search.includes(w))).sort((a, b) => (a.source === "free") - (b.source === "free") || SORTS.title(a, b));
    if (!L.list.length) nodes.push(el("p", { class: "soft empty" }, T.noMatch(L.query)));
  } else if (view === "home") nodes.push(...homeRows());
  else if (view === "folders") {
    if (L.others) L.list = [...L.videos].filter(unseen).sort(SORTS[L.sort] || SORTS.added);
    else nodes.push(...browse([...L.movies, ...L.shows, ...L.videos].filter(t => t.source === "mine")));
    if (!L.list.length && !nodes.length) nodes.push(el("p", { class: "soft empty" }, T.empty));
  } else {
    const src = sources().now, [kind, name] = [L.genre.slice(0, 2), L.genre.slice(2)];
    L.list = ofKind().filter(t => shown(t) && unseen(t) && from(t, src) && (!kind || (kind === "g:" ? t.genres : t.cats).includes(name))).sort(SORTS[L.sort] || SORTS.added);
  }
  if ($("filters")) drawTools();
  L.root.replaceChildren(...nodes);
  if (L.list.length) do more(); while (L.shown < Math.min(had, L.list.length));
  $("main").scrollTop = keep ? top : 0;
  fill();
}

// shown : les films libres ne se montrent que si on les a demandés (réglages).
const shown = t => t.source !== "free" || S.free;

// homeRows : l'accueil de la télé. Le film mis en avant d'abord, puis ce qu'on regarde (Reprendre, chaînes), puis les films.
function homeRows() {
  const rows = [], add = (id, title, list, set) => list.length && rows.push(row(id, title, list, set));
  const movies = L.movies.filter(shown), series = L.shows.filter(shown), mine = movies.filter(t => t.source === "mine");
  const known = [...movies, ...series].filter(t => t.meta);
  add("recent", T.recent, [...known].filter(t => t.source === "mine").sort(SORTS.added).slice(0, 30));
  add("movies", T.movies, [...movies].sort((a, b) => (a.source !== "mine") - (b.source !== "mine") || SORTS.rating(a, b)).slice(0, 60), { kind: "movies" });
  add("shows", T.shows, [...series].sort((a, b) => (a.source !== "mine") - (b.source !== "mine") || SORTS.rating(a, b)).slice(0, 60), { kind: "shows" });
  const count = new Map();
  for (const t of mine) for (const g of t.genres) count.set(g, (count.get(g) || 0) + 1);
  for (const [g] of [...count].filter(([g, n]) => n >= 6 && T.genres[g]).sort((a, b) => b[1] - a[1]).slice(0, 3))
    add("g-" + g, T.genres[g], mine.filter(t => t.genres.includes(g)).sort(SORTS.added), { kind: "movies", genre: "g:" + g });
  if (S.free) add("free", T.free, L.movies.filter(t => t.source === "free").sort(SORTS.added), { kind: "movies", source: "free" });
  add("others", T.others, L.videos.filter(t => !t.waiting).sort(SORTS.added), { view: "folders", others: true });
  // Le film mis en avant change chaque jour, parmi ceux qui ont une belle image.
  const day = Math.floor(Date.now() / 86400000);
  const stars = known.filter(t => t.meta.backdrop && !t.off).sort((a, b) => (a.source !== "mine") - (b.source !== "mine") || (a.key < b.key ? -1 : 1));
  const pick = stars.filter(t => t.source === "mine").length ? stars.filter(t => t.source === "mine") : stars;
  // Rien encore (ni film, ni reprise, ni chaîne, ni favori) : l'accueil du nouveau venu (home.js), comme le téléphone.
  if (!rows.length && !L.histList.length && !C.all.length && !hasFavorites()) return [newcomer()];
  // Comme le téléphone : Reprendre, Mes favoris (les chaînes favorites y sont), Chaînes, les films, Caster autre chose, À découvrir.
  return [pick.length ? hero(pick[day % pick.length]) : "", going(), favoritesRow(), seenChannels(), ...rows, castMoreRow(), startRow()];
}

// going : ce qui est commencé, et l'épisode suivant des séries en cours. Un clic reprend.
function going() {
  const seen = new Set(), cards = [];
  for (const h of L.histList) {
    if (cards.length >= 30) break;
    const t = L.byItem.get(h.id) || h.id.includes(".") && L.byItem.get(h.id.split(".")[0]);
    if (t && t.web && t.items.length && !h.done && h.started && !seen.has(t.key)) { // lancée depuis le navigateur, position inconnue ou pas
      seen.add(t.key);
      cards.push(goingCard(t, t.items.find(i => i.id === h.id)));
      continue;
    }
    if (!t) {
      if (h.orphan && h.resume) cards.push(goingCard({ key: h.id, type: "video", title: h.title, items: [], meta: null, online: h }, { id: h.id }));
      continue;
    }
    if (seen.has(t.key)) continue;
    seen.add(t.key);
    if (t.off) continue;
    if (h.resume) cards.push(goingCard(t, t.items.find(i => i.id === h.id) || { id: h.id, name: h.title }));
    else if (h.done && t.type === "show" && t.next && !(L.hist.get(t.next.id) || {}).done) cards.push(goingCard(t, t.next));
  }
  return cards.length ? shelf("going", T.continue, cards, null, "wide") : "";
}

function goingCard(t, it) {
  const box = el("span", { class: "art" }, el("span", { class: "blank" }, icon(t.type === "show" ? ICONS.series : ICONS.movie)));
  const still = () => it.path && !it.remote ? box.append(picture(thumb(it))) : 0;
  if (t.meta && t.meta.backdrop) box.append(picture(art("w300", t.meta.backdrop), "", still));
  else if (it.path && !it.remote) still();
  else if (t.meta && t.meta.poster) box.append(picture(art("w342", t.meta.poster)));
  else if (t.online && t.online.poster) box.append(picture(`/api/online/${t.online.id}/poster`));
  else if (t.poster) box.append(picture(t.poster));
  box.append(el("span", { class: "over" }, icon(ICONS.play)), bar(part(it)));
  const sub = t.type === "show" && it.guess ? t.web && !it.guess.season ? T.episode(it.guess.episode) : T.ep(it.guess.season, it.guess.episode) : T.continue;
  const node = el("button", { class: "tile wide", type: "button", title: t.title, onclick: () => watchFile(t, it) }, box,
    el("span", { class: "tile-name one" }, t.title), sub ? el("span", { class: "small soft" }, sub) : null);
  node.setAttribute("aria-label", `${T.continue} : ${t.title} ${sub}`);
  return withContext(node, () => resumeActions(t, it));
}

// resumeActions : le clic droit d'une carte de « Reprendre » (le téléphone : « Retirer de Reprendre », « Série terminée »).
function resumeActions(t, it) {
  const show = t.type === "show", known = t.items.length > 0 || t.meta || (t.online && t.online.id);
  const ids = show && t.items.length ? t.items.map(i => i.id) : [it.id];
  return [...videoActions(t, it), "-",
    [T.markSeen, () => markSeen([it.id], true)],
    show ? [T.menu.seriesDone, () => markSeen(ids, true)] : [T.menu.resumeRemove, () => t.web ? send("POST", "/api/seen", { ids: [it.id], forget: true }) : markSeen([it.id], false)],
    "-", known && !(t.online && t.online.orphan) && t.key !== it.id ? [T.more, () => openSheet(t)] : null,
    revealAction(it)];
}

// videoActions : lire (sur la télé ou sur ce PC), et depuis le début si elle est commencée.
function videoActions(t, it) {
  if (!it || t.off || it.off) return [];
  return [...playActions(here => watchFile(t, it, false, here)), resumeOf(it) && !t.web ? [T.restart, () => watchFile(t, it, true)] : null];
}
const revealAction = it => it && it.path && !it.remote ? [T.showFile, () => send("POST", "/api/reveal", { id: it.id })] : null;

// titleActions : le clic droit d'une carte de film, de série ou de vidéo.
function titleActions(t) {
  const it = t.file || t.next, ids = t.file ? [t.file.id] : t.items.map(i => i.id);
  const done = t.file ? (L.hist.get(t.file.id) || {}).done : t.seen;
  const one = t.file || (t.items.length === 1 ? t.items[0] : null);
  return [...videoActions(t, it), "-",
    ids.length ? [done ? T.menu.markUnseen : T.markSeen, () => markSeen(ids, !done)] : null,
    [T.more, () => openSheet(t)],
    S.posters && t.source === "mine" ? [t.meta ? T.wrong : T.identify, () => fixDialog(t)] : null,
    revealAction(one)];
}

// episodeActions : le clic droit d'un épisode, dans la fiche d'une série.
function episodeActions(t, it) {
  const done = (L.hist.get(it.id) || {}).done;
  return [...videoActions(t, it), "-", [done ? T.menu.markUnseen : T.markSeen, () => markSeen([it.id], !done)], revealAction(it)];
}
const bar = p => p ? el("progress", { max: 1, value: Math.max(.03, p) }) : "";

// ---------------------------------------------------------------- dossiers

const DISK = "M4 3h16a2 2 0 0 1 2 2v5a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2zm0 11h16a2 2 0 0 1 2 2v3a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2v-3a2 2 0 0 1 2-2zM6 6.500v2h2v-2zm0 10v2h2v-2z";
// browse montre un dossier comme il est sur le disque : le chemin, ses sous-dossiers, puis ses vidéos.
function browse(all) {
  const c = abc();
  const files = all.flatMap(t => t.items.filter(it => it.path && !(L.hideSeen && (L.hist.get(it.id) || {}).done)).map(it => ({ ...t, file: it }))).sort((a, b) => c.compare(a.file.name, b.file.name));
  const inside = (f, p) => f.file.folder === p.folder && (!p.dir || f.file.dir === p.dir || f.file.dir.startsWith(p.dir + "/"));
  // Le dossier ouvert a pu disparaître : on remonte jusqu'à un dossier qui existe.
  while (L.place && !files.some(f => inside(f, L.place))) L.place = L.place.dir ? { ...L.place, dir: L.place.dir.split("/").slice(0, -1).join("/") } : null;
  const tops = allFolders(), only = tops.length === 1;
  const at = L.place || (only ? { folder: tops[0].id, dir: "" } : null);
  const open = p => { L.place = p; arrange(); };
  const subs = new Map();
  L.list = [];
  if (!at) for (const f of tops) subs.set(f.id, { name: f.name, remote: f.remote, place: { folder: f.id, dir: "" }, files: files.filter(x => x.file.folder === f.id) });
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
    steps.push([tops.find(f => f.id === at.folder).name, { folder: at.folder, dir: "" }]);
    const parts = at.dir.split("/").filter(Boolean);
    parts.forEach((p, i) => steps.push([p, { folder: at.folder, dir: parts.slice(0, i + 1).join("/") }]));
  }
  const path = el("nav", { class: "path" }, ...steps.flatMap(([name, p], i) => {
    const last = i === steps.length - 1;
    return [i ? icon(ICONS.next) : "", last ? el("span", { class: "name" }, name) : button(name, () => open(p), "quiet")];
  }));
  // À côté du nom d'un dossier partagé de ce PC : l'ouvrir, et ses règles de rangement (rules.js : elles ne valent que pour
  // lui). « Ajouter un dossier », qui ne dépend d'aucun dossier, est dans l'en-tête, à côté du titre « Dossiers » (library) ;
  // à la racine, ce titre suffit : pas de « Dossiers » répété dans la page.
  const mine = at && !tops.find(f => f.id === at.folder).remote;
  const out = [at ? titled(path, mine ? button(T.openFolder, () => send("POST", "/api/reveal", at), "quiet") : "",
    mine && !at.dir && typeof rulesButton === "function" ? rulesButton(at.folder) : "") : ""];
  if (subs.size) out.push(el("div", { class: "grid wide" }, ...[...subs.values()].filter(s => s.files.length).sort((a, b) => at ? c.compare(a.name, b.name) : 0).map(s => {
    const covers = [...new Map(s.files.filter(f => f.meta && f.meta.poster).map(f => [f.meta.poster, f])).values()].slice(0, 3);
    const tile = el("button", { class: "tile wide folder" + (s.files.every(f => f.file.off) ? " off" : ""), type: "button", title: s.name, onclick: () => open(s.place) },
      el("span", { class: "art" }, covers.length ? el("span", { class: "covers" }, ...covers.map(f => el("span", {}, picture(art("w185", f.meta.poster))))) : el("span", { class: "blank" }, icon(ICONS.folder))),
      el("span", { class: "folder-name" }, icon(s.remote ? DISK : ICONS.folder), el("span", {}, s.name)), el("span", { class: "small soft" }, T.videos(s.files.length)));
    return withContext(tile, () => folderActions(s, open));
  })));
  return out;
}

// folderActions : le clic droit d'un dossier. Ouvrir, l'ouvrir dans le gestionnaire de fichiers (dossiers de ce PC), tout
// marquer vu ou non vu, et pour un dossier partagé, ne plus le partager.
function folderActions(s, open) {
  const local = !s.remote && !allFolders().find(f => f.id === s.place.folder && f.remote);
  const ids = s.files.map(f => f.file.id), done = ids.length && ids.every(id => (L.hist.get(id) || {}).done);
  const shared = !s.place.dir && S.folders.find(f => f.id === s.place.folder);
  return [[T.home.open, () => open(s.place)], local ? [T.openFolder, () => send("POST", "/api/reveal", s.place)] : null,
    local && shared && typeof openRules === "function" ? [T.rules.button, () => openRules(shared.id)] : null, "-",
    ids.length ? [done ? T.menu.allUnseen : T.menu.allSeen, () => markSeen(ids, !done)] : null,
    shared ? "-" : null,
    shared ? [T.stopSharing, () => ask(T.confirmFolder(shared.name), T.stopSharing, () => send("DELETE", "/api/folders/" + encodeURIComponent(shared.id)))] : null];
}

// ageText : ce que veut dire la classification d'âge, au survol (« TP » : tous publics).
function ageText(a) {
  if (/^(TP|U|G|0|ALL|AL)$/i.test(a)) return T.ageAll;
  const n = /^\D{0,3}(\d{1,2})\+?$/.exec(a);
  return n ? T.ageMin(n[1]) : T.ageRating(a);
}

// ---------------------------------------------------------------- cartes

function card(t, place) {
  const wide = t.type === "video" || !!t.file;
  const one = t.file || (t.last ? t.last.it : t.items[0]), done = t.file ? (L.hist.get(t.file.id) || {}).done : t.seen, at = part(one);
  const sig = [t.title, t.off, t.meta && t.meta.poster + t.meta.backdrop, t.items[0] && t.items[0].modified, done, at.toFixed(2), S.lang].join("|");
  const id = place + "|" + t.key + (t.file ? t.file.id : "");
  const old = L.cards.get(id);
  if (old && old.sig === sig) { old.tile.now = t; return old.node; }
  const tile = { now: t };
  const poster = !wide && t.meta && t.meta.poster;
  const box = el("span", { class: "art" }, el("span", { class: "blank" }, icon(t.type === "show" ? ICONS.series : ICONS.movie), wide ? "" : el("span", {}, t.title)));
  const file = t.file || t.items[0], still = () => file && file.path && !file.remote && box.append(picture(thumb(file)));
  if (poster) box.append(picture(art("w342", poster)));
  else if (t.file && t.type === "movie" && t.meta.backdrop) box.append(picture(art("w300", t.meta.backdrop), "", still));
  else if (t.online && t.online.poster) box.append(picture(`/api/online/${t.online.id}/poster`));
  else if (wide || !L.pending) still();
  if (done) box.append(el("span", { class: "seen", title: T.seen1 }, icon(TICK)));
  else if (at) box.append(bar(at));
  const node = el("button", { class: "tile" + (wide ? " wide" : "") + (t.off ? " off" : ""), type: "button", title: t.file ? t.file.path : t.title, onclick: () => openSheet(tile.now) }, box,
    wide ? el("span", { class: "tile-name" }, t.file ? t.file.name : t.title) : null);
  node.setAttribute("aria-label", t.file ? t.file.name : t.title);
  withContext(node, () => titleActions(tile.now));
  L.cards.set(id, { sig, node, tile });
  return node;
}

// row : une rangée de titres ; « Tout voir » ouvre la recherche (ou les dossiers) déjà réglée sur ces titres.
function row(id, title, list, set) {
  const all = set && (() => { go(set.view || "search"); Object.assign(L, { others: false, kind: "", source: null, genre: "" }, set); arrange(); });
  return shelf(id, title, list.slice(0, ROW).map(t => card(t, id)), list.length > ROW || set && set.view ? all : set && all);
}

// titled : un titre de section et ses boutons, collés juste à côté de lui (jamais au bout de la ligne). Partout le même.
function titled(title, ...actions) {
  return el("div", { class: "titled" }, typeof title === "string" ? el("h2", { class: "section" }, title) : title, ...actions.filter(Boolean));
}

// shelf : une rangée qui défile de côté, avec « Tout voir » s'il y a plus à montrer.
function shelf(id, title, cards, all, cls = "") {
  const strip = el("div", { class: "strip " + cls }, ...cards);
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
    titled(title, all ? button(T.seeAll, all, "quiet") : null),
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
  while (LISTS.includes(view) && L.root && L.shown < L.list.length && m.scrollHeight - m.scrollTop - m.clientHeight < 900) more();
}

// ---------------------------------------------------------------- titre mis en avant et fiche

const kindOf = t => t.type === "show" ? "tv" : "movie";
async function detail(t) {
  if (t.web) return webDetail(t);
  if (!t.meta && !t.online) return null;
  try {
    const r = await fetch(t.online && (!t.meta || t.type === "show") ? `/api/online/${t.online.id}` : `/api/titles/${kindOf(t)}/${t.meta.id}`);
    if (!r.ok) return null;
    const d = await r.json();
    if (d.parts) { // les épisodes d'une série d'abonnement ne sont demandés qu'à l'ouverture de sa fiche
      t.items = t.online.parts = d.parts.map(p => ({ id: p.id, online: true, name: p.title || "", guess: { season: p.season, episode: p.number }, about: p.overview, runtime: p.runtime }));
      progress(t);
    }
    return d;
  } catch { return null; }
}

function facts(t, d) {
  const m = d || t.meta || {};
  const list = [];
  if (t.year) list.push(String(t.year));
  if (t.type === "show") {
    const seasons = new Set(t.items.map(i => i.guess.season)).size, n = t.items.length;
    if (n || d && d.seasons) list.push(T.seasons(d && d.seasons || seasons));
    if (n) list.push(T.episodes(d && d.episodes > n ? d.episodes : n) + (d && d.episodes > n ? ` (${T.here(n)})` : ""));
  } else if (d && d.runtime) list.push(minutes(d.runtime));
  const g = (m.genres && m.genres.length ? m.genres : t.genres).slice(0, 3).map(x => T.genres[x]).filter(Boolean).join(", ");
  if (g || t.cats.length) list.push(g || t.cats[0]);
  const stars = m.rating || t.rating;
  return el("p", { class: "facts" }, stars ? rating(stars) : null, el("span", {}, list.join("  ·  ")), d && d.age ? el("span", { class: "age", title: ageText(d.age) }, d.age) : null);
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
  if (old) { old.tile.now = t; old.tile.draw(); return old.node; }
  const tile = { now: t, d: null, draw: () => draw(tile.d) };
  const text = el("div", { class: "hero-text" });
  const draw = d => text.replaceChildren(heading(t, d, "h2"), facts(t, d), d && d.overview ? el("p", { class: "plot", dir: "auto" }, d.overview) : "",
    el("div", { class: "actions" }, playButton(tile.now, tile.now.next), button(T.more, () => openSheet(tile.now), "glass")));
  draw(null);
  const bg = picture(art("w1280", t.meta.backdrop), "backdrop");
  bg.loading = "eager";
  const node = el("section", { class: "star" }, bg, text);
  L.cards.set(id, { sig: "", node, tile });
  detail(t).then(d => { if (d) { tile.d = d; draw(d); } });
  return node;
}

// watchFile lit une vidéo (restart : depuis le début ; here : sur ce PC même si une télé est choisie).
async function watchFile(t, it, restart, here) {
  if (t.web) return webResume(it.web, here); // vidéo d'un site : sa page se rouvre et la vidéo repart (browser.js)
  const title = t.type === "show" && it.guess ? `${t.title} ${T.ep(it.guess.season, it.guess.episode)}` : t.title;
  toast(T.opening(title));
  const q = [restart && "restart", here && "here"].filter(Boolean).join("&");
  const r = await send("POST", "/api/watch/" + encodeURIComponent(it.id) + (q ? "?" + q : ""), undefined, {
    lecteur_a_choisir: () => openWith(t, it, true),
    lecteur_absent: () => ask(T.noPlayer, T.getVlc, getVlc),
  });
  opened(r, title);
}
function opened(r, title) {
  if (r) toast(r.tv ? T.sentTo(title, r.tv) : r.player ? T.openingIn(title, r.player) : T.opening(title));
}

// openWith : choisir un autre lecteur, gardé pour la suite. unsure : le programme par défaut n'est pas un lecteur reconnu.
// again : ce qu'on relance une fois le lecteur choisi (par défaut, la vidéo t/it de la collection).
async function openWith(t, it, unsure, again) {
  const { players: list } = await players();
  const real = list.some(p => p.name);
  const d = el("dialog", { onclose: () => d.remove() },
    el("h2", { class: "section" }, T.openWith),
    unsure ? el("p", { class: "soft choose-why" }, T.chooseText) : null,
    el("div", { class: "choices" }, ...list.map(p => button(p.name || T.playerSystem, async () => {
      d.close();
      if (await send("POST", "/api/settings", { player: p.id })) again ? again() : watchFile(t, it);
    })), real ? null : button(T.getVlc, getVlc)),
    el("p", { class: "small soft" }, T.openWithText),
    el("div", { class: "head" }, el("span", { class: "grow" }), button(T.cancel, () => d.close(), "quiet")));
  document.body.append(d);
  d.showModal();
}
const getVlc = () => send("POST", "/api/open/vlc");

function playButton(t, it) {
  const h = it && L.hist.get(it.id), at = resumeOf(it) || t.web && h && h.started && !h.done;
  const g = t.type === "show" && it && it.guess && (!t.web || it.guess.season) && it.guess;
  // « Reprendre » tout court, sans minute ni épisode (consigne de Guillaume) ; sinon « Lire S1 E3 », « Lire ».
  return el("button", { class: "main play", type: "button", disabled: t.off || !it, onclick: () => watchFile(t, it) }, icon(S.tv ? CAST : ICONS.play),
    at ? T.resume : g ? T.playEp(g.season, g.episode) : T.play);
}
const restartButton = (t, it) => resumeOf(it) && !t.off && !t.web ? button(T.restart, () => watchFile(t, it, true), "glass") : "";

// seenButton marque un titre vu, ou à revoir.
function seenButton(t) {
  if (!t.items.length) return "";
  const b = el("button", { class: "glass mark" + (t.seen ? " on" : ""), type: "button", onclick: () => send("POST", "/api/seen", { ids: t.items.map(i => i.id), done: !t.seen }) }, icon(TICK), t.seen ? T.seen1 : T.markSeen);
  b.setAttribute("aria-pressed", t.seen);
  return b;
}

function openButton(t, it) {
  if (S.tv || !it) return "";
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
  if (!t.meta && t.items[0] && t.items[0].path && !t.items[0].remote) bg(thumb(t.items[0]));
  else if (t.meta && t.meta.backdrop) bg(art("w1280", t.meta.backdrop));
  else if (t.poster) bg(t.poster);

  let got = null;
  const draw = d => {
    t = mine.t;
    const it = t.file || t.next;
    text.replaceChildren(heading(t, d, "h1"), facts(t, d),
      d && d.tagline ? el("p", { class: "tagline" }, d.tagline) : "",
      d && d.overview ? el("p", { class: "plot full select", dir: "auto" }, d.overview) : "",
      t.off ? el("p", { class: "warn" }, T.errors.disque_absent) : "",
      el("div", { class: "actions" }, playButton(t, it), restartButton(t, it), seenButton(t), openButton(t, it),
        S.posters && t.source === "mine" ? button(t.meta ? T.wrong : T.identify, () => fixDialog(t), "glass") : ""));
    const cast = (d && d.cast || []).map(p => el("div", { class: "person" },
      el("span", { class: "face" }, el("span", { class: "initial" }, p.name.slice(0, 1)), p.photo ? picture(art("w185", p.photo)) : ""),
      el("span", { class: "person-name" }, p.name), el("span", { class: "small soft" }, p.job ? T.jobs[p.job] : p.role || "")));
    extra.replaceChildren(t.type === "show" ? seasons(t, d) : "",
      cast.length ? el("section", {}, el("h2", { class: "section" }, T.cast), el("div", { class: "cast" }, ...cast)) : "",
      t.type === "show" ? "" : files(t));
  };
  draw(null);
  // Vu, repris ailleurs : la fiche ouverte suit.
  mine.again = () => {
    const now = [...L.movies, ...L.shows, ...L.videos, ...L.web.values()].find(x => x.key === t.key);
    if (!now) return;
    mine.t = t.file ? { ...now, file: t.file } : now;
    const top = node.scrollTop;
    draw(got);
    node.scrollTop = top;
  };
  detail(t).then(d => {
    if (L.sheet !== mine || !d) return;
    got = d;
    if (!(t.meta && t.meta.backdrop) && d.backdrop) bg(art("w1280", d.backdrop));
    draw(d);
  });
}

function files(t) {
  const names = new Map(allFolders().map(f => [f.id, f.name]));
  if (t.online && t.items.length < 2) return "";
  return el("section", {}, el("h2", { class: "section" }, t.items.length > 1 ? T.versions : T.file),
    ...t.items.map(it => el("div", { class: "row" },
      it.path ? el("div", {}, el("p", { class: "name", title: it.path }, it.path.slice(it.path.lastIndexOf("/") + 1)),
        el("p", { class: "small soft" }, [it.size && size(it.size), [names.get(it.folder), ...it.dir.split("/").filter(Boolean)].join(" › ")].filter(Boolean).join("  ·  ")))
        : el("div", {}, el("p", { class: "name", dir: "auto" }, it.title), el("p", { class: "small soft" }, it.free ? T.free : [T.subscription, it.cat].filter(Boolean).join("  ·  "))),
      el("span", { class: "row-buttons" }, it.path && !it.remote ? button(T.showFile, () => send("POST", "/api/reveal", { id: it.id }), "quiet") : "",
        t.items.length > 1 ? button(T.play, () => watchFile(t, it)) : ""))));
}

function seasons(t, d) {
  const list = [...new Set(t.items.map(i => i.guess.season))], tmdb = t.meta ? t.meta.id : d && d.id;
  if (!list.length) return "";
  const box = el("div", { class: "episodes" });
  const tabs = list.map(n => button(n ? T.season(n) : T.specials, () => show(n), "chip"));
  let current = -1;
  function show(n) {
    current = n;
    if (L.sheet) L.sheet.season = n;
    list.forEach((x, i) => tabs[i].setAttribute("aria-pressed", x === n));
    const draw = eps => box.replaceChildren(...t.items.filter(i => i.guess.season === n).map(it => {
      const e = eps.find(e => e.number === it.guess.episode) || {};
      const frame = el("span", { class: "art" }, el("span", { class: "blank" }, icon(ICONS.series)));
      const own = () => it.path && !it.remote && frame.append(picture(thumb(it)));
      if (e.still) frame.append(picture(art("w300", e.still), "", own)); else if (!tmdb || eps.asked) own();
      const seen = (L.hist.get(it.id) || {}).done;
      frame.append(el("span", { class: "over" }, icon(ICONS.play)), seen ? el("span", { class: "seen", title: T.seen1 }, icon(TICK)) : bar(part(it)));
      const b = el("button", { class: "episode" + (it.off ? " off" : ""), type: "button", title: it.path || "", onclick: () => watchFile(t, it) }, frame,
        el("span", { class: "episode-text" },
          el("span", { class: "episode-head" }, el("span", { class: "name" }, `${it.guess.episode}. ${e.name || it.online && it.name || T.episode(it.guess.episode)}`), el("span", { class: "small soft" }, e.runtime || it.runtime ? minutes(e.runtime || it.runtime) : it.size ? size(it.size) : "")),
          e.overview || it.about ? el("span", { class: "small soft clip" }, e.overview || it.about) : null));
      return withContext(b, () => episodeActions(t, it));
    }));
    draw([]);
    const done = eps => { if (current === n && box.isConnected) draw(Object.assign(eps, { asked: true })); };
    if (tmdb) fetch(`/api/titles/tv/${tmdb}/${n}`).then(r => r.ok ? r.json() : []).then(done, () => done([]));
  }
  show(t.file ? t.file.guess.season : list.includes(L.sheet.season) ? L.sheet.season : t.last && t.next ? t.next.guess.season : list.find(n => n > 0) ?? list[0]);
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
  return L.list.filter(t => (t.meta || t.online && t.online.poster) && !t.off);
}

// surprise tire un titre pour les indécis : les affiches défilent, ralentissent, et une seule reste.
function surprise() {
  const box = el("div", { class: "draw" }), text = el("div", { class: "draw-text" });
  const frame = el("span", { class: "art" });
  const stop = () => { clearTimeout(surprise.timer); d.remove(); };
  const again = button(T.another, () => roll(), "glass");
  const d = el("dialog", { class: "surprise", onclose: stop }, box);
  const x = el("button", { class: "round close", type: "button", onclick: () => d.close() }, icon(CLOSE));
  x.setAttribute("aria-label", T.cancel);
  box.append(frame, text, x);
  d.addEventListener("click", e => { if (e.target === d) d.close(); });
  document.body.append(d);
  d.showModal();
  const face = t => {
    const img = t.meta && t.meta.poster ? picture(art("w342", t.meta.poster)) : t.online && t.online.poster ? picture(`/api/online/${t.online.id}/poster`) : el("span", { class: "blank" }, icon(ICONS.movie), el("span", {}, t.title));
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
    const others = all.filter(o => o !== t && (o.meta && o.meta.poster || L.cards.size && o.online)).sort(() => Math.random() - .5).slice(0, 9);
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
        const play = playButton(t, t.next);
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

// unseen : pas encore vu (« Masquer les vus » coché), comme le téléphone.
const unseen = t => !L.hideSeen || !t.seen;

// drawTools : sous la barre de recherche, de quoi choisir ce qu'on voit (films ou séries, provenance, genre, ordre) et
// « Au hasard ». Dans les dossiers : les dossiers, ou les vidéos rangées nulle part.
function drawTools() {
  const listing = view === "search" && !L.query, src = sources();
  const all = !listing ? [] : ofKind().filter(t => shown(t) && from(t, src.now));
  const genres = [...new Set(all.flatMap(t => t.genres))].filter(g => T.genres[g]).map(g => ["g:" + g, T.genres[g]]).sort((a, b) => abc().compare(a[1], b[1]));
  const cats = [...new Set(all.flatMap(t => t.cats))].map(c => ["c:" + c, c]).sort((a, b) => abc().compare(a[1], b[1]));
  const kinds = [...genres, ...cats];
  if (listing && L.genre && !kinds.some(k => k[0] === L.genre)) L.genre = "";
  if (view === "folders" && !L.videos.length) L.others = false;
  const key = JSON.stringify([S.lang, view, L.kind, L.genre, L.sort, L.others, L.hideSeen, L.query !== "", kinds, src, L.videos.length > 0, L.list.length > 1]);
  if (key === L.tools) return;
  L.tools = key;
  const pickOne = (label, value, options, change) => picker(label, options, value, v => { change(v); arrange(); }, "chip");
  const sorts = [["added", T.byDate], ["title", T.byName], ...(view === "folders" ? [] : [["rating", T.byRating], ["year", T.byYear]])];
  const chip = (text, on, set) => { const b = button(text, () => { set(); arrange(); }, "chip"); b.setAttribute("aria-pressed", on); return b; };
  $("filters").replaceChildren(
    ...(listing ? [["", T.kindAll], ["movies", T.movies], ["shows", T.shows]].filter(([k]) => k !== "shows" || L.shows.some(shown))
      .map(([k, text]) => chip(text, L.kind === k, () => { L.kind = k; L.genre = ""; })) : []),
    ...(view === "folders" && L.videos.length ? [chip(T.byFolder, !L.others, () => { L.others = false; L.place = null; }), chip(T.others, L.others, () => { L.others = true; })] : []),
    listing && src.list.length > 1 ? pickOne(T.allSources, src.now, src.list, v => { L.source = v; L.genre = ""; }) : "",
    listing && kinds.length > 1 ? pickOne(T.genre, L.genre, [["", T.allGenres], ...kinds], v => { L.genre = v; }) : "",
    listing || view === "folders" && L.others ? pickOne(T.sort, L.sort, sorts, v => { L.sort = v; }) : "",
    listing || view === "folders" ? chip(T.hideSeen, L.hideSeen, () => { L.hideSeen = !L.hideSeen; localStorage.setItem("hideSeen", L.hideSeen ? "1" : ""); }) : "",
    listing && L.list.length > 1 ? el("button", { class: "chip dice", type: "button", onclick: surprise }, icon(ICONS.dice), T.random) : "");
}

// headerSearch : sur Rechercher, Chaînes et Dossiers, l'en-tête devient la barre de recherche, comme pour le navigateur :
// le titre (et ses boutons, collés à lui), puis la grande barre juste à côté ; la télé, le partage et les boutons de la
// fenêtre restent à droite. Rend le champ.
function headerSearch(title, placeholder, value, change, ...extra) {
  const old = $("findbar");
  if (old) old.remove();
  const input = el("input", { type: "search", id: "search", placeholder, value, oninput: () => change(input.value.trim()) });
  input.setAttribute("aria-label", placeholder);
  const clear = el("button", { type: "button", class: "web-ic web-clear", hidden: !value, onclick: () => { input.value = ""; change(""); input.focus(); } }, icon(CLOSE));
  clear.setAttribute("aria-label", T.browser.clear);
  clear.title = T.browser.clear;
  input.addEventListener("input", () => { clear.hidden = !input.value; });
  input.addEventListener("keydown", e => { if (e.key === "Escape" && input.value) { e.preventDefault(); clear.click(); } });
  const bar = el("div", { id: "findbar" }, el("h1", { class: "web-title" }, ...logoTitle(title)), ...extra,
    el("label", { class: "web-pill find-pill" }, icon(RAIL[1][1]), input, clear));
  $("title").after(bar);
  requestAnimationFrame(() => input.focus({ preventScroll: true }));
  return input;
}

// library : la recherche (sa barre dans l'en-tête, les choix en haut de la page), les dossiers (de même), ou l'accueil.
function library() {
  L.root = el("div", { class: "library" });
  L.tools = "";
  const status = el("span", { id: "searching", class: "soft small", role: "status" });
  if (view === "home") return el("div", {}, status, L.root);
  const filters = el("div", { id: "filters", class: "chips" });
  const find = q => {
    clearTimeout(L.timer);
    L.timer = setTimeout(() => { L.query = q; arrange(); }, 120);
  };
  if (view === "folders") {
    // Dossiers : le titre, « Ajouter un dossier » collé à lui (il vaut pour tout l'écran), puis la recherche dans les dossiers.
    const add = el("button", { type: "button", class: "quiet head-add", onclick: pickFolder }, icon(PLUS), el("span", {}, T.addAFolder));
    add.title = T.addAFolder;
    add.setAttribute("aria-label", T.addAFolder);
    headerSearch(T.head.folders, T.searchFolders, L.query, find, add);
  } else headerSearch(T.head.find, T.search, L.query, find);
  return el("div", { class: "page-wide" }, el("div", { class: "tools" }, filters, status), L.root);
}

function renderLibrary(force) {
  // La liste ne dépend que des dossiers, du catalogue et des affiches : le reste de l'état ne la redessine pas.
  const folders = JSON.stringify([S.lang, S.free, S.folders.map(f => [f.id, f.name, f.available, f.scanning && !f.items])]);
  const cards = JSON.stringify([S.tv, C.key]);
  if (folders !== L.folders) L.dirty = true;
  if (force || drawn !== view + S.lang) {
    drawn = view + S.lang;
    closeSheet();
    $("main").replaceChildren(library());
    arrange();
  } else if (folders !== L.folders || view === "home" && cards !== L.shareKey) arrange(true);
  L.folders = folders;
  L.shareKey = cards;
  loadLibrary();
  if (view === "home" && S.channels) loadChannels();
}

addEventListener("keydown", e => {
  if (e.key === "Escape" && L.sheet && !document.querySelector("dialog[open]")) closeSheet();
});
