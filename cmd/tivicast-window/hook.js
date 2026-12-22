// Ajouté par Tivicast à chaque page de la vue des sites, dans le monde du site lui-même (web_linux.go) : c'est le seul
// endroit d'où l'on voit les réponses des requêtes de la page. Il ne fait que signaler au repérage des vidéos (sniff.js,
// dans un monde isolé que le site ne voit pas) les adresses de vidéos qu'elles contiennent : des listes HLS chargées en
// coulisse sans « .m3u8 » dans l'adresse, et les adresses que l'API d'un lecteur donne à la page (Arte : la
// configuration de son lecteur). Il ne peut rien d'autre.
(function () {
  "use strict";
  if (!/^https?:$/.test(location.protocol)) return;
  var post = window.postMessage.bind(window);
  function tell(o) { try { post({ tivicastHook: o }, "*"); } catch (e) {} }

  // H.265 (HEVC) caché aux sites : leur lecteur choisit alors sa version H.264, celle que toutes les télés acceptent,
  // et c'est son adresse que le repérage trouve et envoie.
  var HEVC = /\b(hvc1|hev1|hevc|dvh1|dvhe)\b|codecs=["']?h265/i;
  function noHevc(t) { return typeof t === "string" && HEVC.test(t); }
  try {
    if (window.MediaSource && MediaSource.isTypeSupported) {
      var its = MediaSource.isTypeSupported.bind(MediaSource);
      MediaSource.isTypeSupported = function (t) { return noHevc(t) ? false : its(t); };
    }
    if (window.ManagedMediaSource && ManagedMediaSource.isTypeSupported) {
      var mts = ManagedMediaSource.isTypeSupported.bind(ManagedMediaSource);
      ManagedMediaSource.isTypeSupported = function (t) { return noHevc(t) ? false : mts(t); };
    }
    var cpt = HTMLMediaElement.prototype.canPlayType;
    HTMLMediaElement.prototype.canPlayType = function (t) { return noHevc(t) ? "" : cpt.call(this, t); };
    if (navigator.mediaCapabilities && navigator.mediaCapabilities.decodingInfo) {
      var mc = navigator.mediaCapabilities, di = mc.decodingInfo.bind(mc);
      mc.decodingInfo = function (c) {
        var v = c && c.video && c.video.contentType;
        if (noHevc(v)) return Promise.resolve({ supported: false, smooth: false, powerEfficient: false });
        return di(c);
      };
    }
  } catch (e) {}

  function looksHls(t) { return typeof t === "string" && (t.lastIndexOf("#EXTM3U", 0) === 0 || t.indexOf("<MPD") >= 0); }
  var VIDEO_IN_JSON = /^https?:\/\/[^\s"]+\.(m3u8|mp4)(\?[^\s"]*)?$/i;
  function fromJson(o, depth) {
    if (depth > 12 || o === null || o === undefined) return;
    if (typeof o === "string") { if (o.length < 4096 && VIDEO_IN_JSON.test(o)) tell({ url: o }); return; }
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
            if (looksHls(x.responseText)) tell({ url: String(x.responseURL || x.__tvcUrl), hls: true });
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
          if (ct.indexOf("mpegurl") >= 0 || ct.indexOf("dash+xml") >= 0) tell({ url: r.url, hls: true });
          else if (ct.indexOf("json") >= 0) r.clone().text().then(jsonText).catch(function () {});
          else if (ct === "" || ct.indexOf("text") >= 0 || ct.indexOf("octet") >= 0)
            r.clone().text().then(function (t) { if (looksHls(t)) tell({ url: r.url, hls: true }); }).catch(function () {});
        } catch (e) {}
        return r;
      });
    };
  } catch (e) {}
  // Liste HLS montée en mémoire par le lecteur (Blob passé à URL.createObjectURL, variantes en data:) et morceaux
  // chiffrés par la page elle-même (clé AES donnée au navigateur par crypto.subtle.importKey) : rien ne passe sur le
  // réseau ; le texte de la liste et la clé sont signalés au repérage, comme le fait le téléphone. Enveloppes (Proxy)
  // et non remplacements : certains lecteurs vérifient que ces fonctions sont restées d'origine et quittent la vidéo
  // sinon (xtremestream renvoie vers son accueil). Ce cadre-ci : sniff.js, qui y tourne aussi, donne son adresse.
  try {
    if (window.Proxy && window.Reflect && window.URL && URL.createObjectURL) {
      URL.createObjectURL = new Proxy(URL.createObjectURL, { apply: function (t, self, args) {
        var b = args[0];
        try {
          var ty = (b && b.type) || "";
          if (b && b.size > 20 && b.size < 4000000 && typeof b.text === "function" && !/^(video|audio|image)\//i.test(ty) && !/javascript|css|html/i.test(ty))
            b.text().then(function (x) { if (x.lastIndexOf("#EXTM3U", 0) === 0) tell({ inline: x }); }).catch(function () {});
        } catch (e) {}
        return Reflect.apply(t, self, args);
      } });
      var sub = window.crypto && window.crypto.subtle;
      if (sub && sub.importKey) sub.importKey = new Proxy(sub.importKey, { apply: function (t, self, args) {
        try {
          var f = args[0], k = args[1], a = args[2], n = a && (a.name || a);
          if (f === "raw" && /^AES-CBC$/i.test(String(n)) && k && k.byteLength === 16) {
            var by = k instanceof ArrayBuffer ? new Uint8Array(k) : new Uint8Array(k.buffer, k.byteOffset || 0, 16), h = "";
            for (var i = 0; i < 16; i++) h += ("0" + by[i].toString(16)).slice(-2);
            tell({ aesKey: h });
          }
        } catch (e) {}
        return Reflect.apply(t, self, args);
      } });
    }
  } catch (e) {}
  // Vidéo protégée (DRM) : la page demande un système de clés. Rien à chercher, comme le dit le téléphone.
  try {
    var keys = navigator.requestMediaKeySystemAccess;
    if (keys) navigator.requestMediaKeySystemAccess = function () { tell({ drm: true }); return keys.apply(this, arguments); };
  } catch (e) {}
})();
