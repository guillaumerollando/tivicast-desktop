"use strict";
// Toute la fenêtre : elle attend l'état du programme (sans l'interroger en boucle) et redessine ce qui a changé.

const TEXTS = {
  fr: {
    title: "Tivicast pour PC",
    ready: "Prêt", paused: "En pause", no_network: "Pas de réseau", blocked: "Bloqué", setup: "",
    pause: "Mettre en pause", resume: "Reprendre", settings: "Réglages", back: "Retour",
    welcome: "Choisis le dossier de tes films",
    welcomeText: "Tes vidéos restent sur ce PC. Seuls les téléphones que tu relies peuvent les voir, et seulement chez toi.",
    welcomeWindows: "Windows va te demander si Tivicast peut utiliser le réseau. Réponds « Autoriser » : sans ça, ton téléphone ne verra pas ce PC.",
    choose: "Choisir un dossier", pickTitle: "Choisis le dossier à partager",
    folders: "Dossiers partagés", addFolder: "Ajouter", videos: n => n === 0 ? "Aucune vidéo trouvée" : n === 1 ? "1 vidéo" : `${n} vidéos`,
    scanning: "Recherche des vidéos…", stopSharing: "Ne plus partager", confirmFolder: n => `Ne plus partager « ${n} » ? Aucun fichier ne sera effacé.`,
    phones: "Téléphones reliés", addPhone: "Relier un téléphone", noPhone: "Aucun téléphone relié pour l'instant.",
    remove: "Retirer", confirmPhone: n => `Retirer « ${n} » ? Il n'aura plus accès à ce PC.`, online: "Connecté",
    seen: d => `Vu ${d}`, playing: n => `En lecture : ${n}`,
    pairTitle: "Relie ton téléphone", pair1: "Installe Tivicast sur ton téléphone.", pair2: "Mets-le sur le même Wi-Fi que ce PC.",
    pair3: "Vise ce code avec l'appareil photo.", pairCode: "Le code ne passe pas ? Dans Tivicast, ouvre Réseau, choisis ce PC et tape :",
    cancel: "Annuler", later: "Plus tard", paired: n => `${n} est relié`, pairedText: "Ouvre Tivicast sur ton téléphone : tes vidéos sont là. Tu peux fermer cette fenêtre, le partage continue.",
    noTray: " Pour la rouvrir, lance Tivicast à nouveau.", finish: "Terminé",
    autostart: "Lancer avec l'ordinateur", autostartText: "Tes films sont prêts dès que tu ouvres ta session.",
    pcName: "Nom de ce PC", pcNameText: "Tel que ton téléphone le montre.", language: "Langue",
    share: "Partager Tivicast", shareText: "Copie un message à envoyer à un ami.", shared: "Message copié",
    shareMessage: "J'envoie mes films du PC à la télé avec Tivicast, une appli gratuite et libre : https://rollandostudio.com",
    bug: "Signaler un problème", bugText: "On lit tout et on répond.", journal: "Ouvrir le journal", quit: "Quitter Tivicast", quitText: "Le partage s'arrête jusqu'au prochain lancement.",
    by: "Fait par", site: "Découvrir nos autres applis", version: v => `Version ${v}`,
    noticeNetwork: "Ce PC n'est relié à aucun réseau. Branche-le à ta box ou au Wi-Fi, le partage reprendra tout seul.",
    noticeBlocked: "Windows bloque Tivicast. Ouvre « Autoriser une application via le Pare-feu Windows », puis coche Tivicast pour les réseaux privés. Si ton compte n'est pas administrateur, il faut le mot de passe d'un administrateur.",
    noticeMaybe: "Ton téléphone ne trouve pas ce PC ? Un pare-feu est actif et bloque peut-être Tivicast.",
    errors: {
      dossier_introuvable: "Ce dossier n'existe plus.", disque_absent: "Le disque n'est pas branché.", acces_refuse: "Ce PC n'a pas le droit de lire ce dossier.",
      dossier_deja_partage: "Ce dossier est déjà partagé.", dossier_trop_large: "Choisis un dossier précis, pas tout le disque du système.",
    },
    error: "Ça n'a pas marché. Réessaie.",
  },
  en: {
    title: "Tivicast for PC",
    ready: "Ready", paused: "Paused", no_network: "No network", blocked: "Blocked", setup: "",
    pause: "Pause", resume: "Resume", settings: "Settings", back: "Back",
    welcome: "Choose your movies folder",
    welcomeText: "Your videos stay on this PC. Only the phones you connect can see them, and only at home.",
    welcomeWindows: "Windows will ask whether Tivicast can use the network. Choose “Allow”: otherwise your phone won't see this PC.",
    choose: "Choose a folder", pickTitle: "Choose the folder to share",
    folders: "Shared folders", addFolder: "Add", videos: n => n === 0 ? "No videos found" : n === 1 ? "1 video" : `${n} videos`,
    scanning: "Looking for videos…", stopSharing: "Stop sharing", confirmFolder: n => `Stop sharing “${n}”? No files will be deleted.`,
    phones: "Connected phones", addPhone: "Connect a phone", noPhone: "No phone connected yet.",
    remove: "Remove", confirmPhone: n => `Remove “${n}”? It will lose access to this PC.`, online: "Online",
    seen: d => `Seen ${d}`, playing: n => `Now playing: ${n}`,
    pairTitle: "Connect your phone", pair1: "Install Tivicast on your phone.", pair2: "Join the same Wi-Fi as this PC.",
    pair3: "Point the camera at this code.", pairCode: "Code not scanning? In Tivicast, open Network, choose this PC and type:",
    cancel: "Cancel", later: "Later", paired: n => `${n} is connected`, pairedText: "Open Tivicast on your phone: your videos are there. You can close this window, sharing keeps running.",
    noTray: " To open it again, launch Tivicast.", finish: "Done",
    autostart: "Start with the computer", autostartText: "Your movies are ready as soon as you sign in.",
    pcName: "Name of this PC", pcNameText: "As shown on your phone.", language: "Language",
    share: "Share Tivicast", shareText: "Copies a message to send to a friend.", shared: "Message copied",
    shareMessage: "I send movies from my PC to my TV with Tivicast, a free and open source app: https://rollandostudio.com",
    bug: "Report a problem", bugText: "We read everything and reply.", journal: "Open the log", quit: "Quit Tivicast", quitText: "Sharing stops until the next launch.",
    by: "Made by", site: "Discover our other apps", version: v => `Version ${v}`,
    noticeNetwork: "This PC isn't connected to a network. Connect it to your router or Wi-Fi and sharing will resume by itself.",
    noticeBlocked: "Windows is blocking Tivicast. Open “Allow an app through Windows Firewall” and tick Tivicast for private networks. If your account isn't an administrator, you'll need an administrator's password.",
    noticeMaybe: "Phone can't find this PC? A firewall is on and may be blocking Tivicast.",
    errors: {
      dossier_introuvable: "This folder no longer exists.", disque_absent: "The drive isn't plugged in.", acces_refuse: "This PC isn't allowed to read this folder.",
      dossier_deja_partage: "This folder is already shared.", dossier_trop_large: "Choose a specific folder, not the whole system drive.",
    },
    error: "That didn't work. Try again.",
  },
};

let S = null;          // dernier état reçu
let T = TEXTS.fr;
let view = "home";     // home, pair, paired, settings
let known = null;      // appareils connus à l'ouverture de l'écran « Relier »
let newPhone = "";
let drawn = "";
const $ = id => document.getElementById(id);

// el fabrique un élément ; les textes passent toujours par textContent, jamais interprétés comme du code.
function el(tag, props = {}, ...children) {
  const e = document.createElement(tag);
  for (const [k, v] of Object.entries(props)) {
    if (k === "class") e.className = v;
    else if (k.startsWith("on")) e.addEventListener(k.slice(2), v);
    else e[k] = v;
  }
  e.append(...children.filter(c => c !== null && c !== undefined && c !== ""));
  return e;
}
const button = (text, onclick, cls = "") => el("button", { class: cls, onclick, type: "button" }, text);

function toast(text) {
  const t = $("toast");
  t.textContent = text;
  t.classList.add("on");
  clearTimeout(toast.timer);
  toast.timer = setTimeout(() => t.classList.remove("on"), 3500);
}

// ask demande confirmation avant une action qui coupe quelque chose.
function ask(text, yes, action) {
  const d = el("dialog", { onclose: () => d.remove() },
    el("p", {}, text),
    el("div", { class: "head" }, el("span", { class: "grow" }),
      button(T.cancel, () => d.close(), "quiet"), button(yes, () => { d.close(); action(); }, "main")));
  document.body.append(d);
  d.showModal();
}

async function copy(text) {
  try {
    await navigator.clipboard.writeText(text);
    return true;
  } catch { // la page n'a pas toujours droit au presse-papiers selon le système
    const t = el("textarea", { value: text, class: "offscreen" });
    document.body.append(t);
    t.select();
    const ok = document.execCommand("copy");
    t.remove();
    return ok;
  }
}

async function send(method, path, body) {
  try {
    const r = await fetch(path, { method, body: body === undefined ? undefined : JSON.stringify(body) });
    if (r.ok) return true;
    const e = await r.json().catch(() => ({}));
    toast(T.errors[e.error && e.error.code] || T.error);
  } catch {
    toast(T.error);
  }
  return false;
}

async function pickFolder(ev) {
  const b = ev.currentTarget;
  b.disabled = true;
  try {
    const r = await fetch("/window/pick?title=" + encodeURIComponent(T.pickTitle), { method: "POST" });
    const { path } = await r.json();
    const first = S.folders.length === 0;
    if (path && await send("POST", "/api/folders", { path }) && first && S.devices.length === 0) startPairing();
  } finally {
    b.disabled = false;
  }
}

function startPairing() {
  known = new Set(S.devices.map(d => d.id));
  view = "pair";
  send("POST", "/api/pairing");
  render();
}

function go(v) {
  if (view === "pair" && v !== "pair") send("DELETE", "/api/pairing");
  view = v;
  render(true);
}

function ago(ms) {
  const min = Math.round((ms - Date.now()) / 60000);
  const f = new Intl.RelativeTimeFormat(S.lang, { numeric: "auto" });
  if (min > -60) return f.format(min, "minute");
  if (min > -1440) return f.format(Math.round(min / 60), "hour");
  return f.format(Math.round(min / 1440), "day");
}

function welcome() {
  return el("section", { class: "hero" },
    el("h2", {}, T.welcome),
    el("p", { class: "soft" }, T.welcomeText),
    S.os === "windows" ? el("p", { class: "soft" }, T.welcomeWindows) : null,
    button(T.choose, pickFolder, "main big"));
}

function home() {
  const folders = S.folders.map(f => el("div", { class: "row" },
    el("div", {},
      el("p", { class: "name", title: f.path }, f.name),
      !f.available ? el("p", { class: "small warn" }, T.errors[f.code] || T.error)
        : el("p", { class: "small soft" }, f.scanning && f.items === 0 ? T.scanning : T.videos(f.items))),
    button(T.stopSharing, () => ask(T.confirmFolder(f.name), T.stopSharing, () => send("DELETE", "/api/folders/" + encodeURIComponent(f.id))), "quiet danger")));
  const phones = S.devices.map(d => el("div", { class: "row" },
    el("div", {},
      el("p", { class: "name" }, d.name),
      d.online ? el("p", { class: "small live" }, T.online) : el("p", { class: "small soft" }, T.seen(ago(d.lastSeen)))),
    button(T.remove, () => ask(T.confirmPhone(d.name), T.remove, () => send("DELETE", "/api/devices/" + encodeURIComponent(d.id))), "quiet danger")));
  return el("div", {},
    ...S.playing.slice(0, 1).map(n => el("p", { class: "playing" }, T.playing(n))),
    el("div", { class: "columns" },
      el("section", { class: "card" },
        el("div", { class: "head" }, el("h2", { class: "grow" }, T.folders), button(T.addFolder, pickFolder)),
        el("div", {}, ...folders)),
      el("section", { class: "card" },
        el("div", { class: "head" }, el("h2", { class: "grow" }, T.phones), button(T.addPhone, startPairing, phones.length ? "" : "main")),
        phones.length ? el("div", {}, ...phones) : el("p", { class: "soft" }, T.noPhone))));
}

function qr(p) {
  const ns = "http://www.w3.org/2000/svg", q = 3;
  const s = document.createElementNS(ns, "svg");
  s.setAttribute("viewBox", `${-q} ${-q} ${p.size + 2 * q} ${p.size + 2 * q}`);
  s.setAttribute("class", "qr");
  s.setAttribute("shape-rendering", "crispEdges");
  s.setAttribute("role", "img");
  s.setAttribute("aria-label", "QR code");
  const d = document.createElementNS(ns, "path");
  d.setAttribute("d", p.path);
  s.append(d);
  return s;
}

function pairing() {
  if (!S.pairing) return el("section", { class: "hero" });
  return el("section", { class: "pair" },
    qr(S.pairing),
    el("div", {},
      el("h2", {}, T.pairTitle),
      el("ol", {}, el("li", {}, T.pair1), el("li", {}, T.pair2), el("li", {}, T.pair3)),
      el("p", { class: "soft small" }, T.pairCode),
      el("p", { class: "code select" }, S.pairing.code),
      button(S.devices.length ? T.cancel : T.later, () => go("home"))));
}

function paired() {
  return el("section", { class: "hero" },
    el("div", { class: "done" }, "✓"),
    el("h2", {}, T.paired(newPhone)),
    el("p", { class: "soft" }, T.pairedText + (S.tray ? "" : T.noTray)),
    button(T.finish, () => go("home"), "main big"));
}

function settings() {
  const line = (title, text, control, tag = "div") => el(tag, { class: "row" },
    el("div", {}, el("p", { class: "name" }, title), text ? el("p", { class: "small soft" }, text) : null), control);
  const name = el("input", { type: "text", value: S.name, maxLength: 40, onchange: () => send("POST", "/api/settings", { name: name.value }) });
  const lang = el("select", { onchange: () => send("POST", "/api/settings", { lang: lang.value }) },
    el("option", { value: "fr" }, "Français"), el("option", { value: "en" }, "English"));
  lang.value = S.lang;
  const auto = el("input", { type: "checkbox", checked: S.autostart, onchange: () => send("POST", "/api/settings", { autostart: auto.checked }) });
  const share = async () => toast(await copy(T.shareMessage) ? T.shared : T.error);
  return el("div", { class: "settings" },
    el("section", { class: "card" },
      line(T.autostart, T.autostartText, auto, "label"),
      line(T.pcName, T.pcNameText, name, "label"),
      line(T.language, "", lang, "label")),
    el("section", { class: "card" },
      line(T.share, T.shareText, button(T.share, share)),
      line(T.bug, T.bugText, el("span", {}, button(T.journal, () => send("POST", "/api/open/journal"), "quiet"), button(T.bug, () => send("POST", "/api/open/bug")))),
      line(T.quit, T.quitText, button(T.quit, () => send("POST", "/api/quit"), "danger"))),
    el("div", { class: "studio" },
      el("p", { class: "small soft" }, `${T.title} · ${T.version(S.app)}`),
      el("p", { class: "small soft" }, T.by),
      el("img", { src: "rollando.svg", alt: "Rollando Studio" }),
      button(T.site, () => send("POST", "/api/open/site"), "quiet")));
}

function render(force) {
  T = TEXTS[S.lang] || TEXTS.en;
  document.documentElement.lang = S.lang;
  const setup = S.status === "setup";
  if (setup && view !== "settings") view = "home";
  $("title").textContent = T.title;
  $("status").textContent = T[S.status];
  $("status").className = S.status;
  $("pause").hidden = setup || view !== "home";
  $("pause").textContent = S.status === "paused" ? T.resume : T.pause;
  $("settings").hidden = view === "pair" || view === "paired";
  $("settings").textContent = view === "settings" ? T.back : T.settings;
  const note = S.status === "no_network" ? T.noticeNetwork : S.status === "blocked" ? T.noticeBlocked
    : S.firewall === "maybe" && !setup && S.devices.length === 0 && S.os !== "windows" ? T.noticeMaybe : "";
  $("notice").hidden = !note;
  $("notice").textContent = note;

  // Ne redessine que si quelque chose de visible a changé : pas de clignotement, et la saisie en cours reste.
  const { version, ...shown } = S;
  const key = view + JSON.stringify(shown);
  if (key === drawn && !force) return;
  if (!force && view === "settings" && document.activeElement && document.activeElement.type === "text") return;
  drawn = key;
  $("main").replaceChildren(
    view === "settings" ? settings() : setup ? welcome() : view === "pair" ? pairing() : view === "paired" ? paired() : home());
}

function onState(s) {
  const before = S;
  S = s;
  // « Relier un téléphone » choisi dans le menu de l'icône.
  if (S.pairing && view !== "pair" && (!before || !before.pairing) && view !== "paired") {
    known = new Set(S.devices.map(d => d.id));
    view = "pair";
  }
  if (view === "pair" && known) {
    const d = S.devices.find(d => !known.has(d.id));
    if (d) { newPhone = d.name; view = "paired"; known = null; }
    else if (before && before.pairing && !S.pairing) send("POST", "/api/pairing"); // trop d'essais ratés : nouveau code
  }
  if (S.settings) { // demandés par le menu de l'icône
    send("DELETE", "/api/view");
    S.settings = false;
    if (view !== "settings") return go("settings");
  }
  clearTimeout(onState.timer);
  if (view === "pair" && S.pairing) {
    // Un code neuf remplace le code expiré tant que l'écran est ouvert.
    onState.timer = setTimeout(() => view === "pair" && send("POST", "/api/pairing"), Math.max(1000, S.pairing.expires - Date.now() - 5000));
  }
  render();
}

async function listen() {
  let after = -1;
  for (;;) {
    try {
      const r = await fetch("/api/state?after=" + after);
      if (!r.ok) throw new Error(r.status);
      const s = await r.json();
      after = s.version;
      onState(s);
    } catch {
      await new Promise(ok => setTimeout(ok, 1000));
      after = -1;
    }
  }
}

$("pause").addEventListener("click", () => send("POST", S.status === "paused" ? "/api/resume" : "/api/pause"));
$("settings").addEventListener("click", () => go(view === "settings" ? "home" : "settings"));
send("POST", "/api/verify");
listen();
