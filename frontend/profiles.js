"use strict";
// Les profils de la famille, comme sur le téléphone : chacun son « Reprendre » et ses « vu » ; un profil enfant ne montre
// que les films et séries de son âge (âge conseillé de TMDB ; inconnu : caché sauf s'il le permet), sans chaînes ni
// abonnements ni films libres. Discret : sans profil ajouté, rien ne change (ni pastille dans le menu de gauche).
// Le profil choisi est propre à ce PC ; la liste est en commun avec les téléphones reliés.

const PF = { current: null, kids: "", ages: new Map(), agesKey: "", busy: false, menu: null };
const PROFILE_AGES = [6, 10, 12, 16];
const EDIT = "M3 17.250V21h3.750L17.810 9.940l-3.750-3.750zM20.710 7.040a1 1 0 0 0 0-1.410l-2.340-2.340a1 1 0 0 0-1.410 0l-1.830 1.830 3.750 3.750z";
const PLUS = "M19 13h-6v6h-2v-6H5v-2h6V5h2v6h6z";

const profileList = () => S && S.profiles ? S.profiles.list : [];
const profileNow = () => profileList().find(p => p.id === S.profiles.current) || null;
// kidProfile : le profil enfant choisi sur ce PC, sinon rien.
const kidProfile = () => { const p = profileNow(); return p && p.age >= 0 ? p : null; };
const kidNow = () => kidProfile() !== null;
const profileName = p => p ? p.name : T.profiles.main;
const profileColor = p => p ? "#" + (p.color & 0xFFFFFF).toString(16).padStart(6, "0") : "";

// allowed : ce qu'un profil peut voir d'un titre de la collection (library.js). Enfant : seulement ce qui vient des
// dossiers et disques de la maison, de son âge ; l'inconnu (vidéos perso, fichiers non reconnus) s'il l'a permis.
function allowed(t) {
  const p = kidProfile();
  if (!p) return true;
  if (t.source !== "mine") return false;
  const age = t.meta ? PF.ages.get((t.meta.series ? "s" : "m") + t.meta.id) : undefined;
  return age === undefined || age < 0 ? p.unknown : age <= p.age;
}

// profileDot : la pastille d'un profil, son initiale sur sa couleur (le profil de départ : celle de Tivicast).
function profileDot(p, cls = "") {
  const d = el("span", { class: "profile-dot " + cls + (p ? "" : " main") }, (profileName(p).trim()[0] || "?").toUpperCase());
  if (p) d.style.background = profileColor(p);
  return d;
}

// drawProfiles : appelé à chaque état reçu. Pastille du menu de gauche, liste refaite au changement de profil ou d'âge.
function drawProfiles() {
  if (!T || !T.profiles || !S.profiles) return;
  railProfile();
  const now = S.profiles.current, kids = JSON.stringify(profileList().map(p => [p.id, p.age, p.unknown]));
  const moved = PF.current !== null && PF.current !== now;
  if (moved || kids !== PF.kids) {
    L.dirty = true;
    if (LISTS.includes(view) && L.root) {
      arrange(!moved);
      if (moved) $("main").scrollTop = 0; // autre profil : un autre accueil, vu depuis le haut (comme le téléphone)
    }
  }
  if (moved && view === "channels") render(true);
  PF.current = now;
  PF.kids = kids;
  if (profileList().some(p => p.age >= 0)) {
    const key = S.profiles.ages + "|" + S.titles;
    if (key !== PF.agesKey && !PF.busy) loadAges(key);
  }
}

async function loadAges(key) {
  PF.busy = true;
  try {
    const r = await fetch("/api/profiles/ages");
    if (!r.ok) throw new Error(r.status);
    PF.ages = new Map(Object.entries((await r.json()).ages || {}));
    PF.agesKey = key;
    if (kidNow()) {
      L.dirty = true;
      if (LISTS.includes(view) && L.root) arrange(true);
    }
  } catch { /* réessayé au prochain état */ } finally {
    PF.busy = false;
  }
}

// ---------------------------------------------------------------- menu de gauche

// railProfile : la pastille du profil choisi, juste au-dessus des réglages, seulement s'il y a des profils.
function railProfile() {
  const rail = $("rail");
  let b = $("profile-rail");
  if (!b) {
    b = el("button", { id: "profile-rail", type: "button", class: "rail-item profile-rail", onclick: profileMenu });
    b.setAttribute("aria-haspopup", "menu");
  }
  const gear = [...rail.children].find(x => x.view === "settings");
  if (gear && b.nextElementSibling !== gear) rail.insertBefore(b, gear);
  const p = profileNow(), key = JSON.stringify([S.lang, p, profileList().length]);
  b.hidden = profileList().length === 0;
  if (b.key === key) return;
  b.key = key;
  const label = `${T.profiles.switch} · ${profileName(p)}`;
  b.replaceChildren(profileDot(p), el("span", { class: "rail-label" }, label));
  b.setAttribute("aria-label", label);
}

// profileMenu : changer de profil d'un clic ; « Ajouter un profil » en bas, comme la feuille du téléphone.
function profileMenu(ev) {
  if (PF.menu) { PF.menu(); return; }
  const anchor = ev.currentTarget, now = S.profiles.current;
  const entry = p => {
    const id = p ? p.id : "";
    const o = el("button", { type: "button", class: "profile-entry", onclick: () => { close(); switchProfile(id); } },
      profileDot(p, "small"),
      el("span", { class: "profile-text" }, el("span", { class: "name", dir: "auto" }, profileName(p)),
        p && p.age >= 0 ? el("span", { class: "small soft" }, T.profiles.kidUntil(p.age)) : null),
      id === now ? icon(TICK, "icon tick") : null);
    o.setAttribute("role", "menuitemradio");
    o.setAttribute("aria-checked", id === now);
    return o;
  };
  const add = el("button", { type: "button", class: "profile-entry add", onclick: () => { close(); profileDialog(null); } },
    el("span", { class: "profile-dot small add" }, icon(PLUS)), el("span", { class: "profile-text" }, el("span", { class: "name" }, T.profiles.add)));
  const box = el("div", { class: "profile-menu" }, el("p", { class: "small soft" }, T.profiles.title), entry(null), ...profileList().map(entry), add);
  box.setAttribute("role", "menu");
  document.body.append(box);
  const r = anchor.getBoundingClientRect();
  box.style.insetInlineStart = r.right + 10 + "px";
  box.style.top = Math.max(8, Math.min(r.bottom - box.offsetHeight, innerHeight - box.offsetHeight - 8)) + "px";
  const items = [...box.querySelectorAll("button")];
  (items.find(i => i.getAttribute("aria-checked") === "true") || items[0]).focus({ preventScroll: true });
  const outside = e => { if (!box.contains(e.target) && !anchor.contains(e.target)) close(); };
  const keys = e => {
    const i = items.indexOf(document.activeElement);
    if (e.key === "Escape") { e.preventDefault(); close(); anchor.focus(); }
    else if (e.key === "ArrowDown") { e.preventDefault(); items[Math.min(items.length - 1, i + 1)].focus(); }
    else if (e.key === "ArrowUp") { e.preventDefault(); items[Math.max(0, i - 1)].focus(); }
  };
  function close() {
    box.remove();
    removeEventListener("pointerdown", outside, true);
    removeEventListener("resize", close);
    box.removeEventListener("keydown", keys);
    PF.menu = null;
  }
  addEventListener("pointerdown", outside, true);
  addEventListener("resize", close);
  box.addEventListener("keydown", keys);
  PF.menu = close;
}

async function switchProfile(id) {
  if (id === S.profiles.current) return;
  await send("POST", "/api/profile", { id });
}

// ---------------------------------------------------------------- réglages

// profilesCard : les profils dans les réglages, en tête comme sur le téléphone. Un clic choisit, le crayon modifie.
function profilesCard() {
  const list = profileList(), now = S.profiles.current;
  const row = p => {
    const id = p ? p.id : "";
    const pick = el("button", { type: "button", class: "profile-pick", onclick: () => switchProfile(id) },
      profileDot(p),
      el("div", {}, el("p", { class: "name", dir: "auto" }, profileName(p)), p && p.age >= 0 ? el("p", { class: "small soft" }, T.profiles.kidUntil(p.age)) : null),
      id === now ? icon(TICK, "icon tick") : null);
    pick.setAttribute("aria-pressed", id === now);
    const edit = p ? el("button", { type: "button", class: "quiet icon-button", title: T.profiles.edit, onclick: () => profileDialog(p) }, icon(EDIT)) : null;
    if (edit) edit.setAttribute("aria-label", T.profiles.edit);
    return el("div", { class: "row profile-row" }, pick, edit);
  };
  return el("section", { class: "card profiles" },
    titled(T.profiles.title, button(T.profiles.add, () => profileDialog(null), list.length ? "quiet" : "main")),
    el("p", { class: "small soft" }, T.profiles.explain), // comme la feuille du téléphone (sans redire « Reprendre » deux fois)
    list.length ? el("div", {}, row(null), ...list.map(row)) : null);
}

// profileDialog : ajouter ou modifier un profil (prénom, profil enfant et son âge, l'inconnu), ou le supprimer.
function profileDialog(p) {
  const t = T.profiles;
  let age = p && p.age >= 0 ? p.age : 10;
  const name = el("input", { type: "text", value: p ? p.name : "", maxLength: 30, placeholder: t.name });
  name.setAttribute("aria-label", t.name);
  const kid = el("input", { type: "checkbox", checked: !!p && p.age >= 0 });
  const unknown = el("input", { type: "checkbox", checked: !!p && p.unknown });
  const chips = el("div", { class: "chips" }, ...PROFILE_AGES.map(a => {
    const c = el("button", { type: "button", class: "chip", onclick: () => { age = a; for (const x of chips.children) x.setAttribute("aria-pressed", x.age === a); } }, t.age(a));
    c.age = a;
    c.setAttribute("aria-pressed", a === age);
    return c;
  }));
  const line = (title, text, control) => el("label", { class: "row" }, el("div", {}, el("p", { class: "name" }, title), el("p", { class: "small soft" }, text)), control);
  const kidOnly = el("div", { class: "profile-kid" }, chips, line(t.unknown, t.unknownText, unknown));
  const show = () => { kidOnly.hidden = !kid.checked; };
  kid.addEventListener("change", show);
  show();
  const save = button(t.save, async () => {
    const body = { name: name.value.trim(), age: kid.checked ? age : undefined, unknown: kid.checked && unknown.checked };
    if (await send("POST", "/api/profiles" + (p ? "/" + encodeURIComponent(p.id) : ""), body)) d.close();
  }, "main");
  const ready = () => { save.disabled = !name.value.trim(); };
  name.addEventListener("input", ready);
  name.addEventListener("keydown", e => { if (e.key === "Enter" && !save.disabled) save.click(); });
  ready();
  const remove = p ? button(t.delete, () => { d.close(); ask(`${t.deleteAsk(p.name)} ${t.deleteText}`, t.delete, () => send("DELETE", "/api/profiles/" + encodeURIComponent(p.id))); }, "quiet danger") : null;
  const d = el("dialog", { class: "profile-dialog", onclose: () => d.remove() },
    el("h2", { class: "section" }, p ? t.edit : t.add),
    name,
    line(t.kid, t.kidSub, kid),
    kidOnly,
    el("div", { class: "head" }, remove, el("span", { class: "grow" }), button(T.cancel, () => d.close(), "quiet"), save));
  document.body.append(d);
  d.showModal();
  name.focus();
}

// phoneProfile : dans la liste des téléphones, le profil de chacun (seulement s'il y a des profils) : comme sur le
// téléphone, ou toujours le même (« ce téléphone, c'est le profil de Léa »).
function phoneProfile(d) {
  const list = profileList();
  if (!list.length) return null;
  const ph = S.profiles.phones[d.id] || {}, t = T.profiles;
  const chosen = list.find(p => p.id === ph.chosen) || null;
  const options = [["", t.phoneAuto(profileName(chosen))], ["=", t.main], ...list.map(p => ["=" + p.id, p.name])];
  const value = ph.pinned ? "=" + (ph.profile || "") : "";
  const pick = picker(t.phone, options, value, v => send("POST", "/api/devices/" + encodeURIComponent(d.id) + "/profile",
    v ? { pinned: true, profile: v.slice(1) } : { pinned: false }), "end");
  pick.title = t.phoneText;
  return el("div", { class: "phone-profile" }, el("span", { class: "small soft" }, t.title), pick);
}
