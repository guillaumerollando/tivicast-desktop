"use strict";
// La télé : la choisir en haut de la fenêtre, puis la commander par la barre du bas pendant la lecture.

const TV = { menu: null, bar: null, key: "", drag: false, timer: 0 };
const CAST = "M21 3H3a2 2 0 0 0-2 2v3h2V5h18v14h-7v2h7a2 2 0 0 0 2-2V5a2 2 0 0 0-2-2zM1 18v3h3a3 3 0 0 0-3-3zm0-4v2a5 5 0 0 1 5 5h2a7 7 0 0 0-7-7zm0-4v2a9 9 0 0 1 9 9h2A11 11 0 0 0 1 10z";
const PC = "M20 18a2 2 0 0 0 2-2V6a2 2 0 0 0-2-2H4a2 2 0 0 0-2 2v10a2 2 0 0 0 2 2H0v2h24v-2zM4 6h16v10H4z";
const TICK = "M9.500 16.200 5.300 12l-1.400 1.400 5.600 5.600 12-12-1.400-1.400z";

const chosenTV = () => S.tvs.find(t => t.id === S.tv);

function drawTVButton() {
  const b = $("tv"), t = chosenTV(), name = t ? t.name : T.thisPc, key = name + S.lang + !!t;
  if (b.sig !== key) {
    b.sig = key;
    b.className = "quiet tv" + (t ? " on" : "");
    b.replaceChildren(icon(t ? CAST : PC), el("span", {}, name));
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

// ---------------------------------------------------------------- barre de lecture

const clock = s => {
  s = Math.max(0, Math.round(s));
  const h = Math.floor(s / 3600), m = Math.floor(s / 60) % 60, x = String(s % 60).padStart(2, "0");
  return h ? `${h}:${String(m).padStart(2, "0")}:${x}` : `${m}:${x}`;
};
const PAUSE = "M6 5h4v14H6zm8 0h4v14h-4z", STOP = "M6 6h12v12H6z",
  BACK10 = "M12 5V1L7 6l5 5V7a6 6 0 1 1-6 6H4a8 8 0 1 0 8-8z", FORWARD10 = "M12 5V1l5 5-5 5V7a6 6 0 1 0 6 6h2a8 8 0 1 1-8-8z",
  SOUND = "M3 9v6h4l5 5V4L7 9zm13.500 3A4.500 4.500 0 0 0 14 8v8a4.500 4.500 0 0 0 2.500-4zM14 3.200v2.100a7 7 0 0 1 0 13.400v2.100a9 9 0 0 0 0-17.600z";

function castPosition() {
  const c = S.cast, p = c.pos + (c.state === "playing" ? (Date.now() - c.at) / 1000 : 0);
  return c.dur ? Math.min(p, c.dur) : p;
}
const order = (what, value) => send("POST", "/api/cast/" + what, { value });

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

function drawBar() {
  const c = S.cast, box = $("cast");
  document.body.classList.toggle("casting", !!c);
  box.hidden = !c;
  if (!c) {
    TV.bar = null;
    clearInterval(TV.timer);
    return box.replaceChildren();
  }
  const key = [c.key, c.tv, c.live, c.title, S.lang].join("|");
  if (!TV.bar || TV.bar.key !== key) {
    const b = TV.bar = { key };
    const jump = by => () => order("seek", Math.max(0, castPosition() + by));
    b.sub = el("p", { class: "small soft" });
    b.time = el("span", { class: "time" });
    b.end = el("span", { class: "time" });
    b.play = tool("", ICONS.play, () => order("toggle"), "main");
    b.seek = slider(T.play, 0, v => order("seek", v), v => { b.time.textContent = clock(v); });
    b.volume = slider(T.volume, 100, v => order("volume", v));
    b.sound = el("div", { class: "sound" }, icon(SOUND), b.volume);
    b.seekBox = el("div", { class: "seek" }, b.time, b.seek, b.end);
    const cover = el("span", { class: "art" }, el("span", { class: "blank" }, icon(ICONS.movie)), picture("/api/cast/poster?" + encodeURIComponent(c.key)));
    box.replaceChildren(
      el("div", { class: "cast-what" }, cover, el("div", {}, el("p", { class: "name", dir: "auto", title: c.title }, c.title), b.sub)),
      el("div", { class: "cast-play" },
        el("div", { class: "cast-tools" }, c.live ? "" : tool(T.back10, BACK10, jump(-10)), b.play, c.live ? "" : tool(T.forward10, FORWARD10, jump(10))), b.seekBox),
      el("div", { class: "cast-end" }, b.sound, tool(T.stop, STOP, () => order("stop"))));
  }
  const b = TV.bar, t = S.tvs.find(x => x.id === c.tv);
  b.sub.textContent = c.state === "loading" ? T.tvLoading : [t && t.name, c.live && T.live].filter(Boolean).join("  ·  ");
  const paused = c.state === "paused", label = paused ? T.play : T.pauseVideo;
  b.play.replaceChildren(icon(paused ? ICONS.play : PAUSE));
  b.play.title = label;
  b.play.setAttribute("aria-label", label);
  b.play.disabled = c.state === "loading";
  b.seekBox.hidden = c.live || !c.dur;
  b.sound.hidden = c.volume < 0;
  if (!b.volume.held && c.volume >= 0) { b.volume.value = c.volume; b.volume.paint(); }
  const tick = () => {
    if (!S.cast || b.seek.held || b.seekBox.hidden) return;
    const p = castPosition();
    b.seek.max = Math.round(S.cast.dur);
    b.seek.value = p;
    b.seek.paint();
    b.time.textContent = clock(p);
    b.end.textContent = clock(S.cast.dur);
  };
  tick();
  clearInterval(TV.timer);
  if (c.state === "playing" && !c.live) TV.timer = setInterval(() => { if (!document.hidden) tick(); }, 1000);
}
