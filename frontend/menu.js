"use strict";
// Le clic droit, là où il sert : cartes de films et de séries, « Reprendre », épisodes, chaînes, favoris, dossiers.
// Un seul menu pour toute la fenêtre. Sur un écran tactile, l'appui long ouvre le même ; au clavier, la touche Menu ou
// Maj+F10. Le menu du navigateur n'est retiré que sur ces éléments : les champs de texte gardent le leur.
// Clavier dans le menu : flèches, Début, Fin, Entrée ; Échap ou Tab le ferment.

const CTX = { close: null, press: null, pressed: 0 };

// ctxMenu ouvre les actions [texte, action] (ou [texte, action, coché]) au point x, y de la fenêtre. Une action fausse est sautée ; « - » sépare.
function ctxMenu(actions, x, y, from) {
  closeCtx();
  if (picker.close) picker.close();
  if (typeof closeTVMenu === "function") closeTVMenu();
  const list = actions.filter(Boolean).filter((a, i, l) => a !== "-" || (i > 0 && l[i - 1] !== "-" && i < l.length - 1));
  if (!list.some(a => a !== "-")) return;
  const box = el("div", { class: "options ctx-menu" });
  box.setAttribute("role", "menu");
  const items = [];
  for (const a of list) {
    if (a === "-") { box.append(el("div", { class: "ctx-sep", role: "separator" })); continue; }
    const [text, act, on] = a; // on (vrai ou faux) : un réglage qu'on coche, la coche au bout
    const b = el("button", { type: "button", tabIndex: -1, onclick: () => { close(true); act(); } }, el("span", {}, text),
      on === undefined ? "" : icon("M9.500 16.200 5.300 12l-1.400 1.400 5.600 5.600 12-12-1.400-1.400z", "icon tick"));
    b.setAttribute("role", on === undefined ? "menuitem" : "menuitemcheckbox");
    if (on !== undefined) b.setAttribute("aria-checked", on ? "true" : "false");
    items.push(b);
    box.append(b);
  }
  (from && from.closest("dialog[open]") || document.body).append(box); // dans une fenêtre du dessus : sinon caché dessous
  // Au curseur, et toujours dans la fenêtre : il s'ouvre vers le haut ou vers la gauche s'il le faut.
  const w = box.offsetWidth, h = Math.min(box.offsetHeight, innerHeight - 16), rtl = document.documentElement.dir === "rtl";
  let left = rtl ? x - w : x;
  if (left + w > innerWidth - 8) left = x - w;
  if (left < 8) left = Math.min(x, innerWidth - w - 8);
  box.style.left = Math.max(8, left) + "px";
  box.style.top = Math.max(8, y + h > innerHeight - 8 ? y - h : y) + "px";
  box.style.maxHeight = innerHeight - 16 + "px";
  items[0].focus({ preventScroll: true });
  const outside = e => { if (!box.contains(e.target)) close(); };
  const scrolled = e => { if (!box.contains(e.target)) close(); };
  const key = e => {
    const i = items.indexOf(document.activeElement), last = items.length - 1;
    const to = { ArrowDown: i < last ? i + 1 : 0, ArrowUp: i > 0 ? i - 1 : last, Home: 0, End: last }[e.key];
    if (to !== undefined) { e.preventDefault(); items[to].focus(); }
    else if (e.key === "Escape" || e.key === "Tab") { e.preventDefault(); e.stopPropagation(); close(true); }
  };
  function close(back) {
    box.remove();
    removeEventListener("pointerdown", outside, true);
    removeEventListener("scroll", scrolled, true);
    removeEventListener("wheel", scrolled, true);
    removeEventListener("resize", closeCtx);
    removeEventListener("blur", closeCtx);
    CTX.close = null;
    if (back && from && from.isConnected) from.focus({ preventScroll: true });
  }
  addEventListener("pointerdown", outside, true);
  addEventListener("scroll", scrolled, true);
  addEventListener("wheel", scrolled, { capture: true, passive: true });
  addEventListener("resize", closeCtx);
  addEventListener("blur", closeCtx);
  box.addEventListener("keydown", key);
  box.addEventListener("contextmenu", e => e.preventDefault());
  CTX.close = close;
}
function closeCtx() { if (CTX.close) CTX.close(); }

// withContext donne à node le menu de ses actions (une fonction : lue à l'ouverture, donc toujours à jour). Rend node.
function withContext(node, actions) {
  node.addEventListener("contextmenu", e => {
    e.preventDefault();
    e.stopPropagation();
    if (Date.now() - CTX.pressed < 800) return; // déjà ouvert par l'appui long
    // Touche Menu ou Maj+F10 : pas de curseur, le menu s'ouvre sous l'élément.
    const r = node.getBoundingClientRect(), keyboard = !e.clientX && !e.clientY;
    ctxMenu(actions(), keyboard ? r.left + 12 : e.clientX, keyboard ? r.bottom - 8 : e.clientY, node);
  });
  // Appui long au doigt (ou au stylet) : le même menu ; le clic qui suit est ignoré.
  node.addEventListener("pointerdown", e => {
    if (e.pointerType === "mouse") return;
    clearTimeout(CTX.press);
    const x = e.clientX, y = e.clientY;
    const stop = () => { clearTimeout(CTX.press); node.removeEventListener("pointermove", moved); };
    const moved = m => { if (Math.hypot(m.clientX - x, m.clientY - y) > 10) stop(); };
    node.addEventListener("pointermove", moved);
    node.addEventListener("pointerup", stop, { once: true });
    node.addEventListener("pointercancel", stop, { once: true });
    CTX.press = setTimeout(() => {
      stop();
      CTX.pressed = Date.now();
      if (navigator.vibrate) navigator.vibrate(20);
      ctxMenu(actions(), x, y, node);
    }, 550);
  });
  node.addEventListener("click", e => {
    if (Date.now() - CTX.pressed < 800) { e.preventDefault(); e.stopImmediatePropagation(); CTX.pressed = 0; }
  }, true);
  return node;
}

// ---------------------------------------------------------------- actions communes

// playActions : où lire. Avec une télé choisie : sur elle (d'abord) ou sur ce PC. Sans télé : sur ce PC, ou sur une des
// télés trouvées (elle devient la télé choisie, comme dans le menu de l'en-tête). play(here) lance.
function playActions(play) {
  const tv = typeof chosenTV === "function" ? chosenTV() : null;
  if (tv) return [[T.menu.playOn(tv.name), () => play(false)], [T.nowPlaying.onPc, () => play(true)]];
  const out = [[T.nowPlaying.onPc, () => play(true)]];
  for (const t of (S.tvs || []).filter(t => t.online).slice(0, 4)) out.push([T.menu.playOn(t.name), async () => { if (await send("POST", "/api/tv", { id: t.id })) play(false); }]);
  return out;
}

// channelMenu : les actions d'une chaîne, comme sur le téléphone (appui long d'une chaîne) : où la lire, favori,
// renommer et retirer des récentes (une chaîne regardée), la grille des programmes, la masquer. where : « recent » dans
// « Regardées récemment », « home » dans la rangée « Chaînes » de l'accueil, « fav » parmi les favorites.
function channelMenu(c, where) {
  const t = T.ch, fav = isFavChannel(c), seen = where === "recent" || where === "home";
  return [...playActions(here => watchChannel(c, here)), "-",
    [fav ? t.favRemove : t.favAdd, () => setChannelFav(c, !fav)],
    seen || fav ? [t.rename, () => renameChannel(c, where)] : null,
    seen ? [where === "home" ? t.removeChannel : t.forget, () => forgetChannel(c)] : null,
    [t.schedule, () => scheduleDialog(c)],
    where === "home" ? null : [t.hide, () => hideChannel(c)]];
}

// markSeen : marquer vu ou non vu (une vidéo, une série entière, un dossier).
const markSeen = (ids, done) => ids.length && send("POST", "/api/seen", { ids, done });
