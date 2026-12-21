"use strict";
// Navigateur web, comme sur le téléphone. Son accueil (cet écran) : la barre « Site ou recherche », mes sites (les
// favoris de pages d'accueil), des sites gratuits et légaux à essayer tant qu'on en a peu, les pages gardées en favori
// (séries, films), puis comment trouver une vidéo. Un site choisi s'ouvre dans cette fenêtre même, avec la barre de
// Tivicast par-dessus (cmd/tivicast-window/browser.js), qui repère ses vidéos et permet de revenir ici.

const B = { home: null, menu: null, problem: null };
// Couleurs des tuiles de sites : celles du téléphone, tirées du nom du site (toujours la même pour un site).
const SITE_COLORS = ["#2e6f8e", "#7a3e9d", "#2f8f6b", "#b5523b", "#3a5ba0", "#8e6a2e", "#9c2f5a"];
const GLOBE = "M12 2a10 10 0 1 0 0 20 10 10 0 0 0 0-20zm6.900 6h-2.900a15.700 15.700 0 0 0-1.400-3.600A8 8 0 0 1 18.900 8zM12 4c.8 1.200 1.500 2.500 1.900 4h-3.800c.4-1.500 1.100-2.800 1.900-4zM4.300 14a8.200 8.200 0 0 1 0-4h3.400a16.500 16.500 0 0 0 0 4zm.8 2h2.900c.3 1.300.8 2.500 1.400 3.600A8 8 0 0 1 5.100 16zM8 8H5.100a8 8 0 0 1 4.300-3.600C8.800 5.500 8.400 6.700 8 8zm4 12c-.8-1.200-1.500-2.500-1.900-4h3.800c-.4 1.500-1.100 2.800-1.900 4zm2.300-6H9.700a14.700 14.700 0 0 1 0-4h4.700a14.700 14.700 0 0 1 0 4zm.3 5.600c.6-1.100 1.100-2.300 1.400-3.600h2.900a8 8 0 0 1-4.300 3.600zm1.800-5.600a16.500 16.500 0 0 0 0-4h3.400a8.200 8.200 0 0 1 0 4z";
const MORE = "M12 8a2 2 0 1 0 0-4 2 2 0 0 0 0 4zm0 2a2 2 0 1 0 0 4 2 2 0 0 0 0-4zm0 6a2 2 0 1 0 0 4 2 2 0 0 0 0-4z";
const SEARCH = "M15.500 14h-.8l-.3-.3A6.500 6.500 0 1 0 9.500 16a6.500 6.500 0 0 0 4.200-1.600l.3.3v.8l5 5 1.500-1.500zm-6 0a4.500 4.500 0 1 1 0-9 4.500 4.500 0 0 1 0 9z";

// openBrowser : sans adresse, l'accueil du navigateur (menu de gauche) ; avec une adresse, la fenêtre va sur ce site.
function openBrowser(url = "") {
  if (!url) return go("browser");
  return fetch("/window/browser", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ url }) });
}

// browseTo : ce qui est tapé dans la barre ; un site, sinon une recherche (comme le téléphone).
function browseTo(text) {
  const t = text.trim();
  if (!t) return;
  openBrowser(/^https?:\/\//i.test(t) ? t : !t.includes(" ") && t.includes(".") ? "https://" + t : "https://duckduckgo.com/?q=" + encodeURIComponent(t));
}

// Revenir d'un site par la barre ouvre directement cet écran.
// Une page qui n'a pas pu s'ouvrir y revient aussi, avec ce qui s'est passé (#browser?err=…&u=…).
// (Une page qui échoue laisse souvent la fenêtre sur cette page-ci : seule l'ancre change.)
function browserHash() {
  if (!location.hash.startsWith("#browser")) return false;
  const q = new URLSearchParams(location.hash.slice(9));
  B.problem = q.get("err") && /^https?:\/\//.test(q.get("u") || "") ? { kind: q.get("err"), url: q.get("u") } : null;
  history.replaceState(null, "", location.pathname);
  return true;
}
addEventListener("DOMContentLoaded", () => { if (browserHash()) view = "browser"; });
addEventListener("hashchange", () => { if (browserHash() && S) { go("browser"); drawBrowser(); } });

// À la place d'un écran noir : ce qui se passe, en clair, et quoi faire (comme le téléphone).
function problemPanel(p) {
  const t = T.browser, host = hostOf(p.url) || p.url;
  const [title, body] = {
    offline: [t.errOffline, t.errOfflineBody],
    notfound: [t.errNotFound, t.errNotFoundBody(host)],
    timeout: [t.errTimeout, host],
    ssl: [t.errSsl, t.errSslBody(host) + " " + t.errSslHint],
  }[p.kind] || [t.errGeneric, host];
  const close = () => { B.problem = null; drawBrowser(); };
  return el("section", { class: "card browser-problem", role: "alert" },
    el("h2", {}, title), el("p", { class: "soft" }, body),
    el("div", { class: "head" }, button(t.retry, () => { B.problem = null; openBrowser(p.url); }, "main"), button(t.backHome, close, "quiet")));
}

const hostOf = u => { try { return new URL(u).hostname.replace(/^www\./, "").toLowerCase(); } catch { return ""; } };

// Couleur d'un site : même calcul que le téléphone (hashCode de Java sur son nom).
function siteColor(host) {
  let h = 0;
  for (let i = 0; i < host.length; i++) h = (Math.imul(31, h) + host.charCodeAt(i)) | 0;
  return SITE_COLORS[(h & 0x7fffffff) % SITE_COLORS.length];
}
const siteBrush = c => `linear-gradient(135deg, color-mix(in srgb, ${c} 85%, #15171c), color-mix(in srgb, ${c} 35%, #15171c))`;

// Un favori est un site (sa page d'accueil) ou une page de série, de film… (« Favoris »), comme sur le téléphone.
const HOME_PATHS = new Set(["", "home", "accueil", "index.html", "index.php", "fr", "en", "de", "es", "it", "pt", "nl", "pl", "play", "replay"]);
function isSitePage(url) {
  try { return HOME_PATHS.has(new URL(url).pathname.replace(/^\/+|\/+$/g, "").toLowerCase()); } catch { return true; }
}
// Nom court d'un site : « Otakubinge - Accueil » → « Otakubinge ».
const shortTitle = (title, host) => (title || "").split(/\s+[-|·•–—:]\s+/)[0].trim() || host;
// Numéro d'épisode dans l'adresse ou le titre (« …/episode-12 », « Épisode 12 », « (3/4) »).
function episodeOf(url, title) {
  const m = (url || "").match(/(?:[?&](?:ep|episode|e)=|(?<![a-z])(?:episode|episodio|épisode|folge|ep)[-_ ./]?)(\d{1,4})(?!\d)/i)
    || (title || "").match(/(?:épisode|episode|episodio|folge|ep\.?|e)\s*(\d{1,4})\b|\b\d{1,2}\s*x\s*(\d{1,3})\b/i)
    || (title || "").match(/\((\d{1,2})\s*\/\s*\d{1,2}\)/);
  const n = m && +(m[1] || m[2]);
  return n && (n < 1900 || n > 2100) ? n : 0;
}

// Pays de l'utilisateur, d'après les langues du système (« fr-FR ») : la télé publique de son pays en tête.
function countries() {
  const out = new Set();
  for (const l of navigator.languages || [navigator.language]) {
    const r = (l || "").split(/[-_]/)[1];
    if (r && r.length === 2) out.add(r.toUpperCase());
  }
  if (!out.size) {
    const byLang = { fr: "FR", de: "DE", es: "ES", it: "IT", nl: "NL", pt: "BR", pl: "PL", cs: "CZ", ro: "RO", sv: "SE", en: "GB" };
    if (byLang[S.lang]) out.add(byLang[S.lang]);
  }
  return out;
}

async function loadBrowserHome() {
  const h = await send("GET", "/api/browser/home");
  if (!h) return;
  B.home = h;
  if (view === "browser") drawBrowser();
}

function renderBrowser(force) {
  if (force || !B.home) loadBrowserHome();
  if (force || !drawn.startsWith("browser|" + S.lang + "|")) drawBrowser();
}

function drawBrowser() {
  drawn = "browser|" + S.lang + "|";
  closeSiteMenu();
  const m = $("main"), h = B.home, t = T.browser;
  const input = el("input", { type: "search", class: "big-search", placeholder: t.hint, spellcheck: false, autocomplete: "off" });
  input.setAttribute("aria-label", t.hint);
  const bar = el("form", { class: "search-bar browser-search", onsubmit: e => { e.preventDefault(); browseTo(input.value); } }, icon(SEARCH), input);
  const page = el("div", { class: "browser-home" }, el("h1", { class: "page-title" }, t.title), bar);
  if (B.problem) page.append(problemPanel(B.problem));
  requestAnimationFrame(() => input.focus({ preventScroll: true }));
  if (!h) return m.replaceChildren(page);

  const favs = h.favorites || [];
  const sites = favs.filter(f => isSitePage(f.url)), pages = favs.filter(f => !isSitePage(f.url));
  // Mes sites d'abord (c'est l'accueil du navigateur).
  if (sites.length) page.append(el("section", { class: "browser-section" }, titled(t.mySites), el("div", { class: "grid sites" }, ...sites.map(siteTile))));
  // Des sites gratuits et légaux à essayer (ceux pas encore dans « Mes sites »), tant qu'on en a peu.
  if (sites.length < 6) {
    const known = sites.map(f => hostOf(f.url)), where = countries(), dismissed = new Set(h.dismissed || []);
    const list = h.starters.filter(s => !dismissed.has(s.host) && !known.some(k => k.endsWith(s.host)) &&
      (!s.countries || s.countries.some(c => where.has(c)))).sort((a, b) => !a.countries - !b.countries);
    if (list.length) page.append(el("section", { class: "browser-section" }, el("p", { class: "soft" }, t.startSites),
      el("div", { class: "grid starters" }, ...list.map(starterCard))));
  }
  // Les séries et films suivis.
  if (pages.length) page.append(el("section", { class: "browser-section" }, titled(t.bookmarks), el("div", { class: "grid wide" }, ...pages.map(pageCard))));
  page.append(el("div", { class: "browser-empty" }, icon(SEARCH), el("h2", {}, t.startTitle), el("p", { class: "soft" }, t.startBody)));
  m.replaceChildren(page);
}

// siteLogo : le logo du site, sinon sa première lettre sur une pastille.
function siteLogo(host, size) {
  const box = el("span", { class: "site-logo", style: `--size:${size}px` }, el("b", {}, (host[0] || "?").toUpperCase()));
  const img = el("img", { alt: "", decoding: "async" });
  img.addEventListener("load", () => box.classList.add("on"));
  img.addEventListener("error", () => img.remove());
  img.src = "/api/browser/icon/" + encodeURIComponent(host);
  box.append(img);
  return box;
}

// Tuile de « Mes sites » : fond à la couleur du site, son logo et son nom. Clic droit ou « ⋮ » : renommer, retirer.
function siteTile(f) {
  const host = hostOf(f.url), name = shortTitle(f.title, host);
  const b = el("button", { type: "button", class: "site-tile", title: f.url, style: `background:${siteBrush(siteColor(host))}`, onclick: () => openBrowser(f.url) },
    siteLogo(host, 30), el("span", { class: "site-name" }, name));
  b.setAttribute("aria-label", name + ", " + host);
  return withMenu(b, [[T.browser.rename, () => renameFavorite(f, name)], [T.browser.favRemove, () => removeFavorite(f)]]);
}

// Site proposé : sa carte, à sa couleur, avec sa description. « ⋮ » : ne plus proposer.
function starterCard(s) {
  const b = el("button", { type: "button", class: "starter", style: `background:${siteBrush(siteColor(s.host))}`, onclick: () => openBrowser(s.url) },
    el("span", { class: "starter-head" }, siteLogo(s.host, 24), el("b", {}, s.name)),
    el("span", { class: "starter-desc" }, T.browser[s.desc] || ""));
  return withMenu(b, [[T.browser.dismiss, () => dismissStarter(s.host)]]);
}

// Page gardée en favori (série, film) : son image, son nom, l'épisode où l'on en est, sinon « Reprendre ».
function pageCard(f) {
  const host = hostOf(f.url), ep = episodeOf(f.url, f.title);
  const art = el("span", { class: "art" });
  art.append(el("span", { class: "blank" }, siteLogo(host, 44)));
  if (f.image) art.append(picture("/api/browser/image?u=" + encodeURIComponent(f.image)));
  const b = el("button", { type: "button", class: "tile wide", title: f.url, onclick: () => openBrowser(f.url) }, art,
    el("span", { class: "tile-name" }, shortTitle(f.title, host)),
    el("span", { class: "small soft" }, ep ? T.browser.episode(ep) : T.browser.resume));
  return withMenu(b, [[T.browser.rename, () => renameFavorite(f, f.title)], [T.browser.favRemove, () => removeFavorite(f)]]);
}

// withMenu : un bouton « ⋮ » au survol et le clic droit ouvrent les actions de la tuile.
function withMenu(tile, actions) {
  const more = el("button", { type: "button", class: "tile-more", title: actions.map(a => a[0]).join(" · ") }, icon(MORE));
  more.setAttribute("aria-label", more.title);
  const show = (e, x, y) => { e.preventDefault(); e.stopPropagation(); siteMenu(actions, x, y); };
  more.addEventListener("click", e => { const r = more.getBoundingClientRect(); show(e, r.left, r.bottom + 6); });
  tile.addEventListener("contextmenu", e => show(e, e.clientX, e.clientY));
  return el("div", { class: "menu-box" }, tile, more);
}

function siteMenu(actions, x, y) {
  closeSiteMenu();
  const box = el("div", { class: "options" }, ...actions.map(([text, act]) => el("button", { type: "button", onclick: () => { closeSiteMenu(); act(); } }, el("span", {}, text))));
  document.body.append(box);
  box.style.left = Math.max(8, Math.min(x, innerWidth - box.offsetWidth - 8)) + "px";
  box.style.top = Math.max(8, Math.min(y, innerHeight - box.offsetHeight - 8)) + "px";
  box.firstElementChild.focus({ preventScroll: true });
  const outside = e => { if (!box.contains(e.target)) closeSiteMenu(); };
  const key = e => { if (e.key === "Escape") closeSiteMenu(); };
  B.menu = () => { box.remove(); removeEventListener("pointerdown", outside, true); removeEventListener("keydown", key, true); $("main").removeEventListener("scroll", B.menu); B.menu = null; };
  addEventListener("pointerdown", outside, true);
  addEventListener("keydown", key, true);
  $("main").addEventListener("scroll", B.menu, { passive: true });
}
function closeSiteMenu() { if (B.menu) B.menu(); }

async function removeFavorite(f) {
  if (await send("POST", "/api/browser/favorites", { URL: f.url, Remove: true })) loadBrowserHome();
}
async function dismissStarter(host) {
  if (await send("POST", "/api/browser/dismiss", { Host: host })) loadBrowserHome();
}
function renameFavorite(f, name) {
  const input = el("input", { type: "text", value: name, maxLength: 120 });
  const d = el("dialog", { onclose: () => d.remove() },
    el("form", { method: "dialog", class: "rename", onsubmit: async e => {
      e.preventDefault();
      d.close();
      if (input.value.trim() && await send("POST", "/api/browser/favorites", { URL: f.url, Title: input.value, Rename: true })) loadBrowserHome();
    } },
    el("h2", {}, T.browser.rename), input,
    el("div", { class: "head" }, el("span", { class: "grow" }), button(T.cancel, () => d.close(), "quiet"), el("button", { type: "submit", class: "main" }, T.browser.rename))));
  document.body.append(d);
  d.showModal();
  input.select();
}
