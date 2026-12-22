"use strict";
// L'aide « ? », comme celle du téléphone (HelpSheet, Tips.kt) : les problèmes courants, chacun avec ce que le programme
// constate et de quoi agir tout de suite, puis « Signaler un problème ». Sans ce qui ne concerne que le téléphone (veille
// d'Android, appli qui sert la vidéo).

const HELP_ICON = "M11 18h2v-2h-2zm1-16C6.480 2 2 6.480 2 12s4.480 10 10 10 10-4.480 10-10S17.520 2 12 2zm0 18c-4.410 0-8-3.590-8-8s3.590-8 8-8 8 3.590 8 8-3.590 8-8 8zm0-14c-2.210 0-4 1.790-4 4h2c0-1.100.900-2 2-2s2 .900 2 2c0 2-3 1.750-3 5h2c0-2.250 3-2.500 3-5 0-2.210-1.790-4-4-4z";
const HELP_OK = "M12 2C6.480 2 2 6.480 2 12s4.480 10 10 10 10-4.480 10-10S17.520 2 12 2zm-2 15-5-5 1.410-1.410L10 14.170l7.590-7.590L19 8z";
const HELP_BAD = "M11 15h2v2h-2zm0-8h2v6h-2zm.990-5C6.470 2 2 6.480 2 12s4.470 10 9.990 10C17.520 22 22 17.520 22 12S17.520 2 11.990 2zM12 20c-4.420 0-8-3.580-8-8s3.580-8 8-8 8 3.580 8 8-3.580 8-8 8z";
const HELP_CHEVRON = "M7.410 8.590 12 13.170l4.590-4.580L18 10l-6 6-6-6z";
const HELP = { node: null, ips: null, key: "" };

function drawHelpButton() {
  const b = $("help");
  if (!b || b.lang === S.lang) return;
  b.lang = S.lang;
  b.replaceChildren(icon(HELP_ICON));
  b.title = T.help.open;
  b.setAttribute("aria-label", T.help.open);
}

async function openHelp() {
  if (HELP.node) return;
  const h = T.help;
  HELP.node = el("dialog", { class: "help-dialog", onclose: () => { HELP.node.remove(); HELP.node = null; } });
  HELP.node.setAttribute("aria-label", h.title);
  document.body.append(HELP.node);
  HELP.key = "";
  fillHelp();
  HELP.node.showModal();
  send("POST", "/api/tv/search");
  const r = await send("GET", "/api/help");
  HELP.ips = r && r.ips || [];
  HELP.key = "";
  fillHelp();
}

const helpStatus = (ok, text) => el("p", { class: "help-status" + (ok ? " ok" : "") }, icon(ok ? HELP_OK : HELP_BAD), el("span", {}, text));

// fillHelp : redessiné à chaque changement d'état (télés trouvées, vidéo en cours), sans refermer ce qui est ouvert.
function fillHelp() {
  const d = HELP.node;
  if (!d) return;
  const c = S.cast && !S.cast.live ? S.cast : null;
  const more = c && S.castMore;
  const key = JSON.stringify([S.lang, HELP.ips, S.tvs.filter(t => t.online).length, S.tvSearching, c && [c.mime, c.via, c.title], more && more.subs.length, S.embed, S.tv]);
  if (key === HELP.key) return;
  HELP.key = key;
  const h = T.help, opened = new Set([...d.querySelectorAll("details[open]")].map(x => x.dataset.k));
  // Une rubrique : une ligne qu'on ouvre (titre, chevron), puis l'explication et ce que le programme constate.
  const item = (k, title, body, ...diag) => {
    const x = el("details", { class: "help-item", open: opened.has(k) },
      el("summary", {}, el("span", { class: "grow" }, title), icon(HELP_CHEVRON)),
      el("div", { class: "help-body" }, el("p", { class: "soft" }, body), el("div", { class: "help-diag" }, ...diag)));
    x.dataset.k = k;
    return x;
  };
  const found = S.tvs.filter(t => t.online).length;
  const ip = HELP.ips && HELP.ips[0];
  const tvItem = item("tv", h.tvTitle, h.tvBody,
    HELP.ips ? helpStatus(!!ip, ip ? h.pcOnline(ip) : h.pcOffline) : null,
    helpStatus(found > 0, h.tvsFound(found)),
    el("div", { class: "help-actions" },
      button(S.tvSearching ? T.tvSearching : T.tvAgain, () => send("POST", "/api/tv/search"), S.tvSearching ? "quiet" : ""),
      button(T.tvAddIp, () => { d.close(); tvMenu(); const b = TV.menu && TV.menu.querySelector(".tv-ip button"); if (b) b.click(); }, "quiet")));
  const tv = chosenTV();
  const formatItem = item("format", h.formatTitle, h.formatBody,
    c ? el("p", {}, h.current(helpFormat(c.mime), c.via || "—")) : el("p", {}, h.noVideo),
    !tv ? el("p", { class: "small soft" }, h.noTv) : null);
  // Sous-titres : Google Cast les montre lui-même ; en DLNA, ils sont intégrés aux MP4 (réglage, comme le téléphone).
  const embed = el("input", { type: "checkbox", checked: S.embed, onchange: () => send("POST", "/api/settings", { embed: embed.checked }) });
  const cast = c ? c.via === "Google Cast" : !!(tv && tv.cast && !tv.location);
  const subsItem = item("subs", h.subsTitle, h.subsBody,
    el("p", {}, !tv && !c ? h.noTv : cast ? h.tvCast : h.tvDlna),
    more ? helpStatus(more.subs.length > 0, h.subsFound(more.subs.length)) : null,
    el("label", { class: "help-switch" }, el("span", { class: "grow" }, T.embed), embed));
  // Lecture sur ce PC : VLC conseillé (gratuit et libre, il lit presque tout et dit où il en est pour « Reprendre »).
  const playerItem = item("player", h.playerTitle, h.playerBody,
    el("div", { class: "help-actions" }, button(T.getVlc, getVlc, "quiet")));
  // En-tête comme les autres fenêtres (règles de rangement) : le titre, la croix au bout. En bas, la ligne des réglages
  // « Signaler un problème » : le titre et sa phrase, puis les deux boutons.
  const close = el("button", { class: "quiet close", type: "button", title: T.photos.close, onclick: () => d.close() }, icon(CLOSE));
  close.setAttribute("aria-label", T.photos.close);
  d.replaceChildren(
    el("div", { class: "head help-head" }, icon(HELP_ICON), el("h2", { class: "grow" }, h.title), close),
    el("p", { class: "help-label" }, h.section),
    el("div", { class: "help-list" }, tvItem, formatItem, subsItem, playerItem),
    el("div", { class: "help-report" },
      el("div", { class: "grow" }, el("p", { class: "name" }, T.bug), el("p", { class: "small soft" }, T.bugText)),
      button(T.journal, () => send("POST", "/api/open/journal"), "quiet"),
      button(T.bug, () => send("POST", "/api/open/bug"))));
}

// helpFormat : le format en mots courts, comme le téléphone (« MP4 », « MKV », « HLS »).
function helpFormat(mime) {
  const m = (mime || "").toLowerCase();
  if (m.includes("mpegurl")) return "HLS";
  if (m.includes("dash")) return "DASH";
  const sub = m.split("/")[1] || "";
  return ({ "x-matroska": "MKV", "x-mkv": "MKV", "mp2t": "TS", "quicktime": "MOV", "x-msvideo": "AVI", "avi": "AVI", "mpeg": m.startsWith("audio") ? "MP3" : "MPEG" }[sub]
    || sub.replace(/^x-/, "").toUpperCase() || "?");
}
