"use strict";
// L'Ambiance, comme sur le téléphone (AmbianceSheet, AmbianceCards, AmbianceDialogs, AmbiancePlayer) : la télé devient un
// cadre vivant (photos qui défilent ou visualiseur de la musique, l'heure, une radio). Les ambiances gardées et les idées,
// puis « Personnaliser » : photos, musique, affichage ; « Garder cette ambiance » ; la barre « Lancer sur la télé » reste
// en bas. Pendant l'ambiance : l'aperçu de ce qui passe sur la télé, le morceau, « Choisir une radio », passer, arrêter.
// Pack soutien : les mêmes verrous que le téléphone (sans lui, les idées toutes faites seulement ; « Personnaliser »
// grisé avec un cadenas, pas d'ambiances gardées). Le PC ne le vend pas : il s'ouvre quand un téléphone relié l'a
// acheté (d.pack, appris par la liaison et vérifié aussi par le programme). FFmpeg, qui fabrique la vidéo, n'est téléchargé qu'après « Télécharger ».

const A = {
  data: null, key: "", loading: false, again: false, root: null, notice: 0, seen: false, last: "", startAfter: false,
  audio: null, listening: "", listenLoading: "", previewTimer: 0, pollTimer: 0, track: "", cancelled: false, choices: null,
};
const AMB_COLOR = "#16A3B8";
const AMB = {
  sparkle: "m19 9 1.250-2.750L23 5l-2.750-1.250L19 1l-1.250 2.750L15 5l2.750 1.250zm-7.500.500L9 4 6.500 9.500 1 12l5.500 2.500L9 20l2.500-5.500L17 12zM19 15l-1.250 2.750L15 19l2.750 1.250L19 23l1.250-2.750L23 19l-2.750-1.250z",
  favorite: "M12 21.350l-1.450-1.320C5.400 15.360 2 12.280 2 8.500 2 5.420 4.420 3 7.500 3c1.740 0 3.410.810 4.500 2.090C13.090 3.810 14.760 3 16.500 3 19.580 3 22 5.420 22 8.500c0 3.780-3.400 6.860-8.550 11.540z",
  photos: "M22 16V4a2 2 0 0 0-2-2H8a2 2 0 0 0-2 2v12a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2zm-11-4 2 2.700L16 11l4 5H8zM2 6v14a2 2 0 0 0 2 2h14v-2H4V6z",
  note: "M12 3v10.550A4 4 0 1 0 14 17V7h4V3z",
  clock: "M12 2a10 10 0 1 0 0 20 10 10 0 0 0 0-20zm0 18a8 8 0 1 1 0-16 8 8 0 0 1 0 16zm.500-13H11v6l5.250 3.150.750-1.230-4.500-2.670z",
  tune: "M3 17v2h6v-2zM3 5v2h10V5zm10 16v-2h8v-2h-8v-2h-2v6zM7 9v2H3v2h4v2h2V9zm14 4v-2H11v2zm-6-4h2V7h4V5h-4V3h-2z",
  add: "M19 13h-6v6h-2v-6H5v-2h6V5h2v6h6z",
  radio: "M3.240 6.150A2 2 0 0 0 2 8v12a2 2 0 0 0 2 2h16a2 2 0 0 0 2-2V8a2 2 0 0 0-2-2H8.300l8.260-3.340L15.880 1zM7 20a3 3 0 1 1 0-6 3 3 0 0 1 0 6zm13-8h-2v-2h-2v2H4V8h16z",
  library: "M20 2H8a2 2 0 0 0-2 2v12a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V4a2 2 0 0 0-2-2zm-2 5h-3v5.500a2.500 2.500 0 1 1-1-2V5h4zM4 6H2v14a2 2 0 0 0 2 2h14v-2H4z",
  star: "M22 9.240l-7.190-.620L12 2 9.190 8.630 2 9.240l5.460 4.730L5.820 21 12 17.270 18.180 21l-1.630-7.030zM12 15.400l-3.760 2.270 1-4.280-3.320-2.880 4.380-.380L12 6.100l1.710 4.040 4.380.380-3.320 2.880 1 4.280z",
  tv: "M21 3H3a2 2 0 0 0-2 2v12a2 2 0 0 0 2 2h5v2h8v-2h5a2 2 0 0 0 2-2V5a2 2 0 0 0-2-2zm0 14H3V5h18z",
  next: "M6 18l8.500-6L6 6zm10-12v12h2V6z",
  stop: "M6 6h12v12H6z",
  play: "M8 5v14l11-7z",
  lock: "M18 8h-1V6A5 5 0 0 0 7 6v2H6a2 2 0 0 0-2 2v10a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V10a2 2 0 0 0-2-2zm-6 9a2 2 0 1 1 0-4 2 2 0 0 1 0 4zm3.100-9H8.900V6a3.100 3.100 0 0 1 6.200 0z",
  check: "M9 16.170 4.830 12l-1.420 1.410L9 19 21 7l-1.410-1.410z",
  checked: "M12 2a10 10 0 1 0 0 20 10 10 0 0 0 0-20zm-2 15-5-5 1.410-1.410L10 14.170l7.590-7.590L19 8z",
  close: "M19 6.410 17.590 5 12 10.590 6.410 5 5 6.410 10.590 12 5 17.590 6.410 19 12 13.410 17.590 19 19 17.590 13.410 12z",
  search: "M15.500 14h-.790l-.280-.270A6.500 6.500 0 1 0 9.500 16a6.470 6.470 0 0 0 4.230-1.570l.270.280v.790l5 4.990L20.490 19zm-6 0a4.500 4.500 0 1 1 0-9 4.500 4.500 0 0 1 0 9z",
  power: "M15.670 4H14V2h-4v2H8.330A1.330 1.330 0 0 0 7 5.330v15.330C7 21.400 7.600 22 8.330 22h7.330c.740 0 1.340-.600 1.340-1.330V5.330C17 4.600 16.400 4 15.670 4zM11 20v-5.500H9L13 7v5.500h2z",
  eq: "M7 18h2V6H7zm4 4h2V2h-2zm-8-8h2v-4H3zm12 4h2V6h-2zm4-8v4h2v-4z",
};
const THEME_ICONS = {
  MINE: AMB.photos, LANDSCAPES: "M14 6l-3.750 5 2.850 3.800-1.600 1.200C9.810 13.750 7 10 7 10l-6 8h22z",
  MOUNTAINS: "M14 6l-4.220 5.630 1.250 1.670L14 9.330 19 16h-8.460l-4.010-5.370L1 18h22z",
  LAKES: "M2 15c2 0 2-1 4-1s2 1 4 1 2-1 4-1 2 1 4 1 2-1 4-1v2c-2 0-2 1-4 1s-2-1-4-1-2 1-4 1-2-1-4-1-2 1-4 1zm0 4c2 0 2-1 4-1s2 1 4 1 2-1 4-1 2 1 4 1 2-1 4-1v2c-2 0-2 1-4 1s-2-1-4-1-2 1-4 1-2-1-4-1-2 1-4 1zM2 7c2 0 2-1 4-1s2 1 4 1 2-1 4-1 2 1 4 1 2-1 4-1v2c-2 0-2 1-4 1s-2-1-4-1-2 1-4 1-2-1-4-1-2 1-4 1zm0 4c2 0 2-1 4-1s2 1 4 1 2-1 4-1 2 1 4 1 2-1 4-1v2c-2 0-2 1-4 1s-2-1-4-1-2 1-4 1-2-1-4-1-2 1-4 1z",
  FORESTS: "M12 2 6 10h2.500L4 16h7v6h2v-6h7l-4.500-6H18z",
  CITIES: "M15 11V5l-3-3-3 3v2H3v14h18V11zm-8 8H5v-2h2zm0-4H5v-2h2zm0-4H5V9h2zm6 8h-2v-2h2zm0-4h-2v-2h2zm0-4h-2V9h2zm0-4h-2V5h2zm6 12h-2v-2h2zm0-4h-2v-2h2z",
  SPACE: "M12.340 2.020C6.590 1.820 2 6.420 2 12a10 10 0 0 0 18.660 4.980c-7.510-.250-12.090-8.430-8.320-14.960z",
  TEXTURES: "M19.510 3.080 3.080 19.510c.090.340.270.650.510.900.250.240.560.420.900.510L20.930 4.490a2 2 0 0 0-1.420-1.410zM11.880 3 3 11.880v2.830L14.710 3zM5 3a2 2 0 0 0-2 2v2l4-4zm14 18a2 2 0 0 0 2-2v-2l-4 4zm-9.710 0h2.830L21 12.120V9.290z",
  MUSEUM: "M12 3a9 9 0 0 0 0 18c.830 0 1.500-.670 1.500-1.500 0-.390-.150-.740-.390-1.010a1.500 1.500 0 0 1 1.120-2.490H16a5 5 0 0 0 5-5c0-4.420-4.030-8-9-8zm-5.500 9a1.500 1.500 0 1 1 0-3 1.500 1.500 0 0 1 0 3zm3-4a1.500 1.500 0 1 1 0-3 1.500 1.500 0 0 1 0 3zm5 0a1.500 1.500 0 1 1 0-3 1.500 1.500 0 0 1 0 3zm3 4a1.500 1.500 0 1 1 0-3 1.500 1.500 0 0 1 0 3z",
  MIX: "M10.590 9.170 5.410 4 4 5.410l5.170 5.170zM14.500 4l2.040 2.040L4 18.590 5.410 20 17.960 7.460 20 9.500V4zm.330 9.410-1.410 1.410 3.130 3.130L14.500 20H20v-5.500l-2.040 2.040z",
  VISUALIZER: AMB.eq,
};
const ambBrush = c => `linear-gradient(135deg, color-mix(in srgb, ${c} 85%, #15171c), color-mix(in srgb, ${c} 35%, #15171c))`;
const tA = () => T.ambiance;
const ambThemeLabel = id => tA()["theme_" + id] || id;
const ambMoodLabel = id => tA()["mood_" + id] || id;
const ambVizLabel = id => tA()["viz_" + id] || id;
const ambIcon = (d, cls = "icon") => icon(d, cls);
// « 30 s », « 1 min », « 1 min 30 », « 1 h » (ambDuration du téléphone).
const ambDuration = s => s >= 3600 ? "1 h" : s >= 60 && s % 60 === 0 ? `${s / 60} min` : s >= 60 ? `${Math.floor(s / 60)} min ${s % 60}` : `${s} s`;
const ambMegas = n => new Intl.NumberFormat(S.lang, { style: "unit", unit: "megabyte", maximumFractionDigits: 0 }).format(Math.max(1, Math.round(n / 1e6)));

// La couleur de l'ambiance réglée : celle de l'idée d'où elle vient, sinon celle d'un favori qui lui correspond.
function ambianceColor(set, d = A.data) {
  const idea = d.ideas.find(i => i.on) || d.ideas.find(i => i.theme === set.theme && i.mood === set.mood);
  if (idea) return idea.hex;
  const p = d.presets.find(p => p.theme === set.theme && p.mood === set.mood && p.hex);
  return p ? p.hex : AMB_COLOR;
}

// ---------------------------------------------------------------- données

async function loadAmbiance() {
  if (A.loading) { A.again = true; return A.data; }
  A.loading = true;
  try {
    const r = await fetch("/api/ambiance");
    if (r.ok) A.data = await r.json();
  } catch { /* on garde ce qu'on a */ } finally {
    A.loading = false;
  }
  if (A.again) { A.again = false; return loadAmbiance(); }
  return A.data;
}

const ambSend = async (method, path, body) => {
  const ok = await send(method, path, body);
  await loadAmbiance();
  drawAmbiance();
  return ok;
};
const ambSet = body => ambSend("POST", "/api/ambiance/settings", body);

// Pour l'accueil : les ambiances gardées (couleur en « #RRGGBB »).
async function ambiancePresets() {
  const d = await loadAmbiance();
  return d ? d.presets.map(p => ({ ...p, color: p.hex })) : [];
}

// openAmbiance : ouvre l'écran ; depuis un favori de l'accueil, ses réglages sont chargés (rien ne part sur la télé
// avant « Lancer sur la télé » : la télé retenue n'est peut-être pas la bonne).
async function openAmbiance(p) {
  if (p && p.id) await send("POST", `/api/ambiance/presets/${encodeURIComponent(p.id)}/apply`);
  A.key = "";
  go("ambiance");
}

async function deleteAmbiancePreset(p) {
  await ambSend("DELETE", "/api/ambiance/presets/" + encodeURIComponent(p.id));
}

// « Personnaliser » une ambiance gardée : nom, icône, couleur (comme les autres favoris de l'accueil).
function customizeAmbiancePreset(p) {
  const t = T.home;
  let chosenIcon = p.icon || "", chosenColor = p.hex || "";
  const input = el("input", { type: "text", value: p.name, maxLength: 40 });
  input.setAttribute("aria-label", t.name);
  const hues = typeof HUE === "object" ? Object.values(HUE) : [AMB_COLOR];
  const kinds = typeof STYLE_ICONS === "object" ? STYLE_ICONS : [];
  const shape = k => typeof styleIcon === "function" ? styleIcon(k) : AMB.sparkle;
  const pick = (list, now, set) => {
    const box = el("div", { class: "style-choices" });
    const fill = () => box.replaceChildren(...list.map(([v, node, ambLabel]) => {
      const b = el("button", { type: "button", class: "style-choice" + (v === now() ? " on" : ""), onclick: () => { set(v); fill(); } }, node());
      b.setAttribute("aria-label", ambLabel);
      b.setAttribute("aria-pressed", v === now());
      b.title = ambLabel;
      return b;
    }));
    fill();
    return box;
  };
  const icons = pick([["", () => icon(AMB.sparkle), tA().title], ...kinds.map(k => [k, () => icon(shape(k)), t["icon_" + k] || k])], () => chosenIcon, v => { chosenIcon = v; });
  const colors = pick([["", () => el("span", { class: "swatch", style: `background:${AMB_COLOR}` }), t.color], ...hues.map(c => [c, () => el("span", { class: "swatch", style: `background:${c}` }), c])],
    () => chosenColor, v => { chosenColor = v; });
  const d = el("dialog", { class: "style-dialog", onclose: () => d.remove() },
    el("form", { method: "dialog", class: "rename", onsubmit: async e => {
      e.preventDefault();
      d.close();
      await ambSend("PUT", "/api/ambiance/presets/" + encodeURIComponent(p.id), { name: input.value.trim(), icon: chosenIcon, color: chosenColor });
      if (typeof loadHome === "function") loadHome(true);
    } },
      el("h2", {}, t.customizeTitle), el("label", { class: "field" }, el("span", { class: "small soft" }, t.name), input),
      el("span", { class: "small soft" }, t.icon), icons, el("span", { class: "small soft" }, t.color), colors,
      el("div", { class: "head" }, el("span", { class: "grow" }), button(T.cancel, () => d.close(), "quiet"), el("button", { type: "submit", class: "main" }, t.save))));
  document.body.append(d);
  d.showModal();
}

// ---------------------------------------------------------------- l'écran

// renderAmbiance : appelé par render() à chaque changement d'état ; relit l'Ambiance et ne redessine que ce qui a changé.
async function renderAmbiance(force) {
  if (force) A.key = "";
  if (!A.root || !A.root.isConnected) A.key = "";
  if (!A.data) $("main").replaceChildren(el("div", { class: "amb-page" }, el("h1", { class: "page-title" }, T.home.ambiance || "Ambiance")));
  await loadAmbiance();
  if (view !== "ambiance") return;
  drawAmbiance();
}

function drawAmbiance() {
  const d = A.data;
  if (!d || view !== "ambiance") return;
  ambWatch();
  ambNotices(d);
  // Télé choisie entre-temps (« Lancer » sans télé) : l'ambiance part aussitôt.
  if (A.startAfter && d.tv.ok) { A.startAfter = false; ambLaunch(); }
  const key = JSON.stringify([S.lang, d.pack, d.settings, d.presets, d.tv, d.running, d.photos, d.tool, d.state.phase, d.state.theme, d.state.mood,
    d.state.station, d.state.tv, d.state.viz, d.state.canSwitch, d.state.radioBusy, A.listening, A.listenLoading]);
  if (key === A.key) return ambDrawLive(d);
  A.key = key;
  const main = $("main"), top = main.scrollTop;
  A.root = ambPage(d);
  main.replaceChildren(A.root);
  main.scrollTop = top;
  ambDrawLive(d);
}

// Ce qui bouge sans tout redessiner : le morceau (qui glisse), le crédit de la photo.
function ambDrawLive(d) {
  const s = d.state, box = A.root && A.root.querySelector(".amb-track");
  if (box && s.track !== A.track) {
    const old = box.firstElementChild;
    if (old) { old.classList.add("out"); setTimeout(() => old.remove(), 260); }
    if (s.track) box.append(el("p", { class: "amb-song in" }, ambIcon(AMB.note), el("span", { dir: "auto" }, s.track)));
    A.track = s.track || "";
  }
  const credit = A.root && A.root.querySelector(".amb-credit");
  if (credit) credit.textContent = s.credit || "";
}

// Le bon moment pour dire ce qui n'a pas marché (une seule fois).
function ambNotices(d) {
  const s = d.state;
  if (!A.seen) { A.seen = true; A.notice = s.noticeId || 0; return; }
  if (!s.noticeId || s.noticeId === A.notice) return;
  A.notice = s.noticeId;
  const t = tA();
  const text = { failed: t.failed, no_photos: t.noPhotos, viz_need_music: t.vizNeedMusic, pick_tv: t.chooseTV, radio_failed: t.previewFailed,
    ffmpeg: t.ffmpegMissing, no_music: t.noMusic, stopped_on_tv: t.stoppedOnTV }[s.notice];
  if (s.notice === "ffmpeg") return ambAskFFmpeg(true);
  if (s.notice === "pick_tv" && typeof tvMenu === "function") tvMenu();
  if (text) toast(text);
}

// Pendant l'ambiance : l'aperçu toutes les secondes ; pendant le téléchargement de FFmpeg : sa progression.
function ambWatch() {
  const d = A.data, live = d && d.state.phase === "playing", busy = d && (d.tool.download.state === "downloading" || d.state.phase === "preparing");
  if (live && !A.previewTimer) A.previewTimer = setInterval(ambRefreshPreview, 1000);
  if (!live && A.previewTimer) { clearInterval(A.previewTimer); A.previewTimer = 0; }
  if (busy && !A.pollTimer) A.pollTimer = setInterval(async () => {
    if (view !== "ambiance") return;
    const before = A.data && A.data.tool.ready;
    await loadAmbiance();
    if (A.data && !before && A.data.tool.ready && A.startAfterTool) { A.startAfterTool = false; ambLaunch(); }
    drawAmbiance();
  }, 600);
  if (!busy && A.pollTimer) { clearInterval(A.pollTimer); A.pollTimer = 0; }
  // Écoute d'essai : elle s'arrête en quittant l'écran.
  clearTimeout(A.leave);
  A.leave = setTimeout(function check() { if (view !== "ambiance") { ambStopListen(); clearInterval(A.previewTimer); A.previewTimer = 0; } else A.leave = setTimeout(check, 1000); }, 1000);
}

function ambRefreshPreview() {
  const img = A.root && A.root.querySelector(".amb-preview img.next");
  if (!img || view !== "ambiance" || document.hidden) return;
  const next = new Image();
  next.onload = () => { img.src = next.src; img.classList.add("on"); };
  next.src = "/api/ambiance/preview.jpg?t=" + Date.now();
}

function ambPage(d) {
  const t = tA(), set = d.settings, s = d.state;
  const head = el("div", { class: "amb-head", style: `background:${ambBrush(AMB_COLOR)}` },
    el("div", { class: "amb-head-title" }, ambIcon(AMB.sparkle), el("h1", {}, t.title)),
    el("p", {}, t.sub));
  const parts = [head];
  if (s.phase) parts.push(ambPlayer(d));
  const cards = [ambPhotosCard(d), ambMusicCard(d), ambDisplayCard(d)];
  if (!d.pack) cards.forEach(ambLock);
  parts.push(ambPresetsCard(d),
    el("h2", { class: "section amb-section", id: "amb-customize" }, t.customize),
    el("div", { class: "amb-cards" }, ...cards));
  if (d.pack) {
    const save = button("", () => ambSavePreset(d), "outline amb-save-button");
    save.replaceChildren(ambIcon(AMB.star), el("span", {}, t.savePreset));
    parts.push(el("div", { class: "amb-save" }, save));
  } else {
    // Sans le pack : ce qu'il ouvre, et où le prendre (le téléphone) ; l'ambiance, elle, se lance quand même.
    parts.push(el("section", { class: "amb-pack" },
      el("div", { class: "amb-pack-title" }, ambIcon(AMB.favorite), el("h3", {}, t.packTitle)),
      el("p", {}, t.packBody), el("p", { class: "small soft" }, t.packPhone)));
  }
  parts.push(el("p", { class: "small soft amb-note" }, t.creditsNote));
  return el("div", { class: "amb-page" }, el("div", { class: "amb-scroll" }, ...parts), ambLaunchBar(d));
}

// Une rubrique : carte arrondie, pastille d'icône à la couleur de l'Ambiance, titre (et ce qui va avec lui), contenu.
function ambCard(d, title, extra, ...content) {
  return el("section", { class: "amb-card" },
    el("div", { class: "amb-card-head" }, el("span", { class: "amb-dot" }, ambIcon(d)), el("h3", {}, title), ...(extra || [])),
    ...content);
}
// Une rubrique réservée au pack soutien (AmbCard locked du téléphone) : « Pack soutien » et un cadenas à côté du titre,
// le contenu grisé ; un clic n'importe où dit où se prend le pack au lieu de changer un réglage.
function ambLock(card) {
  const t = tA(), head = card.firstElementChild;
  head.append(el("span", { class: "amb-pill" }, ambIcon(AMB.lock), el("span", {}, t.packTitle)));
  const body = el("div", { class: "amb-locked-body", inert: true }, ...[...card.children].slice(1));
  const cover = el("button", { type: "button", class: "amb-cover", onclick: () => toast(t.packPhone) });
  cover.setAttribute("aria-label", t.packTitle + " : " + t.packPhone);
  card.classList.add("locked");
  card.append(body, cover);
  return card;
}
const ambLabel = (text, ...extra) => el("div", { class: "amb-label" }, el("span", {}, text), ...extra);
const ambNote = text => el("p", { class: "small soft amb-small" }, text);
const ambChip = (text, on, onclick, lead) => {
  const b = el("button", { type: "button", class: "chip amb-chip", onclick }, lead ? ambIcon(lead) : "", el("span", { dir: "auto" }, text));
  b.setAttribute("aria-pressed", !!on);
  return b;
};

// Une ambiance (gardée ou idée) : dégradé à sa couleur, icône, nom, puis la musique en petit ; un liseré blanc si
// les réglages actuels sont ceux-là.
function ambTile(iconPath, title, sub, color, on, onclick, menu) {
  const b = el("button", { type: "button", class: "amb-tile" + (on ? " on" : ""), style: `background:${ambBrush(color)}`, onclick, title },
    el("span", { class: "amb-tile-top" }, ambIcon(iconPath), on ? ambIcon(AMB.checked, "icon amb-tick") : ""),
    el("span", { class: "amb-tile-name", dir: "auto" }, title), el("span", { class: "amb-tile-sub", dir: "auto" }, sub));
  b.setAttribute("aria-pressed", !!on);
  if (menu) b.addEventListener("contextmenu", e => { e.preventDefault(); menu(b); });
  return b;
}

function ambPresetsCard(d) {
  const t = tA(), set = d.settings;
  const presets = d.presets.map(p => {
    const sub = p.mood === "MY_RADIO" && p.radio ? p.radio.name : ambMoodLabel(p.mood);
    const kind = p.icon && typeof styleIcon === "function" ? styleIcon(p.icon) : THEME_ICONS[p.theme];
    const tile = ambTile(kind || AMB.sparkle, p.name, sub, p.hex || AMB_COLOR, p.matches, () => ambSend("POST", `/api/ambiance/presets/${encodeURIComponent(p.id)}/apply`),
      () => ambPresetMenu(p, tile));
    const more = el("button", { type: "button", class: "amb-tile-more", title: t.customizeFav, onclick: e => { e.stopPropagation(); ambPresetMenu(p, more); } }, ambIcon("M12 8a2 2 0 1 0 0-4 2 2 0 0 0 0 4zm0 2a2 2 0 1 0 0 4 2 2 0 0 0 0-4zm0 6a2 2 0 1 0 0 4 2 2 0 0 0 0-4z"));
    more.setAttribute("aria-label", t.customizeFav + " : " + p.name);
    return el("div", { class: "amb-tile-box" }, tile, more);
  });
  const ideas = d.ideas.map(i => ambTile(THEME_ICONS[i.theme], ambMoodLabel(i.mood), ambThemeLabel(i.theme), i.hex, i.on,
    () => ambSend("POST", `/api/ambiance/idea/${i.theme}-${i.mood}`)));
  // Sans le pack soutien : les idées seulement (pas d'ambiances gardées), comme sur le téléphone.
  if (!d.pack) return ambCard(AMB.favorite, t.ideas, null, ambNote(t.freeHint), el("div", { class: "amb-ideas" }, ...ideas));
  return ambCard(AMB.favorite, t.presets, null,
    presets.length ? el("div", { class: "amb-presets" }, ...presets) : ambNote(t.presetsHint),
    ambLabel(t.ideas), el("div", { class: "amb-ideas" }, ...ideas));
}

// Le menu d'une ambiance gardée : personnaliser, retirer.
function ambPresetMenu(p, anchor) {
  const t = tA();
  if (picker.close) picker.close();
  const box = el("div", { class: "options amb-menu" });
  const close = () => { box.remove(); removeEventListener("pointerdown", outside, true); };
  const outside = e => { if (!box.contains(e.target)) close(); };
  box.append(button(t.customizeFav, () => { close(); customizeAmbiancePreset(p); }),
    button(t.forget, () => { close(); deleteAmbiancePreset(p); }));
  document.body.append(box);
  const r = anchor.getBoundingClientRect();
  box.style.top = Math.min(innerHeight - 120, r.bottom + 4) + "px";
  box.style.left = Math.min(innerWidth - 220, r.left) + "px";
  addEventListener("pointerdown", outside, true);
  box.querySelector("button").focus();
}

function ambPhotosCard(d) {
  const t = tA(), set = d.settings;
  const chips = d.themes.map(id => ambChip(ambThemeLabel(id), set.theme === id, async () => {
    if (id === "MINE" && !d.photos) return ambPickPhotos();
    ambSet({ theme: id });
  }));
  const parts = [el("div", { class: "chips" }, ...chips)];
  if (set.theme === "MINE") parts.push(el("div", { class: "amb-row" },
    button("", ambPickPhotos, "outline amb-icon-button"), d.photos ? el("span", { class: "soft" }, t.photoCount(d.photos)) : ""));
  if (set.theme === "MINE") parts[1].firstElementChild.replaceChildren(ambIcon(AMB.photos), el("span", {}, t.choosePhotos));
  if (set.theme === "VISUALIZER") parts.push(...ambVizPicker(d));
  return ambCard(AMB.photos, t.photos, null, ...parts);
}

// « Mes photos » : celles de l'album (écran Photos), choisies dans la fenêtre du système.
async function ambPickPhotos() {
  const t = tA();
  let paths = [];
  try {
    const q = `?title=${encodeURIComponent(t.choosePhotos)}&filter=${encodeURIComponent(t.theme_MINE)}`;
    ({ paths } = await (await fetch("/window/pick-photos" + q, { method: "POST" })).json());
  } catch { return toast(T.error); }
  if (!paths || !paths.length) return;
  const list = await send("POST", "/api/photos/selection", { paths });
  if (list) await ambSet({ theme: "MINE" });
}

// Les visualiseurs : en cocher un (il reste affiché) ou plusieurs (ils passent à tour de rôle) ; « Tous ».
function ambVizPicker(d) {
  const t = tA(), set = d.settings, all = set.viz.length === d.vizStyles.length;
  if (!A.lastViz || !d.vizStyles.includes(A.lastViz)) A.lastViz = set.viz[0];
  const toggle = v => {
    A.lastViz = v;
    const on = set.viz.includes(v);
    if (on && set.viz.length === 1) return drawAmbiance();
    const list = on ? set.viz.filter(x => x !== v) : d.vizStyles.filter(x => x === v || set.viz.includes(x));
    ambSet({ viz: list });
  };
  return [
    el("div", { class: "amb-label" }, el("span", { class: "small soft" }, t.vizHint),
      button(all ? t.vizOne : t.vizAll, () => ambSet({ viz: all ? [A.lastViz] : d.vizStyles }), "quiet")),
    el("div", { class: "chips" }, ...d.vizStyles.map(v => ambChip(ambVizLabel(v), set.viz.includes(v), () => toggle(v), set.viz.includes(v) ? AMB.check : null))),
    ambNote(ambVizLabel(A.lastViz) + " · " + (t["vizDesc_" + A.lastViz] || "")),
    el("p", { class: "amb-power small" }, ambIcon(AMB.power), el("span", {}, t.vizPower)),
    set.mood === "NONE" ? el("p", { class: "small amb-error" }, t.vizNeedMusic) : "",
  ];
}

function ambMusicCard(d) {
  const t = tA(), set = d.settings, hidden = new Set(set.hidden || []);
  const mine = (set.radios || []).map(st => ambChip(st.name, set.mood === "MY_RADIO" && set.radio === st.url, () => ambSet({ radio: st.url }), AMB.radio));
  mine.push(ambChip(set.radios && set.radios.length ? t.addRadio : t.addRadioFirst, false, () => ambRadioPicker(), AMB.add));
  const moods = d.moods.filter(m => m !== "MY_RADIO" && !hidden.has(m)).map(m => ambChip(ambMoodLabel(m), set.mood === m, async () => {
    await ambSet({ mood: m });
    if (m === "MY_MUSIC" && !(set.music || []).length) ambPickMusic();
  }));
  moods.push(ambChip(t.manage, false, () => ambManageDialog(), AMB.tune));
  // ▶ « Écouter » le style choisi, collé au titre « Radios par style ».
  const styled = !["NONE", "MY_RADIO", "MY_MUSIC"].includes(set.mood);
  const styleKey = "style:" + set.mood;
  const listenStyle = styled ? ambListenButton(styleKey, () => ambListenMood(set.mood, styleKey),
    A.listening === styleKey ? t.previewStop : t.previewStyle(ambMoodLabel(set.mood))) : "";
  const parts = [ambLabel(t.myRadios), el("div", { class: "chips" }, ...mine), ambLabel(t.styles, listenStyle), el("div", { class: "chips" }, ...moods)];
  if (set.mood === "MY_MUSIC") {
    const n = (set.music || []).length;
    parts.push(el("div", { class: "amb-row" }, ambIcon(AMB.library, "icon amb-accent"), el("span", {}, t.musicCount(n)),
      button(t.pickMusic, ambPickMusic, "quiet"), n ? button(t.musicClear, () => ambSend("DELETE", "/api/ambiance/music"), "quiet") : ""),
    ambNote(t.musicNote));
  }
  return ambCard(AMB.note, t.music, null, ...parts);
}

async function ambPickMusic() {
  const t = tA();
  let paths = [];
  try {
    const q = `?title=${encodeURIComponent(t.pickMusic)}&filter=${encodeURIComponent(t.mood_MY_MUSIC)}`;
    ({ paths } = await (await fetch("/window/pick-music" + q, { method: "POST" })).json());
  } catch { return toast(T.error); }
  if (paths && paths.length) await ambSend("POST", "/api/ambiance/music", { paths });
}

function ambDisplayCard(d) {
  const t = tA(), set = d.settings, viz = set.theme === "VISUALIZER";
  const clock = el("input", { type: "checkbox", checked: set.clock || !d.pack, onchange: () => ambSet({ clock: clock.checked }) });
  clock.setAttribute("aria-label", t.clock);
  const parts = [el("label", { class: "amb-switch" }, el("span", { class: "grow" }, t.clock), clock)];
  if (!viz || set.viz.length > 1) {
    const list = d.durations;
    let i = list.findIndex(x => x >= set.seconds);
    if (i < 0) i = list.length - 1;
    const value = el("span", { class: "amb-value" }, ambDuration(list[i]));
    const range = el("input", { type: "range", min: 0, max: list.length - 1, step: 1, value: i });
    const paint = () => { value.textContent = ambDuration(list[+range.value]); range.style.setProperty("--done", (range.value / (list.length - 1) * 100) + "%"); };
    range.addEventListener("input", paint);
    range.addEventListener("change", () => ambSet({ seconds: list[+range.value] }));
    range.setAttribute("aria-label", viz ? t.vizSwitch : t.each);
    paint();
    parts.push(el("div", { class: "amb-duration" }, el("div", { class: "amb-label" }, el("span", { class: "grow" }, viz ? t.vizSwitch : t.each), value), range));
  }
  return ambCard(AMB.clock, t.display, null, ...parts);
}

// La barre du bas, toujours visible : l'ambiance choisie, la télé qui va la recevoir, et « Lancer sur la télé ».
function ambLaunchBar(d) {
  const t = tA(), set = d.settings, dl = d.tool.download;
  const color = ambianceColor(set, d);
  const info = el("div", { class: "amb-bar-info" },
    el("span", { class: "amb-bar-icon", style: `background:${ambBrush(color)}` }, ambIcon(THEME_ICONS[set.theme] || AMB.sparkle)),
    el("div", { class: "amb-bar-text" },
      el("span", { class: "amb-bar-title" }, ambMoodLabel(set.mood) + " · " + ambThemeLabel(set.theme)),
      el("span", { class: "small soft" }, d.tv.ok ? t.onTV(d.tv.name) : t.chooseTV)));
  let action;
  if (dl.state === "downloading") {
    const pct = dl.total ? Math.min(100, Math.round(dl.done / dl.total * 100)) : 0;
    action = el("div", { class: "amb-download" },
      el("span", { class: "small" }, t.ffmpegProgress(new Intl.NumberFormat(S.lang, { style: "percent" }).format(pct / 100))),
      el("progress", { max: 100, value: pct }),
      button(T.cancel, () => { A.cancelled = true; A.startAfterTool = false; ambSend("DELETE", "/api/ambiance/ffmpeg"); }, "quiet"));
  } else {
    const running = d.running;
    action = button("", ambLaunch, "main big amb-launch");
    action.replaceChildren(ambIcon(AMB.tv), el("span", {}, running ? t.apply : t.start));
    action.disabled = d.state.phase === "preparing" && !running;
  }
  // Le choix vient de changer (une idée, un thème, une radio) : une petite animation le montre dans la barre.
  const sig = set.mood + "|" + set.theme + "|" + color;
  if (A.barSig && A.barSig !== sig && !matchMedia("(prefers-reduced-motion: reduce)").matches) info.classList.add("changed");
  A.barSig = sig;
  return el("div", { class: "amb-bar" }, info, action);
}

// « Lancer sur la télé » (ou « Appliquer sur la télé ») : FFmpeg d'abord (avec l'accord de l'utilisateur), puis une télé.
async function ambLaunch() {
  const d = A.data;
  if (!d) return;
  if (!d.tool.ready) {
    if (!d.tool.can) return toast(tA().ffmpegMissing);
    return ambAskFFmpeg(false);
  }
  if (!d.tv.ok) {
    A.startAfter = true;
    toast(tA().chooseTV);
    if (typeof tvMenu === "function" && !TV.menu) tvMenu();
    return;
  }
  ambStopListen();
  await ambSend("POST", d.running ? "/api/ambiance/apply" : "/api/ambiance/start");
  $("main").scrollTo({ top: 0, behavior: "smooth" });
}

// FFmpeg : demandé une seule fois ; une fois « Télécharger » choisi, il se télécharge sans plus jamais demander.
function ambAskFFmpeg(fromNotice) {
  const d = A.data, t = tA();
  if (!d) return;
  if (!d.tool.can) return toast(t.ffmpegMissing);
  const fetchIt = () => {
    A.cancelled = false;
    A.startAfterTool = true;
    ambSend("POST", "/api/ambiance/ffmpeg");
  };
  if (d.tool.accepted) {
    if (d.tool.download.state === "failed" && !A.cancelled && fromNotice) toast(t.ffmpegFailed);
    return fetchIt();
  }
  const dlg = el("dialog", { class: "amb-consent", onclose: () => dlg.remove() },
    el("h2", {}, t.ffmpegTitle),
    el("p", {}, t.ffmpegBody(ambMegas(d.tool.size || 80e6))),
    el("div", { class: "head" }, el("span", { class: "grow" }),
      button(t.ffmpegLater, () => dlg.close(), "quiet"),
      button(t.ffmpegDownload, () => { dlg.close(); fetchIt(); }, "main")));
  document.body.append(dlg);
  dlg.showModal();
}

// ---------------------------------------------------------------- pendant l'ambiance

function ambPlayer(d) {
  const t = tA(), s = d.state, preparing = s.phase === "preparing";
  const color = ambianceColor({ theme: s.theme, mood: s.mood }, d);
  const radioLine = preparing ? t.preparing
    : (s.station ? t.radio(s.station) : s.mood === "NONE" ? ambMoodLabel("NONE") : s.mood === "MY_MUSIC" ? ambMoodLabel("MY_MUSIC") : t.noRadio)
      + (s.tv ? " · " + s.tv : "");
  const shot = el("img", { class: "next", alt: "" });
  const box = el("div", { class: "amb-preview", style: `background:${ambBrush(color)}` },
    preparing ? el("span", { class: "amb-wait" }, el("span", { class: "amb-ring" }), ambIcon(AMB.sparkle)) : "",
    shot,
    el("div", { class: "amb-preview-shade" }),
    el("div", { class: "amb-preview-text" },
      el("strong", {}, t.title + " · " + ambThemeLabel(s.theme)),
      el("span", { class: "amb-preview-line" }, el("span", { class: "amb-eq" + (preparing ? "" : " on") }, el("i"), el("i"), el("i")), el("span", { dir: "auto" }, radioLine))),
    preparing ? el("progress", { class: "amb-progress" }) : "");
  if (!preparing) { shot.src = "/api/ambiance/preview.jpg?t=" + Date.now(); shot.onload = () => shot.classList.add("on"); }
  A.track = "";
  const controls = el("div", { class: "amb-controls" },
    el("div", { class: "amb-track" }),
    el("p", { class: "small soft amb-credit", dir: "auto" }, s.credit || ""));
  if (s.phase === "playing" && s.station && s.canSwitch) controls.append(ambRadioChoices(d));
  const skip = button("", () => ambSend("POST", "/api/ambiance/skip"), "amb-icon-button");
  skip.replaceChildren(ambIcon(AMB.next), el("span", {}, s.theme === "VISUALIZER" ? t.vizNext : t.next));
  const stop = button("", () => ambSend("POST", "/api/ambiance/stop"), "outline amb-icon-button");
  stop.replaceChildren(ambIcon(AMB.stop), el("span", {}, t.stop));
  controls.append(el("div", { class: "amb-buttons" }, skip, stop),
    button(t.change, () => document.getElementById("amb-customize").scrollIntoView({ behavior: "smooth" }), "quiet amb-change"));
  return el("div", { class: "amb-player" }, box, controls);
}

// « Choisir une radio » : les radios du style (ou de « Mes radios »), celle qui joue cochée ; un clic y passe sans couper l'image.
function ambRadioChoices(d) {
  const t = tA(), s = d.state;
  const b = button("", async () => {
    if (A.choicesBox) return ambCloseChoices();
    const box = A.choicesBox = el("div", { class: "options amb-menu amb-choices" }, el("span", { class: "amb-spin" }));
    const r = b.getBoundingClientRect();
    box.style.top = r.bottom + 4 + "px";
    box.style.left = r.left + "px";
    document.body.append(box);
    addEventListener("pointerdown", ambOutsideChoices, true);
    let list = [];
    try { list = await (await fetch("/api/ambiance/choices")).json(); } catch { /* vide */ }
    if (A.choicesBox !== box) return;
    box.replaceChildren(...list.map(st => {
      const on = st.url === s.radioUrl;
      const item = el("button", { type: "button", class: on ? "on" : "", onclick: () => { ambCloseChoices(); ambSend("POST", "/api/ambiance/switch", st); } },
        ambIcon(on ? AMB.check : AMB.radio), el("span", { class: "grow", dir: "auto" }, st.name));
      item.setAttribute("aria-pressed", on);
      return item;
    }));
  }, "chip amb-chip");
  b.disabled = s.radioBusy;
  b.replaceChildren(s.radioBusy ? el("span", { class: "amb-spin small" }) : ambIcon(AMB.radio), el("span", {}, t.pickRadio));
  return b;
}
const ambOutsideChoices = e => { if (A.choicesBox && !A.choicesBox.contains(e.target)) ambCloseChoices(); };
function ambCloseChoices() {
  if (A.choicesBox) A.choicesBox.remove();
  A.choicesBox = null;
  removeEventListener("pointerdown", ambOutsideChoices, true);
}

// ---------------------------------------------------------------- écouter une radio sur le PC

function ambListenButton(key, start, text) {
  const playing = A.listening === key, loading = A.listenLoading === key;
  const b = button("", () => (playing || loading) ? ambStopListen() : start(), "quiet amb-listen" + (playing ? " on" : ""));
  b.replaceChildren(loading ? el("span", { class: "amb-spin small" }) : ambIcon(playing ? AMB.stop : AMB.play), text ? el("span", {}, text) : "");
  if (!text) b.setAttribute("aria-label", playing ? tA().previewStop : tA().preview);
  return b;
}

function ambStopListen() {
  if (A.audio) { A.audio.pause(); A.audio.removeAttribute("src"); A.audio.load(); }
  const was = A.listening || A.listenLoading;
  A.listening = A.listenLoading = "";
  if (was) ambRefreshListen();
}
const ambRefreshListen = () => { A.key = ""; drawAmbiance(); if (A.dialogRefresh) A.dialogRefresh(); };

// listen : joue la radio dans la fenêtre (le son passe par le programme : pas d'adresse donnée au navigateur).
function ambListen(key, list) {
  ambStopListen();
  if (!A.audio) A.audio = new Audio();
  const a = A.audio;
  A.listenLoading = key;
  ambRefreshListen();
  let i = 0;
  const next = () => {
    if (A.listenLoading !== key) return;
    if (i >= list.length) { A.listenLoading = ""; ambRefreshListen(); return toast(tA().previewFailed); }
    const st = list[i++];
    a.onplaying = () => { if (A.listenLoading === key) { A.listenLoading = ""; A.listening = key; ambRefreshListen(); } };
    a.onerror = next;
    a.src = `/api/ambiance/ambListen?u=${encodeURIComponent(st.url)}&n=${encodeURIComponent(st.name || "")}`;
    a.play().catch(() => {});
  };
  next();
}

async function ambListenMood(mood, key) {
  A.listenLoading = key;
  ambRefreshListen();
  let list = [];
  try { list = await (await fetch(`/api/ambiance/moods/${mood}/stations`)).json(); } catch { /* vide */ }
  if (A.listenLoading !== key) return;
  ambListen(key, list.slice(0, 4));
}

// ---------------------------------------------------------------- fenêtres

// « Choisir une radio » : chercher par son nom dans l'annuaire Radio Browser, ou coller l'adresse d'un flux.
function ambRadioPicker() {
  const t = tA();
  let found = [], searching = false, timer = 0, asked = "";
  const query = el("input", { type: "search", placeholder: t.radioSearch });
  query.setAttribute("aria-label", t.radioSearch);
  const list = el("div", { class: "amb-radio-list" });
  const url = el("input", { type: "url", placeholder: "https://…" });
  url.setAttribute("aria-label", t.radioUrl);
  const add = button(T.ambiance.add, () => pick({ name: "", url: url.value.trim() }), "quiet");
  const pick = async st => { d.close(); await ambSend("POST", "/api/ambiance/radios", st); };
  const fill = () => {
    const q = query.value.trim(), mine = q.length < 2;
    const items = mine ? A.data.settings.radios || [] : found;
    list.replaceChildren(
      mine && items.length ? el("h3", { class: "amb-dialog-label" }, t.myRadios) : "",
      searching ? el("span", { class: "amb-spin" }) : "",
      ...items.map(st => el("div", { class: "amb-radio-row" },
        el("button", { type: "button", class: "amb-radio-pick", onclick: () => pick(st) }, ambIcon(AMB.radio),
          el("span", { class: "grow" }, el("span", { class: "amb-radio-name", dir: "auto" }, st.name), st.country ? el("span", { class: "small soft" }, st.country) : "")),
        ambListenButton("radio:" + st.url, () => ambListen("radio:" + st.url, [st])),
        mine ? button("", async () => { await ambSend("POST", "/api/ambiance/radios/forget", { url: st.url }); fill(); }, "quiet amb-x") : "")));
    list.querySelectorAll(".amb-x").forEach(b => { b.replaceChildren(ambIcon(AMB.close)); b.setAttribute("aria-label", t.forget); b.title = t.forget; });
    add.disabled = !/^https?:\/\//.test(url.value.trim());
  };
  query.addEventListener("input", () => {
    clearTimeout(timer);
    const q = query.value.trim();
    if (q.length < 2) { found = []; searching = false; return fill(); }
    searching = true;
    fill();
    timer = setTimeout(async () => {
      asked = q;
      let r = [];
      try { r = await (await fetch("/api/ambiance/search?q=" + encodeURIComponent(q))).json(); } catch { /* vide */ }
      if (asked !== query.value.trim()) return;
      found = r;
      searching = false;
      fill();
    }, 450);
  });
  url.addEventListener("input", fill);
  const d = el("dialog", { class: "amb-dialog", onclose: () => { A.dialogRefresh = null; ambStopListen(); d.remove(); } },
    el("h2", {}, t.pickRadio),
    el("label", { class: "amb-search" }, ambIcon(AMB.search), query),
    list,
    el("div", { class: "amb-url" }, el("label", { class: "field grow" }, el("span", { class: "small soft" }, t.radioUrl), url), add),
    el("div", { class: "head" }, el("span", { class: "grow" }), button(T.cancel, () => d.close(), "quiet")));
  A.dialogRefresh = fill;
  fill();
  document.body.append(d);
  d.showModal();
  query.focus();
}

// « Gérer » : « Mes radios » (écouter, retirer) et les styles à garder (cases à cocher).
function ambManageDialog() {
  const t = tA();
  const body = el("div", { class: "amb-manage" });
  const fill = () => {
    const set = A.data.settings, hidden = new Set(set.hidden || []), mine = set.radios || [];
    body.replaceChildren(
      el("h3", { class: "amb-dialog-label" }, t.myRadios),
      mine.length ? "" : el("p", { class: "soft" }, t.noRadioChosen),
      ...mine.map(st => el("div", { class: "amb-radio-row" }, ambIcon(AMB.radio, "icon soft"), el("span", { class: "grow amb-radio-name", dir: "auto" }, st.name),
        ambListenButton("radio:" + st.url, () => ambListen("radio:" + st.url, [st])),
        button("", async () => { await ambSend("POST", "/api/ambiance/radios/forget", { url: st.url }); fill(); }, "quiet amb-x"))),
      button(t.addRadio, () => { d.close(); ambRadioPicker(); }, "quiet amb-add"),
      el("h3", { class: "amb-dialog-label" }, t.styles),
      ...A.data.moods.filter(m => m !== "MY_RADIO" && m !== "NONE").map(m => {
        const box = el("input", { type: "checkbox", class: "amb-check", checked: !hidden.has(m), onchange: async () => {
          const h = new Set(A.data.settings.hidden || []);
          if (box.checked) h.delete(m); else h.add(m);
          await ambSend("POST", "/api/ambiance/settings", { hidden: [...h] });
        } });
        return el("label", { class: "amb-style" }, box, el("span", {}, ambMoodLabel(m)));
      }));
    body.querySelectorAll(".amb-x").forEach(b => { b.replaceChildren(ambIcon(AMB.close)); b.setAttribute("aria-label", t.forget); b.title = t.forget; });
  };
  const d = el("dialog", { class: "amb-dialog", onclose: () => { A.dialogRefresh = null; ambStopListen(); d.remove(); } },
    el("h2", {}, t.manage), body,
    el("div", { class: "head" }, el("span", { class: "grow" }), button(t.close, () => d.close(), "main")));
  A.dialogRefresh = fill;
  fill();
  document.body.append(d);
  d.showModal();
}

// « Garder cette ambiance » : son nom, proposé d'après les réglages.
function ambSavePreset(d) {
  const t = tA(), set = d.settings;
  const radio = (set.radios || []).find(r => r.url === set.radio) || (set.radios || [])[0];
  const name = ambThemeLabel(set.theme) + " · " + (set.mood === "MY_RADIO" && radio ? radio.name : ambMoodLabel(set.mood));
  const input = el("input", { type: "text", value: name, maxLength: 40 });
  const dlg = el("dialog", { onclose: () => dlg.remove() },
    el("form", { method: "dialog", class: "rename", onsubmit: async e => {
      e.preventDefault();
      dlg.close();
      await ambSend("POST", "/api/ambiance/presets", { name: input.value.trim() || name });
      if (typeof loadHome === "function") loadHome(true);
    } },
      el("h2", {}, t.savePreset), el("p", { class: "soft" }, t.savePresetSub),
      el("label", { class: "field" }, el("span", { class: "small soft" }, t.presetName), input),
      el("div", { class: "head" }, el("span", { class: "grow" }), button(T.cancel, () => dlg.close(), "quiet"), el("button", { type: "submit", class: "main" }, t.save))));
  document.body.append(dlg);
  dlg.showModal();
  input.select();
}

// ambianceOnTV : ce qui passe sur la télé est l'Ambiance (pour que la barre « En cours » ouvre son écran).
const ambianceOnTV = c => !!(c && c.live && T && T.ambiance && c.title === T.ambiance.title);
