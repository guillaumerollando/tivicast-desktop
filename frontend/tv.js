"use strict";
// La télé : la choisir dans l’en-tête, la commander par la barre du bas pendant la lecture, ou par l’écran « En cours ».

const TV = { menu: null, bar: null, screen: null, key: "", timer: 0, state: "" };
const CAST = "M21 3H3a2 2 0 0 0-2 2v3h2V5h18v14h-7v2h7a2 2 0 0 0 2-2V5a2 2 0 0 0-2-2zM1 18v3h3a3 3 0 0 0-3-3zm0-4v2a5 5 0 0 1 5 5h2a7 7 0 0 0-7-7zm0-4v2a9 9 0 0 1 9 9h2A11 11 0 0 0 1 10z";
const PC = "M20 18a2 2 0 0 0 2-2V6a2 2 0 0 0-2-2H4a2 2 0 0 0-2 2v10a2 2 0 0 0 2 2H0v2h24v-2zM4 6h16v10H4z";
const CARET = "M7 9.500l5 5 5-5z";
const TICK = "M9.500 16.200 5.300 12l-1.400 1.400 5.600 5.600 12-12-1.400-1.400z";

const chosenTV = () => S.tvs.find(t => t.id === S.tv);

function drawTVButton() {
  const b = $("tv"), t = chosenTV(), name = t ? t.name : T.thisPc, key = name + S.lang + !!t;
  if (b.sig !== key) {
    b.sig = key;
    b.className = "pill tv" + (t ? " on" : "");
    b.replaceChildren(icon(t ? CAST : PC), el("span", {}, name), icon(CARET, "icon caret"));
    b.title = T.tvChoose;
    b.setAttribute("aria-label", `${T.tvChoose} : ${name}`);
  }
  if (TV.menu) fillTVMenu();
}

function tvMenu() {
  if (TV.menu) return closeTVMenu();
  if (picker.close) picker.close();
  send("POST", "/api/tv/search");
  TV.menu = el("div", { class: "options tvs" });
  TV.menu.setAttribute("role", "dialog");
  TV.menu.setAttribute("aria-label", T.tvChoose);
  TV.key = "";
  document.body.append(TV.menu);
  const r = $("tv").getBoundingClientRect(), rtl = document.documentElement.dir === "rtl";
  TV.menu.style.top = r.bottom + 6 + "px";
  TV.menu.style[rtl ? "left" : "right"] = Math.max(8, rtl ? r.left : innerWidth - r.right) + "px";
  fillTVMenu();
  TV.menu.querySelector("button").focus({ preventScroll: true });
  $("tv").setAttribute("aria-expanded", "true");
  addEventListener("pointerdown", outsideTV, true);
  addEventListener("resize", closeTVMenu);
}
const outsideTV = e => { if (!TV.menu.contains(e.target) && !$("tv").contains(e.target)) closeTVMenu(); };

function closeTVMenu() {
  if (!TV.menu) return;
  const inside = TV.menu.contains(document.activeElement);
  TV.menu.remove();
  TV.menu = null;
  $("tv").setAttribute("aria-expanded", "false");
  removeEventListener("pointerdown", outsideTV, true);
  removeEventListener("resize", closeTVMenu);
  if (inside) $("tv").focus({ preventScroll: true });
}

function fillTVMenu() {
  const key = JSON.stringify([S.tvs, S.tv, S.tvSearching, S.lang]);
  if (key === TV.key) return;
  TV.key = key;
  const at = [...TV.menu.querySelectorAll("button")].indexOf(document.activeElement);
  const choose = id => async () => { closeTVMenu(); if (id !== S.tv) await send("POST", "/api/tv", { id }); };
  const line = (id, name, d) => {
    const b = el("button", { type: "button", onclick: choose(id) }, icon(d), el("span", { class: "grow", dir: "auto" }, name), icon(TICK, "icon tick"));
    b.setAttribute("aria-pressed", id === S.tv);
    return b;
  };
  const items = S.tvs.map(t => line(t.id, t.name, CAST));
  TV.menu.replaceChildren(line("", T.thisPc, PC), ...items,
    !items.length && !S.tvSearching ? el("div", { class: "tv-none" }, el("p", { class: "name" }, T.tvNone), el("p", { class: "small soft" }, T.tvNoneText)) : "",
    S.tvSearching ? el("p", { class: "small soft tv-none searching" }, T.tvSearching)
      : button(T.tvAgain, () => send("POST", "/api/tv/search"), "again"));
  if (at >= 0) (TV.menu.querySelectorAll("button")[at] || TV.menu.querySelector("button")).focus({ preventScroll: true });
}

// ---------------------------------------------------------------- lecture sur la télé

const clock = s => {
  s = Math.max(0, Math.round(s));
  const h = Math.floor(s / 3600), m = Math.floor(s / 60) % 60, x = String(s % 60).padStart(2, "0");
  return h ? `${h}:${String(m).padStart(2, "0")}:${x}` : `${m}:${x}`;
};
const PAUSE = "M6 5h4v14H6zm8 0h4v14h-4z", STOP = "M6 6h12v12H6z",
  BACK10 = "M12 5V1L7 6l5 5V7a6 6 0 1 1-6 6H4a8 8 0 1 0 8-8z", FORWARD10 = "M12 5V1l5 5-5 5V7a6 6 0 1 0 6 6h2a8 8 0 1 1-8-8z",
  SOUND = "M3 9v6h4l5 5V4L7 9zm13.500 3A4.500 4.500 0 0 0 14 8v8a4.500 4.500 0 0 0 2.500-4zM14 3.200v2.100a7 7 0 0 1 0 13.400v2.100a9 9 0 0 0 0-17.600z",
  UP = "M7.400 15.400 12 10.800l4.600 4.600L18 14l-6-6-6 6z", DOWN = "M7.400 8.600 12 13.200l4.600-4.600L18 10l-6 6-6-6z",
  WARN = "M1 21h22L12 2zm12-3h-2v-2h2zm0-4h-2v-4h2z",
  FRAME = "M21 3H3a2 2 0 0 0-2 2v3h2V5h18v14h-7v2h7a2 2 0 0 0 2-2V5a2 2 0 0 0-2-2z",
  WAVES = ["M1 18v3h3a3 3 0 0 0-3-3z", "M1 14v2a5 5 0 0 1 5 5h2a7 7 0 0 0-7-7z", "M1 10v2a9 9 0 0 1 9 9h2A11 11 0 0 0 1 10z"];

function castPosition() {
  const c = S.cast, p = c.pos + (c.state === "playing" ? (Date.now() - c.at) / 1000 : 0);
  return c.dur ? Math.min(p, c.dur) : p;
}
const order = (what, value) => send("POST", "/api/cast/" + what, { value });
const poster = c => "/api/cast/poster?" + encodeURIComponent(c.key);
// Une vidéo de ce PC (clé « pc:<id> ») peut se rouvrir ici ; une chaîne ou un abonnement, non.
const pcVideo = c => c.key && c.key.startsWith("pc:") ? c.key.slice(3) : "";
// phase : ce que l'écran montre — l'attente, l'échec, ou les commandes.
const phase = c => c.state === "loading" || c.state === "failed" ? c.state : "on";

// castStatus : « En lecture · Télé du salon », ou ce qui se passe.
function castStatus(c) {
  if (c.state === "loading") return T.tvLoading;
  if (c.state === "failed") return T.nowPlaying.failed;
  const t = S.tvs.find(x => x.id === c.tv);
  return [c.state === "paused" ? T.nowPlaying.paused : T.nowPlaying.playing, t && t.name].filter(Boolean).join(" · ");
}

function tool(label, d, onclick, cls = "", text = "") {
  const b = el("button", { class: "tool " + cls, type: "button", title: label, onclick }, icon(d), text ? el("span", {}, text) : "");
  b.setAttribute("aria-label", label);
  return b;
}

function slider(label, max, change, moved) {
  const s = el("input", { type: "range", min: 0, max, step: 1 });
  s.setAttribute("aria-label", label);
  s.paint = () => s.style.setProperty("--done", `${s.max > 0 ? s.value / s.max * 100 : 0}%`);
  s.addEventListener("input", () => { s.held = true; s.paint(); if (moved) moved(+s.value); });
  s.addEventListener("change", async () => { await change(+s.value); s.held = false; });
  return s;
}

// beacon : l'icône de diffusion ; ses ondes s'allument l'une après l'autre quand la télé joue (classe « on »).
function beacon() {
  const s = icon(FRAME, "icon beacon");
  for (const d of WAVES) {
    const p = document.createElementNS("http://www.w3.org/2000/svg", "path");
    p.setAttribute("d", d);
    p.setAttribute("class", "wave");
    s.append(p);
  }
  return s;
}

// controls : les commandes partagées par la barre du bas et l'écran « En cours » ; paint les met à jour.
function controls(c, big) {
  const jump = by => () => order("seek", Math.max(0, castPosition() + by));
  const p = { time: el("span", { class: "time" }), end: el("span", { class: "time" }), volume: slider(T.volume, 100, v => order("volume", v)) };
  p.play = tool("", ICONS.play, () => order("toggle"), big ? "round main" : "main");
  p.seek = slider(T.play, 0, v => order("seek", v), v => { p.time.textContent = clock(v); });
  p.line = el("div", { class: "seek" }, p.time, p.seek, p.end);
  p.sound = el("div", { class: "sound" }, icon(SOUND), p.volume);
  p.stop = tool(T.stop, STOP, () => order("stop"), big ? "round" : "");
  p.buttons = c.live ? [p.play]
    : [tool(T.back10, BACK10, jump(-10), big ? "round" : ""), p.play, tool(T.forward10, FORWARD10, jump(10), big ? "round" : "")];
  return p;
}

function paint(p, c) {
  const paused = c.state === "paused", label = paused ? T.play : T.pauseVideo;
  p.play.replaceChildren(icon(paused ? ICONS.play : PAUSE));
  p.play.title = label;
  p.play.setAttribute("aria-label", label);
  p.play.disabled = c.state !== "playing" && c.state !== "paused";
  p.line.hidden = c.live || !c.dur;
  p.sound.hidden = c.volume < 0;
  if (!p.volume.held && c.volume >= 0) { p.volume.value = c.volume; p.volume.paint(); }
}

// tick avance les barres de progression entre deux nouvelles de la télé.
function tick() {
  const c = S.cast;
  if (!c) return;
  for (const p of [TV.bar, TV.screen && TV.screen.parts]) {
    if (!p || p.seek.held || p.line.hidden) continue;
    const at = castPosition();
    p.seek.max = Math.round(c.dur);
    p.seek.value = at;
    p.seek.paint();
    p.time.textContent = clock(at);
    p.end.textContent = clock(c.dur);
  }
}

// ---------------------------------------------------------------- barre du bas

function drawBar() {
  const c = S.cast, box = $("cast");
  document.body.classList.toggle("casting", !!c);
  box.hidden = !c;
  clearInterval(TV.timer);
  if (!c) {
    TV.bar = null;
    TV.state = "";
    closePlaying();
    return box.replaceChildren();
  }
  const key = [c.key, c.tv, c.live, c.title, S.lang].join("|");
  if (!TV.bar || TV.bar.key !== key) TV.bar = buildBar(box, c, key);
  const b = TV.bar;
  b.status.textContent = castStatus(c);
  b.what.classList.toggle("failed", c.state === "failed");
  b.beacon.classList.toggle("on", c.state === "playing");
  paint(b, c);
  if (c.state === "failed" && TV.state !== "failed") openPlaying(); // l'écran dit pourquoi et propose de lire ici
  TV.state = c.state;
  drawPlaying();
  tick();
  if (c.state === "playing" && !c.live) TV.timer = setInterval(() => { if (!document.hidden) tick(); }, 1000);
}

// La barre : l'image et le titre ouvrent l'écran « En cours », les commandes restent sous la main.
function buildBar(box, c, key) {
  const b = { key, ...controls(c, false), status: el("span", { class: "grow" }), beacon: beacon() };
  b.what = el("button", { class: "cast-what", type: "button", title: T.nowPlaying.open, onclick: openPlaying },
    el("span", { class: "art" }, el("span", { class: "blank" }, icon(ICONS.movie)), picture(poster(c))),
    el("span", { class: "cast-text" },
      el("span", { class: "name", dir: "auto" }, c.title),
      el("span", { class: "small soft cast-status" }, b.beacon, b.status)));
  b.what.setAttribute("aria-label", `${T.nowPlaying.open} : ${c.title}`);
  box.replaceChildren(b.what,
    el("div", { class: "cast-play" }, el("div", { class: "cast-tools" }, ...b.buttons), b.line),
    el("div", { class: "cast-end" }, b.sound, b.stop, tool(T.nowPlaying.open, UP, openPlaying)));
  return b;
}

// ---------------------------------------------------------------- écran « En cours sur la télé »

function openPlaying() {
  if (!S.cast || TV.screen) return;
  // L'Ambiance a son propre écran (ambiance.js), comme sur le téléphone.
  if (typeof ambianceOnTV === "function" && ambianceOnTV(S.cast)) return openAmbiance();
  closeTVMenu();
  const node = el("div", { class: "playing", tabIndex: -1 });
  node.setAttribute("role", "dialog");
  node.setAttribute("aria-modal", "true");
  node.setAttribute("aria-label", T.nowPlaying.title);
  TV.screen = { node, back: document.activeElement, media: "", phase: "" };
  document.body.append(node);
  document.body.classList.add("playing-open");
  addEventListener("keydown", playingKeys, true);
  drawPlaying();
  tick();
  node.focus({ preventScroll: true });
}

function closePlaying() {
  const s = TV.screen;
  if (!s) return;
  TV.screen = null;
  s.node.remove();
  document.body.classList.remove("playing-open");
  removeEventListener("keydown", playingKeys, true);
  const back = s.back && s.back.isConnected ? s.back : TV.bar && TV.bar.what;
  if (back) back.focus({ preventScroll: true });
}

function drawPlaying() {
  const s = TV.screen, c = S.cast;
  if (!s || !c) return;
  const media = [c.key, c.tv, c.live, c.title, S.lang].join("|");
  if (s.media !== media) {
    s.media = media;
    s.phase = "";
    scene(s, c);
  }
  if (s.phase !== phase(c)) {
    s.phase = phase(c);
    body(s, c);
  }
  s.status.textContent = castStatus(c);
  s.line.classList.toggle("failed", c.state === "failed");
  s.beacon.classList.toggle("on", c.state === "playing");
  if (s.parts) paint(s.parts, c);
}

// scene : le fond flouté, l'affiche et le titre, gardés tant que la vidéo ne change pas. Les scripts de la page partagent
// leurs noms : celui-ci s'appelait « frame », comme le haut de fenêtre d'app.js, chargé après, qui le remplaçait ; l'écran
// restait alors vide, tout noir.
function scene(s, c) {
  const src = poster(c);
  s.status = el("span", {});
  s.beacon = beacon();
  s.line = el("p", { class: "playing-status" }, s.beacon, s.status, c.live ? el("span", { class: "playing-live" }, T.live) : "");
  s.body = el("div", { class: "playing-body" });
  s.node.replaceChildren(
    el("div", { class: "playing-bg" }, haze(src)),
    el("div", { class: "playing-top" },
      tool(T.nowPlaying.close, DOWN, closePlaying, "playing-close"),
      el("span", { class: "playing-label" }, T.nowPlaying.title)),
    el("div", { class: "playing-main" },
      el("div", { class: "art playing-art" + (c.live ? " logo" : "") },
        el("span", { class: "blank" }, icon(c.live ? CAST : ICONS.movie)), picture(src)),
      el("div", { class: "playing-side" },
        s.line,
        el("h2", { class: "playing-title", dir: "auto" }, c.title),
        s.body)),
    el("p", { class: "playing-keys small soft" }, T.nowPlaying.keys));
}

// haze : le fond de l'écran « En cours », l'affiche floutée et plus vive. Pas de filtre CSS (cher sur toute la fenêtre, et
// que certaines cartes graphiques rendent tout noir) : l'affiche est réduite une fois à quelques pixels, plus colorée,
// et ce tout petit dessin agrandi à la taille de la fenêtre donne le flou de lui-même.
function haze(src) {
  const c = el("canvas");
  const img = new Image();
  img.decoding = "async";
  img.onload = () => {
    const w = 24, h = Math.max(4, Math.min(72, Math.round(w * img.naturalHeight / img.naturalWidth))); // les proportions de l'image
    const mid = el("canvas", { width: w * 4, height: h * 4 }); // en deux étapes : d'un coup, des pixels isolés ressortiraient
    mid.getContext("2d").drawImage(img, 0, 0, w * 4, h * 4);
    c.width = w;
    c.height = h;
    const g = c.getContext("2d");
    g.drawImage(mid, 0, 0, w, h);
    const d = g.getImageData(0, 0, w, h), p = d.data;
    for (let i = 0; i < p.length; i += 4) { // couleurs plus vives (×1,3 autour du gris de même clarté)
      const y = .2126 * p[i] + .7152 * p[i + 1] + .0722 * p[i + 2];
      for (let k = 0; k < 3; k++) p[i + k] = y + (p[i + k] - y) * 1.3;
    }
    g.putImageData(d, 0, 0);
    c.classList.add("on");
  };
  img.src = src;
  return c;
}

// body : selon la phase, l'attente, l'échec avec ce qu'on peut faire, ou les commandes.
function body(s, c) {
  s.parts = null;
  const id = pcVideo(c), here = cls => id ? button(T.nowPlaying.onPc, () => watchHere(id, c.title), cls) : "";
  if (c.state === "loading") {
    s.body.replaceChildren(el("div", { class: "playing-wait" }, el("span", {})),
      el("div", { class: "playing-actions" }, button(T.cancel, () => order("stop"), "outline")));
    return;
  }
  if (c.state === "failed") {
    s.body.replaceChildren(el("p", { class: "playing-error" }, icon(WARN), el("span", {}, T.errors.tele_refuse)),
      el("div", { class: "playing-actions" }, here("main"), button(T.nowPlaying.close, () => order("stop"), id ? "outline" : "main")));
    return;
  }
  const p = s.parts = controls(c, true);
  p.line.classList.add("big");
  s.body.replaceChildren(p.line,
    el("div", { class: "playing-buttons" }, ...p.buttons, p.stop),
    el("div", { class: "playing-actions" }, p.sound, here("outline")));
}

// watchHere : la vidéo quitte la télé et s'ouvre dans le lecteur de ce PC, là où elle en était.
// La télé choisie reste la même pour les vidéos suivantes.
async function watchHere(id, title) {
  const tv = S.tv;
  await order("stop");
  if (tv && !await send("POST", "/api/tv", { id: "" })) return;
  const r = await send("POST", "/api/watch/" + encodeURIComponent(id));
  if (tv) await send("POST", "/api/tv", { id: tv });
  if (r) toast(r.player ? T.openingIn(title, r.player) : T.opening(title));
}

// Clavier de l'écran : Espace lecture ou pause, flèches ±10 s, Échap ferme. Écouté avant les autres raccourcis de la fenêtre.
function playingKeys(e) {
  const c = S.cast;
  if (!c || !TV.screen || TV.menu || document.querySelector("dialog[open]") || e.ctrlKey || e.metaKey || e.altKey) return;
  const range = e.target instanceof HTMLInputElement && e.target.type === "range", ready = phase(c) === "on";
  if (e.key === "Escape") closePlaying();
  else if (e.key === " " && !(e.target instanceof HTMLButtonElement)) { if (ready) order("toggle"); }
  else if ((e.key === "ArrowLeft" || e.key === "ArrowRight") && !range && ready && !c.live && c.dur) {
    order("seek", Math.max(0, castPosition() + (e.key === "ArrowLeft" ? -10 : 10)));
  } else return;
  e.preventDefault();
  e.stopPropagation();
}
