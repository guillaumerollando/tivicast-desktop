// Ajouté par Tivicast à chaque page du navigateur (cadre principal) : la barre d'adresse et le repérage des vidéos.
// La page est celle d'un site quelconque : ce script ne sait rien de l'utilisateur et ne peut que proposer une vidéo
// au code Go de la fenêtre, qui vérifie tout. « T » : les phrases, remplies par la fenêtre.
(function boot(T) {
  "use strict";
  if (window !== window.top) return;
  if (window.__tivicast) { window.__tivicast.scan(); return; }
  if (!document.documentElement || !document.body) { // page à peine commencée : on revient un peu plus tard
    setTimeout(function () { boot(T); }, 100);
    return;
  }
  var H = 52; // hauteur de la barre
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
      if (dur > 0 && isFinite(dur) && !found[i].dur) { found[i].dur = dur; render(); }
      return;
    }
    // Variante ou piste d'une liste déjà trouvée (même dossier) : la première, la liste maîtresse, suffit.
    if (hls && found.some(function (f) { return f.hls && dirOf(f.url) === dirOf(s); })) return;
    if (found.length >= 15) return;
    found.push({ url: s, hls: hls, dur: dur > 0 && isFinite(dur) ? dur : 0 });
    // La plus longue d'abord (le film avant les pubs de 15 s) ; durée inconnue : les listes HLS d'abord.
    found.sort(function (a, b) { return (b.dur || (b.hls ? 1 : 0.5)) - (a.dur || (a.hls ? 1 : 0.5)); });
    render();
  }

  // Ce que la page a déjà chargé, et tout ce qu'elle chargera.
  try {
    new PerformanceObserver(function (l) { l.getEntries().forEach(function (e) { add(e.name); }); })
      .observe({ type: "resource", buffered: true });
  } catch (e) {}
  // Listes HLS chargées en coulisse sans « .m3u8 » dans l'adresse : reconnues à leur contenu ou à leur type.
  function looksHls(t) { return typeof t === "string" && (t.lastIndexOf("#EXTM3U", 0) === 0 || t.indexOf("<MPD") >= 0); }
  try {
    var xo = XMLHttpRequest.prototype.open, xs = XMLHttpRequest.prototype.send;
    XMLHttpRequest.prototype.open = function (m, u) { this.__tvcUrl = u; return xo.apply(this, arguments); };
    XMLHttpRequest.prototype.send = function () {
      var x = this;
      x.addEventListener("load", function () {
        try { if ((x.responseType === "" || x.responseType === "text") && looksHls(x.responseText)) add(x.responseURL || x.__tvcUrl, 0, true); } catch (e) {}
      });
      return xs.apply(this, arguments);
    };
  } catch (e) {}
  try {
    var fo = window.fetch;
    if (fo) window.fetch = function () {
      return fo.apply(this, arguments).then(function (r) {
        try {
          var ct = (r.headers.get("content-type") || "").toLowerCase();
          if (ct.indexOf("mpegurl") >= 0 || ct.indexOf("dash+xml") >= 0) add(r.url, 0, true);
          else if (ct === "" || ct.indexOf("text") >= 0 || ct.indexOf("octet") >= 0)
            r.clone().text().then(function (t) { if (looksHls(t)) add(r.url, 0, true); }).catch(function () {});
        } catch (e) {}
        return r;
      });
    };
  } catch (e) {}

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
  function minutes(d) { return d >= 60 ? Math.round(d / 60) + " min" : d > 0 ? Math.round(d) + " s" : ""; }

  // ---------------------------------------------------------------- barre
  var host = document.createElement("tivicast-bar");
  host.style.cssText = "all:initial;position:fixed;top:0;left:0;right:0;z-index:2147483647;display:block";
  var root = host.attachShadow({ mode: "closed" });
  var ICON = {
    back: "M15 6l-6 6 6 6", forward: "M9 6l6 6-6 6", reload: "M20 12a8 8 0 1 1-2.3-5.7M20 4v5h-5",
    star: "M12 3.5l2.6 5.3 5.9.9-4.3 4.1 1 5.8-5.2-2.7-5.2 2.7 1-5.8-4.3-4.1 5.9-.9z", play: "M8 5v14l11-7z",
  };
  function icon(n) {
    return '<svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="2" ' +
      'stroke-linecap="round" stroke-linejoin="round"><path d="' + ICON[n] + '"/></svg>';
  }
  root.innerHTML =
    "<style>" +
    ":host{font:14px/1.3 system-ui,-apple-system,'Segoe UI',sans-serif;color:#e8eaee}" +
    ".bar{box-sizing:border-box;height:" + H + "px;display:flex;align-items:center;gap:6px;padding:0 10px;background:#14171d;border-bottom:1px solid #262a33}" +
    "button{font:inherit;color:inherit;background:none;border:0;border-radius:8px;cursor:pointer;height:36px;display:inline-flex;align-items:center;gap:6px;padding:0 10px;white-space:nowrap}" +
    "button:hover{background:#232833}button:disabled{opacity:.35;cursor:default;background:none}" +
    ".ic{width:36px;padding:0;justify-content:center}" +
    "form{flex:1 1 auto;max-width:760px;display:flex}" +
    "input{flex:1;min-width:120px;height:36px;box-sizing:border-box;border:1px solid #303643;border-radius:18px;background:#0f1115;color:inherit;font:inherit;padding:0 16px;outline:none}" +
    "input:focus{border-color:#4c8dff}" +
    ".fav svg{fill:none}.fav.on{color:#f5c542}.fav.on svg{fill:currentColor}" +
    ".grow{flex:1 1 0}" +
    ".hint{color:#9aa1ad;white-space:nowrap;overflow:hidden;text-overflow:ellipsis;min-width:0}" +
    ".main{background:#4c8dff;color:#fff;font-weight:600}.main:hover{background:#3d7cf0}" +
    ".soft{background:#232833}.soft:hover{background:#2c3240}" +
    ".list{position:absolute;right:10px;top:" + (H + 6) + "px;width:min(520px,calc(100vw - 20px));max-height:60vh;overflow:auto;background:#1b1f27;border:1px solid #303643;border-radius:12px;box-shadow:0 12px 32px rgba(0,0,0,.45);padding:6px}" +
    ".row{display:flex;align-items:center;gap:8px;padding:6px 8px;border-radius:8px}.row:hover{background:#232833}" +
    ".row span{flex:1;min-width:0;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}.row small{color:#9aa1ad}" +
    ".toast{position:absolute;left:50%;transform:translateX(-50%);top:" + (H + 8) + "px;background:#1b1f27;border:1px solid #303643;border-radius:10px;padding:8px 14px;max-width:80vw;box-shadow:0 8px 24px rgba(0,0,0,.4)}" +
    "[hidden]{display:none!important}" +
    "</style>" +
    '<div class="bar">' +
    '<button class="ic" data-do="back">' + icon("back") + '</button>' +
    '<button class="ic" data-do="forward">' + icon("forward") + '</button>' +
    '<button class="ic" data-do="reload">' + icon("reload") + '</button>' +
    '<form><input type="text" spellcheck="false" autocomplete="off"></form>' +
    '<button class="ic fav" data-do="fav">' + icon("star") + '</button>' +
    '<div class="grow"></div>' +
    '<span class="hint"></span>' +
    '<button class="soft" data-do="player" hidden></button>' +
    '<button class="soft" data-do="list" hidden></button>' +
    '<button class="soft" data-do="here" hidden></button>' +
    '<button class="main" data-do="tv" hidden>' + icon("play") + '<b></b></button>' +
    "</div>" +
    '<div class="list" hidden></div><div class="toast" hidden></div>';
  function $(q) { return root.querySelector(q); }
  var input = $("input"), list = $(".list"), toast = $(".toast");
  [["back", "browser.back"], ["forward", "browser.forward"], ["reload", "browser.reload"]].forEach(function (b) {
    $('[data-do="' + b[0] + '"]').title = T[b[1]] || "";
  });
  input.placeholder = T["browser.address"] || "";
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

  function play(f, here) {
    if (busy) return;
    busy = true;
    list.hidden = true;
    say(T["browser.sending"]);
    var page = location.href, img = document.querySelector('meta[property="og:image"], meta[name="twitter:image"]');
    var cookie = "";
    try { if (site(new URL(f.url).hostname) === site(location.hostname)) cookie = document.cookie; } catch (e) {}
    send({ do: "play", url: f.url, hls: f.hls, here: here, page: page, title: document.title.trim(),
      image: img && img.content ? new URL(img.content, page).href : "", cookie: cookie, ua: navigator.userAgent });
  }

  // Adresse tapée : un site, sinon une recherche (comme le téléphone).
  function go(text) {
    var t = text.trim();
    if (!t) return;
    if (!/^https?:\/\//i.test(t)) t = t.indexOf(" ") < 0 && t.indexOf(".") > 0 ? "https://" + t : "https://duckduckgo.com/?q=" + encodeURIComponent(t);
    location.href = t;
  }
  $("form").addEventListener("submit", function (e) { e.preventDefault(); go(input.value); });
  input.addEventListener("focus", function () { input.select(); });
  root.addEventListener("click", function (e) {
    var b = e.target.closest ? e.target.closest("button[data-do]") : null;
    if (!b || !e.isTrusted) return; // un clic simulé par le site ne compte pas
    switch (b.dataset.do) {
      case "back": history.back(); break;
      case "forward": history.forward(); break;
      case "reload": location.reload(); break;
      case "fav": state.fav = !state.fav; render(); send({ do: "fav", on: state.fav, page: location.href, title: document.title.trim() }); break;
      case "player": location.href = player; break;
      case "list": list.hidden = !list.hidden; if (!list.hidden) fill(); break;
      case "tv": play(found[0], !state.tv); break;
      case "here": play(found[0], true); break;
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

  // ---------------------------------------------------------------- réponses du code Go
  window.__tivicast = {
    scan: scan,
    state: function (s) { state.tv = !!s.tv; state.fav = !!s.fav; render(); },
    answer: function (text) { busy = false; say(text); },
  };
  document.documentElement.appendChild(host);
  render();
  scan();
  setInterval(scan, 2000);
  // Wails n'envoie les réponses du code Go qu'une fois son « runtime » prêt, ce qu'il ne dit pas sur la page d'un site.
  post("wails:runtime:ready");
  send({ do: "hello", page: location.href });
})(/*TEXTES*/{});
