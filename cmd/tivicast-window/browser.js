// Ajouté par Tivicast à chaque page de sa fenêtre (cadre principal). Sur un site : la barre d'adresse et le repérage
// des vidéos ; dans la page de l'appli, rien. La page est celle d'un site quelconque : ce script ne sait rien de
// l'utilisateur et ne peut que proposer une vidéo au code Go de la fenêtre, qui vérifie tout. « T » : les phrases,
// « OS » : le système, remplis par la fenêtre.
(function boot(T, OS) {
  "use strict";
  if (window !== window.top || !/^https?:$/.test(location.protocol) || location.hostname === "wails.localhost") return;
  if (window.__tivicast) { window.__tivicast.scan(); return; }
  if (!document.documentElement || !document.body) { // page à peine commencée : on revient un peu plus tard
    setTimeout(function () { boot(T, OS); }, 100);
    return;
  }
  var H = 52; // hauteur de la barre
  var started = Date.now();
  var found = [], state = { tv: false, fav: false }, busy = false;

  // ---------------------------------------------------------------- envoi au code Go de la fenêtre
  function send(o) { post("tivicast:" + JSON.stringify(o)); }
  function post(m) {
    try { if (window.webkit && webkit.messageHandlers && webkit.messageHandlers.external) return webkit.messageHandlers.external.postMessage(m); } catch (e) {}
    try { if (window.chrome && chrome.webview) return chrome.webview.postMessage(m); } catch (e) {}
  }

  // ---------------------------------------------------------------- repérage des vidéos (mêmes règles que le téléphone)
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

  // add retient une adresse si c'est une vidéo. hls : liste reconnue à son contenu, sans « .m3u8 » dans l'adresse.
  function add(raw, dur, hls) {
    var u;
    try { u = new URL(raw, location.href); } catch (e) { return; }
    if (!/^https?:$/.test(u.protocol) || isAd(u) || PART.test(u.pathname)) return;
    u.hash = "";
    var s = u.href, ext = (u.pathname.match(/\.([a-z0-9]+)$/i) || [])[1];
    ext = ext ? ext.toLowerCase() : "";
    if (!hls && !MEDIA[ext]) return;
    hls = hls || ext === "m3u8" || ext === "mpd";
    if (s === location.href.split("#")[0]) return;
    for (var i = 0; i < found.length; i++) if (found[i].url === s) {
      if (dur > 0 && !found[i].dur) { found[i].dur = dur; render(); }
      return;
    }
    // Variante ou piste d'une liste déjà trouvée (même dossier) : la première, la liste maîtresse, suffit.
    if (hls && found.some(function (f) { return f.hls && dirOf(f.url) === dirOf(s); })) return;
    if (found.length >= 15) return;
    found.push({ url: s, hls: hls, dur: dur > 0 ? dur : 0 });
    // La plus longue d'abord (le film avant les pubs de 15 s) ; durée inconnue : les listes HLS d'abord.
    found.sort(function (a, b) { return Math.min(b.dur || (b.hls ? 1 : 0.5), 1e9) - Math.min(a.dur || (a.hls ? 1 : 0.5), 1e9); });
    render();
  }

  // Ce que la page a déjà chargé, et tout ce qu'elle chargera.
  try {
    new PerformanceObserver(function (l) { l.getEntries().forEach(function (e) { add(e.name); }); })
      .observe({ type: "resource", buffered: true });
  } catch (e) {}
  // Listes HLS chargées en coulisse sans « .m3u8 » dans l'adresse : reconnues à leur contenu ou à leur type.
  function looksHls(t) { return typeof t === "string" && (t.lastIndexOf("#EXTM3U", 0) === 0 || t.indexOf("<MPD") >= 0); }
  // Les adresses de vidéos que l'API d'un lecteur donne à la page (Arte : la configuration de son lecteur), même si
  // ce PC ne sait pas lire la vidéo dans la page : le lecteur n'ira alors jamais chercher la liste lui-même.
  var VIDEO_IN_JSON = /^https?:\/\/[^\s"]+\.(m3u8|mp4)(\?[^\s"]*)?$/i;
  function fromJson(o, depth) {
    if (depth > 12 || o === null || o === undefined) return;
    if (typeof o === "string") { if (o.length < 4096 && VIDEO_IN_JSON.test(o)) add(o); return; }
    if (typeof o !== "object") return;
    if (Array.isArray(o)) { for (var i = 0; i < o.length && i < 200; i++) fromJson(o[i], depth + 1); return; }
    var n = 0;
    for (var k in o) { if (n++ > 400) return; try { fromJson(o[k], depth + 1); } catch (e) {} }
  }
  function jsonText(t) {
    if (typeof t !== "string" || t.length > 2e6 || !/\.(m3u8|mp4)/i.test(t)) return;
    try { fromJson(JSON.parse(t), 0); } catch (e) {}
  }
  try {
    var xo = XMLHttpRequest.prototype.open, xs = XMLHttpRequest.prototype.send;
    XMLHttpRequest.prototype.open = function (m, u) { this.__tvcUrl = u; return xo.apply(this, arguments); };
    XMLHttpRequest.prototype.send = function () {
      var x = this;
      x.addEventListener("load", function () {
        try {
          if (x.responseType === "" || x.responseType === "text") {
            if (looksHls(x.responseText)) add(x.responseURL || x.__tvcUrl, 0, true);
            else jsonText(x.responseText);
          } else if (x.responseType === "json") fromJson(x.response, 0);
        } catch (e) {}
      });
      return xs.apply(this, arguments);
    };
  } catch (e) {}
  var fo = window.fetch;
  try {
    if (fo) window.fetch = function () {
      return fo.apply(this, arguments).then(function (r) {
        try {
          var ct = (r.headers.get("content-type") || "").toLowerCase();
          if (ct.indexOf("mpegurl") >= 0 || ct.indexOf("dash+xml") >= 0) add(r.url, 0, true);
          else if (ct.indexOf("json") >= 0) r.clone().text().then(jsonText).catch(function () {});
          else if (ct === "" || ct.indexOf("text") >= 0 || ct.indexOf("octet") >= 0)
            r.clone().text().then(function (t) { if (looksHls(t)) add(r.url, 0, true); }).catch(function () {});
        } catch (e) {}
        return r;
      });
    };
  } catch (e) {}

  // Arte : si son lecteur n'a encore rien demandé (il ne demande rien quand ce PC ne sait pas lire la vidéo), on demande
  // à son API, comme lui, la configuration de la vidéo de la page (« …/videos/123456-000-A/… ») ou du direct.
  var arteAsked = "";
  function arte() {
    if (!/(^|\.)arte\.tv$/i.test(location.hostname) || found.length) return;
    var m = location.pathname.match(/^\/([a-z]{2})\/(?:videos\/(\d{6}-\d{3}-[A-Z])\/|(live|direct)\/?$)/), id = m && (m[2] || "LIVE");
    if (!id || arteAsked === location.pathname) return;
    arteAsked = location.pathname;
    (fo || fetch).call(window, "https://api.arte.tv/api/player/v2/config/" + m[1] + "/" + id, { credentials: "omit" })
      .then(function (r) { return r.ok ? r.json() : null; }).then(function (j) { if (j) fromJson(j, 0); }).catch(function () {});
  }

  // Le lecteur d'un autre site, dans un cadre : ce script n'y entre pas. On propose d'ouvrir ce lecteur en grand.
  var player = "";
  function scan() {
    document.querySelectorAll("video, video source").forEach(function (v) {
      var s = v.currentSrc || v.src;
      if (s && s.indexOf("http") === 0) add(s, v.duration);
    });
    document.querySelectorAll('meta[property^="og:video"], meta[property="twitter:player:stream"], meta[name="twitter:player:stream"]')
      .forEach(function (m) { if (m.content) add(m.content); });
    var best = "", area = 0;
    document.querySelectorAll("iframe[src]").forEach(function (f) {
      var r = f.getBoundingClientRect(), u;
      try { u = new URL(f.src, location.href); } catch (e) { return; }
      if (!/^https?:$/.test(u.protocol) || u.host === location.host || isAd(u) || r.width < 300 || r.height < 150) return;
      if (r.width * r.height > area) { area = r.width * r.height; best = u.href; }
    });
    if (best !== player) { player = best; render(); }
    if (Date.now() - started > 3000) arte();
    decoders();
    if (!host.isConnected) document.documentElement.appendChild(host); // retirée par la page
    shift();
  }
  ["play", "loadedmetadata", "durationchange"].forEach(function (n) {
    document.addEventListener(n, function (e) {
      var v = e.target;
      if (v && v.tagName === "VIDEO") add(v.currentSrc || v.src, v.duration);
    }, true);
  });

  // ---------------------------------------------------------------- nom d'une vidéo
  var TECH = /^(index|master|playlist|manifest|stream|video|chunklist|main|live|prog_index|media|play|get)$/i;
  function label(f) {
    var name = "";
    try { name = decodeURIComponent(new URL(f.url).pathname.split("/").pop()); } catch (e) {}
    var base = name.replace(/\.[^.]*$/, "");
    var technical = !name || name.indexOf(".") < 0 || TECH.test(base) || (name.match(/\d/g) || []).length >= 5 ||
      /[a-z0-9]{20,}/i.test(base) || (base.indexOf("_") >= 0 && base.indexOf(" ") < 0);
    return ((technical && document.title.trim()) || name || f.url).slice(0, 80);
  }
  function minutes(d) { return d === Infinity ? T["browser.live"] || "" : d >= 60 ? Math.round(d / 60) + " min" : d > 0 ? Math.round(d) + " s" : ""; }

  // ---------------------------------------------------------------- barre
  var host = document.createElement("tivicast-bar");
  host.style.cssText = "all:initial;position:fixed;top:0;left:0;right:0;z-index:2147483647;display:block";
  var root = host.attachShadow({ mode: "closed" });
  var ICON = {
    min: "M6 12h12", max: "M6.5 6.5h11v11h-11z", restore: "M8.5 8.5h9v9h-9zM6 15V6h9", close: "M7 7l10 10M17 7L7 17",
    back: "M15 6l-6 6 6 6", home: "M4 11l8-7 8 7M6 9.5V20h4.5v-5.5h3V20H18V9.5", forward: "M9 6l6 6-6 6", reload: "M20 12a8 8 0 1 1-2.3-5.7M20 4v5h-5",
    star: "M12 3.5l2.6 5.3 5.9.9-4.3 4.1 1 5.8-5.2-2.7-5.2 2.7 1-5.8-4.3-4.1 5.9-.9z", play: "M8 5v14l11-7z",
  };
  function icon(n, size) {
    return '<svg viewBox="0 0 24 24" width="' + (size || 20) + '" height="' + (size || 20) + '" fill="none" stroke="currentColor" stroke-width="2" ' +
      'stroke-linecap="round" stroke-linejoin="round"><path d="' + ICON[n] + '"/></svg>';
  }
  // Couleurs de l'appli (frontend/style.css). Tout est dans une ombre fermée : les styles du site n'y entrent pas, et
  // l'hôte remet à zéro tout ce qui s'hérite (police, couleur…), d'où les couleurs posées sur .tv et sur chaque champ.
  var MAC = OS === "darwin", FRAMED = OS === "linux" || OS === "windows";
  root.innerHTML =
    "<style>" +
    ".tv{all:initial;display:block;color-scheme:dark;font:14px/1.3 Inter,'Segoe UI',Cantarell,'Ubuntu Sans',Ubuntu,system-ui,-apple-system,sans-serif;color:#ece7e1;cursor:default;user-select:none;-webkit-user-select:none}" +
    ".tv *{box-sizing:border-box}" +
    ".bar{height:" + H + "px;display:flex;align-items:center;gap:4px;padding:0 0 0 " + (MAC ? 80 : 12) + "px;background:#0f1115;border-bottom:1px solid #22262d}" +
    ".logo{gap:0;font-weight:800;font-size:17px;letter-spacing:-.02em;margin:0 6px 0 0;padding:0 10px;white-space:nowrap;color:#ece7e1}.logo i{font-style:normal;color:#ffb86b}" +
    "button{font:inherit;font-weight:600;color:#ece7e1;background:none;border:0;border-radius:99px;cursor:pointer;height:36px;display:inline-flex;align-items:center;gap:6px;padding:0 14px;white-space:nowrap;outline:none}" +
    "button:hover{background:#22262d}button:disabled{opacity:.35;cursor:default;background:none}" +
    "button:focus-visible{box-shadow:0 0 0 2px #ffb86b}" +
    ".ic{width:36px;padding:0;justify-content:center;color:#bdb6ad}.ic:hover{color:#ece7e1}" +
    "form{flex:1 1 360px;min-width:160px;max-width:640px;display:flex;margin:0 4px}" +
    "input{all:unset;flex:1;min-width:120px;height:36px;box-sizing:border-box;border:1px solid #22262d;border-radius:99px;background:#1a1d23;color:#ece7e1;caret-color:#ffb86b;font:inherit;font-weight:400;padding:0 16px;user-select:text;-webkit-user-select:text;cursor:text}" +
    "input::placeholder{color:#bdb6ad;opacity:1}" +
    "input::selection{background:#ffb86b;color:#3a2000}" +
    "input:hover{background:#22262d}input:focus{border-color:#ffb86b;background:#1a1d23}" +
    ".fav.on{color:#ffc94d}.fav.on svg{fill:currentColor}" +
    ".grow{flex:1 1 0;align-self:stretch}" +
    ".hint{flex:0 1 auto;color:#bdb6ad;white-space:nowrap;overflow:hidden;text-overflow:ellipsis;min-width:0;margin:0 6px}" +
    ".main{background:#ffb86b;color:#3a2000}.main:hover{background:#ffc588}" +
    ".soft{background:#22262d}.soft:hover{background:#2b2f37}" +
    ".acts{flex:0 4 auto;min-width:0;display:flex;align-items:center;gap:6px;padding-right:12px}.acts button{flex:none}" +
    // Boutons de la fenêtre : ronds et discrets comme GNOME ; rectangles collés au coin comme Windows 11.
    ".win{flex:none;display:flex;align-items:center;gap:12px;padding:0 14px 0 6px}" +
    ".win button{width:24px;height:24px;padding:0;justify-content:center;background:rgb(255 255 255 / .1);color:#ece7e1}" +
    ".win button:hover{background:rgb(255 255 255 / .18)}.win button:active{background:rgb(255 255 255 / .26)}" +
    ".os-windows .win{align-self:stretch;align-items:stretch;gap:0;padding:0}" +
    ".os-windows .win button{width:46px;height:auto;border-radius:0;background:none}" +
    ".os-windows .win button:hover{background:rgb(255 255 255 / .08)}.os-windows .win .x:hover{background:#c42b1c;color:#fff}" +
    ".list{position:absolute;right:10px;top:" + (H + 6) + "px;width:min(520px,calc(100vw - 20px));max-height:60vh;overflow:auto;background:#1a1d23;border:1px solid #3a3e46;border-radius:16px;box-shadow:0 12px 32px rgba(0,0,0,.45);padding:6px}" +
    ".row{display:flex;align-items:center;gap:8px;padding:6px 8px;border-radius:10px}.row:hover{background:#22262d}" +
    ".row span{flex:1;min-width:0;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}.row small{color:#bdb6ad}" +
    ".toast{z-index:2;position:absolute;left:50%;transform:translateX(-50%);top:" + (H + 8) + "px;background:#ece7e1;color:#0f1115;font-weight:600;border-radius:12px;padding:10px 16px;max-width:80vw;box-shadow:0 8px 24px rgba(0,0,0,.4)}" +
    ".edge{position:fixed;z-index:2147483647}.max .edge{display:none}" +
    "[data-edge=n],[data-edge=s]{left:12px;right:12px;height:4px;cursor:ns-resize}[data-edge=n]{top:0}[data-edge=s]{bottom:0}" +
    "[data-edge=e],[data-edge=w]{top:12px;bottom:12px;width:4px;cursor:ew-resize}[data-edge=e]{right:0}[data-edge=w]{left:0}" +
    "[data-edge=ne],[data-edge=nw],[data-edge=se],[data-edge=sw]{width:12px;height:12px}" +
    "[data-edge=ne],[data-edge=nw]{top:0}[data-edge=se],[data-edge=sw]{bottom:0}[data-edge=ne],[data-edge=se]{right:0}[data-edge=nw],[data-edge=sw]{left:0}" +
    "[data-edge=ne],[data-edge=sw]{cursor:nesw-resize}[data-edge=nw],[data-edge=se]{cursor:nwse-resize}" +
    ".note{position:absolute;left:0;right:0;top:" + H + "px;display:flex;align-items:center;gap:10px;padding:8px 8px 8px 16px;background:#2b2f37;border-bottom:1px solid #3a3e46;color:#ece7e1}" +
    ".note span{flex:1;user-select:text;-webkit-user-select:text;cursor:text}.note code{font:13px ui-monospace,monospace;background:#0f1115;border-radius:6px;padding:2px 6px;color:#ffb86b}" +
    "[hidden]{display:none!important}" +
    "</style>" +
    '<div class="tv os-' + OS + '"><div class="bar">' +
    '<button class="logo" data-do="home">Tivi<i>cast</i></button>' +
    '<button class="ic" data-do="home">' + icon("home") + '</button>' +
    '<button class="ic" data-do="back">' + icon("back") + '</button>' +
    '<button class="ic" data-do="forward">' + icon("forward") + '</button>' +
    '<button class="ic" data-do="reload">' + icon("reload") + '</button>' +
    '<form><input type="text" spellcheck="false" autocomplete="off"></form>' +
    '<button class="ic fav" data-do="fav">' + icon("star") + '</button>' +
    '<div class="grow"></div>' +
    '<div class="acts"><span class="hint"></span>' +
    '<button class="soft" data-do="player" hidden></button>' +
    '<button class="soft" data-do="list" hidden></button>' +
    '<button class="soft" data-do="here" hidden></button>' +
    '<button class="main" data-do="tv" hidden>' + icon("play") + '<b></b></button></div>' +
    (FRAMED ? '<div class="win"><button data-do="minimise">' + icon("min", 16) + '</button>' +
      '<button data-do="maximise">' + icon("max", 16) + '</button><button class="x" data-do="close">' + icon("close", 16) + '</button></div>' : "") +
    "</div>" +
    '<div class="list" hidden></div><div class="toast" hidden></div>' +
    '<div class="note" hidden><span></span><button class="ic" data-do="note">' + icon("close", 16) + '</button></div>' +
    (FRAMED ? ["n", "s", "e", "w", "ne", "nw", "se", "sw"].map(function (e) { return '<div class="edge" data-edge="' + e + '"></div>'; }).join("") : "") +
    "</div>";
  function $(q) { return root.querySelector(q); }
  var input = $("input"), list = $(".list"), toast = $(".toast");
  [["back", "browser.back"], ["forward", "browser.forward"], ["reload", "browser.reload"], ["minimise", "browser.minimise"],
    ["maximise", "browser.maximise"], ["close", "browser.close"], ["home", "browser.home"], ["note", "browser.close"]].forEach(function (b) {
    root.querySelectorAll('[data-do="' + b[0] + '"]').forEach(function (el) { el.title = el.ariaLabel = T[b[1]] || ""; });
  });
  input.placeholder = T["browser.hint"] || T["browser.address"] || "";
  input.value = location.href;
  $('[data-do="player"]').textContent = T["browser.player"] || "";
  $('[data-do="here"]').textContent = T["browser.playHere"] || "";

  function render() {
    var any = found.length > 0;
    $(".hint").textContent = any ? label(found[0]) : (T["browser.none"] || "");
    $('[data-do="player"]').hidden = any || !player;
    var more = $('[data-do="list"]');
    more.hidden = found.length < 2;
    more.textContent = (T["browser.more"] || "").replace("{0}", found.length);
    // Une télé choisie : « Lire sur la télé » en grand, « Lire ici » à côté ; sinon seulement « Lire ici », en grand.
    var main = $('[data-do="tv"]');
    main.hidden = !any;
    main.querySelector("b").textContent = state.tv ? T["browser.playTV"] : T["browser.playHere"];
    $('[data-do="here"]').hidden = !any || !state.tv;
    var fav = $('[data-do="fav"]');
    fav.classList.toggle("on", state.fav);
    fav.title = state.fav ? T["browser.favRemove"] : T["browser.favAdd"];
    if (!list.hidden) fill();
  }
  function fill() {
    list.textContent = "";
    found.forEach(function (f) {
      var row = document.createElement("div"), name = document.createElement("span"), d = document.createElement("small");
      row.className = "row";
      name.textContent = label(f);
      name.title = f.url;
      d.textContent = minutes(f.dur);
      row.append(name, d);
      [[false, state.tv ? "browser.playTV" : "browser.playHere"], [true, "browser.playHere"]].forEach(function (b, i) {
        if (i === 1 && !state.tv) return;
        var btn = document.createElement("button");
        btn.className = i ? "soft" : "main";
        btn.textContent = T[b[1]];
        btn.onclick = function () { play(f, b[0]); };
        row.append(btn);
      });
      list.append(row);
    });
  }
  var toastTimer = 0;
  function say(text) {
    toast.textContent = text;
    toast.hidden = !text;
    clearTimeout(toastTimer);
    if (text) toastTimer = setTimeout(function () { toast.hidden = true; }, 6000);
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

  // Lecture dans la page impossible faute de décodeur (Linux : modules GStreamer absents) : on le dit, avec quoi
  // installer ; la télé, elle, lit la vidéo sans que ce PC ait à la décoder.
  var noteClosed = false, h264 = null, broken = false;
  function decoders() {
    if (OS !== "linux" || noteClosed) return;
    if (h264 === null) {
      try {
        h264 = !!(window.MediaSource && MediaSource.isTypeSupported('video/mp4; codecs="avc1.42E01E,mp4a.40.2"')) ||
          document.createElement("video").canPlayType('video/mp4; codecs="avc1.42E01E"') !== "";
      } catch (e) { h264 = true; }
    }
    var show = !h264 && (broken || found.length > 0);
    var note = $(".note");
    if (!show || !note.hidden) return;
    var parts = (T["browser.noDecoder"] || "").split("{0}"), span = note.querySelector("span");
    span.textContent = parts[0];
    var code = document.createElement("code");
    code.textContent = "sudo apt install gstreamer1.0-libav gstreamer1.0-plugins-bad";
    span.append(code, parts.slice(1).join(""));
    note.hidden = false;
  }
  document.addEventListener("error", function (e) {
    var v = e.target;
    if (v && (v.tagName === "VIDEO" || v.tagName === "SOURCE")) {
      var err = (v.tagName === "VIDEO" ? v : v.parentNode).error;
      if (!err || err.code === 3 || err.code === 4) { broken = true; decoders(); }
    }
  }, true);

  function play(f, here) {
    if (busy) return;
    busy = true;
    list.hidden = true;
    say(T["browser.sending"]);
    var page = location.href;
    var cookie = "";
    try { if (site(new URL(f.url).hostname) === site(location.hostname)) cookie = document.cookie; } catch (e) {}
    send({ do: "play", url: f.url, hls: f.hls, here: here, page: page, title: document.title.trim(),
      image: pageImage(), cookie: cookie, ua: navigator.userAgent });
  }

  // Adresse tapée : un site, sinon une recherche (comme le téléphone).
  function go(text) {
    var t = text.trim();
    if (!t) return;
    if (!/^https?:\/\//i.test(t)) t = t.indexOf(" ") < 0 && t.indexOf(".") > 0 ? "https://" + t : "https://duckduckgo.com/?q=" + encodeURIComponent(t);
    location.href = t;
  }
  $("form").addEventListener("submit", function (e) { e.preventDefault(); go(input.value); });
  // Un clic dans l'adresse la sélectionne en entier (le relâchement du clic ne doit pas défaire la sélection).
  var fresh = false;
  input.addEventListener("mousedown", function () { fresh = root.activeElement !== input; });
  input.addEventListener("mouseup", function (e) { if (fresh) { e.preventDefault(); input.select(); } fresh = false; });
  input.addEventListener("focus", function () { input.select(); });
  root.addEventListener("click", function (e) {
    var b = e.target.closest ? e.target.closest("button[data-do]") : null;
    if (!b || !e.isTrusted) return; // un clic simulé par le site ne compte pas
    switch (b.dataset.do) {
      case "back": history.back(); break;
      case "forward": history.forward(); break;
      case "reload": location.reload(); break;
      case "fav": state.fav = !state.fav; render(); send({ do: "fav", on: state.fav, page: location.href, title: document.title.trim(), icon: siteIcon(), image: pageImage() }); break;
      case "home": send({ do: "home" }); break;
      case "note": noteClosed = true; $(".note").hidden = true; break;
      case "player": location.href = player; break;
      case "list": list.hidden = !list.hidden; if (!list.hidden) fill(); break;
      case "tv": play(found[0], !state.tv); break;
      case "here": play(found[0], true); break;
      case "minimise": case "maximise": case "close": send({ do: "window", what: b.dataset.do }); break;
    }
  });
  // Raccourcis habituels d'un navigateur.
  window.addEventListener("keydown", function (e) {
    var k = e.key;
    if ((e.ctrlKey || e.metaKey) && (k === "l" || k === "L")) { e.preventDefault(); input.focus(); }
    else if (k === "F5" || ((e.ctrlKey || e.metaKey) && (k === "r" || k === "R"))) { e.preventDefault(); location.reload(); }
    else if (e.altKey && k === "ArrowLeft") history.back();
    else if (e.altKey && k === "ArrowRight") history.forward();
    else if (k === "Escape") list.hidden = true;
  }, true);
  // Pas d'autres fenêtres : un lien « nouvel onglet » s'ouvre ici. Les fenêtres ouvertes par script (pubs) restent bloquées.
  document.addEventListener("click", function (e) {
    var a = e.target && e.target.closest ? e.target.closest('a[target="_blank"][href]') : null;
    if (!a || !e.isTrusted || e.button !== 0 || e.ctrlKey || e.metaKey || e.shiftKey) return;
    if (/^https?:/i.test(a.href)) { e.preventDefault(); location.href = a.href; }
  }, true);
  // La vidéo du site en plein écran : la barre s'efface.
  ["fullscreenchange", "webkitfullscreenchange"].forEach(function (n) {
    document.addEventListener(n, function () { host.hidden = !!(document.fullscreenElement || document.webkitFullscreenElement); });
  });

  // ---------------------------------------------------------------- place de la barre
  // Le contenu de la page commence sous la barre ; ses bandeaux fixés en haut aussi.
  document.documentElement.style.setProperty("padding-top", H + "px", "important");
  function shift() {
    var els = document.querySelectorAll("body > *, body > * > *, header, nav");
    for (var i = 0; i < els.length && i < 400; i++) {
      var el = els[i];
      if (el === host || el.__tvcTop) continue;
      var cs = getComputedStyle(el);
      if (cs.position !== "fixed" && cs.position !== "sticky") continue;
      var top = parseFloat(cs.top);
      if (!isNaN(top) && top < H && el.getBoundingClientRect().top < H) {
        el.style.setProperty("top", top + H + "px", "important");
        el.__tvcTop = true;
      }
    }
  }

  // ---------------------------------------------------------------- haut de fenêtre (Linux, Windows : fenêtre sans cadre)
  // On déplace la fenêtre en tirant la barre (hors boutons et champ), on l'agrandit d'un double-clic, on tire ses bords
  // pour la redimensionner. Wails fait le geste lui-même ; le site pourrait envoyer les mêmes messages, sans plus d'effet
  // que l'utilisateur à la souris.
  var maximised = false;
  function frame(f) {
    maximised = !!f.maximised;
    root.querySelector(".tv").classList.toggle("max", maximised);
    var m = $('[data-do="maximise"]');
    if (!m) return;
    m.innerHTML = icon(maximised ? "restore" : "max", 16);
    m.title = m.ariaLabel = T[maximised ? "browser.restore" : "browser.maximise"] || "";
  }
  function handle(e) { // un endroit vide de la barre
    var t = e.target;
    return t && t.closest && !t.closest("button, input, form, .list, .toast") && !!t.closest(".bar");
  }
  if (FRAMED || MAC) {
    var armed = false;
    root.addEventListener("mousedown", function (e) { armed = e.isTrusted && e.button === 0 && e.detail === 1 && handle(e); });
    root.addEventListener("mousemove", function (e) {
      if (armed && e.buttons & 1) post("wails:drag");
      armed = false;
    });
    root.addEventListener("mouseup", function () { armed = false; });
    root.addEventListener("dblclick", function (e) {
      if (!e.isTrusted || !handle(e)) return;
      if (MAC) post("wails:drag:doubleclick"); else send({ do: "window", what: "maximise" });
    });
  }
  // Les bords : de fines bandes par-dessus la page (et ses barres de défilement), qui tirent la fenêtre.
  if (FRAMED) {
    root.querySelectorAll(".edge").forEach(function (el) {
      el.addEventListener("mousedown", function (e) {
        if (!e.isTrusted || e.button !== 0) return;
        e.preventDefault();
        post("wails:resize:" + el.dataset.edge + "-resize");
      });
    });
    var sized = 0; // agrandie ou rendue à sa taille par le système (Super+Haut…) : l'icône suit
    window.addEventListener("resize", function () {
      clearTimeout(sized);
      sized = setTimeout(function () { send({ do: "window", what: "" }); }, 250);
    });
  }

  // ---------------------------------------------------------------- réponses du code Go
  window.__tivicast = {
    scan: scan,
    state: function (s) { state.tv = !!s.tv; state.fav = !!s.fav; render(); },
    answer: function (text) { busy = false; say(text); },
    frame: frame,
  };
  document.documentElement.appendChild(host);
  render();
  scan();
  setInterval(scan, 2000);
  // Wails n'envoie les réponses du code Go qu'une fois son « runtime » prêt, ce qu'il ne dit pas sur la page d'un site.
  post("wails:runtime:ready");
  send({ do: "hello", page: location.href });
  if (FRAMED) send({ do: "window", what: "" });
})(/*TEXTES*/{}, "");
