"use strict";
// Règles de rangement d'un dossier de l'onglet Dossiers (seulement les disques de ce PC) : chaque dossier partagé a les
// siennes. Le programme qui partage les applique en fond (internal/rules) ; ce panneau les montre, les règle, montre pour
// chaque règle cochée un aperçu sur les vrais fichiers du dossier avant d'activer, et le journal des derniers rangements
// de ce dossier avec « Annuler ».

const RULES = { dialog: null, folder: "", draft: null, view: null, preview: null, turn: 0, version: -1, samples: {} };

// rulesButton : le bouton « Règles de rangement » d'un dossier partagé de ce PC, collé à son nom dans l'onglet Dossiers
// (les règles sont celles de ce dossier).
function rulesButton(folder) {
  return S.folders.some(f => f.id === folder) ? button(T.rules.button, () => openRules(folder), "quiet") : "";
}

async function rulesLoad() {
  try {
    const r = await fetch("/api/rules");
    if (r.ok) return await r.json();
  } catch { /* le programme redémarre : la prochaine version de l'état relira */ }
  return null;
}

// openRules ouvre le panneau des règles d'un dossier.
async function openRules(folder) {
  const v = await rulesLoad();
  if (!v) return toast(T.error);
  if (RULES.dialog) RULES.dialog.close();
  RULES.view = v;
  RULES.folder = folder;
  RULES.draft = null;
  RULES.preview = null;
  RULES.samples = {};
  RULES.dialog = el("dialog", { class: "rules", onclose: closeRules });
  document.body.append(RULES.dialog);
  // Le panneau suit l'état du programme (nouveaux rangements, lecture terminée) sans l'interroger en boucle.
  RULES.onState = onState;
  onState = s => { RULES.onState(s); if (RULES.dialog && s.version !== RULES.version) { RULES.version = s.version; rulesRefresh(); } };
  drawRules();
  RULES.dialog.showModal();
}

function closeRules() {
  if (RULES.onState) onState = RULES.onState;
  RULES.onState = null;
  RULES.dialog.remove();
  RULES.dialog = null;
}

async function rulesRefresh() {
  clearTimeout(RULES.timer);
  RULES.timer = setTimeout(async () => {
    const v = await rulesLoad();
    if (!v || !RULES.dialog) return;
    RULES.view = v;
    RULES.samples = {}; // une vidéo vue, un fichier arrivé : les exemples changent
    RULES.preview = null;
    drawRules(true);
  }, 300);
}

const ruleOf = id => (RULES.view.folders.find(f => f.id === id) || {}).rules || {};
const ruleSame = (a, b) => JSON.stringify(a || {}) === JSON.stringify(b || {});

// drawRules dessine le panneau du dossier RULES.folder ; keep : garder ce que l'utilisateur est en train de régler.
function drawRules(keep) {
  const v = RULES.view, d = RULES.dialog, f = v.folders.find(x => x.id === RULES.folder);
  if (!keep || !RULES.draft) RULES.draft = JSON.parse(JSON.stringify(f ? f.rules : {}));
  const scroll = d.scrollTop;
  const head = el("div", { class: "head" }, el("h2", { class: "section" }, f ? T.rules.titleFor(f.name) : T.rules.button), el("span", { class: "grow" }),
    el("button", { class: "quiet close", type: "button", title: T.rules.close, onclick: () => d.close() }, icon(CLOSE)));
  const parts = [head];
  if (!f) {
    parts.push(el("p", {}, T.rules.noFolder));
    return d.replaceChildren(...parts);
  }
  parts.push(el("p", { class: "soft" }, T.rules.intro), el("p", { class: "rule-scope small" }, T.rules.onlyThis(f.name)));
  if (!f.local) {
    parts.push(el("p", { class: "rule-note" }, T.rules.notLocal));
  } else {
    parts.push(ruleSeen(), ruleRename(), ruleSeries(), ruleDoubles());
    if (!ruleSame(RULES.draft, f.rules)) parts.push(rulePreview(f));
  }
  if (v.waiting) parts.push(el("p", { class: "rule-note" }, T.rules.waiting(v.waiting)));
  if (f.rules.doubles) parts.push(ruleDoublesBox(v.doubles));
  parts.push(ruleJournal(v.actions.filter(a => a.folder === f.id)));
  d.replaceChildren(...parts);
  d.scrollTop = scroll;
}

// ruleCard : une règle, sa case collée à son titre, puis ce qu'elle fait et ses réglages quand elle est cochée.
function ruleCard(title, text, on, toggle, ...options) {
  const sw = el("input", { type: "checkbox", checked: on, onchange: () => { toggle(sw.checked); ruleChanged(); } });
  sw.setAttribute("aria-label", title);
  const active = on && ruleIsSaved(title);
  return el("section", { class: "rule" + (on ? " on" : "") },
    el("label", { class: "rule-title" }, sw, el("h3", {}, title), active ? el("span", { class: "rule-on small" }, T.rules.active) : ""),
    el("p", { class: "soft small" }, text), ...(on ? options : []));
}

// ruleIsSaved : la règle de ce titre est déjà active telle quelle (pour dire « Activée » même si une autre est en cours de réglage).
function ruleIsSaved(title) {
  const s = ruleOf(RULES.folder), d = RULES.draft;
  return title === T.rules.seenTitle ? s.seen && ruleSame(s.seen, d.seen) : title === T.rules.renameTitle ? s.rename && ruleSame(s.rename, d.rename)
    : title === T.rules.seriesTitle ? s.series && d.series : title === T.rules.doublesTitle ? s.doubles && d.doubles : false;
}

function ruleChanged() {
  RULES.preview = null;
  drawRules(true);
}

// ruleSeen : « Ranger les films vus ». Cocher ouvre la fenêtre de choix de dossier du système : la destination est un vrai
// dossier, choisi par l'utilisateur, jamais un nom inventé ; puis « Changer ».
function ruleSeen() {
  const d = RULES.draft, s = d.seen || {}, saved = ruleOf(RULES.folder).seen;
  const season = el("input", { type: "checkbox", checked: !!s.season, onchange: () => { d.seen.season = season.checked; ruleChanged(); } });
  const dest = s.path || "";
  const pick = button(dest ? T.rules.seenChange : T.rules.seenChoose, rulePickDest, dest ? "quiet" : "main");
  return ruleCard(T.rules.seenTitle, T.rules.seenText, !!d.seen, on => {
    d.seen = on ? JSON.parse(JSON.stringify(saved || {})) : undefined;
    if (on && !d.seen.path) setTimeout(() => { const b = RULES.dialog && RULES.dialog.querySelector(".rule-pick"); if (b) b.click(); });
  },
  el("div", { class: "rule-row" }, el("span", { class: "soft" }, T.rules.seenDest),
    dest ? el("span", { class: "mono rule-dest", title: dest }, dest) : el("span", { class: "soft" }, saved && !saved.path ? T.rules.seenMissing : T.rules.seenNoDest),
    (pick.classList.add("rule-pick"), pick)),
  dest ? "" : el("p", { class: "small soft" }, T.rules.seenHint),
  el("label", { class: "rule-row" }, season, el("span", {}, T.rules.season)),
  ruleSample("seen"));
}

// rulePickDest : la fenêtre de choix de dossier du système, ouverte sur la destination actuelle ou sur ce dossier.
async function rulePickDest(ev) {
  const b = ev.currentTarget, d = RULES.draft;
  b.disabled = true;
  try {
    const root = (S.folders.find(f => f.id === RULES.folder) || {}).path || "";
    const q = `?title=${encodeURIComponent(T.rules.seenPick)}&dir=${encodeURIComponent((d.seen && d.seen.path) || root)}`;
    const { path } = await (await fetch("/window/pick-folder" + q, { method: "POST" })).json();
    if (path && d.seen && RULES.draft === d) {
      d.seen.path = path;
      ruleChanged();
      return;
    }
  } catch { /* fenêtre de choix refermée */ }
  b.disabled = false;
}

// Un exemple par format dans la liste (comme internal/rules/names.go) ; l'aperçu dessous montre les vrais fichiers.
const RULE_SAMPLES = { spaces: "Babylon (2022).mkv", dots: "Babylon.2022.mkv", snake: "babylon_2022.mkv", kebab: "babylon-2022.mkv" };
const RULE_FORMATS = { spaces: "formatSpaces", dots: "formatDots", snake: "formatSnake", kebab: "formatKebab" };

function ruleRename() {
  const d = RULES.draft, fmt = (d.rename || {}).format || "spaces";
  const options = RULES.view.formats.map(f => [f, `${T.rules[RULE_FORMATS[f]]} — ${RULE_SAMPLES[f]}`]);
  return ruleCard(T.rules.renameTitle, T.rules.renameText, !!d.rename, on => { d.rename = on ? { format: (ruleOf(RULES.folder).rename || {}).format || "spaces" } : undefined; },
    el("div", { class: "rule-row" }, el("span", { class: "soft" }, T.rules.format), picker(T.rules.format, options, fmt, f => { d.rename.format = f; ruleChanged(); })),
    ruleSample("rename"));
}

function ruleSeries() {
  const d = RULES.draft;
  return ruleCard(T.rules.seriesTitle, T.rules.seriesText, !!d.series, on => { d.series = on || undefined; }, ruleSample("series"));
}

function ruleDoubles() {
  const d = RULES.draft;
  return ruleCard(T.rules.doublesTitle, T.rules.doublesText, !!d.doubles, on => { d.doubles = on || undefined; });
}

// ruleAsk : ce que des règles feraient tout de suite dans ce dossier, calculé par le programme sur les vrais fichiers,
// sans rien toucher.
// only : seulement les vidéos que cette règle déplace (avec les autres règles cochées).
async function ruleAsk(rules, only = "") {
  try {
    const r = await fetch("/api/rules/preview", { method: "POST", body: JSON.stringify({ folder: RULES.folder, rules, only }) });
    if (r.ok) return await r.json();
    const e = await r.json().catch(() => ({}));
    return { error: (e.error && e.error.code) || "?" };
  } catch {
    return { error: "?" };
  }
}

const ruleExample = x => el("div", { class: "rule-example" }, el("span", { class: "mono from" }, x.from), icon(ICONS.next), el("span", { class: "mono to" }, x.to));

// ruleSample : l'aperçu d'une règle cochée, sur 5 vrais fichiers de ce dossier au plus, pour que rien ne surprenne : ce
// qu'elle ferait avec les autres règles cochées (un épisode renommé et rangé dans sa saison).
function ruleSample(kind) {
  const box = el("div", { class: "rule-sample" }, el("p", { class: "small soft" }, "…"));
  const rules = ruleClean(RULES.draft), key = JSON.stringify([RULES.folder, rules, kind]);
  // Une destination des vus refusée (hors des dossiers partagés) est dite sous sa règle seulement : les autres montrent
  // leur aperçu sans elle.
  const others = { ...rules };
  delete others.seen;
  RULES.samples[key] = RULES.samples[key] || ruleAsk(rules, kind).then(p => p.error && kind !== "seen" && rules.seen ? ruleAsk(others, kind) : p);
  RULES.samples[key].then(p => {
    if (p.error) return box.replaceChildren(el("p", { class: "small rule-skip" }, T.errors[p.error] || T.error));
    const ex = p.examples.slice(0, 5);
    box.replaceChildren(el("p", { class: "small soft" }, T.rules.examples),
      ...(ex.length ? ex.map(ruleExample) : [el("p", { class: "small soft" }, kind === "seen" ? T.rules.seenNone : T.rules.previewNone)]),
      p.count ? el("p", { class: "small" }, T.rules.count(p.count)) : "",
      p.unsure ? el("p", { class: "small soft" }, T.rules.unsure(p.unsure)) : "");
  });
  return box;
}

// rulePreview : « Activer » ou « Enregistrer ». Avec plusieurs règles qui déplacent, ce qu'elles feraient ensemble (un
// épisode renommé et rangé dans sa saison), sur les vrais fichiers.
function rulePreview(f) {
  const d = RULES.draft, movers = [d.seen, d.rename, d.series].filter(Boolean).length;
  const save = el("button", { class: "main", type: "button", disabled: !!(d.seen && !d.seen.path), onclick: async () => {
    save.disabled = true;
    const body = { folder: f.id, rules: ruleClean(RULES.draft) };
    if (await send("POST", "/api/rules", body)) {
      const v = await rulesLoad();
      if (v) RULES.view = v;
      RULES.draft = null;
      RULES.preview = null;
      drawRules();
    } else save.disabled = false;
  } }, Object.values(f.rules).some(Boolean) ? T.rules.save : T.rules.activate);
  const cancel = button(T.cancel, () => { RULES.draft = null; RULES.preview = null; drawRules(); }, "quiet");
  const bar = el("div", { class: "head" }, d.seen && !d.seen.path ? el("span", { class: "small soft" }, T.rules.seenNoDest) : "", el("span", { class: "grow" }), cancel, save);
  if (movers < 2 || d.seen && !d.seen.path) return el("section", { class: "rule-preview" }, bar);
  const list = el("div", { class: "rule-examples" });
  if (RULES.preview) ruleFillPreview(list, RULES.preview);
  else {
    list.append(el("p", { class: "soft small" }, "…"));
    const mine = ++RULES.turn;
    ruleAsk(ruleClean(d)).then(p => {
      if (mine !== RULES.turn || p.error) return;
      RULES.preview = p;
      ruleFillPreview(list, p);
    });
  }
  return el("section", { class: "rule-preview" }, el("h3", {}, T.rules.preview), list, bar);
}

function ruleFillPreview(list, p) {
  list.replaceChildren(
    ...(p.examples.length ? p.examples.map(ruleExample) : [el("p", { class: "soft small" }, T.rules.previewNone)]),
    p.count ? el("p", { class: "small" }, T.rules.count(p.count)) : "",
    p.unsure ? el("p", { class: "small soft" }, T.rules.unsure(p.unsure)) : "");
}

// ruleClean : seulement les règles cochées, comme le programme les attend. La destination des vus : le dossier choisi.
function ruleClean(d) {
  const out = {};
  if (d.seen) out.seen = { path: d.seen.path || "", season: !!d.seen.season };
  if (d.rename) out.rename = { format: d.rename.format };
  if (d.series) out.series = true;
  if (d.doubles) out.doubles = true;
  return out;
}

const RULE_TITLES = { seen: "seenTitle", rename: "renameTitle", series: "seriesTitle" };
const RULE_SKIPS = { taken: "skipTaken", gone: "skipGone", denied: "skipDenied", copy: "skipCopy" };

// ruleJournal : les derniers rangements, chacun avec « Annuler » qui remet tout en place.
function ruleJournal(actions) {
  const box = el("section", { class: "rule-journal" }, el("h3", {}, T.rules.actions));
  if (!actions.length) box.append(el("p", { class: "soft small" }, T.rules.noActions));
  const when = new Intl.DateTimeFormat(S.lang, { day: "numeric", month: "short", hour: "2-digit", minute: "2-digit" });
  const name = id => (RULES.view.folders.find(f => f.id === id) || {}).name || "";
  for (const a of actions.slice(0, 30)) {
    const m = a.moves || [];
    let title;
    if (a.rule === "undo") title = T.rules.back;
    else if (m.length === 1) {
      const to = m[0].files[0].to, dir = to.includes("/") ? to.slice(0, to.lastIndexOf("/")) : name(m[0].toFolder);
      title = a.rule === "seen" || a.rule === "series" ? T.rules.movedTo(m[0].title, dir) : T.rules.movedTo(m[0].files[0].from.split("/").pop(), to.split("/").pop());
    } else {
      const kinds = [...new Set(m.flatMap(x => x.kinds || []))].map(k => T.rules[RULE_TITLES[k]]).filter(Boolean);
      title = `${kinds.join(", ") || T.rules.button} · ${T.rules.moved(m.length)}`;
    }
    const undo = a.undone ? el("span", { class: "small soft" }, T.rules.undone)
      : a.rule !== "undo" && m.length ? button(T.cancel, async e => { e.currentTarget.disabled = true; if (await send("POST", "/api/rules/undo/" + encodeURIComponent(a.id))) rulesRefresh(); else e.currentTarget.disabled = false; }, "quiet") : "";
    const line = el("div", { class: "rule-action" + (a.undone ? " undone" : "") },
      el("div", { class: "titled" }, el("span", { class: "rule-what" }, title), undo),
      el("span", { class: "small soft" }, when.format(a.at)));
    if (m.length > 1) line.append(el("div", { class: "small soft mono" }, ...m.slice(0, 4).map(x => el("div", {}, `${x.files[0].from} → ${x.files[0].to}`)), m.length > 4 ? el("div", {}, "…") : ""));
    if (m.some(x => x.numbered)) line.append(el("div", { class: "small soft" }, T.rules.numbered));
    for (const s of (a.skipped || []).slice(0, 5)) line.append(el("div", { class: "small rule-skip" }, (T.rules[RULE_SKIPS[s.reason]] || T.rules.skipError)(s.name)));
    box.append(line);
  }
  return box;
}

function ruleBytes(n) {
  const u = ["B", "KB", "MB", "GB", "TB"];
  let i = 0;
  while (n >= 1000 && i < u.length - 1) { n /= 1000; i++; }
  return new Intl.NumberFormat(S.lang, { maximumFractionDigits: n < 10 && i > 2 ? 1 : 0 }).format(n) + " " + u[i];
}

// ruleDoublesBox : le même film en plusieurs fichiers. Seulement montré : « Montrer » ouvre le dossier, rien n'est supprimé.
function ruleDoublesBox(list) {
  const box = el("section", { class: "rule-doubles" }, el("h3", {}, T.rules.doubles));
  if (!list.length) box.append(el("p", { class: "soft small" }, T.rules.noDoubles));
  for (const g of list) box.append(el("div", { class: "rule-double" },
    el("div", { class: "rule-what" }, [g.title, g.year, g.episode].filter(Boolean).join(" · ")),
    ...g.files.map(x => el("div", { class: "titled small" }, el("span", { class: "mono soft" }, `${x.folder}/${x.path}`),
      el("span", {}, [x.quality, ruleBytes(x.size)].filter(Boolean).join(" · ")),
      button(T.openFolder, () => send("POST", "/api/reveal", { id: x.id }), "quiet")))));
  return box;
}
