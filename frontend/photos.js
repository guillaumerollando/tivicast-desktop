"use strict";
// Photos : l'album du téléphone. La case « Album » de l'accueil (home.js) fait choisir des photos dans la fenêtre de choix
// du système, puis les montre en grand ou en diaporama, avec les vignettes dessous. Si une télé est choisie, la photo
// regardée part aussi sur la télé. Le dernier choix est gardé par le programme pour la prochaine fois.

const P = { photos: null, shown: 0, grid: null, viewer: null, timer: 0, sending: false, queued: null };
const PHOTO_STEP = 120; // vignettes ajoutées à la fois
const SLIDE_EVERY = 6000; // comme le téléphone (« une photo toutes les 6 s »)
const STRIP_MAX = 500;   // vignettes sous la photo

// photoURL : une vignette (thumb) ou la photo en grand (full) ; la date change l'adresse quand le fichier change.
const photoURL = (p, size) => `/api/photos/${encodeURIComponent(p.id)}/${size}?v=${p.date}`;

async function loadPhotos() {
  const list = await send("GET", "/api/photos/selection");
  if (!list) return;
  P.photos = list;
  if (view === "photos" && !P.viewer) drawPhotos();
}

// choosePhotos : la fenêtre de choix de fichiers du système, plusieurs photos à la fois.
async function choosePhotos(ev) {
  await choose(ev, async () => {
    const q = "?title=" + encodeURIComponent(T.photos.choose) + "&filter=" + encodeURIComponent(T.photos.filter);
    const { paths } = await (await fetch("/window/pick-photos" + q, { method: "POST" })).json();
    return paths && paths.length ? { paths } : null;
  });
}

// choosePhotoFolder : un dossier entier, avec ses sous-dossiers.
async function choosePhotoFolder(ev) {
  await choose(ev, async () => {
    const { path } = await (await fetch("/window/pick?title=" + encodeURIComponent(T.photos.chooseFolder), { method: "POST" })).json();
    return path ? { folder: path } : null;
  });
}

async function choose(ev, ask) {
  const b = ev.currentTarget;
  b.disabled = true;
  try {
    const body = await ask();
    if (!body) return; // fenêtre de choix fermée sans rien choisir
    const list = await send("POST", "/api/photos/selection", body);
    if (!list) return;
    if (!list.length) return toast(T.photos.empty); // rien de lisible : le choix d'avant reste
    P.photos = list;
    drawPhotos();
    $("main").scrollTo({ top: 0 });
  } catch {
    toast(T.error);
  } finally {
    b.disabled = false;
  }
}

async function clearPhotos() {
  if (await send("DELETE", "/api/photos/selection")) {
    P.photos = [];
    drawPhotos();
  }
}

// renderPhotos remplit la page : redessinée seulement quand on y arrive ou que la langue change.
function renderPhotos(force) {
  if (force || P.photos === null) loadPhotos();
  if (force || !drawn.startsWith("photos|" + S.lang + "|")) drawPhotos();
}

function drawPhotos() {
  drawn = "photos|" + S.lang + "|";
  P.grid = null;
  const m = $("main"), list = P.photos;
  if (list === null) return m.replaceChildren();
  if (!list.length) {
    // Rien de choisi : ce que fait cet écran, et de quoi choisir.
    m.replaceChildren(el("div", { class: "photos-start" }, el("h1", { class: "page-title" }, T.photos.title),
      el("p", { class: "soft" }, T.photos.intro),
      el("div", { class: "actions" }, button(T.photos.choose, choosePhotos, "main big"), button(T.photos.chooseFolder, choosePhotoFolder, "glass"))));
    return;
  }
  P.grid = el("div", { class: "grid photo-grid" });
  P.shown = 0;
  m.replaceChildren(el("div", {},
    titled(el("h1", { class: "page-title" }, T.photos.count(list.length)), button(T.photos.slideshow, () => openViewer(0, true), "main"),
      button(T.photos.chooseMore, choosePhotos, "glass"), button(T.photos.clear, clearPhotos, "quiet")),
    P.grid));
  fillPhotos();
}

// fillPhotos ajoute des vignettes tant que le bas de la page est proche : un choix de milliers de photos reste léger.
function fillPhotos() {
  const m = $("main");
  while (view === "photos" && P.grid && P.grid.isConnected && P.shown < P.photos.length && m.scrollHeight - m.scrollTop - m.clientHeight < 900) {
    const from = P.shown;
    P.grid.append(...P.photos.slice(from, from + PHOTO_STEP).map((p, i) => {
      const b = el("button", { class: "tile photo", type: "button", title: p.name, onclick: () => openViewer(from + i, false) },
        el("span", { class: "art" }, picture(photoURL(p, "thumb"))));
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
  if (P.viewer || !P.photos || !P.photos.length) return;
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
  // Sous la photo, comme l'album du téléphone : où l'on en est, sur quelle télé, le diaporama, « Arrêter », les vignettes.
  const album = T.home ? {
    count: el("b", { class: "album-count" }), where: el("span", { class: "soft" }), state: el("span", { class: "album-state small" }),
    strip: el("div", { class: "album-strip" }),
  } : null;
  if (album) {
    album.strip.append(...P.photos.slice(0, STRIP_MAX).map((p, i) => {
      const b = el("button", { type: "button", class: "album-thumb", onclick: () => step(i - P.viewer.at) }, picture(photoURL(p, "thumb")));
      b.setAttribute("aria-label", T.home.counter(i + 1, P.photos.length));
      return b;
    }));
    node.append(el("div", { class: "album-bar" },
      el("div", { class: "album-line" }, album.count, album.where, el("span", { class: "grow" }), album.state, button(T.home.stop, stopAlbum, "glass")),
      P.photos.length > 1 ? album.strip : ""));
  }
  node.setAttribute("role", "dialog");
  node.setAttribute("aria-modal", "true");
  node.setAttribute("aria-label", T.photos.title);
  P.viewer = { node, img, name, play, album, at, back: document.activeElement };
  document.body.append(node);
  addEventListener("keydown", viewerKeys, true);
  node.focus({ preventScroll: true });
  showPhoto(at);
  if (slideshow) toggleSlideshow();
  else drawPlay();
  // Diaporama sans télé : la photo prend tout l'écran du PC ; en sortir (Échap) ferme la visionneuse.
  if (slideshow && !S.tv && node.requestFullscreen) node.requestFullscreen().then(() => { if (P.viewer) P.viewer.full = true; }, () => {});
}
document.addEventListener("fullscreenchange", () => { if (!document.fullscreenElement && P.viewer && P.viewer.full) closeViewer(); });

function closeViewer() {
  const v = P.viewer;
  if (!v) return;
  clearInterval(P.timer);
  P.timer = 0;
  P.viewer = null;
  if (document.fullscreenElement) document.exitFullscreen().catch(() => {});
  v.node.remove();
  removeEventListener("keydown", viewerKeys, true);
  if (v.back && v.back.isConnected) v.back.focus({ preventScroll: true });
}

function showPhoto(i) {
  const v = P.viewer, n = P.photos.length;
  v.at = (i + n) % n;
  const p = P.photos[v.at];
  v.img.src = photoURL(p, "full");
  v.name.textContent = `${p.name} · ${v.at + 1} / ${n}`;
  new Image().src = photoURL(P.photos[(v.at + 1) % n], "full"); // la suivante est prête à temps
  if (v.album) {
    const tv = S.tv && chosenTV();
    v.album.count.textContent = T.home.counter(v.at + 1, n);
    v.album.where.textContent = tv ? T.home.onTV(tv.name) : "";
    v.album.strip.querySelectorAll(".album-thumb.on").forEach(b => b.classList.remove("on"));
    const thumb = v.album.strip.children[v.at];
    if (thumb) { thumb.classList.add("on"); thumb.scrollIntoView({ block: "nearest", inline: "center", behavior: "smooth" }); }
  }
  if (S.tv) toTV(p);
}

// stopAlbum : « Arrêter » : la télé n'affiche plus la photo, l'album se ferme.
function stopAlbum() {
  if (S.tv) order("stop");
  closeViewer();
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
  if (!v.album) return;
  v.album.state.textContent = P.timer ? T.home.slideOn : T.home.slideOff;
  v.album.state.classList.toggle("on", !!P.timer);
}

// toTV n'envoie qu'une photo à la fois : si la télé est lente, seule la dernière demandée part ensuite.
async function toTV(p) {
  if (P.sending) { P.queued = p; return; }
  P.sending = true;
  await send("POST", "/api/photos/show", { photo: p.id }, { tele_refuse: () => toast(T.photos.refused) });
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
