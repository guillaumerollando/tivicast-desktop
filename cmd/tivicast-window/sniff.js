// Repérage des vidéos de la vue des sites (web_linux.go, web_darwin.go, web_windows.go), dans un monde isolé : le site ne
// voit ni ce script ni le gestionnaire de messages « tivicast », seul lien vers le programme (sous Windows, WebView2 n'a
// pas de monde isolé : le script tourne dans celui du site, qui ne peut de toute façon que proposer des vidéos). Mêmes
// règles que le téléphone (et que bar.js) : vidéos de la page, de ses balises, des réponses que hook.js signale, des
// lecteurs dans des cadres (le script tourne aussi dans chaque cadre et passe ce qu'il trouve à la page principale), le
// tout sans les pubs ni les morceaux de flux.
(function () {
  "use strict";
  if (!/^https?:$/.test(location.protocol)) return;
  var TOP = window === window.top;
  var found = [], drm = false, arteAsked = "", lastInput = 0, started = Date.now();
  // Le seul envoi vers le programme (page principale) ; un cadre passe par elle. WebKit (Linux, macOS) : le gestionnaire
  // « tivicast » du monde isolé ; WebView2 (Windows, sans monde isolé) : chrome.webview, pris avant tout script du site.
  var wv = window.chrome && window.chrome.webview, wvPost = wv && wv.postMessage && wv.postMessage.bind(wv);
  var stringify = JSON.stringify;
  function send(o) {
    try {
      var wk = window.webkit && window.webkit.messageHandlers && window.webkit.messageHandlers.tivicast;
      if (wk) wk.postMessage(stringify(o));
      else if (wvPost) wvPost(stringify(o));
    } catch (e) {}
  }
  function up(o) { if (TOP) take(o); else try { window.top.postMessage({ tivicastFrame: o }, "*"); } catch (e) {} }

  // ---------------------------------------------------------------- ce qui n'est pas une vidéo à envoyer
  var MEDIA = { m3u8: 1, mpd: 1, mp4: 1, m4v: 1, webm: 1, mov: 1, mkv: 1 };
  // Morceaux d'un flux découpé, en-têtes de pistes, anciennes versions archivées : pas une vidéo à part entière.
  var PART = /(^|\/)(init|chunk|segment|seg|frag|fragment)[-_.]?\d*([-_.]\d+)*[-_.][^\/]*$|_init\.(mp4|m4a|webm)$|-fragmented\.mp4$|\/\d{14}(!|%21)|(^|\/)auto-?play-(sample|test)\./i;
  // Régies de publicité (la liste courte de l'appli du téléphone) et adresses typiques des pubs.
  var ADS = ("doubleclick.net googlesyndication.com googleadservices.com adservice.google.com imasdk.googleapis.com " +
    "adnxs.com adsrvr.org amazon-adsystem.com popads.net popcash.net propellerads.com adsterra.com exoclick.com juicyads.com " +
    "trafficjunky.net hilltopads.net adcash.com clickadu.com onclickads.net a-ads.com mgid.com taboola.com outbrain.com " +
    "criteo.com pubmatic.com rubiconproject.com openx.net smartadserver.com s0.2mdn.net fwmrm.net freewheel.tv spotxchange.com " +
    "spotx.tv springserve.com teads.tv aniview.com vidoomy.com connatix.com primis.tech sekindo.com adform.net " +
    "adsafeprotected.com moatads.com doubleverify.com innovid.com tremorhub.com lkqd.net unrulymedia.com smartclip.net " +
    "stickyadstv.com serving-sys.com flashtalking.com jwpltx.com exdynsrv.com realsrv.com magsrv.com tsyndicate.com").split(" ");
  var AD_PATH = /\/pagead\/|\/pubads|\/adview|\/ads\/vast|\/vast\.xml|\/vmap|\/ad_break|\/get_midroll|\/adserver/i;
  function isAd(u) {
    var h = u.hostname.toLowerCase();
    for (var i = 0; i < ADS.length; i++) if (h === ADS[i] || h.slice(-ADS[i].length - 1) === "." + ADS[i]) return true;
    return AD_PATH.test(u.pathname + "?" + u.search);
  }
  function site(h) { return h.toLowerCase().replace(/^www\./, "").split(".").slice(-2).join("."); }
  function dirOf(s) { return s.split("?")[0].replace(/[^\/]*$/, ""); }

  // candidate : une adresse vue dans ce cadre ; vérifiée par la page principale.
  function candidate(raw, dur, hls) {
    var u;
    try { u = new URL(raw, location.href); } catch (e) { return; }
    if (!/^https?:$/.test(u.protocol)) return;
    up({ url: u.href, dur: dur === Infinity ? -1 : dur > 0 ? dur : 0, hls: !!hls });
  }

  // ---------------------------------------------------------------- page principale : la liste
  function add(raw, dur, hls) {
    var u;
    try { u = new URL(raw); } catch (e) { return; }
    if (!/^https?:$/.test(u.protocol) || isAd(u) || PART.test(u.pathname)) return;
    u.hash = "";
    var s = u.href, ext = (u.pathname.match(/\.([a-z0-9]+)$/i) || [])[1];
    ext = ext ? ext.toLowerCase() : "";
    if (!hls && !MEDIA[ext]) return;
    hls = hls || ext === "m3u8" || ext === "mpd";
    if (s === location.href.split("#")[0]) return;
    for (var i = 0; i < found.length; i++) if (found[i].url === s) {
      if (dur && !found[i].dur) { found[i].dur = dur; changed(); }
      return;
    }
    // Variante ou piste d'une liste déjà trouvée (même dossier) : la première, la liste maîtresse, suffit.
    if (hls && found.some(function (f) { return f.hls && dirOf(f.url) === dirOf(s); })) return;
    if (found.length >= 15) return;
    var f = { url: s, hls: hls, dur: dur || 0, host: u.hostname.replace(/^www\./, ""), q: 0, h: 0 };
    found.push(f);
    if (hls && ext !== "mpd") qualities(f);
    changed();
  }
  // Les qualités d'une liste HLS maîtresse (« Auto · 4 qualités · 1080p »), comme la liste du téléphone.
  function qualities(f) {
    fetch(f.url, { credentials: "include" }).then(function (r) { return r.ok ? r.text() : ""; }).then(function (t) {
      if (t.length > 2e6) return;
      var n = 0, h = 0, re = /#EXT-X-STREAM-INF:([^\n]*)/g, m;
      while ((m = re.exec(t))) {
        n++;
        var r = /RESOLUTION=\d+x(\d+)/.exec(m[1]);
        if (r && +r[1] > h) h = +r[1];
      }
      if (n > 1 || h) { f.q = n > 1 ? n : 0; f.h = h; changed(); }
    }).catch(function () {});
  }
  // La plus longue d'abord (le film avant les pubs de 15 s) ; direct, puis durée inconnue : les listes HLS d'abord.
  function rank(f) { return f.dur < 0 ? 1e9 : f.dur || (f.hls ? 1 : 0.5); }

  var TECH = /^(index|master|playlist|manifest|stream|video|chunklist|main|live|prog_index|media|play|get)$/i;
  function label(f) {
    var name = "";
    try { name = decodeURIComponent(new URL(f.url).pathname.split("/").pop()); } catch (e) {}
    var base = name.replace(/\.[^.]*$/, "");
    var technical = !name || name.indexOf(".") < 0 || TECH.test(base) || (name.match(/\d/g) || []).length >= 5 ||
      /[a-z0-9]{20,}/i.test(base) || (base.indexOf("_") >= 0 && base.indexOf(" ") < 0);
    return ((technical && document.title.trim()) || name || f.url).slice(0, 80);
  }

  var timer = 0;
  function changed() {
    if (timer) return;
    timer = setTimeout(function () {
      timer = 0;
      found.sort(function (a, b) { return rank(b) - rank(a); });
      var cookie = "";
      // Les cookies de la page seulement pour une vidéo de son propre site (le programme revérifie).
      try { if (found.some(function (f) { return site(f.host) === site(location.hostname); })) cookie = document.cookie; } catch (e) {}
      send({ do: "found", cookie: cookie, ua: navigator.userAgent, found: found.map(function (f) {
        return { url: f.url, hls: f.hls, dur: f.dur, label: label(f), host: f.host, q: f.q, h: f.h };
      }) });
    }, 250);
  }

  // Ce qu'un cadre ou le monde du site signale à la page principale.
  function take(o) {
    if (!o || typeof o !== "object") return;
    if (typeof o.url === "string" && o.url.length < 8192) add(o.url, typeof o.dur === "number" ? o.dur : 0, !!o.hls);
    if (o.drm && !drm) { drm = true; send({ do: "drm" }); }
    if (typeof o.inline === "string" && o.inline.length < 4e6 && o.inline.lastIndexOf("#EXTM3U", 0) === 0 && typeof o.frame === "string")
      send({ do: "inline", text: o.inline, frame: o.frame, ua: navigator.userAgent });
    if (typeof o.aesKey === "string" && /^[0-9a-f]{32}$/.test(o.aesKey)) send({ do: "aeskey", key: o.aesKey });
    // Vidéo lancée par l'utilisateur : seulement s'il vient vraiment d'agir sur la page (un site ne peut pas le simuler).
    if (o.played && (!navigator.userActivation || navigator.userActivation.hasBeenActive)) send({ do: "played", url: location.href });
  }
  window.addEventListener("message", function (e) {
    var d = e.data;
    if (!d || typeof d !== "object") return;
    if (d.tivicastHook && e.source === window) {
      var h = d.tivicastHook;
      if (h.drm) up({ drm: true });
      else if (typeof h.url === "string") candidate(h.url, 0, h.hls);
      // Liste fabriquée dans ce cadre, et clé AES donnée par sa page : avec l'adresse de ce cadre (pas celle que dirait
      // le site), base de ses adresses, Referer et Origin de ses morceaux.
      else if (typeof h.inline === "string" && h.inline.length < 4e6) up({ inline: h.inline, frame: location.href });
      else if (typeof h.aesKey === "string" && /^[0-9a-f]{32}$/.test(h.aesKey)) up({ aesKey: h.aesKey });
    } else if (TOP && d.tivicastFrame) take(d.tivicastFrame);
    else if (!TOP && d.tivicastDo && e.source === window.top) act(d.tivicastDo);
  });

  // ---------------------------------------------------------------- ce que la page montre
  try {
    new PerformanceObserver(function (l) { l.getEntries().forEach(function (e) { candidate(e.name); }); })
      .observe({ type: "resource", buffered: true });
  } catch (e) {}
  // Page reprise telle quelle par Retour (cache de l'historique) : l'appli l'a oubliée en la quittant, on lui redit tout.
  window.addEventListener("pageshow", function (e) {
    if (!e.persisted) return;
    setTimeout(function () {
      try { performance.getEntriesByType("resource").forEach(function (r) { candidate(r.name); }); } catch (x) {}
      info = ""; changed(); scan();
    }, 600);
  });
  // Arte : si son lecteur n'a encore rien demandé (il ne demande rien quand ce PC ne sait pas lire la vidéo), on demande
  // à son API, comme lui, la configuration de la vidéo de la page (« …/videos/123456-000-A/… ») ou du direct.
  var VIDEO_IN_JSON = /^https?:\/\/[^\s"]+\.(m3u8|mp4)(\?[^\s"]*)?$/i;
  function fromJson(o, depth) {
    if (depth > 12 || o === null || o === undefined) return;
    if (typeof o === "string") { if (o.length < 4096 && VIDEO_IN_JSON.test(o)) candidate(o); return; }
    if (typeof o !== "object") return;
    if (Array.isArray(o)) { for (var i = 0; i < o.length && i < 200; i++) fromJson(o[i], depth + 1); return; }
    var n = 0;
    for (var k in o) { if (n++ > 400) return; try { fromJson(o[k], depth + 1); } catch (e) {} }
  }
  function arte() {
    if (!/(^|\.)arte\.tv$/i.test(location.hostname) || found.length) return;
    var m = location.pathname.match(/^\/([a-z]{2})\/(?:videos\/(\d{6}-\d{3}-[A-Z])\/|(live|direct)\/?$)/), id = m && (m[2] || "LIVE");
    if (!id || arteAsked === location.pathname) return;
    arteAsked = location.pathname;
    fetch("https://api.arte.tv/api/player/v2/config/" + m[1] + "/" + id, { credentials: "omit" })
      .then(function (r) { return r.ok ? r.json() : null; }).then(function (j) { if (j) fromJson(j, 0); }).catch(function () {});
  }

  // Logo du site (le plus grand déclaré) et image de la page, pour sa tuile dans les favoris.
  function siteIcon() {
    var best = "", size = -1;
    document.querySelectorAll('link[rel~="icon"], link[rel~="apple-touch-icon"], link[rel="shortcut icon"]').forEach(function (l) {
      var n = parseInt((l.getAttribute("sizes") || "").split("x")[0], 10) || (/apple/.test(l.rel) ? 180 : 16);
      if (l.href && /^https?:/.test(l.href) && !/\.svg(\?|$)/i.test(l.href) && n > size) { size = n; best = l.href; }
    });
    return best;
  }
  function pageImage() {
    var img = document.querySelector('meta[property="og:image"], meta[name="twitter:image"]');
    try { return img && img.content ? new URL(img.content, location.href).href : ""; } catch (e) { return ""; }
  }

  // Ce que la page dit de sa série, pour « Reprendre » : son titre (og:title), les vidéos qu'elle déclare (JSON-LD
  // TVEpisode, partOfSeries…), ses liens vers son propre site (les autres épisodes) et les liens « épisode suivant » ou
  // « précédent ». Le programme en tire la série et l'épisode (internal/control/webseries.go).
  var NEXT = /((é|e)pisode|ep\.?)\s*(suivant|next)|next\s*(episode|ep)|prochain\s*(é|e)pisode|^\s*(suivant|next)\s*[›»>→]?\s*$/i;
  var PREV = /((é|e)pisode|ep\.?)\s*(pr(é|e)c(é|e)dent|previous|prev)|previous\s*(episode|ep)|^\s*[‹«<←]?\s*(pr(é|e)c(é|e)dent|previous|prev)\s*$/i;
  function pageMeta() {
    var og = document.querySelector('meta[property="og:title"]'), ld = [], links = [], seen = {}, next = "", prev = "";
    var str = function (v) { return typeof v === "string" ? v.slice(0, 300) : ""; };
    var int = function (v) { var n = parseInt(v, 10); return n > 0 && n < 10000 ? n : 0; };
    function walk(o, d) {
      if (!o || typeof o !== "object" || d > 5 || ld.length >= 5) return;
      if (Array.isArray(o)) { for (var i = 0; i < o.length && i < 30; i++) walk(o[i], d + 1); return; }
      if (o["@graph"]) walk(o["@graph"], d + 1);
      var t = [].concat(o["@type"] || []).join(" ");
      if (!/Episode|VideoObject|Movie|Clip/.test(t)) return;
      var sea = o.partOfSeason && typeof o.partOfSeason === "object" ? o.partOfSeason : {};
      var ser = o.partOfSeries && typeof o.partOfSeries === "object" ? o.partOfSeries : sea.partOfSeries && typeof sea.partOfSeries === "object" ? sea.partOfSeries : {};
      ld.push({ Name: str(o.name), Series: str(ser.name), Season: int(sea.seasonNumber), Episode: int(o.episodeNumber) });
    }
    document.querySelectorAll('script[type="application/ld+json"]').forEach(function (s) {
      var t = s.textContent || "";
      if (t.length < 300000) try { walk(JSON.parse(t), 0); } catch (e) {}
    });
    var rel = document.querySelector('a[rel~="next"][href],link[rel~="next"][href]');
    if (rel) next = rel.href;
    rel = document.querySelector('a[rel~="prev"][href],link[rel~="prev"][href]');
    if (rel) prev = rel.href;
    var as = document.querySelectorAll("a[href]");
    for (var i = 0; i < as.length && i < 3000; i++) {
      var a = as[i], h = a.href;
      if (h.indexOf("http") !== 0 || a.host !== location.host) continue;
      h = h.split("#")[0];
      var label = ((a.getAttribute("aria-label") || "") + " " + (a.title || "")).trim();
      var text = (a.textContent || "").replace(/\s+/g, " ").trim();
      if (text.length < 60 || label) {
        if (!next && (NEXT.test(text) || NEXT.test(label))) next = h;
        if (!prev && (PREV.test(text) || PREV.test(label))) prev = h;
      }
      if (seen[h] || !/\d/.test(a.pathname + a.search) || links.length >= 250) continue;
      seen[h] = 1;
      links.push({ URL: h, Text: (text || label).slice(0, 80) });
    }
    return { OG: og && og.content ? og.content.slice(0, 300) : "", LD: ld, Links: links, Next: next, Prev: prev };
  }

  var info = "";
  function scan() {
    if (!document.documentElement) return;
    document.querySelectorAll("video, video source").forEach(function (v) {
      var s = v.currentSrc || v.src;
      if (s && s.indexOf("http") === 0) candidate(s, v.duration);
    });
    document.querySelectorAll('meta[property^="og:video"], meta[property="twitter:player:stream"], meta[name="twitter:player:stream"]')
      .forEach(function (m) { if (m.content) candidate(m.content); });
    if (!TOP) return;
    if (Date.now() - started > 3000) arte();
    var meta = pageMeta(), i = JSON.stringify([siteIcon(), pageImage(), meta]);
    if (i !== info) { info = i; send({ do: "page", icon: siteIcon(), image: pageImage(), meta: meta }); }
  }
  ["play", "loadedmetadata", "durationchange"].forEach(function (n) {
    document.addEventListener(n, function (e) {
      var v = e.target;
      if (!v || v.tagName !== "VIDEO") return;
      candidate(v.currentSrc || v.src, v.duration);
      if (n === "play" && hold(v)) up({ played: true });
    }, true);
  });

  // ---------------------------------------------------------------- pas de lecture dans la fenêtre de Tivicast
  // Une vidéo du site ne se regarde pas ici : comme un fichier du PC, elle part sur la télé ou dans le lecteur vidéo de
  // l'ordinateur. Dès qu'elle démarre, elle est mise en pause ; lancée par l'utilisateur, l'appli propose ces choix.
  // Seul le lecteur lancé son coupé par l'appli pour trouver la vidéo (« nudge ») tourne quelques secondes.
  var nudged = 0;
  function hold(v) {
    var asked = Date.now() - lastInput < 3000;
    if (!asked && Date.now() - nudged < 8000) return false;
    try { v.pause(); } catch (e) {}
    return asked;
  }

  ["pointerdown", "keydown"].forEach(function (n) {
    window.addEventListener(n, function (e) { if (e.isTrusted) lastInput = Date.now(); }, true);
  });

  // ---------------------------------------------------------------- raccourcis d'un navigateur, pour la barre de l'appli
  if (TOP) window.addEventListener("keydown", function (e) {
    if (!e.isTrusted) return;
    var k = e.key, c = e.ctrlKey || e.metaKey, what = "";
    if (c && (k === "l" || k === "L")) what = "address";
    else if (k === "F5" || (c && (k === "r" || k === "R"))) what = "reload";
    else if (e.altKey && k === "ArrowLeft") what = "back";
    else if (e.altKey && k === "ArrowRight") what = "forward";
    else if (k === "Escape") what = "escape";
    if (!what) return;
    if (what !== "escape") e.preventDefault();
    send({ do: "key", what: what });
  }, true);

  // ---------------------------------------------------------------- page restée vide (comme le téléphone)
  if (TOP) window.addEventListener("load", function () {
    setTimeout(function () {
      var b = document.body;
      if (!b) return;
      var n = (b.innerText || "").trim().length + document.querySelectorAll("img,video,iframe,canvas,svg,embed,object").length;
      if (n) return;
      var a = document.querySelectorAll("*");
      for (var i = 0; i < a.length; i++) if (a[i].shadowRoot) return;
      send({ do: "blank" });
    }, 4000);
  });

  // ---------------------------------------------------------------- ordres du programme
  function act(what) {
    if (what === "nudge") {
      nudged = Date.now();
      setTimeout(function () { if (Date.now() - nudged >= 8000) act("pause"); }, 8000);
    }
    document.querySelectorAll(what === "pause" ? "video, audio" : "video").forEach(function (m) {
      try {
        if (what === "pause") m.pause();
        else { m.muted = true; var p = m.play(); if (p && p.catch) p.catch(function () {}); }
      } catch (e) {}
    });
    for (var i = 0; i < window.frames.length; i++) try { window.frames[i].postMessage({ tivicastDo: what }, "*"); } catch (e) {}
  }
  if (TOP) window.__tivicast = {
    // Une autre page dans le même document (site « une seule page ») : on repart de zéro.
    reset: function () { found = []; arteAsked = ""; drm = false; info = ""; started = Date.now(); changed(); },
    pause: function () { act("pause"); },
    nudge: function () { act("nudge"); },
  };

  scan();
  document.addEventListener("DOMContentLoaded", scan);
  setInterval(scan, 2000);
})();
