"use strict";
// « Listes TV » et « Réseau » : les mêmes écrans que le téléphone (IptvScreen, NetworkScreen), en plus large. Tout ce qui
// est ajouté, renommé ou retiré ici part aussi sur les téléphones reliés (internal/sources). La page ne voit jamais
// l'adresse d'une liste ni un mot de passe : seulement des identifiants.
// openLists() et openNetwork() ouvrent l'écran par-dessus la page ; Échap, la flèche ou le menu de gauche le ferment.

const SRC = { node: null, kind: "", data: null, place: null, entries: null, error: "", loading: false, busy: false, searched: 0, gen: 0 };
const SRC_BACK = "M20 11H7.830l5.590-5.590L12 4l-8 8 8 8 1.410-1.410L7.830 13H20z";
const SRC_ADD = "M19 13h-6v6h-2v-6H5v-2h6V5h2v6h6z";
const SRC_LIST = "M21 3H3c-1.110 0-2 .890-2 2v12a2 2 0 0 0 2 2h5v2h8v-2h5c1.100 0 1.990-.900 1.990-2L23 5c0-1.110-.900-2-2-2zm0 14H3V5h18z";
const SRC_PC = "M20 18c1.100 0 2-.900 2-2V6c0-1.100-.900-2-2-2H4c-1.100 0-2 .900-2 2v10a2 2 0 0 0 2 2H0v2h24v-2zM4 6h16v10H4z";
const SRC_FOLDER = "M10 4H4c-1.100 0-2 .900-2 2v12c0 1.100.900 2 2 2h16c1.100 0 2-.900 2-2V8c0-1.100-.900-2-2-2h-8z";
const SRC_MOVIE = "M18 4l2 4h-3l-2-4h-2l2 4h-3l-2-4H8l2 4H7L5 4H4c-1.100 0-2 .900-2 2v12c0 1.100.900 2 2 2h16c1.100 0 2-.900 2-2V4z";
const SRC_HOME = "M10 20v-6h4v6h5v-8h3L12 3 2 12h3v8z";
const SRC_HOME_OFF = "M12 5.690l5 4.500V18h-2v-6H9v6H7v-7.810zM12 3 2 12h3v8h6v-6h2v6h6v-8h3z";
const SRC_STAR = "M12 17.270 18.180 21l-1.640-7.030L22 9.240l-7.190-.610L12 2 9.190 8.630 2 9.240l5.460 4.730L5.820 21z";
const SRC_STAR_OFF = "m22 9.240-7.190-.620L12 2 9.190 8.630 2 9.240l5.460 4.730L5.820 21 12 17.270 18.180 21l-1.630-7.030zM12 15.400l-3.760 2.270 1-4.280-3.320-2.880 4.380-.380L12 6.100l1.710 4.040 4.380.380-3.320 2.880 1 4.280z";
const SRC_PHONE = "M17 1.010 7 1c-1.100 0-2 .900-2 2v18c0 1.100.900 2 2 2h10c1.100 0 2-.900 2-2V3c0-1.100-.900-1.990-2-1.990zM17 19H7V5h10z";
const SRC_GLOBE = "M12 2C6.480 2 2 6.480 2 12s4.480 10 10 10 10-4.480 10-10S17.520 2 12 2zm-1 17.930c-3.950-.490-7-3.850-7-7.930 0-.620.080-1.210.210-1.790L9 15v1c0 1.100.900 2 2 2zm6.900-2.540c-.260-.810-1-1.390-1.900-1.390h-1v-3c0-.550-.450-1-1-1H8v-2h2c.550 0 1-.450 1-1V7h2c1.100 0 2-.900 2-2v-.410c2.930 1.190 5 4.060 5 7.410 0 2.080-.800 3.970-2.100 5.390z";

const st = () => T.sources;

function openLists() { srcOpen("lists"); }
function openNetwork() { srcOpen("network"); }

// networkFavorites : les dossiers du réseau mis en favori (sur le téléphone ou ici), pour « Mes favoris » de l'accueil.
// S'ouvrent depuis ce PC : les dossiers partagés du réseau, et ceux de ce PC même (« local ») mis en favori sur le téléphone.
function networkFavorites() {
  const list = typeof H !== "undefined" && H.prefs && H.prefs.folders || [];
  return list.filter(f => f.nas || f.local).map(f => {
    const ref = (f.ref || "").split("/").filter(Boolean);
    return f.local ? { id: f.key, name: f.title, local: true, folder: ref[0], dir: ref.slice(1).join("/") }
      : { id: f.key, name: f.title, nas: f.nas, device: f.device, ref: f.ref };
  });
}

// openNetworkFolder : un favori de l'accueil ouvert directement dans « Réseau », ou dans « Dossiers » pour un dossier de ce PC.
function openNetworkFolder(f) {
  if (f.local) {
    go("folders");
    L.place = { folder: f.folder, dir: f.dir || "" };
    arrange();
    return;
  }
  srcOpen("network");
  SRC.place = { host: f.nas, name: f.device || f.name, path: (f.ref || "").split("/").filter(Boolean) };
  srcBrowse();
}

function srcOpen(kind) {
  if (!T) return;
  SRC.kind = kind;
  SRC.place = null;
  SRC.entries = null;
  SRC.error = "";
  if (!SRC.node) {
    SRC.node = el("section", { class: "src-page", tabIndex: -1 });
    SRC.node.setAttribute("role", "dialog");
    SRC.node.setAttribute("aria-modal", "true");
    document.body.append(SRC.node);
    // Un changement arrivé pendant la saisie attend qu'on quitte le champ : la saisie n'est jamais effacée.
    SRC.node.addEventListener("focusout", () => setTimeout(() => {
      if (SRC.stale && !document.querySelector("dialog[open]") && !(document.activeElement && document.activeElement.closest(".src-page input"))) srcDraw();
    }, 0));
    document.body.classList.add("src-open");
    addEventListener("keydown", srcKeys, true);
    $("rail").addEventListener("click", srcClose, true);
  }
  srcDraw();
  SRC.node.focus({ preventScroll: true });
  srcListen(++SRC.gen);
  if (kind === "network") srcSearch(false);
}

function srcClose() {
  if (!SRC.node) return;
  SRC.gen++;
  SRC.node.remove();
  SRC.node = null;
  if ($("srctop")) $("srctop").remove();
  document.body.classList.remove("src-open");
  removeEventListener("keydown", srcKeys, true);
  $("rail").removeEventListener("click", srcClose, true);
}

function srcKeys(e) {
  if (e.key !== "Escape" || document.querySelector("dialog[open]") || picker.close) return;
  e.preventDefault();
  e.stopPropagation();
  srcBack();
}

function srcBack() {
  if (SRC.kind === "network" && SRC.place) {
    if (SRC.place.path.length) { SRC.place.path.pop(); srcBrowse(); } else { SRC.place = null; srcDraw(); }
  } else srcClose();
}

// srcListen attend les changements (ajout fini, inventaire d'un disque, téléphone qui donne ses sources).
async function srcListen(gen) {
  let key = "";
  while (gen === SRC.gen) {
    try {
      const r = await fetch("/api/sources?after=" + encodeURIComponent(key));
      if (!r.ok) throw new Error(r.status);
      const d = await r.json();
      if (gen !== SRC.gen) return;
      key = d.key;
      SRC.data = d;
      if (!document.querySelector(".src-page dialog[open]") && !(document.activeElement && document.activeElement.closest(".src-page input"))) srcDraw();
      else SRC.stale = true;
    } catch {
      await new Promise(ok => setTimeout(ok, 1500));
      key = "";
    }
  }
}

// srcCall envoie un ordre ; les erreurs deviennent les phrases du téléphone.
async function srcCall(method, path, body, raw) {
  try {
    const r = await fetch(path, { method, body: raw !== undefined ? raw : body === undefined ? undefined : JSON.stringify(body) });
    if (r.ok) return r.status === 204 ? true : await r.json();
    const e = (await r.json().catch(() => ({}))).error || {};
    return { failed: e.code || "erreur", message: e.message || "" };
  } catch {
    return { failed: "erreur", message: "" };
  }
}

function srcError(res, name) {
  const s = st();
  return { liste_invalide: s.errNotList, liste_illisible: s.errLoad, nas_identifiant: s.loginFailed, nas_refuse: s.loginDenied,
    nas_injoignable: s.unreachable(name || ""), nas_erreur: s.loginError(res.message), nas_absent: s.addNone }[res.failed] || T.error;
}

// Nom d'une liste gratuite « Tivicast · FR » : le pays dans la langue choisie, comme le téléphone.
function srcName(n) {
  const m = /^Tivicast · ([A-Z]{2,3})$/.exec(n || "");
  if (!m) return n;
  try {
    const type = m[1].length === 2 ? "region" : "language";
    const code = m[1].length === 2 ? (m[1] === "UK" ? "GB" : m[1]) : m[1].toLowerCase();
    const v = new Intl.DisplayNames([S.lang], { type }).of(code);
    return "Tivicast · " + v.charAt(0).toLocaleUpperCase(S.lang) + v.slice(1);
  } catch { return n; }
}

function srcTop(title, ...actions) {
  const back = button("", srcBack, "round");
  back.append(icon(SRC_BACK));
  back.setAttribute("aria-label", T.cancel);
  return el("div", { class: "src-top" }, back, el("h1", { class: "page-title" }, title), ...actions.filter(Boolean));
}

function srcIconButton(path, text, onclick, cls = "quiet") {
  const b = button("", onclick, cls + " src-ib");
  b.append(icon(path), el("span", {}, text));
  b.title = text; // fenêtre étroite : l'icône seule dans l'en-tête, le nom au survol
  return b;
}

function srcDraw() {
  if (!SRC.node) return;
  SRC.stale = false;
  const keep = SRC.node.scrollTop;
  SRC.node.replaceChildren(SRC.kind === "lists" ? srcLists() : SRC.place ? srcFolder() : srcNetwork());
  // La flèche, le titre et ses boutons montent dans l'en-tête, ferrés à gauche comme sur les autres écrans.
  const top = SRC.node.querySelector(".src-top"), old = $("srctop");
  if (old) old.remove();
  if (top) { top.id = "srctop"; $("title").after(top); }
  SRC.node.scrollTop = keep;
}

// ---------------------------------------------------------------- Listes TV

function srcLists() {
  const s = st(), d = SRC.data;
  if (!d) return el("div", {}, srcTop(s.lists), el("p", { class: "soft" }, s.loading));
  const lists = d.lists;
  const title = lists.some(l => l.xtream) ? s.mySources : s.lists;
  const add = srcIconButton(SRC_ADD, s.add, () => { const u = SRC.node.querySelector(".src-url"); if (u) { u.scrollIntoView({ block: "center", behavior: "smooth" }); u.focus(); } }, lists.length ? "quiet" : "main");
  const rows = lists.map(l => {
    const info = [s.count(l.count)];
    const phone = l.phone ? el("span", { class: "src-from", title: l.phone }, icon(SRC_PHONE), l.phone) : null;
    return el("div", { class: "row src-row" },
      el("span", { class: "src-badge" }, icon(l.xtream ? SRC_MOVIE : SRC_LIST)),
      el("div", {}, el("p", { class: "name" }, srcName(l.name)), el("p", { class: "small soft src-info" }, info.join(" · "), phone),
      el("div", { class: "src-actions" },
        l.mine && l.remote ? button(s.update, ev => srcUpdate(ev, l), "quiet") : null,
        button(s.guide, () => srcGuide(l), "quiet"),
        button(s.rename, () => srcRename(l), "quiet"),
        button(s.remove, () => srcRemove(l.id, srcName(l.name)), "quiet danger"))));
  });
  return el("div", { class: "src-body" },
    srcTop(title, add),
    el("div", { class: "src-columns" + (lists.length ? "" : " src-one") },
      lists.length ? el("section", { class: "card" }, el("div", { class: "src-rows" }, ...rows)) : null,
      srcAddPanel(!lists.length)));
}

function srcAddPanel(first) {
  const s = st(), d = SRC.data;
  const busy = () => SRC.busy;
  const status = el("p", { class: "small src-status", role: "status" });
  const say = (text, bad) => { status.textContent = text; status.classList.toggle("warn", !!bad); };
  async function run(btn, work) {
    if (SRC.busy) return;
    SRC.busy = true;
    for (const b of SRC.node.querySelectorAll(".src-add button")) b.disabled = true;
    say(s.loading);
    const r = await work();
    SRC.busy = false;
    for (const b of SRC.node.querySelectorAll(".src-add button")) b.disabled = false;
    if (r && r.failed) say(srcError(r), true);
    else { say(""); if (SRC.stale) srcDraw(); }
    return r;
  }
  const url = el("input", { type: "text", class: "src-url", placeholder: "https://…", spellcheck: false });
  url.setAttribute("aria-label", s.urlHint);
  const go = button(s.import, () => url.value.trim().startsWith("http") && run(go, async () => {
    const r = await srcCall("POST", "/api/sources/lists", { url: url.value.trim() });
    if (r === true) url.value = "";
    return r;
  }), "main");
  url.addEventListener("keydown", e => { if (e.key === "Enter") go.click(); });
  url.addEventListener("input", () => { go.disabled = busy() || !url.value.trim().startsWith("http"); });
  go.disabled = true;
  const pick = el("input", { type: "file", accept: ".m3u,.m3u8,audio/x-mpegurl,audio/mpegurl,text/plain", class: "offscreen" });
  pick.addEventListener("change", () => {
    const f = pick.files && pick.files[0];
    pick.value = "";
    if (f) run(null, async () => srcCall("POST", "/api/sources/file?name=" + encodeURIComponent(f.name), undefined, await f.arrayBuffer()));
  });
  const file = srcIconButton(SRC_FOLDER, s.file, () => pick.click(), "");
  // Le service de chaînes (abonnement) : l'adresse du serveur et les identifiants du fournisseur.
  const server = el("input", { type: "text", placeholder: "http://…", spellcheck: false });
  const user = el("input", { type: "text", spellcheck: false, autocomplete: "off" });
  const pass = el("input", { type: "password", autocomplete: "off" });
  const login = button(s.import, () => server.value.trim() && user.value.trim() && run(login, async () => {
    const r = await srcCall("POST", "/api/sources/xtream", { server: server.value, user: user.value, pass: pass.value });
    if (r === true) server.value = user.value = pass.value = "";
    return r;
  }), "src-solid");
  const field = (label, input) => el("label", { class: "src-field" }, el("span", { class: "small soft" }, label), input);
  const free = d && !d.free ? el("button", { type: "button", class: "src-free", onclick: () => run(null, () => srcCall("POST", "/api/sources/free")) },
    icon(SRC_GLOBE), el("span", {}, el("span", { class: "name" }, s.tryFree), el("span", { class: "small soft" }, s.tryFreeSub))) : null;
  return el("section", { class: "card src-add" },
    first ? el("p", {}, s.intro) : el("h2", { class: "section" }, s.add),
    field(s.urlHint, el("div", { class: "src-line" }, url, go)),
    el("div", { class: "src-line" }, file, pick),
    free,
    el("div", { class: "src-service" },
      el("p", { class: "name" }, s.service), el("p", { class: "small soft" }, s.serviceSub),
      field(s.server, server), el("div", { class: "src-pair" }, field(s.user, user), field(s.password, pass)),
      el("div", { class: "src-line" }, login)),
    status,
    el("p", { class: "small soft" }, s.note));
}

async function srcUpdate(ev, l) {
  const b = ev.currentTarget;
  b.disabled = true;
  toast(st().loading);
  const r = await srcCall("POST", "/api/sources/" + encodeURIComponent(l.id) + "/update");
  b.disabled = false;
  if (r.failed) toast(srcError(r));
}

async function srcRemove(id, name) {
  const r = await srcCall("DELETE", "/api/sources/" + encodeURIComponent(id));
  if (r.failed) toast(srcError(r, name));
}

// srcAsk : une petite fenêtre avec un champ, comme celles du téléphone (renommer, guide des programmes).
function srcAsk(title, help, label, value, yes, done, placeholder = "") {
  const input = el("input", { type: "text", value: value || "", placeholder, spellcheck: false });
  input.setAttribute("aria-label", label);
  const ok = button(yes, async () => { if (await done(input.value) !== false) d.close(); }, "main");
  input.addEventListener("keydown", e => { if (e.key === "Enter") { e.preventDefault(); ok.click(); } });
  const d = el("dialog", { class: "src-dialog", onclose: () => { d.remove(); if (SRC.stale) srcDraw(); } },
    el("h2", { class: "section" }, title),
    help ? el("p", { class: "soft" }, help) : null,
    el("label", { class: "src-field" }, el("span", { class: "small soft" }, label), input),
    el("div", { class: "head" }, el("span", { class: "grow" }), button(T.cancel, () => d.close(), "quiet"), ok));
  document.body.append(d);
  d.showModal();
  input.select();
}

function srcRename(l) {
  const s = st();
  srcAsk(s.rename, "", s.rename, srcName(l.name), s.save, async v => {
    if (!v.trim()) return false;
    const r = await srcCall("POST", "/api/sources/" + encodeURIComponent(l.id) + "/rename", { name: v.trim() });
    if (r.failed) toast(srcError(r));
  });
}

function srcGuide(l) {
  const s = st();
  srcAsk(s.guide, s.guideHelp, s.guideHint, l.guide, s.save, async v => {
    const r = await srcCall("POST", "/api/sources/" + encodeURIComponent(l.id) + "/guide", { url: v.trim() });
    if (r.failed) toast(srcError(r));
  }, "https://…");
}

// ---------------------------------------------------------------- Réseau

function srcSearch(force) {
  if (!force && Date.now() - SRC.searched < 60000) return;
  SRC.searched = Date.now();
  srcCall("POST", "/api/sources/search");
}

function srcDevices() {
  const d = SRC.data;
  if (!d) return [];
  const out = d.hosts.map(h => ({ ...h, saved: true }));
  for (const f of d.found) if (!out.some(h => h.id === f.id)) out.push({ ...f, saved: false });
  return out.sort((a, b) => (b.saved - a.saved) || a.name.localeCompare(b.name));
}

function srcNetwork() {
  const s = st(), d = SRC.data;
  if (!d) return el("div", {}, srcTop(s.network), el("p", { class: "soft" }, s.searching));
  const again = d.searching ? null : srcIconButton("M17.650 6.350A7.958 7.958 0 0 0 12 4c-4.420 0-7.990 3.580-7.990 8s3.570 8 7.990 8c3.730 0 6.840-2.550 7.730-6h-2.080A5.990 5.990 0 0 1 12 18c-3.310 0-6-2.690-6-6s2.690-6 6-6c1.660 0 3.140.690 4.220 1.780L13 11h7V4z", s.searchAgain, () => srcSearch(true));
  const devices = srcDevices().map(h => {
    const open = el("button", { type: "button", class: "src-device", onclick: () => { SRC.place = { host: h.id, name: h.name, path: [] }; srcBrowse(); } },
      el("span", { class: "src-badge" }, icon(SRC_PC)),
      el("span", { class: "src-text" }, el("span", { class: "name" }, h.name),
        el("span", { class: "small soft src-info" }, s.sharedFolders + " · " + h.host, h.phone ? el("span", { class: "src-from" }, icon(SRC_PHONE), h.phone) : null)));
    return el("div", { class: "src-device-row" }, open, h.mine ? button(s.forget, () => srcCall("DELETE", "/api/sources/hosts/" + encodeURIComponent(h.id)), "quiet danger") : null);
  });
  const shares = d.shares.map(sh => el("div", { class: "row src-row" },
    el("span", { class: "src-badge" }, icon(SRC_FOLDER)),
    el("div", {}, el("p", { class: "name" }, sh.title),
      el("p", { class: "small soft src-info" }, sh.device + " · " + (sh.scanning ? T.scanning : sh.phone && !sh.mine ? "" : s.videosCount(sh.count)),
        sh.phone ? el("span", { class: "src-from" }, icon(SRC_PHONE), sh.phone) : null)),
    el("div", { class: "row-buttons" }, button(s.videosRemove, () => srcRemove(sh.id, sh.title), "quiet danger"))));
  const add = srcIconButton(SRC_ADD, s.addComputer, srcAddComputer);
  return el("div", { class: "src-body" },
    srcTop(s.network, add, again),
    el("div", { class: "src-columns" },
      el("section", { class: "card" },
        el("div", { class: "titled" }, el("h2", { class: "section" }, s.found), d.searching ? el("span", { class: "small soft src-searching" }, el("span", { class: "src-spin" }), s.searching) : null),
        devices.length ? el("div", { class: "src-devices" }, ...devices) : !d.searching ? el("p", { class: "soft" }, s.none) : null),
      el("section", { class: "card" },
        el("div", { class: "titled" }, el("h2", { class: "section" }, s.videos),
          d.shares.some(x => x.mine) ? button(s.refresh, () => srcCall("POST", "/api/sources/rescan"), "quiet") : null),
        el("p", { class: "small soft" }, s.videosSub),
        shares.length ? el("div", { class: "src-rows" }, ...shares) : el("p", { class: "small soft" }, s.videosEmpty))),
    srcHelp(!devices.length && !d.searching));
}

function srcHelp(open) {
  const s = st();
  // Sur le PC, seul le NAS compte : les vidéos de ce PC, Tivicast les partage déjà.
  return el("details", { class: "card src-help", open },
    el("summary", { class: "section" }, s.helpTitle),
    el("p", { class: "soft" }, s.helpIntro),
    el("p", { class: "src-help-text" }, s.helpNas));
}

// srcBrowse ouvre un dossier de l'appareil choisi ; sans compte accepté, la fenêtre de connexion d'abord.
async function srcBrowse() {
  const p = SRC.place;
  if (!p) return;
  SRC.loading = true;
  SRC.error = "";
  SRC.entries = null;
  srcDraw();
  const r = await srcCall("GET", "/api/sources/hosts/" + encodeURIComponent(p.host) + "/list?path=" + encodeURIComponent(p.path.join("/")));
  if (SRC.place !== p) return;
  SRC.loading = false;
  if (r.failed === "nas_identifiant") {
    if (!p.path.length) SRC.place = null;
    else p.path.pop();
    srcDraw();
    return srcLogin(p);
  }
  if (r.failed) SRC.error = r.failed === "nas_erreur" || r.failed === "nas_injoignable" ? srcError(r, p.name) : st().folderError;
  else { SRC.entries = r.entries; SRC.fav = r.fav; SRC.favKey = r.favKey; }
  srcDraw();
}

// srcRefresh relit le dossier ouvert sans effacer ce qui est montré (après une lecture, un « vu », une étoile).
async function srcRefresh() {
  const p = SRC.place;
  if (!p || SRC.loading) return;
  const r = await srcCall("GET", "/api/sources/hosts/" + encodeURIComponent(p.host) + "/list?path=" + encodeURIComponent(p.path.join("/")));
  if (SRC.place !== p || r.failed) return;
  SRC.entries = r.entries; SRC.fav = r.fav; SRC.favKey = r.favKey;
  srcDraw();
}

// srcWatch lit une vidéo du dossier ouvert : sur la télé choisie, sinon sur ce PC (here : sur ce PC quoi qu'il arrive),
// là où l'on s'était arrêté sauf restart, comme les autres vidéos.
async function srcWatch(p, e, restart, here) {
  const path = [...p.path, e.name].join("/"), title = e.name.replace(/\.[^.]+$/, "");
  toast(T.opening(title));
  const again = () => srcWatch(p, e, restart, here);
  const r = await send("POST", "/api/sources/hosts/" + encodeURIComponent(p.host) + "/watch", { path, restart: !!restart, here: !!here }, {
    lecteur_a_choisir: () => openWith(null, null, true, again),
    lecteur_absent: () => ask(T.noPlayer, T.getVlc, getVlc),
  });
  opened(r, title);
  if (r) setTimeout(srcRefresh, 1500);
}

async function srcSeen(p, names, done) {
  if (await send("POST", "/api/sources/hosts/" + encodeURIComponent(p.host) + "/seen", { paths: names.map(n => [...p.path, n].join("/")), done })) srcRefresh();
}

// srcFavorite : l'étoile du téléphone. Juste ajouté : on propose de le personnaliser (nom, icône, couleur), sans obligation.
async function srcFavorite(p) {
  const on = !SRC.fav, title = p.path.length ? p.path[p.path.length - 1] : p.name, key = "f:" + SRC.favKey;
  if (!await send("POST", "/api/sources/hosts/" + encodeURIComponent(p.host) + "/favorite", { path: p.path.join("/"), title, on })) return;
  SRC.fav = on;
  srcDraw();
  if (typeof loadHome === "function") await loadHome(true);
  if (on && typeof styleDialog === "function" && H.prefs) styleDialog(key, title, HOME_ICONS.nas);
}

// srcVideo : une vidéo du dossier, comme une vidéo de la collection : clic pour la lire, où l'on en est, clic droit.
function srcVideo(p, e) {
  const t = T, frame = el("span", { class: "src-thumb" }, icon(SRC_MOVIE));
  if (e.done) frame.append(el("span", { class: "seen", title: t.seen1 }, icon(TICK)));
  const b = el("button", { type: "button", class: "src-entry file", title: e.name, onclick: () => srcWatch(p, e) }, frame,
    el("span", { class: "src-name" }, el("span", {}, e.name), e.resume && e.dur ? bar(e.pos / e.dur) : null));
  return withContext(b, () => [...playActions(here => srcWatch(p, e, false, here)), e.resume ? [t.restart, () => srcWatch(p, e, true)] : null, "-",
    [e.done ? t.menu.markUnseen : t.markSeen, () => srcSeen(p, [e.name], !e.done)]]);
}

function srcFolder() {
  const s = st(), p = SRC.place, d = SRC.data || { shares: [] };
  const ref = p.path.join("/");
  const steps = [p.name, ...p.path];
  const crumbs = el("div", { class: "src-crumbs" }, ...steps.flatMap((t, i) => {
    const last = i === steps.length - 1;
    const b = last ? el("span", {}, t) : button(t, () => { p.path.length = i; srcBrowse(); }, "quiet");
    return i ? [el("span", { class: "soft" }, "›"), b] : [b];
  }));
  const on = d.shares.find(sh => sh.host === p.host && sh.ref === ref);
  const home = SRC.entries ? srcIconButton(on ? SRC_HOME : SRC_HOME_OFF, on ? s.removeHome : s.showOnHome, async () => {
    const r = on ? await srcCall("DELETE", "/api/sources/" + encodeURIComponent(on.id))
      : await srcCall("POST", "/api/sources/shares", { host: p.host, ref, title: p.path.length ? p.path[p.path.length - 1] : p.name });
    if (r.failed) toast(srcError(r, p.name));
    else toast(on ? s.offHome : s.onHome);
  }, on ? "main" : "") : null;
  // ★ : le dossier ouvert ressort dans « Mes favoris » sur l'accueil (l'appareil entier aussi, à sa racine).
  const star = SRC.entries ? srcIconButton(SRC.fav ? SRC_STAR : SRC_STAR_OFF, SRC.fav ? s.favRemove : s.favAdd, () => srcFavorite(p), SRC.fav ? "main" : "") : null;
  let body;
  if (SRC.loading) body = el("p", { class: "soft src-searching" }, el("span", { class: "src-spin" }));
  else if (SRC.error) body = el("p", { class: "warn" }, SRC.error);
  else if (!SRC.entries.length) body = el("p", { class: "soft" }, s.emptyFolder);
  else body = el("div", { class: "src-entries" }, ...SRC.entries.map(e => e.folder
    ? el("button", { type: "button", class: "src-entry", onclick: () => { p.path.push(e.name); srcBrowse(); } }, icon(SRC_FOLDER), el("span", {}, e.name))
    : srcVideo(p, e)));
  return el("div", { class: "src-body" },
    srcTop(steps[steps.length - 1], home, star),
    steps.length > 1 ? crumbs : null,
    el("section", { class: "card" }, body));
}

function srcLogin(p) {
  const s = st();
  const user = el("input", { type: "text", spellcheck: false, autocomplete: "off" });
  const pass = el("input", { type: "password", autocomplete: "off" });
  const show = button("", () => { pass.type = pass.type === "password" ? "text" : "password"; }, "quiet src-eye");
  show.append(icon("M12 4.500C7 4.500 2.730 7.610 1 12c1.730 4.390 6 7.500 11 7.500s9.270-3.110 11-7.500c-1.730-4.390-6-7.500-11-7.500zM12 17a5 5 0 1 1 0-10 5 5 0 0 1 0 10zm0-8a3 3 0 1 0 0 6 3 3 0 0 0 0-6z"));
  show.setAttribute("aria-label", s.password);
  const keep = el("input", { type: "checkbox", checked: true });
  const fail = el("p", { class: "warn", role: "alert" });
  const ok = button(s.login, async () => {
    if (!user.value.trim()) return;
    ok.disabled = true;
    const r = await srcCall("POST", "/api/sources/hosts/" + encodeURIComponent(p.host) + "/login", { user: user.value, pass: pass.value, remember: keep.checked });
    ok.disabled = false;
    if (r.failed) { fail.textContent = srcError(r, p.name); return; }
    d.close();
    SRC.place = p;
    srcBrowse();
  }, "main");
  pass.addEventListener("keydown", e => { if (e.key === "Enter") ok.click(); });
  const d = el("dialog", { class: "src-dialog", onclose: () => { d.remove(); if (SRC.stale) srcDraw(); } },
    el("h2", { class: "section" }, s.loginTitle(p.name)),
    el("p", { class: "soft" }, s.loginHelp),
    el("label", { class: "src-field" }, el("span", { class: "small soft" }, s.user), user),
    el("label", { class: "src-field" }, el("span", { class: "small soft" }, s.password), el("div", { class: "src-line" }, pass, show)),
    el("label", { class: "src-check" }, keep, el("span", {}, s.remember)),
    fail,
    el("div", { class: "head" }, el("span", { class: "grow" }), button(T.cancel, () => d.close(), "quiet"), ok));
  document.body.append(d);
  d.showModal();
  user.focus();
}

function srcAddComputer() {
  const s = st();
  const input = el("input", { type: "text", spellcheck: false, placeholder: "192.168.1.40" });
  const fail = el("p", { class: "warn", role: "alert" });
  const ok = button(s.ok, async () => {
    if (!input.value.trim()) return;
    ok.disabled = true;
    const r = await srcCall("POST", "/api/sources/hosts", { address: input.value });
    ok.disabled = false;
    if (r.failed) { fail.textContent = s.addNone; return; }
    d.close();
    SRC.place = { host: r.id, name: r.name, path: r.share ? r.share.split("/") : [] };
    srcBrowse();
  }, "main");
  input.addEventListener("keydown", e => { if (e.key === "Enter") ok.click(); });
  input.addEventListener("input", () => { fail.textContent = ""; });
  const d = el("dialog", { class: "src-dialog", onclose: () => d.remove() },
    el("h2", { class: "section" }, s.addComputer),
    el("label", { class: "src-field" }, el("span", { class: "small soft" }, s.addHint), input),
    el("p", { class: "small soft" }, s.addHelp),
    fail,
    el("div", { class: "head" }, el("span", { class: "grow" }), button(T.cancel, () => d.close(), "quiet"), ok));
  document.body.append(d);
  d.showModal();
  input.focus();
}
