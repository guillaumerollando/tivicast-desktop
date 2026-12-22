"use strict";
// La télé : la choisir dans l’en-tête, la commander par la barre du bas pendant la lecture, ou par l’écran « En cours ».

const TV = { menu: null, bar: null, screen: null, key: "", timer: 0, state: "" };
const CAST = "M21 3H3a2 2 0 0 0-2 2v3h2V5h18v14h-7v2h7a2 2 0 0 0 2-2V5a2 2 0 0 0-2-2zM1 18v3h3a3 3 0 0 0-3-3zm0-4v2a5 5 0 0 1 5 5h2a7 7 0 0 0-7-7zm0-4v2a9 9 0 0 1 9 9h2A11 11 0 0 0 1 10z";
const PC = "M20 18a2 2 0 0 0 2-2V6a2 2 0 0 0-2-2H4a2 2 0 0 0-2 2v10a2 2 0 0 0 2 2H0v2h24v-2zM4 6h16v10H4z";
const CARET = "M7 9.500l5 5 5-5z";
const TICK = "M9.500 16.200 5.300 12l-1.400 1.400 5.600 5.600 12-12-1.400-1.400z";
const UNLINK = "M17 7h-4v1.900h4c1.710 0 3.100 1.390 3.100 3.100 0 1.430-.980 2.630-2.310 2.980l1.460 1.460C20.880 15.610 22 13.950 22 12a5 5 0 0 0-5-5zm-1 4h-2.190l2 2H16zM2 4.270l3.110 3.110A4.991 4.991 0 0 0 2 12a5 5 0 0 0 5 5h4v-1.900H7c-1.710 0-3.100-1.390-3.100-3.100 0-1.590 1.210-2.900 2.760-3.070L8.730 11H8v2h2.730L13 15.270V17h1.730l4.010 4L20 19.740 3.270 3 2 4.270z";

const chosenTV = () => S.tvs.find(t => t.id === S.tv);
// awayTV : la télé choisie, éteinte (elle ne répond pas) : la liste ne garde qu'elle d'éteinte. Les vidéos se lisent sur ce
// PC en attendant ; elle redevient la télé choisie dès qu'elle se rallume (comme le téléphone).
const awayTV = () => !S.tv && S.tvs.find(t => !t.online);

function drawTVButton() {
  const b = $("tv"), t = chosenTV(), away = awayTV(), name = t ? t.name : T.thisPc, key = name + S.lang + !!t + (away ? away.name : "");
  if (b.sig !== key) {
    b.sig = key;
    b.className = "pill tv" + (t ? " on" : "");
    b.replaceChildren(icon(t ? CAST : PC), el("span", {}, name), away ? el("span", { class: "tv-away", dir: "auto" }, T.tvAway(away.name)) : "",
      icon(CARET, "icon caret"));
    b.title = away ? T.tvAwayHint(away.name) : T.tvChoose;
    b.setAttribute("aria-label", `${T.tvChoose} : ${name}` + (away ? ` (${T.tvAway(away.name)})` : ""));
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
  TV.list = el("div", { class: "tv-list" });
  TV.menu.append(TV.list, tvByAddress());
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
  const at = [...TV.list.querySelectorAll("button")].indexOf(document.activeElement);
  const choose = id => async () => { closeTVMenu(); if (id !== S.tv) await send("POST", "/api/tv", { id }); };
  const line = (id, name, d) => {
    const b = el("button", { type: "button", onclick: choose(id) }, icon(d), el("span", { class: "grow", dir: "auto" }, name), icon(TICK, "icon tick"));
    b.setAttribute("aria-pressed", id === S.tv);
    return b;
  };
  // La télé choisie éteinte reste dans la liste, grisée, « Ne répond pas : éteinte ? » ; la toucher la cherche à nouveau.
  const asleep = t => {
    const b = el("button", { type: "button", class: "away", title: T.tvAwayHint(t.name), onclick: () => send("POST", "/api/tv/search") }, icon(CAST),
      el("span", { class: "grow" }, el("span", { class: "name", dir: "auto" }, t.name), el("span", { class: "small soft" }, T.tvAsleep)));
    return b;
  };
  const items = S.tvs.map(t => t.online ? line(t.id, t.name, CAST) : asleep(t)), tv = chosenTV();
  // « Se déconnecter de … » (comme le téléphone) : la télé n'est plus choisie, ce que ce PC y lisait s'arrête.
  const off = tv ? el("button", { type: "button", class: "tv-off", onclick: async () => { closeTVMenu(); await send("POST", "/api/tv/disconnect"); } },
    icon(UNLINK), el("span", { class: "grow", dir: "auto" }, T.tvDisconnect(tv.name))) : "";
  TV.list.replaceChildren(line("", T.thisPc, PC), ...items,
    !S.tvs.some(t => t.online) && !S.tvSearching ? el("div", { class: "tv-none" }, el("p", { class: "name" }, T.tvNone), el("p", { class: "small soft" }, T.tvNoneText)) : "",
    off,
    S.tvSearching ? el("p", { class: "small soft tv-none searching" }, T.tvSearching)
      : button(T.tvAgain, () => send("POST", "/api/tv/search"), "again"));
  if (at >= 0) (TV.list.querySelectorAll("button")[at] || TV.list.querySelector("button")).focus({ preventScroll: true });
}

// tvByAddress : « Ajouter une télé par adresse IP », comme le téléphone ; trouvée, elle devient la télé choisie.
function tvByAddress() {
  const box = el("div", { class: "tv-ip" });
  const open = button(T.tvAddIp, () => {
    const input = el("input", { type: "text", inputMode: "decimal", placeholder: "192.168.1.20", spellcheck: false });
    input.setAttribute("aria-label", T.tvIpLabel);
    const fail = el("p", { class: "small warn", role: "alert" });
    const ok = () => /^\d{1,3}(\.\d{1,3}){3}(:\d{1,5})?$/.test(input.value.trim());
    const add = button(T.tvAdd, async () => {
      if (!ok()) return;
      add.disabled = true;
      add.textContent = T.tvSearching;
      fail.textContent = "";
      const ip = input.value.trim();
      const r = await send("POST", "/api/tv/add", { address: ip }, { tele_introuvable: () => { fail.textContent = T.tvIpNotFound(ip); } });
      add.textContent = T.tvAdd;
      add.disabled = !ok();
      if (r) closeTVMenu();
    }, "main");
    add.disabled = true;
    input.addEventListener("input", () => { add.disabled = !ok(); fail.textContent = ""; });
    input.addEventListener("keydown", e => { if (e.key === "Enter") { e.preventDefault(); add.click(); } });
    box.replaceChildren(el("label", { class: "src-field" }, el("span", { class: "small soft" }, T.tvIpLabel), input),
      el("p", { class: "small soft" }, T.tvIpHelp), add, fail);
    input.focus();
  }, "again");
  box.append(open);
  return box;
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
  WARN = "M1 21h22L12 2zm12-3h-2v-2h2zm0-4h-2v-4h2z";

function castPosition() {
  const c = S.cast, p = c.pos + (c.state === "playing" ? (Date.now() - c.at) / 1000 : 0);
  return c.dur ? Math.min(p, c.dur) : p;
}
const order = (what, value) => send("POST", "/api/cast/" + what, { value });
// L'adresse de l'image change avec la lecture (since) et avec l'image (poster : son empreinte, state.go) : une chaîne lancée
// du téléphone a toujours la même clé, et la même adresse aurait gardé l'image d'avant (gardée une semaine).
const posterTag = c => (c.since || 0) + "." + (c.poster || "");
const poster = c => "/api/cast/poster?" + encodeURIComponent(c.key) + "&v=" + encodeURIComponent(posterTag(c));
// Une vidéo de ce PC (clé « pc:<id> ») peut se rouvrir ici ; une chaîne ou un abonnement, non.
const pcVideo = c => c.key && c.key.startsWith("pc:") ? c.key.slice(3) : "";
// phase : ce que l'écran montre — l'attente, l'échec, ou les commandes. Une vidéo renvoyée (sous-titres changés) garde ses
// commandes pendant qu'elle se recharge.
const phase = c => c.state === "loading" && !c.again || c.state === "failed" ? c.state : "on";

// castStatus : « En lecture · Télé du salon », ou ce qui se passe.
function castStatus(c) {
  if (c.state === "loading" && !c.again) return T.tvLoading;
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

// castBars : les petites barres d'égaliseur du téléphone (EqualizerBars) devant « En lecture · <télé> » : elles dansent
// quand la télé joue (classe « on »), immobiles sinon. Animées en CSS seulement (playing.css).
function castBars() {
  const s = el("span", { class: "bars" }, el("i"), el("i"), el("i"), el("i"));
  s.setAttribute("aria-hidden", "true");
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
  if (TV.screen) drawSkip(TV.screen, c);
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
  const key = [c.key, c.tv, c.live, c.title, posterTag(c), S.lang].join("|");
  if (!TV.bar || TV.bar.key !== key) TV.bar = buildBar(box, c, key);
  const b = TV.bar;
  b.status.textContent = castStatus(c);
  b.what.classList.toggle("failed", c.state === "failed");
  b.bars.classList.toggle("on", c.state === "playing");
  paint(b, c);
  if (c.state === "failed" && TV.state !== "failed") openPlaying(); // l'écran dit pourquoi et propose de lire ici
  TV.state = c.state;
  drawPlaying();
  tick();
  if (c.state === "playing" && !c.live) TV.timer = setInterval(() => { if (!document.hidden) tick(); }, 1000);
}

// La barre : l'image et le titre ouvrent l'écran « En cours », les commandes restent sous la main.
function buildBar(box, c, key) {
  const b = { key, ...controls(c, false), status: el("span", { class: "grow" }), bars: castBars() };
  b.what = el("button", { class: "cast-what", type: "button", title: T.nowPlaying.open, onclick: openPlaying },
    castArt(c, ""),
    el("span", { class: "cast-text" },
      el("span", { class: "name", dir: "auto" }, c.title),
      el("span", { class: "small soft cast-status" }, b.bars, b.status)));
  b.what.setAttribute("aria-label", `${T.nowPlaying.open} : ${c.title}`);
  box.replaceChildren(b.what,
    el("div", { class: "cast-play" }, el("div", { class: "cast-tools" }, ...b.buttons, b.stop), b.line), // l'arrêt à côté, comme le grand lecteur
    el("div", { class: "cast-end" }, b.sound, tool(T.nowPlaying.open, UP, openPlaying)));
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
  if (s.menu) s.menu.close();
  if (s.subOpen) send("POST", "/api/cast/subtitle/done"); // un réglage ouvert : la vidéo repart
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
  const media = [c.key, c.tv, c.live, c.title, posterTag(c), S.lang].join("|");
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
  s.bars.classList.toggle("on", c.state === "playing");
  s.art.classList.toggle("on", c.state === "playing");
  if (s.parts) {
    paint(s.parts, c);
    drawOptions(s, c);
    drawSkip(s, c);
  }
}

// scene : le fond flouté, l'affiche et le titre, gardés tant que la vidéo ne change pas. Les scripts de la page partagent
// leurs noms : celui-ci s'appelait « frame », comme le haut de fenêtre d'app.js, chargé après, qui le remplaçait ; l'écran
// restait alors vide, tout noir.
function scene(s, c) {
  const src = poster(c);
  s.status = el("span", {});
  s.bars = castBars();
  s.line = el("p", { class: "playing-status" }, s.bars, s.status, c.live ? el("span", { class: "playing-live" }, T.live) : "");
  s.body = el("div", { class: "playing-body" });
  s.node.replaceChildren(
    el("div", { class: "playing-bg" }, haze(src, c.live)),
    el("div", { class: "playing-top" },
      tool(T.nowPlaying.close, DOWN, closePlaying, "playing-close"),
      el("span", { class: "playing-label" }, T.nowPlaying.title)),
    el("div", { class: "playing-main" },
      s.art = castArt(c, "playing-art", img => { const rgb = tint(img); if (rgb) s.art.style.setProperty("--halo", rgb.join(" ")); }),
      el("div", { class: "playing-side" },
        s.line,
        el("h2", { class: "playing-title", dir: "auto" }, c.title),
        s.body)),
    el("p", { class: "playing-keys small soft" }, T.nowPlaying.keys));
}

// castArt : l'image de ce qui passe. Une chaîne : son logo entier sur un fond assorti, comme ses tuiles (suit, channels.js)
// et comme le téléphone (ChannelArt) ; une vidéo : son affiche.
// seen(img) : l'image est là (le grand lecteur y prend la couleur de son halo).
function castArt(c, cls, seen) {
  const box = el("span", { class: "art " + cls + (c.live ? " logo" : "") }, el("span", { class: "blank" }, icon(c.live ? CAST : ICONS.movie)));
  // Le halo du téléphone (CastHalo) : une lueur qui respire derrière l'image pendant la lecture (playing.css).
  if (seen) box.prepend(el("span", { class: "halo" }));
  const img = picture(poster(c));
  if (seen) img.addEventListener("load", () => seen(img));
  if (c.live) img.addEventListener("load", () => {
    box.classList.add("has-logo");
    if (typeof suit === "function") suit(box, img);
    if (box.style.background) box.classList.add("solid"); // logo « en carré » : son fond prolongé, moins de marge
  });
  box.append(img);
  return box;
}

// haze : le fond de l'écran « En cours ». Pas de filtre CSS (cher sur toute la fenêtre, et que certaines cartes graphiques
// rendent tout noir) : l'image est réduite à 128 × 72, floutée ici (trois passes de flou large, presque un flou gaussien),
// puis agrandie à la fenêtre ; sans détail fin, l'agrandissement reste lisse, même pour une petite image. Une chaîne
// n'a pas d'affiche : son logo agrandi ne donnerait que des taches ; comme sur le téléphone, une lueur, ici à sa couleur.
const HAZE_W = 128, HAZE_H = 72;
function haze(src, live) {
  const c = el("canvas", { width: HAZE_W, height: HAZE_H });
  const img = new Image();
  img.decoding = "async";
  img.onload = () => {
    if (!img.naturalWidth) return;
    const g = c.getContext("2d", { willReadFrequently: true });
    if (live) glow(g, logoColor(img));
    else {
      const k = 4, mid = el("canvas", { width: HAZE_W * k, height: HAZE_H * k }); // en deux étapes : moins de pixels isolés
      const r = Math.max(mid.width / img.naturalWidth, mid.height / img.naturalHeight), w = img.naturalWidth * r, h = img.naturalHeight * r;
      const m = mid.getContext("2d");
      m.imageSmoothingQuality = "high";
      m.drawImage(img, (mid.width - w) / 2, (mid.height - h) / 2, w, h);
      g.imageSmoothingQuality = "high";
      g.drawImage(mid, 0, 0, HAZE_W, HAZE_H);
      const d = g.getImageData(0, 0, HAZE_W, HAZE_H), p = d.data;
      for (let i = 0; i < 3; i++) soften(p, HAZE_W, HAZE_H, 7);
      for (let i = 0; i < p.length; i += 4) { // couleurs plus vives (×1,3 autour du gris de même clarté)
        const y = .2126 * p[i] + .7152 * p[i + 1] + .0722 * p[i + 2];
        for (let k = 0; k < 3; k++) p[i + k] = y + (p[i + k] - y) * 1.3;
        p[i + 3] = 255;
      }
      g.putImageData(d, 0, 0);
    }
    c.classList.add("on");
  };
  img.src = src;
  return c;
}

// soften : un flou en boîte de rayon r, horizontal puis vertical, sur une image RGBA (bords prolongés).
function soften(p, w, h, r) {
  const line = new Float32Array(Math.max(w, h) * 3), n = 2 * r + 1;
  const pass = (count, len, at) => {
    for (let a = 0; a < count; a++) {
      for (let b = 0; b < len; b++) { const i = at(a, b); line[b * 3] = p[i]; line[b * 3 + 1] = p[i + 1]; line[b * 3 + 2] = p[i + 2]; }
      for (let k = 0; k < 3; k++) {
        let sum = 0;
        for (let b = -r; b <= r; b++) sum += line[Math.min(len - 1, Math.max(0, b)) * 3 + k];
        for (let b = 0; b < len; b++) {
          p[at(a, b) + k] = sum / n;
          sum += line[Math.min(len - 1, b + r + 1) * 3 + k] - line[Math.max(0, b - r) * 3 + k];
        }
      }
    }
  };
  pass(h, w, (y, x) => (y * w + x) * 4);
  pass(w, h, (x, y) => (y * w + x) * 4);
}

// tint : la couleur du halo, celle de l'image portée à sa pleine clarté et un peu blanchie (une lumière, même tirée d'une
// affiche sombre, et qui se détache de la lueur du fond, de la même couleur) ; null : l'ambre de l'appli, comme le téléphone.
function tint(img) {
  let rgb = null;
  try { rgb = img.naturalWidth ? logoColor(img) : null; } catch { return null; }
  const k = rgb && 255 / Math.max(...rgb);
  return rgb && rgb.map(x => Math.round(x * k * .7 + 255 * .3));
}

// logoColor : la couleur vive qui domine dans un logo (les gris, le noir et le blanc ne comptent pas) ; null s'il n'en a pas.
function logoColor(img) {
  const n = 32, g = el("canvas", { width: n, height: n }).getContext("2d", { willReadFrequently: true });
  g.drawImage(img, 0, 0, n, n);
  const p = g.getImageData(0, 0, n, n).data, bins = new Map();
  for (let i = 0; i < p.length; i += 4) {
    const [r, v, b, a] = [p[i], p[i + 1], p[i + 2], p[i + 3]], hi = Math.max(r, v, b), lo = Math.min(r, v, b);
    if (a < 128 || hi < 50 || (hi - lo) / hi < .35) continue;
    const key = (r >> 5) * 64 + (v >> 5) * 8 + (b >> 5), x = bins.get(key) || [0, 0, 0, 0];
    x[0]++; x[1] += r; x[2] += v; x[3] += b;
    bins.set(key, x);
  }
  const top = [...bins.values()].sort((a, b) => b[0] - a[0])[0];
  return top && top[0] >= 12 ? top.slice(1).map(x => Math.round(x / top[0])) : null;
}

// glow : la lueur d'une chaîne, à la couleur de son logo (à défaut, le vert sombre du téléphone), dessinée en dégradés.
function glow(g, rgb) {
  const [r, v, b] = rgb || [38, 92, 84], c = a => `rgb(${r} ${v} ${b} / ${a})`;
  let x = g.createRadialGradient(HAZE_W * .22, -HAZE_H * .15, 0, HAZE_W * .22, -HAZE_H * .15, HAZE_W * .95);
  x.addColorStop(0, c(.95)); x.addColorStop(.55, c(.4)); x.addColorStop(1, c(0));
  g.fillStyle = x;
  g.fillRect(0, 0, HAZE_W, HAZE_H);
  x = g.createRadialGradient(HAZE_W * .9, HAZE_H * 1.1, 0, HAZE_W * .9, HAZE_H * 1.1, HAZE_W * .6);
  x.addColorStop(0, c(.5)); x.addColorStop(1, c(0));
  g.fillStyle = x;
  g.fillRect(0, 0, HAZE_W, HAZE_H);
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
    // Les mots du téléphone, selon ce que la télé ou la source a répondu.
    const why = T.errors[c.error], text = typeof why === "function" ? why(c.detail || "") : why || T.errors.tele_refuse;
    s.body.replaceChildren(el("p", { class: "playing-error" }, icon(WARN), el("span", {}, text)),
      el("div", { class: "playing-actions" }, here("main"), button(T.nowPlaying.close, () => order("stop"), id ? "outline" : "main")));
    return;
  }
  const p = s.parts = controls(c, true);
  p.line.classList.add("big");
  s.skip = el("div", { class: "playing-skip" });
  s.next = el("span", { class: "playing-next" });
  s.opts = el("div", { class: "playing-options" });
  s.optsKey = s.skipKey = s.nextKey = "";
  s.body.replaceChildren(el("div", { class: "playing-progress" }, s.skip, p.line),
    el("div", { class: "playing-buttons" }, ...p.buttons, p.stop),
    el("div", { class: "playing-actions" }, p.sound, here("outline"), s.next), s.opts, c.live ? zapSection(c) : "");
  drawOptions(s, c);
  drawSkip(s, c);
}

// ---------------------------------------------------------------- langue, sous-titres, passages (comme le téléphone)

const NP = {
  subs: "M20 4H4a2 2 0 0 0-2 2v12a2 2 0 0 0 2 2h16a2 2 0 0 0 2-2V6a2 2 0 0 0-2-2zM4 12h4v2H4zm10 6H4v-2h10zm6 0h-4v-2h4zm0-4H10v-2h10z",
  language: "m12.870 15.070-2.540-2.510.030-.030A17.500 17.500 0 0 0 14.070 6H17V4h-7V2H8v2H1v2h11.170C11.500 7.920 10.440 9.750 9 11.350 8.070 10.320 7.300 9.190 6.690 8h-2c.730 1.630 1.730 3.170 2.980 4.560l-5.090 5.020L4 19l5-5 3.110 3.110zM18.500 10h-2L12 22h2l1.120-3h4.750L21 22h2zm-2.620 7 1.620-4.330L19.120 17z",
  next: "M6 18l8.500-6L6 6zM16 6v12h2V6z", skip: "M4 18l8.500-6L4 6zm9-12v12l8.500-6z",
  add: "M19 13h-6v6h-2v-6H5v-2h6V5h2v6h6z", remove: "M19 13H5v-2h14z",
};

// langName : le nom d'une langue dans celle de la fenêtre (« fr » → « Français »).
function langName(code) {
  if (!code) return "";
  try {
    const n = new Intl.DisplayNames([S.lang], { type: "language" }).of(code);
    return n ? n[0].toLocaleUpperCase(S.lang) + n.slice(1) : code;
  } catch { return code; }
}

// numbered : des noms distincts (« Anglais », « Anglais 2 »), comme le téléphone.
function numbered(names) {
  const seen = {};
  return names.map(n => (seen[n] = (seen[n] || 0) + 1) > 1 ? `${n} ${seen[n]}` : n);
}

const voiceNames = m => numbered(m.voices.map((v, i) => v.label || langName(v.lang) || "#" + (i + 1)));
const subNames = m => numbered(m.subs.map((x, i) => x.name || langName(x.lang) || "#" + (i + 1)));
// delayText : « +0,5 s », « −1,0 s ».
const delayText = d => (d > 0 ? "+" : d < 0 ? "−" : "") + Math.abs(d).toLocaleString(S.lang, { minimumFractionDigits: 1, maximumFractionDigits: 1 }) + " s";

// optionRow : une ligne « Sous-titres · Français » : toute la largeur ouvre la liste ; trailing : un bouton au bout.
function optionRow(d, title, value, active, onclick, trailing) {
  const b = el("button", { class: "option-main", type: "button", onclick },
    icon(d, "icon" + (active ? " on" : "")), el("span", { class: "option-title" }, title), el("span", { class: "option-value", dir: "auto" }, value));
  b.setAttribute("aria-label", `${title} : ${value}`);
  return el("div", { class: "option-row" }, b, trailing || "");
}

// drawOptions : les cartes « Langue » et « Sous-titres », redessinées seulement quand elles changent.
function drawOptions(s, c) {
  const m = S.castMore, key = JSON.stringify([m, S.lang, s.subOpen, s.audioOpen]);
  if (s.optsKey === key) return;
  s.optsKey = key;
  const focus = s.opts.contains(document.activeElement) && document.activeElement.dataset.k;
  drawNext(s, m);
  if (!m || c.live) return s.opts.replaceChildren();
  s.opts.replaceChildren(audioCard(s, m), subtitleCard(s, m));
  const back = focus && s.opts.querySelector(`[data-k="${focus}"]`);
  if (back) back.focus({ preventScroll: true });
}

// Langue : les voix du fichier. Sur la télé, c'est elle qui les propose (télécommande), comme sur le téléphone.
function audioCard(s, m) {
  if (m.voices.length < 2) return "";
  const row = optionRow(NP.language, T.nowPlaying.audio, voiceNames(m).join(", "), false, () => { s.audioOpen = !s.audioOpen; drawPlaying(); });
  row.firstChild.dataset.k = "audio";
  row.firstChild.setAttribute("aria-expanded", !!s.audioOpen);
  return el("div", { class: "option-card" }, row, s.audioOpen ? el("p", { class: "option-note" }, T.nowPlaying.audioNote) : "");
}

// Sous-titres : la liste en un clic (Aucun, ceux trouvés, « Ajouter un fichier »), le décalage au bout de la ligne.
function subtitleCard(s, m) {
  const np = T.nowPlaying, names = subNames(m), inVideo = m.inVideo.length > 0;
  if (inVideo) { // déjà dans la vidéo : ils se choisissent avec la télécommande de la télé
    const row = optionRow(NP.subs, np.subs, np.subsInVideo, false, () => { s.subOpen = !s.subOpen; drawPlaying(); });
    row.firstChild.dataset.k = "subs";
    row.firstChild.setAttribute("aria-expanded", !!s.subOpen);
    return el("div", { class: "option-card" }, row, s.subOpen ? el("div", { class: "option-more" },
      el("p", { class: "option-strong" }, numbered([...new Set(m.inVideo)].map(l => langName(l) || "#")).join(", ")),
      el("p", { class: "option-note" }, np.subsInVideoNote)) : "");
  }
  const chosen = m.sub >= 0;
  const delay = chosen ? button(m.delay ? delayText(m.delay) : np.subsDelay, () => toggleDelay(s), "quiet option-end") : "";
  if (delay) { delay.dataset.k = "delay"; delay.setAttribute("aria-expanded", !!s.subOpen); }
  const row = optionRow(NP.subs, np.subs, chosen ? names[m.sub] : m.searching ? T.tvSearching : np.subsNone, chosen, e => subtitleMenu(s, m, e.currentTarget), delay);
  row.firstChild.dataset.k = "subs";
  row.firstChild.addEventListener("contextmenu", e => { e.preventDefault(); addSubtitle(); }); // l'appui long du téléphone
  return el("div", { class: "option-card" }, row, chosen && s.subOpen ? delayPanel(m) : "");
}

function toggleDelay(s) {
  s.subOpen = !s.subOpen;
  if (!s.subOpen) send("POST", "/api/cast/subtitle/done"); // réglage refermé : la vidéo repart
  drawPlaying();
}

// Décalage : − les avance, + les retarde, par pas d'une demi-seconde.
function delayPanel(m) {
  const np = T.nowPlaying, shift = v => send("POST", "/api/cast/subtitle/delay", { value: v });
  const minus = tool(np.subsEarlier, NP.remove, () => shift(-.5), "round small"), plus = tool(np.subsLater, NP.add, () => shift(.5), "round small");
  minus.dataset.k = "earlier";
  plus.dataset.k = "later";
  const value = el("span", { class: "option-delay" }, delayText(m.delay));
  value.setAttribute("aria-live", "polite");
  value.setAttribute("aria-label", `${np.subsDelay} : ${delayText(m.delay)}`);
  return el("div", { class: "option-more" },
    el("div", { class: "option-shift" }, el("span", { class: "option-strong grow" }, np.subsDelay), minus, value, plus),
    el("p", { class: "option-note" }, np.subsDelayHint),
    m.delay ? button(np.subsReset, () => send("POST", "/api/cast/subtitle/delay", { reset: true }), "quiet option-reset") : "",
    el("p", { class: "small soft" }, np.subsNote));
}

async function addSubtitle() {
  try {
    const r = await fetch("/window/pick-subtitle?title=" + encodeURIComponent(T.nowPlaying.subsAdd), { method: "POST" });
    const { path } = await r.json();
    if (path) await send("POST", "/api/cast/subtitle/file", { path });
  } catch { toast(T.error); }
}

// subtitleMenu : la liste des sous-titres, sous la ligne. Clavier : flèches, Entrée, Échap.
function subtitleMenu(s, m, anchor) {
  if (s.menu) return s.menu.close();
  const pick = i => async () => {
    close(true);
    if (i !== m.sub) await send("POST", "/api/cast/subtitle", { value: i });
    if (!s.subOpen) send("POST", "/api/cast/subtitle/done"); // pas de réglage ouvert : la vidéo repart
  };
  const line = (text, on, click, d) => {
    const b = el("button", { type: "button", tabIndex: -1, onclick: click }, d ? icon(d) : "", el("span", { class: "grow", dir: "auto" }, text), d ? "" : icon(TICK, "icon tick"));
    b.setAttribute("role", "menuitemradio");
    b.setAttribute("aria-checked", !!on);
    b.setAttribute("aria-selected", !!on);
    return b;
  };
  const items = [line(T.nowPlaying.subsNone, m.sub < 0, pick(-1)), ...subNames(m).map((n, i) => line(n, i === m.sub, pick(i))),
    line(T.nowPlaying.subsAdd, false, () => { close(true); addSubtitle(); }, NP.add)];
  const box = el("div", { class: "options subs" }, ...items);
  box.setAttribute("role", "menu");
  box.setAttribute("aria-label", T.nowPlaying.subs);
  document.body.append(box);
  const r = anchor.getBoundingClientRect(), below = innerHeight - r.bottom - 16, above = r.top - 16, up = below < Math.min(box.scrollHeight, 260) && above > below;
  box.style.maxHeight = Math.min(420, up ? above : below) + "px";
  box.style.minWidth = Math.min(r.width, 340) + "px";
  box.style[up ? "bottom" : "top"] = (up ? innerHeight - r.top : r.bottom) + 6 + "px";
  box.style.left = Math.max(8, Math.min(document.documentElement.dir === "rtl" ? r.right - box.offsetWidth : r.left, innerWidth - box.offsetWidth - 8)) + "px";
  (items[m.sub + 1] || items[0]).focus({ preventScroll: true });
  const outside = e => { if (!box.contains(e.target) && !anchor.contains(e.target)) close(); };
  function close(back) {
    box.remove();
    removeEventListener("pointerdown", outside, true);
    removeEventListener("resize", s.menu.close);
    anchor.setAttribute("aria-expanded", "false");
    s.menu = null;
    if (back && anchor.isConnected) anchor.focus({ preventScroll: true });
  }
  box.addEventListener("keydown", e => {
    const i = items.indexOf(document.activeElement), last = items.length - 1;
    const to = { ArrowDown: Math.min(last, i + 1), ArrowUp: Math.max(0, i - 1), Home: 0, End: last }[e.key];
    if (to !== undefined) { e.preventDefault(); items[to].focus(); }
    else if (e.key === "Escape" || e.key === "Tab") { e.preventDefault(); e.stopPropagation(); close(true); }
  });
  s.menu = { close: () => close(false) };
  addEventListener("pointerdown", outside, true);
  addEventListener("resize", s.menu.close);
  anchor.setAttribute("aria-expanded", "true");
}

// drawNext : « Épisode suivant », quand la collection de ce PC le connaît.
function drawNext(s, m) {
  const n = m && m.next, key = n ? n.id + S.lang : "";
  if (s.nextKey === key) return;
  s.nextKey = key;
  s.next.replaceChildren(n ? button(T.nowPlaying.next, () => playNext(n), "outline") : "");
  if (n) { s.next.firstChild.prepend(icon(NP.next)); s.next.firstChild.title = n.title; }
}

async function playNext(n) {
  const r = await send("POST", "/api/watch/" + encodeURIComponent(n.id));
  if (r) toast(r.tv ? T.sentTo(n.title, r.tv) : r.player ? T.openingIn(n.title, r.player) : T.opening(n.title));
}

// skipOffer : le passage en cours, la règle du téléphone (Skips.current) : montré une demi-seconde avant son début, caché
// 1,5 s avant sa fin ; jamais pendant un direct ; pas pendant le générique de fin d'un film (rien vers quoi passer).
function skipOffer(c, m) {
  if (!m || c.live || phase(c) !== "on") return null;
  const pos = castPosition(), dur = c.dur;
  const seg = m.skips.find(g => { const end = g.end || dur; return pos >= g.start - .5 && end > 0 && pos < end - 1.5; });
  if (!seg) return null;
  if (seg.kind === "credits" && !m.next && (!seg.end || seg.end >= dur - 5)) return null;
  return { seg, next: seg.kind === "credits" ? m.next : null };
}

// drawSkip : « Passer l'intro », « Passer le récap », « Passer le générique » (ou « Épisode suivant » pendant le générique
// de fin quand on le connaît), juste au-dessus de la barre, au bout.
function drawSkip(s, c) {
  if (!s.skip) return;
  const o = skipOffer(c, S.castMore), np = T.nowPlaying;
  const key = o ? [o.seg.kind, o.seg.start, o.next && o.next.id, S.lang].join("|") : "";
  if (s.skipKey === key) return;
  s.skipKey = key;
  if (!o) return s.skip.replaceChildren();
  const label = o.next ? np.next : { intro: np.skipIntro, recap: np.skipRecap }[o.seg.kind] || np.skipCredits;
  const b = button(label, () => o.next ? playNext(o.next) : order("seek", o.seg.end || c.dur), "main skip");
  b.prepend(icon(o.next ? NP.next : NP.skip));
  s.skip.replaceChildren(b);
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
  else if (c.live && ready && !range && zapKey(e)) { /* chaîne suivante ou précédente (channels.js) */ }
  else if ((e.key === "ArrowLeft" || e.key === "ArrowRight") && !range && ready && !c.live && c.dur) {
    order("seek", Math.max(0, castPosition() + (e.key === "ArrowLeft" ? -10 : 10)));
  } else return;
  e.preventDefault();
  e.stopPropagation();
}
