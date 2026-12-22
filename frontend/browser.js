"use strict";
// Navigateur web, comme sur le téléphone : un écran de l'appli. Sur cet écran, l'en-tête de Tivicast devient la barre du
// navigateur (accueil ou retour, suivant, recharger, l'adresse, le favori) ; le rail de gauche, le choix de la télé et le
// partage restent. Dessous : l'accueil du navigateur (mes sites, sites gratuits à essayer, favoris), ou le site ouvert.
// Sous Linux, le site s'affiche dans une vue web posée par la fenêtre sur la zone #webarea (cmd/tivicast-window/
// web_linux.go), qui reste chargée quand on change d'écran ; la page lui donne sa place, et la cache quand un menu ou une
// fenêtre de l'appli doit passer dessus. En bas : « Épisode N », et le bouton des vidéos repérées pour les lire sur la
// télé. Une vidéo du site ne se lit jamais dans la fenêtre : lancée, elle est mise en pause (sniff.js) et l'appli
// propose, comme pour un fichier du PC, de la lire sur la télé ou avec le lecteur vidéo de l'ordinateur.

const B = { home: null, menu: null };
// W : la vue du site. st : son état, envoyé par la fenêtre (webState).
// hold : la page dont une vidéo a été lancée (et mise en pause), pour le bandeau « Où regarder cette vidéo ? » ; closed :
// fermé par l'utilisateur ; drmClosed : pages dont le message « vidéo protégée » a été fermé (il ne revient pas). player : le lecteur vidéo du PC (/api/players), lu une fois par bandeau.
// miss : la page où le bandeau dit « Vidéo pas encore repérée » ; missSeen : combien de fois il l'a dit, par page ;
// muted : sites où l'utilisateur ne veut plus le voir (« Ne plus afficher pour ce site », gardé par le programme) ;
// search : l'attente d'une vidéo, sans télé choisie ; ytSeen : vidéos YouTube dont on a déjà dit qu'elles ne partent pas.
const W = { embedded: null, st: { open: false, found: [] }, list: false, editing: false, placed: "", auto: null, done: new Set(), tap: false,
  hold: "", closed: false, drmClosed: new Set(), player: null, sent: "", miss: "", missSeen: new Map(), muted: new Set(), search: null, ytSeen: new Set() };
// Couleurs des tuiles de sites : celles du téléphone, tirées du nom du site (toujours la même pour un site).
const SITE_COLORS = ["#2e6f8e", "#7a3e9d", "#2f8f6b", "#b5523b", "#3a5ba0", "#8e6a2e", "#9c2f5a"];
const MORE = "M12 8a2 2 0 1 0 0-4 2 2 0 0 0 0 4zm0 2a2 2 0 1 0 0 4 2 2 0 0 0 0-4zm0 6a2 2 0 1 0 0 4 2 2 0 0 0 0-4z";
const SEARCH = "M15.500 14h-.8l-.3-.3A6.500 6.500 0 1 0 9.500 16a6.500 6.500 0 0 0 4.200-1.600l.3.3v.8l5 5 1.500-1.500zm-6 0a4.500 4.500 0 1 1 0-9 4.500 4.500 0 0 1 0 9z";
// Icônes de la barre (celles du téléphone, Material arrondi).
const WEB_ICONS = {
  home: "M10 20v-6h4v6h5v-8h3L12 3 2 12h3v8z",
  back: "M20 11H7.830l5.590-5.590L12 4l-8 8 8 8 1.410-1.410L7.830 13H20z",
  forward: "M12 4l-1.410 1.410L16.170 11H4v2h12.170l-5.580 5.590L12 20l8-8z",
  reload: "M17.650 6.350A7.950 7.950 0 0 0 12 4a8 8 0 1 0 7.730 10h-2.080A6 6 0 1 1 12 6c1.660 0 3.140.69 4.220 1.780L13 11h7V4z",
  star: "M12 17.270 18.180 21l-1.640-7.030L22 9.240l-7.190-.61L12 2 9.190 8.630 2 9.240l5.460 4.730L5.820 21z",
  starOff: "M22 9.240l-7.190-.62L12 2 9.190 8.630 2 9.240l5.460 4.730L5.820 21 12 17.270 18.180 21l-1.630-7.030zM12 15.400l-3.760 2.270 1-4.280-3.320-2.880 4.380-.38L12 6.100l1.710 4.040 4.380.38-3.320 2.880 1 4.280z",
  close: "M19 6.410 17.590 5 12 10.590 6.410 5 5 6.410 10.590 12 5 17.590 6.410 19 12 13.410 17.590 19 19 17.590 13.410 12z",
  cast: "M1 18v3h3a3 3 0 0 0-3-3zm0-4v2a5 5 0 0 1 5 5h2a7 7 0 0 0-7-7zm0-4v2a9 9 0 0 1 9 9h2c0-6.080-4.930-11-11-11zm20-7H3a2 2 0 0 0-2 2v3h2V5h18v14h-7v2h7a2 2 0 0 0 2-2V5a2 2 0 0 0-2-2z",
  stream: "M20.380 8.570l-1.230 1.850a8 8 0 0 1-.220 7.580H5.070A8 8 0 0 1 15.580 6.850l1.850-1.230A10 10 0 0 0 3.350 19a2 2 0 0 0 1.720 1h13.850a2 2 0 0 0 1.740-1 10 10 0 0 0-.27-10.440zm-9.790 6.840a2 2 0 0 0 2.830 0l5.660-8.490-8.490 5.660a2 2 0 0 0 0 2.830z",
  movie: "M18 4l2 4h-3l-2-4h-2l2 4h-3l-2-4H8l2 4H7L5 4H4a2 2 0 0 0-2 2v12a2 2 0 0 0 2 2h16a2 2 0 0 0 2-2V4z",
  block: "M12 2a10 10 0 1 0 0 20 10 10 0 0 0 0-20zM4 12a8 8 0 0 1 12.900-6.320L5.680 16.900A7.900 7.900 0 0 1 4 12zm8 8a7.900 7.900 0 0 1-4.900-1.680L18.320 7.100A8 8 0 0 1 12 20z",
  touch: "M9 11.240V7.500a2.500 2.500 0 0 1 5 0v3.740c1.210-.81 2-2.180 2-3.740a4.500 4.500 0 0 0-9 0c0 1.560.79 2.930 2 3.740zm9.840 4.630-4.540-2.260a1.300 1.300 0 0 0-.54-.11H13v-6a1.500 1.500 0 0 0-3 0v10.740l-3.440-.72a1.110 1.110 0 0 0-1.040.31L4.760 18.600l4.940 4.940c.27.27.65.440 1.060.44h6.790c.75 0 1.330-.55 1.440-1.280l.75-5.270a1.500 1.500 0 0 0-.9-1.560z",
  error: "M11 15h2v2h-2zm0-8h2v6h-2zm1-5a10 10 0 1 0 0 20 10 10 0 0 0 0-20zm0 18a8 8 0 1 1 0-16 8 8 0 0 1 0 16z",
  offline: "M23.640 7c-.45-.34-4.930-4-11.640-4-1.500 0-2.890.19-4.150.48L18.180 13.800 23.640 7zm-6.600 8.220L3.270 1.440 2 2.720l2.050 2.060C1.910 5.760.590 6.820.36 7l11.630 14.490.01.01.01-.01 3.900-4.860 3.320 3.320 1.270-1.270-3.460-3.460z",
  shield: "M12 2 4 5v6.090c0 5.050 3.410 9.760 8 10.910 4.590-1.150 8-5.860 8-10.910V5zm3.500 12.090-1.410 1.410L12 13.410 9.910 15.500 8.500 14.090 10.590 12 8.500 9.910 9.910 8.500 12 10.590l2.090-2.090 1.410 1.410L13.410 12z",
};

// openBrowser : sans adresse, l'écran du navigateur ; avec une adresse, ce site.
async function openBrowser(url = "") {
  if (kidNow()) return; // profil enfant : sans navigateur, comme le téléphone
  go("browser");
  if (!url) return;
  await webReady();
  if (!W.embedded) return fetch("/window/browser", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ url }) });
  W.list = false;
  W.st = { ...W.st, open: true, url, problem: null, found: [], popup: "" };
  drawBrowser();
  return webPost("open", { URL: url });
}

// browseTo : ce qui est tapé dans la barre ; un site, sinon une recherche (comme le téléphone).
function browseTo(text) {
  const t = text.trim();
  if (!t) return;
  openBrowser(/^https?:\/\//i.test(t) ? t : !t.includes(" ") && t.includes(".") ? "https://" + t : "https://duckduckgo.com/?q=" + encodeURIComponent(t));
}

// La fenêtre dit si elle sait poser le site dans l'écran (Linux), et où en est la page.
function webReady() {
  return webReady.p ||= fetch("/window/web").then(r => r.json()).then(j => { W.embedded = !!j.embedded; if (j.state) W.st = j.state; })
    .catch(() => { W.embedded = false; });
}
const webPost = (what, body) => fetch("/window/web/" + what, { method: "POST", body: body === undefined ? undefined : JSON.stringify(body) }).catch(() => {});
const webDo = what => webPost("do/" + what);
// Revenir d'un site par la barre ajoutée au site (Windows, macOS) ouvre directement cet écran.
addEventListener("DOMContentLoaded", () => {
  if (location.hash.startsWith("#browser")) { view = "browser"; history.replaceState(null, "", location.pathname); }
  webReady().then(() => { if (view === "browser" && S) drawBrowser(); });
});

// webState : l'état de la page, envoyé par la fenêtre à chaque changement.
function webState(st) {
  const before = W.st;
  W.st = st;
  if (!st.open) W.list = false;
  if (pageKey(st.url) !== pageKey(before.url)) W.hold = "";
  // Vidéo lancée dans la page (et mise en pause) : avec une télé choisie, elle y part toute seule, comme sur le
  // téléphone, et la barre « En cours » suffit ; sinon, le bandeau « Où regarder cette vidéo ? ».
  if (st.played > (before.played || 0)) onPlayed();
  if (st.url !== before.url) W.tap = false;
  if (view === "browser") updateBrowser();
}
// webKey : un raccourci tapé dans le site.
function webKey(what) {
  if (what === "address") { const i = $("webaddress"); if (i) { i.focus(); i.select(); } }
  if (what === "escape" && W.list) { W.list = false; updateBrowser(); }
}

// ---------------------------------------------------------------- épisode suivant (mêmes règles que le téléphone)
// Un numéro d'épisode dans l'adresse (« …/episode-12 », « ?ep=12 », « …-1-4/ ») et l'adresse du suivant.
// explicit : le mot « épisode » (ou ep=) y est, pas seulement un nombre à la fin.
function nextEpisode(url) {
  const cut = url.search(/[?#]/), end = cut < 0 ? url.length : cut, path = url.slice(0, end), rest = url.slice(end);
  const build = (at, digits) => {
    const n = +digits;
    if (!n || (n >= 1900 && n <= 2100)) return null; // une année, pas un épisode
    return { number: n, next: url.slice(0, at) + String(n + 1).padStart(digits.length, "0") + url.slice(at + digits.length), explicit: true };
  };
  let m = /([?&](?:ep|episode|e)=)(\d{1,4})(?!\d)/i.exec(rest);
  if (m) return build(end + m.index + m[1].length, m[2]);
  const after = Math.max(0, path.indexOf("/", path.indexOf("://") + 3)), p = path.slice(after);
  const named = [...p.matchAll(/(?<![a-z])(?:episode|episodio|épisode|folge|ep|e)[-_ ./]?(\d{1,4})(?!\d)/gi)].pop();
  if (named) return build(after + named.index + named[0].length - named[1].length, named[1]);
  m = /[-_](\d{1,2})[-_](\d{1,2})\/?$/.exec(p);
  if (m) {
    const n = +m[1], of = +m[2];
    if (n >= 1 && n <= of && of >= 2 && of <= 99) {
      const e = build(after + m.index + 1, m[1]);
      if (!e || n === of) return e && { ...e, next: "" }; // dernière partie : pas de suivant
      // Identifiant qui porte aussi le numéro de partie (Arte : « 130430-001-A » → « 130430-002-A »).
      e.next = e.next.replace(/\/(\d{4,})-(\d{3})-([A-Z])\//, (all, id, k, l) => +k === n ? `/${id}-${String(n + 1).padStart(3, "0")}-${l}/` : all);
      return e;
    }
  }
  m = /[-_/](\d{1,4})(?=(?:[-_/.](?:vostfr|vf|vo|fr|en|sub|dub|hd|html?|php))*\/?$)/i.exec(p);
  return m ? { ...build(after + m.index + 1, m[1]), explicit: false } : null;
}

// ---------------------------------------------------------------- lecture sur la télé
// Les vidéos de moins d'une minute (pubs, aperçus) ne sont pas proposées : personne ne veut les caster.
const webVideos = () => (W.st.found || []).filter(f => !(f.dur > 0 && f.dur < 60));
const pageKey = u => (u || "").split("#")[0];

// webPlay : sur la télé choisie, ou (here, ou sans télé) dans le lecteur vidéo du PC, comme une chaîne (relais,
// en-têtes de la page).
async function webPlay(f, here = !S.tv) {
  W.list = false;
  W.auto = null;
  const key = pageKey(W.st.url);
  W.done.add(key);
  updateBrowser();
  toast(T.browser.sending);
  try {
    const r = await fetch("/window/web/play", { method: "POST", body: JSON.stringify({ URL: f.url, Here: here }) });
    const j = await r.json();
    toast(j.text || T.browser.failed);
    if (!j.ok) { W.done.delete(key); holdShow(); }
    else if (W.hold) { W.closed = true; updateBrowser(); } // parti : la barre « En cours » prend le relais
    if (j.code === "lecteur_a_choisir") openWith(null, null, true, () => { W.player = null; webPlay(f, true); });
    if (j.code === "lecteur_absent") { W.player = { name: "", none: true }; updateBrowser(); }
  } catch { toast(T.browser.failed); W.done.delete(key); holdShow(); }
}

// Une vidéo lancée dans la page, une télé choisie : elle part sur la télé dès qu'elle est repérée (comme le téléphone).
// Déjà envoyée depuis cette page : on laisse regarder dans la page (pas de boucle).
// Rend vrai si l'envoi automatique part, est en route, ou est déjà parti de cette page (le lecteur du site relance
// souvent la lecture plusieurs fois : pas de bandeau en plus de la barre « En cours »).
function userPlayed() {
  if (W.auto) return true;
  if (!S || !S.tv) return false;
  if (W.done.has(pageKey(W.st.url))) return true;
  armAuto(15000, false);
  return true;
}
// onPlayed : une vidéo vient d'être lancée dans la page (et mise en pause). YouTube : rien ne sera repéré, on le dit
// tout de suite, une fois par vidéo (comme le téléphone). Sinon, avec une télé choisie, elle y part toute seule ; sans
// télé, le bandeau « Où regarder cette vidéo ? », qui dit au bout de 15 s si rien n'a été trouvé.
function onPlayed() {
  const key = pageKey(W.st.url);
  if (isYouTube(W.st.url)) {
    if (!W.ytSeen.has(key)) { W.ytSeen.add(key); W.hold = key; W.miss = ""; W.closed = false; updateBrowser(); }
    return;
  }
  if (userPlayed()) return;
  holdShow();
  if (!webVideos().length) missWatch(15000, false);
}
// holdShow : le bandeau pour la page affichée (rien n'est parti tout seul, ou l'envoi a échoué).
function holdShow() {
  W.hold = pageKey(W.st.url);
  W.miss = "";
  W.closed = W.drmClosed.has(W.hold) && W.st.drm && !webVideos().length;
  updateBrowser();
}
// missWatch : attend une vidéo repérée (sans rien lancer : le bandeau propose alors ses choix) ; rien à temps : le dire.
function missWatch(ms, manual) {
  const key = pageKey(W.st.url), w = W.search = { until: Date.now() + ms };
  const tick = () => {
    if (W.search !== w || pageKey(W.st.url) !== key) return;
    if (webVideos().length) { W.search = null; return updateBrowser(); }
    if (Date.now() > w.until) { W.search = null; return missShow(manual); }
    setTimeout(tick, 400);
  };
  tick();
}
// missShow : « Vidéo pas encore repérée », comme le téléphone : une seule fois par page quand la vidéo est lancée,
// toujours après « Chercher encore », jamais sur un site où l'utilisateur ne veut plus le voir.
function missShow(manual) {
  const key = pageKey(W.st.url), n = W.missSeen.get(key) || 0;
  W.hold = key;
  if (missMuted(W.st.url) || (!manual && n)) return updateBrowser();
  W.missSeen.set(key, n + 1);
  W.miss = key;
  W.closed = false;
  updateBrowser();
}
// « Chercher encore » : le lecteur du site démarre, son coupé ; une vidéo trouvée part sur la télé choisie, ou le
// bandeau propose ses choix.
function searchAgain() {
  W.miss = "";
  updateBrowser();
  webDo("nudge");
  for (const ms of [2500, 5000]) setTimeout(() => { if (W.auto || W.search) webDo("nudge"); }, ms);
  if (S.tv) armAuto(12000, true);
  else missWatch(12000, true);
}
// Le site, pour « Ne plus afficher pour ce site » : son nom sans les sous-domaines (une adresse IP telle quelle).
const siteOf = u => { const h = hostOf(u); return /^[\d.]+$|:/.test(h) ? h : h.split(".").slice(-2).join("."); };
const missMuted = u => W.muted.has(siteOf(u));
async function muteSite() {
  const site = siteOf(W.st.url);
  W.closed = true;
  W.miss = "";
  if (site) W.muted.add(site);
  updateBrowser();
  if (site) send("POST", "/api/browser/mute", { Site: site });
}
// « Signaler ce site » : un mail préparé, avec ce que le navigateur a vu sur la page (fenêtres de pub bloquées, vidéo
// protégée, vidéos repérées), comme le téléphone.
async function reportSite() {
  const st = W.st;
  W.closed = true;
  updateBrowser();
  const p = await fetch("/window/web/prefs").then(r => r.ok ? r.json() : null).catch(() => null);
  send("POST", "/api/browser/report", { URL: st.url, Blocked: st.blocked || {}, Popups: p ? !!p.popups : null, DRM: !!st.drm,
    Found: (st.found || []).map(f => ({ Host: f.host, HLS: !!f.hls, Dur: f.dur || 0 })) });
}
// armAuto : attend une vidéo repérée ; background : épisode suivant ouvert d'ici, la page d'avant ne compte pas.
function armAuto(ms, manual, from = "", here = undefined) {
  const a = W.auto = { until: Date.now() + ms, seen: 0, manual, from, at: Date.now(), shown: false };
  const tick = () => {
    if (W.auto !== a) return;
    const ready = !from || pageKey(W.st.url) !== pageKey(from);
    const best = ready ? webVideos()[0] : null;
    // Une seconde de patience après la première vidéo vue : la liste complète arrive souvent juste après.
    if (best && !a.seen) a.seen = Date.now();
    if (best && Date.now() - a.seen > 1000) return webPlay(best, here);
    // Épisode suivant : rien après 6 s, on invite à cliquer sur la vidéo, sans arrêter l'attente.
    if (from && !best && !a.shown && Date.now() - a.at > 6000) {
      a.shown = W.tap = true;
      updateBrowser();
      setTimeout(() => { W.tap = false; updateBrowser(); }, 8000);
    }
    if (Date.now() > a.until) {
      W.auto = null;
      W.tap = false;
      // Envoi automatique sans vidéo trouvée : le bandeau le dit (une fois par page) ; après « Chercher encore », toujours.
      if (manual) missShow(true);
      else if (!from) { holdShow(); return missShow(false); }
      return updateBrowser();
    }
    setTimeout(tick, 400);
  };
  tick();
}
// « Épisode 13 » : la page suivante ; si on regardait cet épisode sur la télé, la suite y part aussi.
function openNext(e) {
  const from = W.st.url, follow = S.tv && W.done.has(pageKey(from));
  openBrowser(e.next);
  if (follow) {
    armAuto(25000, false, from);
    // Beaucoup de lecteurs ne chargent la vidéo qu'à la lecture : on la lance dans la page (son coupé).
    for (const d of [2000, 3500, 5000, 7000, 10000, 15000, 20000]) setTimeout(() => { if (W.auto && !webVideos().length) webDo("nudge"); }, d);
  }
}

// webResume : « Reprendre » une vidéo vue dans le navigateur (accueil, fiche d'une série) : sa page se rouvre ici et sa
// vidéo repart dès qu'elle est repérée, sur la télé choisie ou dans le lecteur du PC (here), comme l'épisode suivant ;
// introuvable, le bandeau « Où regarder cette vidéo ? » prend le relais.
function webResume(url, here) {
  if (!url || kidNow()) return; // profil enfant : sans navigateur
  closeSheet();
  const from = W.st.open && pageKey(W.st.url) !== pageKey(url) ? W.st.url : "";
  W.done.delete(pageKey(url));
  openBrowser(url);
  armAuto(25000, false, from, here);
  for (const d of [2000, 3500, 5000, 7000, 10000, 15000, 20000]) setTimeout(() => { if (W.auto && !webVideos().length) webDo("nudge"); }, d);
}

// ---------------------------------------------------------------- où regarder la vidéo lancée
// Le lecteur vidéo du PC, celui que Tivicast prend pour une adresse (internal/system/stream.go : celui choisi, sinon le
// premier installé ; jamais le programme par défaut, qui serait le navigateur).
async function webPlayer() {
  const { current, players: list } = await players();
  const p = list.find(x => x.id === current && x.id !== "system") || list.find(x => x.id !== "system" && x.name !== "Windows Media Player");
  W.player = { name: p ? p.name : "", none: !p };
  updateBrowser();
}
const isYouTube = u => /(^|\.)(youtube\.com|youtube-nocookie\.com|youtu\.be)$/i.test(hostOf(u));
const openMine = () => webPost("outside", { URL: W.st.url });

// holdNote : le bandeau, en haut de la page, après une vidéo lancée. Les mêmes choix que pour un fichier du PC : la
// télé, ou le lecteur vidéo de l'ordinateur ; le navigateur habituel seulement en repli (pas de lecteur, YouTube, pas
// encore de vidéo trouvée). Vidéo protégée par le site : rien à envoyer, l'appli du site sait le faire.
function holdNote(list) {
  const t = T.browser, st = W.st, best = list[0];
  const link = el("button", { type: "button", class: "web-link", onclick: openMine }, t.openMine);
  const mute = el("button", { type: "button", class: "web-link", onclick: muteSite }, t.missMute);
  const close = webIconButton(WEB_ICONS.close, t.close, () => { W.closed = true; updateBrowser(); });
  const note = (...rows) => el("div", { class: "web-note", role: "status" }, el("div", { class: "grow" }, ...rows), close);
  // YouTube : rien ne part d'ici ; la vidéo s'ouvre dans le navigateur du PC (le bouton d'envoi de YouTube y marche).
  if (isYouTube(st.url)) return note(el("p", {}, el("b", {}, t.youtubeTitle)), el("p", { class: "web-note-body" }, t.youtubeBody),
    el("div", { class: "web-note-actions" }, button(t.youtubeOpen, () => { W.closed = true; updateBrowser(); openMine(); }, "main")));
  // Rien de repéré sur un site où l'utilisateur ne veut plus de message : pas de bandeau (il revient avec une vidéo).
  if (!best && missMuted(st.url)) return "";
  if (st.drm && !best) return el("div", { class: "web-note", role: "status" },
    el("div", { class: "grow" }, el("p", {}, t.drmBody(webHost(st.url))), el("div", { class: "web-note-links" }, link, mute)),
    webIconButton(WEB_ICONS.close, t.close, () => { W.closed = true; W.drmClosed.add(pageKey(st.url)); updateBrowser(); }));
  // Rien de repéré à temps : chercher encore, nous signaler le site, ou ne plus le dire sur ce site.
  if (!best && W.miss === pageKey(st.url)) return note(el("p", {}, el("b", {}, t.missTitle)), el("p", { class: "web-note-body" }, t.missBody),
    el("div", { class: "web-note-actions" }, button(t.missRetry, searchAgain, "main"), button(t.missReport, reportSite)),
    el("div", { class: "web-note-links" }, link, mute));
  if (!W.player) { W.player = { name: "", none: false, loading: true }; webPlayer(); }
  const pc = best && !W.player.none && !W.player.loading;
  const buttons = [];
  if (best) {
    const tv = chosenTV();
    if (tv) buttons.push(el("button", { type: "button", class: "main", onclick: () => webPlay(best, false) }, icon(CAST), T.menu.playOn(tv.name)));
    else for (const x of (S.tvs || []).filter(x => x.online).slice(0, 2))
      buttons.push(el("button", { type: "button", class: "main", onclick: async () => { if (await send("POST", "/api/tv", { id: x.id })) webPlay(best, false); } },
        icon(CAST), T.menu.playOn(x.name)));
  }
  if (pc) buttons.push(button(W.player.name ? t.openIn(W.player.name) : T.nowPlaying.onPc, () => webPlay(best, true), buttons.length ? "" : "main"));
  return el("div", { class: "web-note", role: "status" },
    el("div", { class: "grow" }, el("p", {}, t.holdTitle),
      buttons.length ? el("div", { class: "web-note-actions" }, ...buttons) : "",
      !best || W.player.none ? link : ""),
    close);
}

// ---------------------------------------------------------------- la barre du navigateur, dans l'en-tête
const webHost = u => { try { return new URL(u).hostname.replace(/^www\./, ""); } catch { return u || ""; } };
function webIconButton(d, label, onclick, cls = "") {
  const b = el("button", { type: "button", class: "web-ic " + cls, title: label, onclick }, icon(d));
  b.setAttribute("aria-label", label);
  return b;
}

// La barre est faite une fois, puis suit l'état : l'adresse en cours de saisie n'est jamais effacée.
function drawWebBar() {
  const t = T.browser, st = W.st, open = st.open && !!st.url;
  let bar = $("webbar");
  if (!bar || bar.lang !== S.lang) {
    if (bar) bar.remove();
    bar = el("div", { id: "webbar" });
    bar.lang = S.lang;
    $("title").after(bar);
    const input = el("input", { id: "webaddress", type: "text", spellcheck: false, autocomplete: "off", placeholder: t.hint });
    input.setAttribute("aria-label", t.hint);
    const clear = webIconButton(WEB_ICONS.close, t.clear, () => { input.value = ""; clear.hidden = true; input.focus(); }, "web-clear");
    // Comme dans tout navigateur : cliquer dans la barre sélectionne toute l'adresse, taper la remplace.
    let fresh = false;
    input.addEventListener("mousedown", () => { fresh = document.activeElement !== input; });
    input.addEventListener("mouseup", e => { if (fresh) { e.preventDefault(); input.select(); } fresh = false; });
    input.addEventListener("focus", () => {
      if (!W.editing) { W.editing = true; input.value = W.st.open ? W.st.url || "" : ""; }
      input.select();
      clear.hidden = !input.value;
    });
    input.addEventListener("input", () => { clear.hidden = !input.value; });
    input.addEventListener("blur", () => setTimeout(() => {
      if (document.activeElement === input || document.activeElement === clear) return;
      W.editing = false;
      drawWebBar();
    }, 150));
    input.addEventListener("keydown", e => { if (e.key === "Escape") { W.editing = false; input.blur(); drawWebBar(); } });
    bar.form = el("form", { class: "web-pill", onsubmit: e => { e.preventDefault(); W.editing = false; input.blur(); browseTo(input.value); } },
      icon(SEARCH), input, clear);
    bar.input = input;
    bar.clear = clear;
    bar.nav = el("div", { class: "web-nav" });
    bar.star = el("div", { class: "web-nav" });
    bar.progress = el("div", { class: "web-progress" });
    bar.more = webIconButton(MORE, t.menu, () => webMenu(bar.more));
    bar.more.setAttribute("aria-haspopup", "menu");
    bar.append(el("h1", { class: "web-title" }, ...logoTitle(T.head.browser)), bar.nav, bar.form, bar.star, el("div", { class: "web-nav" }, bar.more), bar.progress);
  }
  if (!W.editing) { bar.input.value = open ? webHost(st.problem ? st.problem.url : st.url) : ""; bar.clear.hidden = true; }
  // Accueil du navigateur quand une page est ouverte (comme le téléphone) ; Retour aussi, faute de geste « retour » sur
  // un PC (et sur l'accueil, Retour ramène à la page qu'on avait quittée).
  bar.nav.replaceChildren(
    !open || st.back ? webIconButton(WEB_ICONS.back, t.back, () => webDo("back"), st.back ? "" : "off") : "",
    open ? webIconButton(WEB_ICONS.home, t.home, () => { W.editing = false; webDo("home"); W.st = { ...W.st, open: false, url: "", found: [] }; drawBrowser(); }) : "",
    st.forward ? webIconButton(WEB_ICONS.forward, t.forward, () => webDo("forward")) : "",
    webIconButton(WEB_ICONS.reload, t.reload, () => webDo("reload"), open ? "" : "off"));
  const fav = open && !st.problem && isFavorite(st.url);
  bar.star.replaceChildren(open && !st.problem ? webIconButton(fav ? WEB_ICONS.star : WEB_ICONS.starOff, fav ? t.favRemove : t.favAdd, () => toggleFavorite(!fav), fav ? "on" : "") : "");
  bar.progress.hidden = !open || !st.loading || st.progress >= 1;
  bar.progress.style.setProperty("--p", Math.max(.05, st.progress || 0));
}

// webMenu : le menu « ⋮ » de la barre, les réglages du navigateur (cmd/tivicast-window/webprefs.go) : bloquer les
// fenêtres de pub, effacer les cookies des sites ; et, une page ouverte, copier son adresse ou l'ouvrir dans le
// navigateur du PC.
async function webMenu(from) {
  const t = T.browser, st = W.st, open = st.open && !!st.url && !st.problem;
  const p = await fetch("/window/web/prefs" + (open ? "?site=" + encodeURIComponent(st.url) : "")).then(r => r.ok ? r.json() : null).catch(() => null);
  const r = from.getBoundingClientRect(), rtl = document.documentElement.dir === "rtl";
  ctxMenu([
    p ? [t.blockPopups, () => webPost("prefs", { Popups: !p.popups }), !!p.popups] : null,
    // Ce site seulement : sur Arte, Plex, ARD et ZDF, les pubs sont laissées tant qu'on ne le demande pas.
    p && p.site ? [t.blockAds, () => webPost("prefs", { Site: st.url, Block: !p.siteBlock }), !!p.siteBlock] : null,
    p && p.clear ? [t.clearCookies, () => ask(t.clearAsk, t.clear, async () => {
      const ok = await fetch("/window/web/clear", { method: "POST" }).then(x => x.ok).catch(() => false);
      toast(ok ? t.cleared : T.error);
    })] : null,
    "-",
    open ? [t.copyAddress, async () => toast(await copy(st.url) ? t.copied : T.error)] : null,
    open ? [t.openOutside, () => webPost("outside", { URL: st.url })] : null,
  ], rtl ? r.right : r.left, r.bottom + 6, from);
}

function isFavorite(url) {
  const k = pageKey(url);
  return !!(B.home && (B.home.favorites || []).some(f => pageKey(f.url) === k));
}
async function toggleFavorite(on) {
  const st = W.st;
  if (await send("POST", "/api/browser/favorites", { URL: pageKey(st.url), Title: shortTitle(st.title, webHost(st.url)), Icon: st.icon, Image: st.image, Remove: !on })) {
    toast(on ? T.browser.favAdd : T.browser.favRemove);
    loadBrowserHome();
  }
}

// ---------------------------------------------------------------- l'écran
async function loadBrowserHome() {
  const h = await send("GET", "/api/browser/home");
  if (!h) return;
  B.home = h;
  W.muted = new Set(h.muted || []);
  if (view === "browser") W.st.open ? drawWebBar() : drawBrowser();
}

function renderBrowser(force) {
  if (force || !B.home) loadBrowserHome();
  if (force || !drawn.startsWith("browser|" + S.lang + "|")) drawBrowser();
}

function drawBrowser() {
  drawn = "browser|" + S.lang + "|";
  closeSiteMenu();
  document.body.classList.toggle("web-open", !!W.st.open);
  drawWebBar();
  if (W.st.open) {
    const area = el("div", { id: "webarea" });
    $("main").replaceChildren(el("div", { class: "web" },
      el("div", { class: "web-notes", id: "webnotes" }),
      el("div", { class: "web-mid" }, area, el("aside", { class: "web-list", id: "weblist" })),
      el("div", { class: "web-foot", id: "webfoot" })));
    webWatch(area);
    return updateBrowser();
  }
  $("main").replaceChildren(startPage());
  webPlace();
}

// updateBrowser : ce qui suit l'état de la page, sans refaire l'écran (la vue du site reste où elle est).
function updateBrowser() {
  if (view !== "browser" || !T) return;
  if (!!W.st.open !== document.body.classList.contains("web-open") || (W.st.open && !$("webarea"))) return drawBrowser();
  drawWebBar();
  if (!W.st.open) return webPlace();
  const t = T.browser, st = W.st, list = st.problem ? [] : webVideos();
  // En haut de la page : fenêtre de pub bloquée, « Clique sur la vidéo », où regarder la vidéo lancée.
  const notes = [];
  if (W.tap) notes.push(el("div", { class: "web-chip main-chip", role: "status" }, icon(WEB_ICONS.touch), t.clickToPlay));
  if (st.popup) notes.push(el("div", { class: "web-chip" }, icon(WEB_ICONS.block), el("span", {}, t.popupBlocked),
    button(t.popupOpen, () => webDo("popup"), "quiet")));
  if (W.hold && W.hold === pageKey(st.url) && !W.closed && !st.problem) notes.push(holdNote(list));
  else W.player = null;
  $("webnotes").replaceChildren(...notes);
  // La page n'a pas pu s'ouvrir : à la place d'un écran noir, ce qui se passe et quoi faire.
  const area = $("webarea");
  area.replaceChildren(...(st.problem ? [problemPanel(st.problem)] : []));
  // Les vidéos de la page, à droite du site (la page reste visible à côté).
  const aside = $("weblist");
  aside.hidden = !W.list || !list.length;
  if (!aside.hidden) aside.replaceChildren(
    el("div", { class: "web-list-head" }, el("h2", {}, t.sheetTitle), webIconButton(WEB_ICONS.close, t.close, () => { W.list = false; updateBrowser(); })),
    el("p", { class: "soft small" }, t.sheetHint),
    ...list.map((f, i) => el("button", { type: "button", class: "web-video", title: f.url, onclick: () => webPlay(f) },
      el("span", { class: "web-badge" }, icon(f.hls ? WEB_ICONS.stream : WEB_ICONS.movie)),
      el("span", { class: "web-video-text" },
        el("span", { class: "web-video-name" }, el("b", {}, f.label || f.host), f.dur ? el("em", {}, f.dur < 0 ? t.live : webDuration(f.dur)) : ""),
        el("span", { class: "small soft" }, [f.q ? t.autoQuality(f.q) + (f.h ? ` · ${f.h}p` : "") : f.h ? f.h + "p" : f.hls ? "HLS" : "MP4/WebM",
          f.host, i === 0 ? t.best : ""].filter(Boolean).join(" · "))),
      icon(WEB_ICONS.cast))));
  // En bas : « Épisode 13 » à gauche, « 3 vidéos » à droite (comme les boutons du téléphone).
  const ep = nextEpisode(st.url || "");
  $("webfoot").replaceChildren(
    ep && ep.next && (ep.explicit || list.length) ? el("button", { type: "button", class: "web-fab soft-fab", onclick: () => openNext(ep) },
      icon(WEB_ICONS.forward), t.nextEpisode(ep.number + 1)) : el("p", { class: "soft small web-hint" }, list.length ? "" : t.none),
    el("span", { class: "grow" }),
    list.length ? el("button", { type: "button", class: "web-fab", onclick: () => { W.list = !W.list; updateBrowser(); } },
      icon(WEB_ICONS.cast), t.found(list.length)) : "");
  webPlace();
}

// « 25 min », « 1 h 32 », « 0:12 ».
const webDuration = d => d < 60 ? "0:" + String(Math.round(d)).padStart(2, "0") : minutes(Math.round(d / 60));

function problemPanel(p) {
  const t = T.browser, host = webHost(p.url);
  const [title, body, ic] = {
    offline: [t.errOffline, t.errOfflineBody, WEB_ICONS.offline],
    notfound: [t.errNotFound, t.errNotFoundBody(host), WEB_ICONS.error],
    timeout: [t.errTimeout, host, WEB_ICONS.error],
    ssl: [t.errSsl, t.errSslBody(host) + " " + t.errSslHint, WEB_ICONS.shield],
    blank: [t.blank, host, WEB_ICONS.error],
  }[p.kind] || [t.errGeneric, host, WEB_ICONS.error];
  return el("section", { class: "web-problem", role: "alert" },
    icon(ic, "icon big-icon"), el("h2", {}, title), el("p", { class: "soft" }, body),
    el("div", { class: "web-problem-actions" },
      el("button", { type: "button", class: "main big", onclick: () => webDo("retry") }, icon(WEB_ICONS.reload), t.retry),
      p.kind !== "offline" ? button(t.openOutside, () => webPost("outside", { URL: p.url })) : ""),
    button(t.backHome, () => { webDo("home"); W.st = { ...W.st, open: false, url: "", problem: null }; drawBrowser(); }, "quiet"));
}

// ---------------------------------------------------------------- la place du site
// La vue du site est posée par la fenêtre sur #webarea. Quand un menu, une fenêtre de l'appli ou l'écran « En cours »
// doit passer dessus, la vue se cache et la page montre à sa place un fond uni avec le nom du site (pas d'image du site :
// la capture faisait planter la page) ; elle se cache aussi quand on quitte l'écran (le site reste chargé).
function webPlace() {
  if (!W.embedded) return;
  const a = $("webarea");
  const here = view === "browser" && W.st.open && !W.st.problem && a && a.isConnected;
  const over = here && (document.querySelector("dialog[open], .options, .profile-menu") || document.body.classList.contains("playing-open"));
  if (a) {
    a.classList.toggle("covered", !!over);
    a.dataset.title = over ? shortTitle(W.st.title, webHost(W.st.url)) : "";
  }
  if (here && !over) {
    const r = a.getBoundingClientRect();
    webRect({ X: r.left, Y: r.top, W: r.width, H: r.height, Show: true });
  } else webRect({ Show: false });
}
function webRect(q) {
  const key = JSON.stringify(q);
  W.shown = !!q.Show;
  if (key === W.placed) return;
  W.placed = key;
  webPost("rect", q);
}
let webSoon = 0;
const webLater = () => { if (!webSoon) webSoon = requestAnimationFrame(() => { webSoon = 0; webPlace(); }); };
function webWatch(area) {
  webWatch.size ||= new ResizeObserver(webLater);
  webWatch.size.disconnect();
  webWatch.size.observe(area);
}
new MutationObserver(webLater).observe(document.body, { subtree: true, childList: true, attributes: true, attributeFilter: ["open", "class", "data-view", "hidden"] });
addEventListener("resize", webLater);
// Raccourcis d'un navigateur, quand on est dans l'appli (dans le site, sniff.js les transmet).
addEventListener("keydown", e => {
  if (view !== "browser") return;
  const k = e.key, c = e.ctrlKey || e.metaKey;
  if (c && (k === "l" || k === "L")) { e.preventDefault(); webKey("address"); }
  else if (!W.st.open) return;
  else if (k === "F5" || (c && (k === "r" || k === "R"))) { e.preventDefault(); webDo("reload"); }
  else if (e.altKey && k === "ArrowLeft") webDo("back");
  else if (e.altKey && k === "ArrowRight") webDo("forward");
  else if (k === "Escape" && W.list) webKey("escape");
});

// ---------------------------------------------------------------- l'accueil du navigateur
function startPage() {
  const h = B.home, t = T.browser;
  const page = el("div", { class: "browser-home" });
  if (!h) return page;
  const favs = h.favorites || [];
  const sites = favs.filter(f => isSitePage(f.url)), pages = favs.filter(f => !isSitePage(f.url));
  // Mes sites d'abord (c'est l'accueil du navigateur).
  if (sites.length) page.append(el("section", { class: "browser-section" }, titled(t.mySites), el("div", { class: "grid sites" }, ...sites.map(siteTile))));
  // Des sites gratuits et légaux à essayer (ceux pas encore dans « Mes sites »), tant qu'on en a peu.
  if (sites.length < 6) {
    const known = sites.map(f => hostOf(f.url)), where = countries(), dismissed = new Set(h.dismissed || []);
    const list = h.starters.filter(s => !dismissed.has(s.host) && !known.some(k => k.endsWith(s.host)) &&
      (!s.countries || s.countries.some(c => where.has(c)))).sort((a, b) => !a.countries - !b.countries);
    if (list.length) page.append(el("section", { class: "browser-section" }, el("p", { class: "soft" }, t.startSites),
      el("div", { class: "grid starters" }, ...list.map(starterCard))));
  }
  // Les séries et films suivis.
  if (pages.length) page.append(el("section", { class: "browser-section" }, titled(t.bookmarks), el("div", { class: "grid wide" }, ...pages.map(pageCard))));
  page.append(el("div", { class: "browser-empty" }, icon(SEARCH), el("h2", {}, t.startTitle), el("p", { class: "soft" }, t.startBody)));
  return page;
}

const hostOf = u => { try { return new URL(u).hostname.replace(/^www\./, "").toLowerCase(); } catch { return ""; } };

// Couleur d'un site : même calcul que le téléphone (hashCode de Java sur son nom).
function siteColor(host) {
  let h = 0;
  for (let i = 0; i < host.length; i++) h = (Math.imul(31, h) + host.charCodeAt(i)) | 0;
  return SITE_COLORS[(h & 0x7fffffff) % SITE_COLORS.length];
}
const siteBrush = c => `linear-gradient(135deg, color-mix(in srgb, ${c} 85%, #15171c), color-mix(in srgb, ${c} 35%, #15171c))`;

// Un favori est un site (sa page d'accueil) ou une page de série, de film… (« Favoris »), comme sur le téléphone.
const HOME_PATHS = new Set(["", "home", "accueil", "index.html", "index.php", "fr", "en", "de", "es", "it", "pt", "nl", "pl", "play", "replay"]);
function isSitePage(url) {
  try { return HOME_PATHS.has(new URL(url).pathname.replace(/^\/+|\/+$/g, "").toLowerCase()); } catch { return true; }
}
// Nom court d'un site : « Otakubinge - Accueil » → « Otakubinge ».
const shortTitle = (title, host) => (title || "").split(/\s+[-|·•–—:]\s+/)[0].trim() || host;
// Numéro d'épisode dans l'adresse ou le titre (« …/episode-12 », « Épisode 12 », « (3/4) »).
function episodeOf(url, title) {
  const m = (url || "").match(/(?:[?&](?:ep|episode|e)=|(?<![a-z])(?:episode|episodio|épisode|folge|ep)[-_ ./]?)(\d{1,4})(?!\d)/i)
    || (title || "").match(/(?:épisode|episode|episodio|folge|ep\.?|e)\s*(\d{1,4})\b|\b\d{1,2}\s*x\s*(\d{1,3})\b/i)
    || (title || "").match(/\((\d{1,2})\s*\/\s*\d{1,2}\)/);
  const n = m && +(m[1] || m[2]);
  return n && (n < 1900 || n > 2100) ? n : 0;
}

// Pays de l'utilisateur, d'après les langues du système (« fr-FR ») : la télé publique de son pays en tête.
function countries() {
  const out = new Set();
  for (const l of navigator.languages || [navigator.language]) {
    const r = (l || "").split(/[-_]/)[1];
    if (r && r.length === 2) out.add(r.toUpperCase());
  }
  if (!out.size) {
    const byLang = { fr: "FR", de: "DE", es: "ES", it: "IT", nl: "NL", pt: "BR", pl: "PL", cs: "CZ", ro: "RO", sv: "SE", en: "GB" };
    if (byLang[S.lang]) out.add(byLang[S.lang]);
  }
  return out;
}

// siteLogo : le logo du site, sinon sa première lettre sur une pastille.
function siteLogo(host, size) {
  const box = el("span", { class: "site-logo", style: `--size:${size}px` }, el("b", {}, (host[0] || "?").toUpperCase()));
  const img = el("img", { alt: "", decoding: "async" });
  img.addEventListener("load", () => box.classList.add("on"));
  img.addEventListener("error", () => img.remove());
  img.src = "/api/browser/icon/" + encodeURIComponent(host);
  box.append(img);
  return box;
}

// Tuile de « Mes sites » : fond à la couleur du site, son logo et son nom. Clic droit ou « ⋮ » : renommer, retirer.
function siteTile(f) {
  const host = hostOf(f.url), name = shortTitle(f.title, host);
  const b = el("button", { type: "button", class: "site-tile", title: f.url, style: `background:${siteBrush(siteColor(host))}`, onclick: () => openBrowser(f.url) },
    siteLogo(host, 30), el("span", { class: "site-name" }, name));
  b.setAttribute("aria-label", name + ", " + host);
  return withMenu(b, [[T.browser.rename, () => renameFavorite(f, name)], [T.browser.favRemove, () => removeFavorite(f)]]);
}

// Site proposé : sa carte, à sa couleur, avec sa description. « ⋮ » : ne plus proposer.
function starterCard(s) {
  const b = el("button", { type: "button", class: "starter", style: `background:${siteBrush(siteColor(s.host))}`, onclick: () => openBrowser(s.url) },
    el("span", { class: "starter-head" }, siteLogo(s.host, 24), el("b", {}, s.name)),
    el("span", { class: "starter-desc" }, T.browser[s.desc] || ""));
  return withMenu(b, [[T.browser.dismiss, () => dismissStarter(s.host)]]);
}

// Page gardée en favori (série, film) : son image, son nom, l'épisode où l'on en est, sinon « Reprendre ».
function pageCard(f) {
  const host = hostOf(f.url), ep = episodeOf(f.url, f.title);
  const art = el("span", { class: "art" });
  art.append(el("span", { class: "blank" }, siteLogo(host, 44)));
  if (f.image) art.append(picture("/api/browser/image?u=" + encodeURIComponent(f.image)));
  const b = el("button", { type: "button", class: "tile wide", title: f.url, onclick: () => openBrowser(f.url) }, art,
    el("span", { class: "tile-name" }, shortTitle(f.title, host)),
    el("span", { class: "small soft" }, ep ? T.browser.episode(ep) : T.browser.resume));
  return withMenu(b, [[T.browser.rename, () => renameFavorite(f, f.title)], [T.browser.favRemove, () => removeFavorite(f)]]);
}

// withMenu : un bouton « ⋮ » au survol ; le clic droit (l'appui long au doigt) ouvre les mêmes actions (menu.js).
function withMenu(tile, actions) {
  const more = el("button", { type: "button", class: "tile-more", title: actions.filter(a => a && a !== "-").map(a => a[0]).join(" · ") }, icon(MORE));
  more.setAttribute("aria-label", more.title);
  more.addEventListener("click", e => { e.preventDefault(); e.stopPropagation(); const r = more.getBoundingClientRect(); siteMenu(actions, r.left, r.bottom + 6, more); });
  withContext(tile, () => actions);
  return el("div", { class: "menu-box" }, tile, more);
}

const siteMenu = (actions, x, y, from) => ctxMenu(actions, x, y, from || document.activeElement);
const closeSiteMenu = () => closeCtx();

async function removeFavorite(f) {
  if (await send("POST", "/api/browser/favorites", { URL: f.url, Remove: true })) loadBrowserHome();
}
async function dismissStarter(host) {
  if (await send("POST", "/api/browser/dismiss", { Host: host })) loadBrowserHome();
}
function renameFavorite(f, name) {
  const input = el("input", { type: "text", value: name, maxLength: 120 });
  const d = el("dialog", { onclose: () => d.remove() },
    el("form", { method: "dialog", class: "rename", onsubmit: async e => {
      e.preventDefault();
      d.close();
      if (input.value.trim() && await send("POST", "/api/browser/favorites", { URL: f.url, Title: input.value, Rename: true })) loadBrowserHome();
    } },
    el("h2", {}, T.browser.rename), input,
    el("div", { class: "head" }, el("span", { class: "grow" }), button(T.cancel, () => d.close(), "quiet"), el("button", { type: "submit", class: "main" }, T.browser.rename))));
  document.body.append(d);
  d.showModal();
  input.select();
}
