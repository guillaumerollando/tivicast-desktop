"use strict";
// Règles de rangement de l'onglet Dossiers (seulement les disques de ce PC). Le programme qui partage les applique en
// fond (internal/rules) ; ce panneau les montre, les règle, montre un aperçu sur les vrais fichiers avant d'activer, et
// le journal des derniers rangements avec « Annuler ».

const R = { dialog: null, folder: "", draft: null, saved: "", view: null, preview: null, turn: 0, version: -1 };

// rulesButton : le bouton de l'onglet Dossiers, collé au titre à côté de « Ajouter un dossier ». folder : celui qui est ouvert.
function rulesButton(folder) {
  return S.folders.length ? button(T.rules.button, () => openRules(folder), "quiet") : "";
}

async function rulesLoad() {
  try {
    const r = await fetch("/api/rules");
    if (r.ok) return await r.json();
  } catch { /* le programme redémarre : la prochaine version de l'état relira */ }
  return null;
}

async function openRules(folder) {
  const v = await rulesLoad();
  if (!v) return toast(T.error);
  R.view = v;
  const local = v.folders.filter(f => f.local);
  R.folder = (v.folders.find(f => f.id === folder) || local[0] || v.folders[0] || {}).id || "";
  R.draft = null;
  R.dialog = el("dialog", { class: "rules", onclose: closeRules });
  document.body.append(R.dialog);
  // Le panneau suit l'état du programme (nouveaux rangements, lecture terminée) sans l'interroger en boucle.
  R.onState = onState;
  onState = s => { R.onState(s); if (R.dialog && s.version !== R.version) { R.version = s.version; rulesRefresh(); } };
  drawRules();
  R.dialog.showModal();
}

function closeRules() {
  if (R.onState) onState = R.onState;
  R.onState = null;
  R.dialog.remove();
  R.dialog = null;
}

async function rulesRefresh() {
  clearTimeout(R.timer);
  R.timer = setTimeout(async () => {
    const v = await rulesLoad();
    if (!v || !R.dialog) return;
    R.view = v;
    drawRules(true);
  }, 300);
}

const rulesOf = id => (R.view.folders.find(f => f.id === id) || {}).rules || {};
const same = (a, b) => JSON.stringify(a || {}) === JSON.stringify(b || {});

// drawRules dessine le panneau ; keep : garder ce que l'utilisateur est en train de régler.
function drawRules(keep) {
  const v = R.view, d = R.dialog, f = v.folders.find(x => x.id === R.folder);
  if (!keep || !R.draft) R.draft = JSON.parse(JSON.stringify(f ? f.rules : {}));
  const scroll = d.scrollTop;
  const local = v.folders.filter(x => x.local);
  const head = el("div", { class: "head" }, el("h2", { class: "section" }, T.rules.button), el("span", { class: "grow" }),
    el("button", { class: "quiet close", type: "button", title: T.rules.close, onclick: () => d.close() }, icon(CLOSE)));
  const parts = [head, el("p", { class: "soft" }, T.rules.intro)];
  if (!f) {
    parts.push(el("p", {}, T.rules.noFolder));
    return d.replaceChildren(...parts);
  }
  if (v.folders.length > 1) parts.push(el("div", { class: "rule-folder" }, el("span", { class: "soft" }, T.rules.folder),
    picker(T.rules.folder, v.folders.map(x => [x.id, x.name]), R.folder, id => { R.folder = id; R.draft = null; R.preview = null; drawRules(); })));
  if (!f.local) {
    parts.push(el("p", { class: "rule-note" }, T.rules.notLocal));
  } else {
    parts.push(seenRule(local), renameRule(), seriesRule(), doublesRule());
    if (!same(R.draft, f.rules)) parts.push(previewBox(f));
  }
  if (v.waiting) parts.push(el("p", { class: "rule-note" }, T.rules.waiting(v.waiting)));
  if (Object.values(v.folders).some(x => x.rules.doubles)) parts.push(doublesBox(v.doubles));
  parts.push(journal(v.actions));
  d.replaceChildren(...parts);
  d.scrollTop = scroll;
}

// rule : une règle, son interrupteur collé à son titre, puis ce qu'elle fait et ses réglages quand elle est choisie.
function rule(title, text, on, toggle, ...options) {
  const sw = el("input", { type: "checkbox", checked: on, onchange: () => { toggle(sw.checked); changed(); } });
  sw.setAttribute("aria-label", title);
  const active = on && isSaved(title);
  return el("section", { class: "rule" + (on ? " on" : "") },
    el("label", { class: "rule-title" }, el("h3", {}, title), sw, active ? el("span", { class: "rule-on small" }, T.rules.active) : ""),
    el("p", { class: "soft small" }, text), ...(on ? options : []));
}

// isSaved : la règle de ce titre est déjà active telle quelle (pour dire « Activée » même si une autre est en cours de réglage).
function isSaved(title) {
  const s = rulesOf(R.folder), d = R.draft;
  return title === T.rules.seenTitle ? s.seen && same(s.seen, d.seen) : title === T.rules.renameTitle ? s.rename && same(s.rename, d.rename)
    : title === T.rules.seriesTitle ? s.series && d.series : title === T.rules.doublesTitle ? s.doubles && d.doubles : false;
}

function changed() {
  R.preview = null;
  drawRules(true);
}

function seenRule(local) {
  const d = R.draft, s = d.seen || {};
  const dir = el("input", { type: "text", id: "rule-dir", value: s.dir || "", spellcheck: false, oninput: () => {
    d.seen.dir = dir.value;
    clearTimeout(R.typing);
    R.typing = setTimeout(() => { R.preview = null; drawRules(true); const n = $("rule-dir"); if (n) { n.focus(); n.setSelectionRange(n.value.length, n.value.length); } }, 600);
  } });
  dir.setAttribute("aria-label", T.rules.seenDir);
  const season = el("input", { type: "checkbox", checked: !!s.season, onchange: () => { d.seen.season = season.checked; changed(); } });
  return rule(T.rules.seenTitle, T.rules.seenText, !!d.seen, on => { d.seen = on ? { dir: T.rules.seenFolder, ...(rulesOf(R.folder).seen || {}) } : undefined; },
    el("div", { class: "rule-row" },
      ...(local.length > 1 ? [el("span", { class: "soft" }, T.rules.seenIn), picker(T.rules.seenIn, local.map(x => [x.id, x.name]), s.folder || R.folder, id => { d.seen.folder = id === R.folder ? "" : id; changed(); })] : []),
      el("span", { class: "soft" }, T.rules.seenDir), dir),
    el("label", { class: "rule-row" }, season, el("span", {}, T.rules.season)));
}

// Exemples des formats, comme internal/rules/names.go.
const FORMAT_SAMPLES = { spaces: ["Babylon (2022).mkv", "Dark - S01E02 - Mensonges.mkv"], dots: ["Babylon.2022.mkv", "Dark.S01E02.Mensonges.mkv"],
  snake: ["babylon_2022.mkv", "dark_s01e02_mensonges.mkv"], kebab: ["babylon-2022.mkv", "dark-s01e02-mensonges.mkv"] };
const FORMAT_NAMES = { spaces: "formatSpaces", dots: "formatDots", snake: "formatSnake", kebab: "formatKebab" };

function renameRule() {
  const d = R.draft, fmt = (d.rename || {}).format || "spaces";
  const options = R.view.formats.map(f => [f, `${T.rules[FORMAT_NAMES[f]]} — ${FORMAT_SAMPLES[f][0]}`]);
  return rule(T.rules.renameTitle, T.rules.renameText, !!d.rename, on => { d.rename = on ? { format: (rulesOf(R.folder).rename || {}).format || "spaces" } : undefined; },
    el("div", { class: "rule-row" }, el("span", { class: "soft" }, T.rules.format), picker(T.rules.format, options, fmt, f => { d.rename.format = f; changed(); }),
      el("span", { class: "soft small mono" }, FORMAT_SAMPLES[fmt][1])));
}

function seriesRule() {
  const d = R.draft;
  return rule(T.rules.seriesTitle, T.rules.seriesText, !!d.series, on => { d.series = on || undefined; },
    el("p", { class: "small mono soft" }, `Dark/${T.rules.seasonFolder(1)}/…`));
}

function doublesRule() {
  const d = R.draft;
  return rule(T.rules.doublesTitle, T.rules.doublesText, !!d.doubles, on => { d.doubles = on || undefined; });
}

// previewBox : ce que les règles choisies feraient tout de suite, sur de vrais fichiers, avant de les activer.
function previewBox(f) {
  const box = el("section", { class: "rule-preview" }, el("h3", {}, T.rules.preview));
  const nothing = !R.draft.seen && !R.draft.rename && !R.draft.series;
  const save = el("button", { class: "main", type: "button", onclick: async () => {
    save.disabled = true;
    const body = { folder: f.id, rules: clean(R.draft) };
    if (await send("POST", "/api/rules", body)) {
      const v = await rulesLoad();
      if (v) R.view = v;
      R.draft = null;
      R.preview = null;
      drawRules();
    } else save.disabled = false;
  } }, Object.values(f.rules).some(Boolean) ? T.rules.save : T.rules.activate);
  const cancel = button(T.cancel, () => { R.draft = null; R.preview = null; drawRules(); }, "quiet");
  if (nothing) return el("section", { class: "rule-preview" }, el("div", { class: "head" }, el("span", { class: "grow" }), cancel, save));
  const list = el("div", { class: "rule-examples" });
  if (R.preview) fillPreview(list, R.preview);
  else {
    list.append(el("p", { class: "soft small" }, "…"));
    const mine = ++R.turn;
    fetch("/api/rules/preview", { method: "POST", body: JSON.stringify({ folder: f.id, rules: clean(R.draft) }) }).then(r => r.ok ? r.json() : null).then(p => {
      if (mine !== R.turn || !p) return;
      R.preview = p;
      fillPreview(list, p);
    }).catch(() => {});
  }
  box.append(list, el("div", { class: "head" }, el("span", { class: "grow" }), cancel, save));
  return box;
}

function fillPreview(list, p) {
  list.replaceChildren(
    ...(p.examples.length ? p.examples.map(x => el("div", { class: "rule-example" }, el("span", { class: "mono from" }, x.from), icon(ICONS.next), el("span", { class: "mono to" }, x.to)))
      : [el("p", { class: "soft small" }, T.rules.previewNone)]),
    p.count ? el("p", { class: "small" }, T.rules.count(p.count)) : "",
    p.unsure ? el("p", { class: "small soft" }, T.rules.unsure(p.unsure)) : "");
}

// clean : seulement les règles choisies, comme le programme les attend.
function clean(d) {
  const out = {};
  if (d.seen) out.seen = { dir: d.seen.dir || "", folder: d.seen.folder || "", season: !!d.seen.season };
  if (d.rename) out.rename = { format: d.rename.format };
  if (d.series) out.series = true;
  if (d.doubles) out.doubles = true;
  return out;
}

const RULE_TITLES = { seen: "seenTitle", rename: "renameTitle", series: "seriesTitle" };
const SKIPS = { taken: "skipTaken", gone: "skipGone", denied: "skipDenied", copy: "skipCopy" };

// journal : les derniers rangements, chacun avec « Annuler » qui remet tout en place.
function journal(actions) {
  const box = el("section", { class: "rule-journal" }, el("h3", {}, T.rules.actions));
  if (!actions.length) box.append(el("p", { class: "soft small" }, T.rules.noActions));
  const when = new Intl.DateTimeFormat(S.lang, { day: "numeric", month: "short", hour: "2-digit", minute: "2-digit" });
  const name = id => (R.view.folders.find(f => f.id === id) || {}).name || "";
  for (const a of actions.slice(0, 30)) {
    const m = a.moves || [];
    let title;
    if (a.rule === "undo") title = T.rules.back;
    else if (m.length === 1) {
      const to = m[0].files[0].to, dir = to.includes("/") ? to.slice(0, to.lastIndexOf("/")) : name(m[0].toFolder);
      title = a.rule === "seen" || a.rule === "series" ? T.rules.movedTo(m[0].title, dir) : T.rules.movedTo(m[0].files[0].from.split("/").pop(), to.split("/").pop());
    } else title = `${T.rules[RULE_TITLES[a.rule]] || T.rules.button} · ${T.rules.moved(m.length)}`;
    const undo = a.undone ? el("span", { class: "small soft" }, T.rules.undone)
      : a.rule !== "undo" && m.length ? button(T.cancel, async e => { e.currentTarget.disabled = true; if (await send("POST", "/api/rules/undo/" + encodeURIComponent(a.id))) rulesRefresh(); else e.currentTarget.disabled = false; }, "quiet") : "";
    const line = el("div", { class: "rule-action" + (a.undone ? " undone" : "") },
      el("div", { class: "titled" }, el("span", { class: "rule-what" }, title), undo),
      el("span", { class: "small soft" }, when.format(a.at)));
    if (m.length > 1) line.append(el("div", { class: "small soft mono" }, ...m.slice(0, 4).map(x => el("div", {}, `${x.files[0].from} → ${x.files[0].to}`)), m.length > 4 ? el("div", {}, "…") : ""));
    if (m.some(x => x.numbered)) line.append(el("div", { class: "small soft" }, T.rules.numbered));
    for (const s of (a.skipped || []).slice(0, 5)) line.append(el("div", { class: "small rule-skip" }, (T.rules[SKIPS[s.reason]] || T.rules.skipError)(s.name)));
    box.append(line);
  }
  return box;
}

function bytes(n) {
  const u = ["B", "KB", "MB", "GB", "TB"];
  let i = 0;
  while (n >= 1000 && i < u.length - 1) { n /= 1000; i++; }
  return new Intl.NumberFormat(S.lang, { maximumFractionDigits: n < 10 && i > 2 ? 1 : 0 }).format(n) + " " + u[i];
}

// doublesBox : le même film en plusieurs fichiers. Seulement montré : « Montrer » ouvre le dossier, rien n'est supprimé.
function doublesBox(list) {
  const box = el("section", { class: "rule-doubles" }, el("h3", {}, T.rules.doubles));
  if (!list.length) box.append(el("p", { class: "soft small" }, T.rules.noDoubles));
  for (const g of list) box.append(el("div", { class: "rule-double" },
    el("div", { class: "rule-what" }, [g.title, g.year, g.episode].filter(Boolean).join(" · ")),
    ...g.files.map(x => el("div", { class: "titled small" }, el("span", { class: "mono soft" }, `${x.folder}/${x.path}`),
      el("span", {}, [x.quality, bytes(x.size)].filter(Boolean).join(" · ")),
      button(T.openFolder, () => send("POST", "/api/reveal", { id: x.id }), "quiet")))));
  return box;
}
