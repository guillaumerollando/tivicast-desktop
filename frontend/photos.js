"use strict";
// Album : celui du téléphone. La case « Album » de l'accueil (home.js) fait choisir des photos et des vidéos dans la
// fenêtre de choix du système, puis les montre en grand ou en diaporama, avec les vignettes dessous. Si une télé est
// choisie, l'élément regardé part aussi sur la télé. Une photo reste 6 secondes en diaporama ; une vidéo est lue
// jusqu'au bout, puis l'album passe à la suite (sur la télé comme dans la fenêtre).

// stream : le flux du diaporama fluide sur la télé (sa clé, et s'il y a été vu), quand le réglage est pris ; fresh : le
// prochain envoi est le premier de cet album (le programme réessaie alors le flux s'il avait échoué).
const P = { photos: null, viewer: null, auto: false, wait: 0, sending: false, queued: null, stream: null, fresh: false };
const SLIDE_EVERY = 6000; // comme le téléphone (« une photo toutes les 6 s »)
const STRIP_MAX = 500;   // vignettes sous la photo
const PLAY_BADGE = "M8 5v14l11-7z";

// photoURL : une vignette (thumb), la photo en grand (full) ou la vidéo (video) ; la date change l'adresse quand le
// fichier change.
const photoURL = (p, size) => `/api/photos/${encodeURIComponent(p.id)}/${size}?v=${p.date}`;
const badge = () => el("span", { class: "album-badge" }, icon(PLAY_BADGE));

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
  const video = el("video", { class: "viewer-img", playsInline: true, hidden: true });
  const mark = badge();
  const name = el("span", { class: "viewer-name" });
  const play = button("", toggleSlideshow, "glass");
  const node = el("div", { class: "viewer", tabIndex: -1 },
    img, video, mark,
    el("div", { class: "viewer-top" }, name, el("span", { class: "grow" }), play, round(CLOSE, T.photos.close, closeViewer, "viewer-close")),
    round(ICONS.prev, T.photos.previous, () => step(-1), "viewer-prev"),
    round(ICONS.next, T.photos.next, () => step(1), "viewer-next"));
  // Sous la photo, comme l'album du téléphone : où l'on en est, sur quelle télé, le diaporama, « Arrêter », les vignettes.
  const album = {
    count: el("b", { class: "album-count" }), where: el("span", { class: "soft" }), state: el("span", { class: "album-state small" }),
    strip: el("div", { class: "album-strip" }), clip: albumVideoBar(),
    // Une vidéo que la fenêtre ne sait pas lire : dans le lecteur du PC.
    here: el("button", { type: "button", class: "main", hidden: true, onclick: playOnPC }, icon(ICONS.play), T.nowPlaying.onPc),
  };
  album.strip.append(...P.photos.slice(0, STRIP_MAX).map((p, i) => {
    const b = el("button", { type: "button", class: "album-thumb", onclick: () => step(i - P.viewer.at) }, picture(photoURL(p, "thumb")), p.video ? badge() : "");
    b.setAttribute("aria-label", T.home.counter(i + 1, P.photos.length) + (p.video ? ", " + T.home.video : ""));
    return b;
  }));
  node.append(el("div", { class: "album-bar" },
    el("div", { class: "album-line" }, album.count, album.where, el("span", { class: "grow" }), album.here, album.state, button(T.home.stop, stopAlbum, "glass")),
    album.clip.node,
    P.photos.length > 1 ? album.strip : ""));
  node.setAttribute("role", "dialog");
  node.setAttribute("aria-modal", "true");
  node.setAttribute("aria-label", T.home.album);
  P.viewer = { node, img, video, mark, name, play, album, at, back: document.activeElement, clip: null, poll: 0 };
  P.stream = null;
  P.fresh = true;
  video.addEventListener("ended", videoEnded);
  video.addEventListener("error", () => { if (P.viewer && P.viewer.clip && P.viewer.clip.here) videoFailed(); });
  for (const e of ["play", "pause", "timeupdate", "durationchange"]) video.addEventListener(e, drawClip);
  document.body.append(node);
  addEventListener("keydown", viewerKeys, true);
  node.focus({ preventScroll: true });
  showPhoto(at);
  if (slideshow) toggleSlideshow();
  else drawPlay();
  followTV();
  // Diaporama sans télé : la photo prend tout l'écran du PC ; en sortir (Échap) ferme la visionneuse.
  if (slideshow && !S.tv && node.requestFullscreen) node.requestFullscreen().then(() => { if (P.viewer) P.viewer.full = true; }, () => {});
}
document.addEventListener("fullscreenchange", () => { if (!document.fullscreenElement && P.viewer && P.viewer.full) closeViewer(); });

function closeViewer() {
  const v = P.viewer;
  if (!v) return;
  clearTimeout(P.wait);
  clearInterval(v.poll);
  P.auto = false;
  P.viewer = null;
  v.video.pause();
  v.video.removeAttribute("src");
  if (document.fullscreenElement) document.exitFullscreen().catch(() => {});
  v.node.remove();
  removeEventListener("keydown", viewerKeys, true);
  if (v.back && v.back.isConnected) v.back.focus({ preventScroll: true });
}

function showPhoto(i) {
  const v = P.viewer, n = P.photos.length;
  v.at = (i + n) % n;
  const p = P.photos[v.at];
  const tv = S.tv && chosenTV();
  // Une vidéo : lue sur la télé choisie, sinon dans la fenêtre ; son image reste affichée pendant ce temps sur le PC.
  v.clip = p.video ? { id: p.id, key: "", here: !tv, seen: false } : null; // key : celle de la télé, donnée à l'envoi
  v.img.hidden = !!(p.video && !tv);
  v.video.hidden = !v.img.hidden;
  v.mark.hidden = !p.video;
  v.album.here.hidden = true;
  v.video.pause();
  if (p.video && !tv) {
    v.video.src = photoURL(p, "video");
    v.video.play().catch(() => {});
  } else {
    v.video.removeAttribute("src");
    v.img.src = photoURL(p, p.video ? "thumb" : "full");
  }
  v.name.textContent = `${p.name} · ${v.at + 1} / ${n}`;
  const next = P.photos[(v.at + 1) % n];
  if (!next.video) new Image().src = photoURL(next, "full"); // la suivante est prête à temps
  v.album.count.textContent = T.home.counter(v.at + 1, n);
  v.album.where.textContent = tv ? T.home.onTV(tv.name) : "";
  v.album.strip.querySelectorAll(".album-thumb.on").forEach(b => b.classList.remove("on"));
  const thumb = v.album.strip.children[v.at];
  if (thumb) { thumb.classList.add("on"); thumb.scrollIntoView({ block: "nearest", inline: "center", behavior: "smooth" }); }
  drawClip();
  schedule();
  if (tv) toTV(p);
}

// ---------------------------------------------------------------- vidéos de l'album

// albumVideoBar : comme le téléphone, sous une vidéo de l'album : lecture / pause, l'avancement et le temps.
function albumVideoBar() {
  const toggle = el("button", { type: "button", class: "round", onclick: toggleClip });
  const bar = el("span", { class: "album-progress" }, el("span"));
  const time = el("span", { class: "small soft" });
  return { node: el("div", { class: "album-video", hidden: true }, toggle, el("div", { class: "grow" }, bar, time)), toggle, bar, time };
}

// clipNow : où en est la vidéo en cours (dans la fenêtre, ou sur la télé d'après ce qu'elle dit).
function clipNow() {
  const v = P.viewer, c = v && v.clip;
  if (!c) return null;
  if (c.here) return { playing: !v.video.paused && !v.video.ended, pos: v.video.currentTime || 0, dur: v.video.duration || 0 };
  const s = S.cast;
  if (!s || !c.key || s.key !== c.key) return { playing: false, pos: 0, dur: 0, waiting: true };
  return { playing: s.state === "playing" || s.state === "loading", pos: castPosition(), dur: s.dur || 0 };
}

function drawClip() {
  const v = P.viewer;
  if (!v) return;
  const b = v.album.clip, now = clipNow();
  b.node.hidden = !now || now.waiting;
  if (b.node.hidden) return;
  const label = now.playing ? T.pauseVideo : T.play;
  b.toggle.replaceChildren(icon(now.playing ? "M6 19h4V5H6zm8-14v14h4V5z" : ICONS.play));
  b.toggle.title = label;
  b.toggle.setAttribute("aria-label", label);
  b.bar.firstChild.style.width = (now.dur ? Math.min(100, now.pos / now.dur * 100) : 0) + "%";
  b.time.textContent = clock(now.pos) + (now.dur ? " / " + clock(now.dur) : "");
}

function toggleClip() {
  const v = P.viewer;
  if (!v || !v.clip) return;
  if (!v.clip.here) return order("toggle");
  if (v.video.paused) v.video.play().catch(() => {});
  else v.video.pause();
}

// followTV suit la télé deux fois par seconde (comme le téléphone) : la vidéo de l'album finie (la télé a lu jusqu'aux
// 15 dernières secondes, comme pour l'historique), l'album passe à la suite.
function followTV() {
  const v = P.viewer;
  clearInterval(v.poll);
  v.poll = setInterval(() => {
    followStream();
    const c = P.viewer && P.viewer.clip;
    if (!c || c.here || !c.key) return;
    const s = S.cast;
    if (s && s.key === c.key) {
      c.seen = s.state !== "failed";
      c.pos = castPosition();
      c.dur = s.dur;
    } else if (c.seen) return c.dur && c.pos < c.dur - 15 ? stoppedOnTV() : videoEnded();
    drawClip();
  }, 500);
}

// followStream : le diaporama fluide quitté sur la télé (télécommande, autre lecture) : comme le téléphone, le
// diaporama s'arrête au lieu de ramener la télé dans l'album à la photo suivante.
function followStream() {
  const st = P.stream;
  if (!st || P.sending) return;
  const s = S.cast;
  if (s && s.key === st.key) st.seen = s.state !== "failed";
  else if (st.seen) {
    P.stream = null;
    if (P.auto) toggleSlideshow();
  }
}

// stoppedOnTV : la vidéo arrêtée sur la télé avant la fin (télécommande) : comme le téléphone, le diaporama s'arrête,
// l'album reste sur la vidéo.
function stoppedOnTV() {
  P.viewer.clip = null;
  if (P.auto) toggleSlideshow();
  drawClip();
}

// videoEnded : comme le téléphone, la vidéo finie, l'élément suivant (en diaporama, ou s'il en reste après) ; sinon
// l'album reste sur la vidéo.
function videoEnded() {
  const v = P.viewer;
  if (!v || !v.clip) return;
  v.clip = null;
  if (P.auto || v.at < P.photos.length - 1) showPhoto(v.at + 1);
  else drawClip();
}

// videoFailed : la fenêtre ne sait pas lire ce format (il lui manque des modules de lecture) : son image reste, avec
// « Lire sur cet ordinateur » ; le diaporama continue comme après une photo.
function videoFailed() {
  const v = P.viewer, p = P.photos[v.at];
  v.clip = null;
  v.video.hidden = true;
  v.img.hidden = false;
  v.img.src = photoURL(p, "thumb");
  v.album.here.hidden = false;
  drawClip();
  schedule(true);
}

// playOnPC : la vidéo dans le lecteur du PC ; le diaporama s'arrête là, le temps de la regarder.
async function playOnPC() {
  const v = P.viewer, p = v && P.photos[v.at];
  if (!p) return;
  if (P.auto) toggleSlideshow();
  opened(await send("POST", "/api/photos/play", { photo: p.id }, { lecteur_absent: () => ask(T.noPlayer, T.getVlc, getVlc) }), p.name);
}

// stopAlbum : « Arrêter » : la télé n'affiche plus la photo, l'album se ferme.
function stopAlbum() {
  if (S.tv) order("stop");
  closeViewer();
}

// step avance ou recule d'un élément ; le diaporama repart de là.
function step(d) {
  showPhoto(P.viewer.at + d);
}

// schedule : en diaporama, la photo suivante dans 6 secondes ; une vidéo, elle, passe à la suite quand elle finit.
function schedule(photo) {
  clearTimeout(P.wait);
  P.wait = 0;
  const v = P.viewer;
  if (!P.auto || !v || v.clip && !photo) return;
  P.wait = setTimeout(() => P.viewer && showPhoto(P.viewer.at + 1), SLIDE_EVERY);
}

function toggleSlideshow() {
  P.auto = !P.auto;
  schedule();
  drawPlay();
}

function drawPlay() {
  const v = P.viewer;
  v.play.textContent = P.auto ? T.photos.stop : T.photos.slideshow;
  v.album.state.textContent = P.auto ? T.home.slideOn : T.home.slideOff;
  v.album.state.classList.toggle("on", P.auto);
}

// toTV n'envoie qu'un élément à la fois : si la télé est lente, seul le dernier demandé part ensuite. Une vidéo que la
// télé refuse ne bloque pas le diaporama : il continue comme après une photo.
async function toTV(p) {
  if (P.sending) { P.queued = p; return; }
  P.sending = true;
  const fresh = P.fresh;
  P.fresh = false;
  const r = await send("POST", "/api/photos/show", { photo: p.id, fresh }, p.video ? undefined : { tele_refuse: () => toast(T.photos.refused) });
  P.sending = false;
  // Une photo par le diaporama fluide : la clé de son flux (rien sinon : photo seule, ou vidéo suivie à part).
  if (!p.video) P.stream = r && r.key ? (P.stream && P.stream.key === r.key ? P.stream : { key: r.key, seen: false }) : null;
  else P.stream = null;
  const v = P.viewer, c = v && v.clip;
  if (c && c.id === p.id && !c.here) {
    if (r && r.key) c.key = r.key;
    else { v.clip = null; drawClip(); schedule(); }
  }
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
