"use strict";
// Photos : les albums du PC (dossier Images et dossiers partagés), une visionneuse plein écran et un diaporama. Si une
// télé est choisie, la photo regardée part aussi sur la télé.

const P = { albums: null, album: null, photos: [], shown: 0, grid: null, viewer: null, timer: 0, sending: false, queued: null };
const PHOTO_STEP = 120; // vignettes ajoutées à la fois
const SLIDE_EVERY = 5000;

// photoURL : une vignette (thumb) ou la photo en grand (full) ; la date change l'adresse quand le fichier change.
const photoURL = (album, p, size) => `/api/photos/${encodeURIComponent(album)}/${encodeURIComponent(p.id)}/${size}?v=${p.date}`;

async function loadAlbums(fresh) {
  const list = await send("GET", "/api/photos" + (fresh ? "?fresh" : ""));
  if (!list) return;
  P.albums = list;
  if (P.album && !list.some(a => a.id === P.album.id)) P.album = null;
  if (view === "photos" && !P.album) drawPhotos(); // un album ouvert garde sa place
}

async function openAlbum(a) {
  const list = await send("GET", "/api/photos/" + encodeURIComponent(a.id));
  if (!list) return;
  P.album = a;
  P.photos = list;
  drawPhotos();
  $("main").scrollTo({ top: 0 });
}

// renderPhotos remplit la page : redessinée seulement quand on y arrive ou que la langue change.
function renderPhotos(force) {
  if (force) loadAlbums(true);
  if (force || !drawn.startsWith("photos|" + S.lang + "|")) drawPhotos();
}

function drawPhotos() {
  drawn = "photos|" + S.lang + "|" + (P.album ? P.album.id : "");
  P.grid = null;
  const m = $("main");
  if (!P.album) {
    const albums = P.albums || [];
    m.replaceChildren(el("div", {}, el("h1", { class: "page-title" }, T.photos.title),
      P.albums && !albums.length ? el("p", { class: "soft empty" }, T.photos.empty) : el("div", { class: "grid wide" }, ...albums.map(albumCard))));
    return;
  }
  const a = P.album;
  const path = el("nav", { class: "path" }, button(T.photos.title, () => { P.album = null; drawPhotos(); }, "quiet"), icon(ICONS.next), el("span", { class: "name" }, a.name));
  P.grid = el("div", { class: "grid photo-grid" });
  P.shown = 0;
  m.replaceChildren(el("div", {}, titled(path, P.photos.length ? button(T.photos.slideshow, () => openViewer(0, true), "quiet") : ""),
    el("p", { class: "soft small photo-count" }, T.photos.count(P.photos.length)), P.grid));
  fillPhotos();
}

function albumCard(a) {
  const b = el("button", { class: "tile wide", type: "button", title: a.name, onclick: () => openAlbum(a) },
    el("span", { class: "art" }, el("span", { class: "blank" }, icon(RAIL.find(r => r[0] === "photos")[1])), picture(photoURL(a.id, { id: a.cover, date: a.date }, "thumb"))),
    el("span", { class: "folder-name" }, el("span", {}, a.name)), el("span", { class: "small soft" }, T.photos.count(a.count)));
  b.setAttribute("aria-label", a.name);
  return b;
}

// fillPhotos ajoute des vignettes tant que le bas de la page est proche : un album de milliers de photos reste léger.
function fillPhotos() {
  const m = $("main");
  while (view === "photos" && P.grid && P.grid.isConnected && P.shown < P.photos.length && m.scrollHeight - m.scrollTop - m.clientHeight < 900) {
    const from = P.shown;
    P.grid.append(...P.photos.slice(from, from + PHOTO_STEP).map((p, i) => {
      const b = el("button", { class: "tile photo", type: "button", title: p.name, onclick: () => openViewer(from + i, false) },
        el("span", { class: "art" }, picture(photoURL(P.album.id, p, "thumb"))));
      b.setAttribute("aria-label", p.name);
      return b;
    }));
    P.shown = Math.min(from + PHOTO_STEP, P.photos.length);
  }
}
addEventListener("DOMContentLoaded", () => $("main").addEventListener("scroll", fillPhotos, { passive: true }));
addEventListener("resize", fillPhotos);

// ---------------------------------------------------------------- visionneuse

function openViewer(at, slideshow) {
  if (P.viewer || !P.photos.length) return;
  const round = (d, label, onclick, cls) => {
    const b = el("button", { class: "round " + cls, type: "button", onclick }, icon(d));
    b.setAttribute("aria-label", label);
    b.title = label;
    return b;
  };
  const img = el("img", { class: "viewer-img", alt: "" });
  const name = el("span", { class: "viewer-name" });
  const play = button("", toggleSlideshow, "glass");
  const node = el("div", { class: "viewer", tabIndex: -1 },
    img,
    el("div", { class: "viewer-top" }, name, el("span", { class: "grow" }), play, round(CLOSE, T.photos.close, closeViewer, "viewer-close")),
    round(ICONS.prev, T.photos.previous, () => step(-1), "viewer-prev"),
    round(ICONS.next, T.photos.next, () => step(1), "viewer-next"));
  node.setAttribute("role", "dialog");
  node.setAttribute("aria-modal", "true");
  node.setAttribute("aria-label", P.album.name);
  P.viewer = { node, img, name, play, at, back: document.activeElement };
  document.body.append(node);
  addEventListener("keydown", viewerKeys, true);
  node.focus({ preventScroll: true });
  showPhoto(at);
  if (slideshow) toggleSlideshow();
  else drawPlay();
}

function closeViewer() {
  const v = P.viewer;
  if (!v) return;
  clearInterval(P.timer);
  P.timer = 0;
  P.viewer = null;
  v.node.remove();
  removeEventListener("keydown", viewerKeys, true);
  if (v.back && v.back.isConnected) v.back.focus({ preventScroll: true });
}

function showPhoto(i) {
  const v = P.viewer, n = P.photos.length;
  v.at = (i + n) % n;
  const p = P.photos[v.at];
  v.img.src = photoURL(P.album.id, p, "full");
  v.name.textContent = `${p.name} · ${v.at + 1} / ${n}`;
  new Image().src = photoURL(P.album.id, P.photos[(v.at + 1) % n], "full"); // la suivante est prête à temps
  if (S.tv) toTV(p);
}

// step avance ou recule d'une photo ; le diaporama repart de là.
function step(d) {
  showPhoto(P.viewer.at + d);
  if (P.timer) restartSlideshow();
}

function restartSlideshow() {
  clearInterval(P.timer);
  P.timer = setInterval(() => P.viewer && showPhoto(P.viewer.at + 1), SLIDE_EVERY);
}

function toggleSlideshow() {
  if (P.timer) {
    clearInterval(P.timer);
    P.timer = 0;
  } else restartSlideshow();
  drawPlay();
}

function drawPlay() {
  const v = P.viewer;
  v.play.textContent = P.timer ? T.photos.stop : T.photos.slideshow;
}

// toTV n'envoie qu'une photo à la fois : si la télé est lente, seule la dernière demandée part ensuite.
async function toTV(p) {
  if (P.sending) { P.queued = p; return; }
  P.sending = true;
  await send("POST", "/api/photos/show", { album: P.album.id, photo: p.id }, { tele_refuse: () => toast(T.photos.refused) });
  P.sending = false;
  const next = P.queued;
  P.queued = null;
  if (next && P.viewer) toTV(next);
}

function viewerKeys(e) {
  const rtl = document.documentElement.dir === "rtl";
  const keys = { ArrowLeft: () => step(rtl ? 1 : -1), ArrowRight: () => step(rtl ? -1 : 1), Escape: closeViewer, " ": toggleSlideshow, Home: () => step(-P.viewer.at), End: () => step(P.photos.length - 1 - P.viewer.at) };
  const k = keys[e.key];
  if (!k || e.target.tagName === "BUTTON" && e.key === " ") return;
  e.preventDefault();
  e.stopImmediatePropagation(); // la visionneuse est par-dessus tout : rien d'autre ne réagit
  k();
}
