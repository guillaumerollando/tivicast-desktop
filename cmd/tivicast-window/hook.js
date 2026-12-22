// Ajouté par Tivicast à chaque page de la vue des sites, dans le monde du site lui-même (web_linux.go) : c'est le seul
// endroit d'où l'on voit les réponses des requêtes de la page. Il ne fait que signaler au repérage des vidéos (sniff.js,
// dans un monde isolé que le site ne voit pas) les adresses de vidéos qu'elles contiennent : des listes HLS chargées en
// coulisse sans « .m3u8 » dans l'adresse, et les adresses que l'API d'un lecteur donne à la page (Arte : la
// configuration de son lecteur, même si ce PC ne sait pas lire la vidéo dans la page). Il ne peut rien d'autre.
(function () {
  "use strict";
  if (!/^https?:$/.test(location.protocol)) return;
  var post = window.postMessage.bind(window);
  function tell(o) { try { post({ tivicastHook: o }, "*"); } catch (e) {} }

  // H.265 (HEVC) caché aux sites : le moteur web l'annonce mais ne le lit pas (Arte : film figé, écran vert sur les
  // cartes NVIDIA). Les sites prennent alors leur version H.264, qui se lit ici et que toutes les télés acceptent.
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
  // Vidéo protégée (DRM) : la page demande un système de clés. Rien à chercher, comme le dit le téléphone.
  try {
    var keys = navigator.requestMediaKeySystemAccess;
    if (keys) navigator.requestMediaKeySystemAccess = function () { tell({ drm: true }); return keys.apply(this, arguments); };
  } catch (e) {}
})();
