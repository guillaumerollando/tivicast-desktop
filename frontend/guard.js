"use strict";
// La clé de la page. La fenêtre sert cette page sous une adresse secrète (/k/<clé>/, voir cmd/tivicast-window/browser.go)
// et ne répond à ce qui agit (/api/, /window/, le « runtime » de Wails) que sous cette adresse : un site affiché dans la
// même fenêtre ne la connaît pas. Ce script, chargé avant tous les autres, y fait passer toutes les demandes de la page.
(function () {
  const m = location.pathname.match(/^\/k\/[0-9a-f]{32}(?=\/)/);
  if (!m) {
    // Page ouverte sans sa clé (par un site qui y aurait envoyé la fenêtre) : la fenêtre la rouvre à la bonne adresse.
    // Dans le cadre d'un site, rien : elle n'y peut rien faire.
    if (window !== window.top) return;
    try { window.webkit.messageHandlers.external.postMessage('tivicast:{"do":"home"}'); } catch {}
    try { window.chrome.webview.postMessage('tivicast:{"do":"home"}'); } catch {}
    return;
  }
  const base = m[0];
  const keyed = u => {
    try {
      const x = new URL(u, location.href);
      if (x.protocol === location.protocol && x.host === location.host && !x.pathname.startsWith(base + "/") && /^\/(api|window|wails)\//.test(x.pathname)) {
        x.pathname = base + x.pathname;
        return x.href;
      }
    } catch {}
    return u;
  };
  const f = window.fetch;
  window.fetch = function (input, init) {
    if (input instanceof Request) input = new Request(keyed(input.url), input);
    else input = keyed(String(input));
    return f.call(this, input, init);
  };
  const open = XMLHttpRequest.prototype.open;
  XMLHttpRequest.prototype.open = function (method, u, ...rest) { return open.call(this, method, keyed(String(u)), ...rest); };
  for (const proto of [HTMLImageElement.prototype, HTMLSourceElement.prototype]) {
    const d = Object.getOwnPropertyDescriptor(proto, "src");
    Object.defineProperty(proto, "src", { ...d, set(v) { d.set.call(this, keyed(String(v))); } });
  }
})();
