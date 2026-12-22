"use strict";
// Les profils de la famille, comme sur le téléphone : chacun son « Reprendre » et ses « vu » ; un profil enfant ne montre
// que les films et séries de son âge (âge conseillé de TMDB ; inconnu : caché sauf s'il le permet), sans chaînes ni
// abonnements ni films libres. Discret : sans profil ajouté, rien ne change (ni pastille dans le menu de gauche).
// Le profil de départ (« Principal ») se modifie comme les autres : nom, couleur, enfant ; il ne se supprime pas.
// Le profil choisi est propre à ce PC ; la liste est en commun avec les téléphones reliés. Un téléphone, c'est un profil :
// les réglages montrent qui est sur chaque profil (ce PC, chaque téléphone), et le PC peut changer celui d'un téléphone.

const PF = { current: null, kids: "", ages: new Map(), agesKey: "", busy: false, menu: null, offered: new Set() };
const PROFILE_AGES = [6, 10, 12, 16];
const EDIT = "M3 17.250V21h3.750L17.810 9.940l-3.750-3.750zM20.710 7.040a1 1 0 0 0 0-1.410l-2.340-2.340a1 1 0 0 0-1.410 0l-1.830 1.830 3.750 3.750z";
const PLUS = "M19 13h-6v6h-2v-6H5v-2h6V5h2v6h6z";

const profileList = () => S && S.profiles ? S.profiles.list : [];
// profileMain : le profil de départ (identifiant vide ; nom vide : « Principal » ; couleur 0 : celle de Tivicast).
const profileMain = () => Object.assign({ name: "", age: -1, color: 0, unknown: false }, S && S.profiles && S.profiles.main, { id: "" });
const profileById = id => profileList().find(p => p.id === id) || (id ? null : profileMain());
const profileNow = () => profileById(S.profiles.current) || profileMain();
// profilesOn : des profils à montrer (un profil ajouté, ou celui de départ modifié).
const profilesOn = () => { const m = profileMain(); return profileList().length > 0 || !!m.name || m.age >= 0 || !!m.color; };
// kidProfile : le profil enfant choisi sur ce PC, sinon rien.
const kidProfile = () => { const p = profileNow(); return p && p.age >= 0 ? p : null; };
const kidNow = () => kidProfile() !== null;
const profileName = p => (p && p.name) || T.profiles.main;
const profileColor = p => p && p.color ? "#" + (p.color & 0xFFFFFF).toString(16).padStart(6, "0") : "";
// phoneNow : le profil d'un téléphone relié (celui que ce PC lui a demandé, tant qu'il n'y est pas passé).
const phoneNow = d => { const ph = (S.profiles.phones || {})[d.id] || {}; return { id: ph.asked ? ph.want || "" : ph.chosen || "", pending: !!ph.asked }; };

// allowed : ce qu'un profil peut voir d'un titre de la collection (library.js). Enfant : seulement ce qui vient des
// dossiers et disques de la maison, de son âge ; l'inconnu (vidéos perso, fichiers non reconnus) s'il l'a permis.
function allowed(t) {
  const p = kidProfile();
  if (!p) return true;
  if (t.source !== "mine") return false;
  const age = t.meta ? PF.ages.get((t.meta.series ? "s" : "m") + t.meta.id) : undefined;
  return age === undefined || age < 0 ? p.unknown : age <= p.age;
}

// profileDot : la pastille d'un profil, son initiale sur sa couleur (sans couleur choisie : celle de Tivicast).
function profileDot(p, cls = "") {
  const c = profileColor(p);
  const d = el("span", { class: "profile-dot " + cls + (c ? "" : " main") }, (profileName(p).trim()[0] || "?").toUpperCase());
  if (c) d.style.background = c;
  return d;
}

// drawProfiles : appelé à chaque état reçu. Pastille du menu de gauche, liste refaite au changement de profil ou d'âge.
function drawProfiles() {
  if (!T || !T.profiles || !S.profiles) return;
  railProfile();
  const now = S.profiles.current, kids = JSON.stringify([profileMain(), ...profileList()].map(p => [p.id, p.age, p.unknown]));
  const moved = PF.current !== null && PF.current !== now;
  if (moved || kids !== PF.kids) {
    L.dirty = true;
    if (LISTS.includes(view) && L.root) {
      arrange(!moved);
      if (moved) $("main").scrollTop = 0; // autre profil : un autre accueil, vu depuis le haut (comme le téléphone)
    }
  }
  if (moved && view === "channels") render(true);
  offerProfiles();
  PF.current = now;
  PF.kids = kids;
  if (profileMain().age >= 0 || profileList().some(p => p.age >= 0)) {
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
  b.hidden = !profilesOn();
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
    const id = p.id;
    const o = el("button", { type: "button", class: "profile-entry", onclick: () => { close(); switchProfile(id); } },
      profileDot(p, "small"),
      el("span", { class: "profile-text" }, el("span", { class: "name", dir: "auto" }, profileName(p)),
        p.age >= 0 ? el("span", { class: "small soft" }, T.profiles.kidUntil(p.age)) : null),
      id === now ? icon(TICK, "icon tick") : null);
    o.setAttribute("role", "menuitemradio");
    o.setAttribute("aria-checked", id === now);
    return o;
  };
  const add = el("button", { type: "button", class: "profile-entry add", onclick: () => { close(); profileDialog(null); } },
    el("span", { class: "profile-dot small add" }, icon(PLUS)), el("span", { class: "profile-text" }, el("span", { class: "name" }, T.profiles.add)));
  const box = el("div", { class: "profile-menu" }, el("p", { class: "small soft" }, T.profiles.title), entry(profileMain()), ...profileList().map(entry), add);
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

// profileUsers : qui est sur ce profil — ce PC, et chaque téléphone relié (« en attente » : le PC lui a demandé d'y passer,
// il le fera dès qu'il est ouvert).
function profileUsers(id) {
  const t = T.profiles, who = [];
  if (id === S.profiles.current) who.push(el("span", { class: "profile-user here" }, icon(PC_ICON), t.thisPc));
  for (const d of S.devices || []) {
    const n = phoneNow(d);
    if (n.id !== id && !(id === "" && !profileById(n.id))) continue; // profil inconnu ici : montré sur celui de départ
    const u = el("span", { class: "profile-user" + (n.pending ? " pending" : "") }, icon(PHONE_ICON), d.name, n.pending ? el("span", { class: "soft" }, " · " + t.pending) : null);
    who.push(u);
  }
  return who.length ? el("p", { class: "profile-users" }, ...who) : null;
}
const PC_ICON = "M20 18c1.100 0 2-.900 2-2V6c0-1.100-.900-2-2-2H4c-1.100 0-2 .900-2 2v10c0 1.100.900 2 2 2H0v2h24v-2zM4 6h16v10H4z";
const PHONE_ICON = "M17 1.010 7 1c-1.100 0-2 .900-2 2v18c0 1.100.900 2 2 2h10c1.100 0 2-.900 2-2V3c0-1.100-.900-1.990-2-1.990zM17 19H7V5h10z";

// profilesCard : les profils dans les réglages, en tête comme sur le téléphone. Un clic choisit le profil de ce PC, le
// crayon modifie (le profil de départ aussi) ; sous chaque profil, qui l'utilise ; puis le profil de chaque téléphone.
function profilesCard() {
  const list = profileList(), now = S.profiles.current, t = T.profiles;
  const row = p => {
    const id = p.id;
    const pick = el("button", { type: "button", class: "profile-pick", onclick: () => switchProfile(id) },
      profileDot(p),
      el("div", {}, el("p", { class: "name", dir: "auto" }, profileName(p)), p.age >= 0 ? el("p", { class: "small soft" }, t.kidUntil(p.age)) : null,
        profileUsers(id)),
      id === now ? icon(TICK, "icon tick") : null);
    pick.setAttribute("aria-pressed", id === now);
    const edit = el("button", { type: "button", class: "quiet icon-button", title: t.edit, onclick: () => profileDialog(p) }, icon(EDIT));
    edit.setAttribute("aria-label", `${t.edit} · ${profileName(p)}`);
    return el("div", { class: "row profile-row" }, pick, edit);
  };
  const phones = list.length ? (S.devices || []).map(d => el("div", { class: "row profile-phone" },
    el("div", {}, el("p", { class: "name" }, d.name),
      d.online ? el("p", { class: "small live" }, T.online) : el("p", { class: "small soft" }, T.seen(ago(d.lastSeen))),
      phoneNow(d).pending ? el("p", { class: "small soft" }, T.profiles.pending) : null),
    phoneProfile(d))) : [];
  return el("section", { class: "card profiles" },
    titled(t.title, button(t.add, () => profileDialog(null), list.length ? "quiet" : "main")),
    el("p", { class: "small soft" }, t.explain), // comme la feuille du téléphone (sans redire « Reprendre » deux fois)
    // Sans profil ajouté aussi, le profil de départ : on peut le modifier (nom, couleur, enfant).
    el("div", {}, row(profileMain()), ...list.map(row)),
    phones.length ? el("div", { class: "profile-phones" }, el("p", { class: "name" }, T.phones), el("p", { class: "small soft" }, t.phonesText), ...phones) : null);
}

// offerProfiles : un téléphone relié alors qu'un autre l'était déjà (le moteur le note) : proposer de lui créer son
// profil, une fois. Créé, il lui est donné aussitôt ; refusé (ou fenêtre fermée), il garde le sien et ce n'est plus proposé.
function offerProfiles() {
  if (document.querySelector("dialog[open]")) return; // pas par-dessus une autre question ; au prochain état
  const d = (S.devices || []).find(x => ((S.profiles.phones || {})[x.id] || {}).offer && !PF.offered.has(x.id));
  if (!d) return;
  PF.offered.add(d.id);
  profileDialog(null, d);
}

// ownerOf : le prénom du propriétaire dans le nom d'un téléphone (« Pixel de Léa », « Léa's iPhone », « iPhone von Max »),
// sinon le nom du téléphone.
function ownerOf(name) {
  const m = name.match(/(?:\s(?:de|d'|d’|di|da|von|van|of|del)\s*)(\p{Lu}[\p{L}-]+)$/u) || name.match(/^(\p{Lu}[\p{L}-]+)['’]s?\s/u);
  return (m ? m[1] : name).slice(0, 30);
}

// profileDialog : ajouter ou modifier un profil (prénom, couleur, profil enfant et son âge, l'inconnu), ou le supprimer.
// Le profil de départ (p.id vide) : son nom peut rester vide (« Principal »), il ne se supprime pas. phone : la proposition
// faite à la liaison d'un nouveau téléphone (« lui créer son profil ? »), qui le lui donne.
function profileDialog(p, phone = null) {
  const t = T.profiles, main = !!p && p.id === "";
  let answered = !phone;
  let age = p && p.age >= 0 ? p.age : 10;
  let color = p ? p.color || 0 : 0;
  const name = el("input", { type: "text", value: p ? p.name : phone ? ownerOf(phone.name) : "", maxLength: 30, placeholder: main ? t.main : t.name });
  name.setAttribute("aria-label", t.name);
  const kid = el("input", { type: "checkbox", checked: !!p && p.age >= 0 });
  const unknown = el("input", { type: "checkbox", checked: !!p && p.unknown });
  const chips = el("div", { class: "chips" }, ...PROFILE_AGES.map(a => {
    const c = el("button", { type: "button", class: "chip", onclick: () => { age = a; for (const x of chips.children) x.setAttribute("aria-pressed", x.age === a); } }, t.age(a));
    c.age = a;
    c.setAttribute("aria-pressed", a === age);
    return c;
  }));
  // Couleurs : celle de Tivicast (pour le profil de départ : telle qu'à l'origine), puis celles du téléphone.
  const choices = main ? [0, ...(S.profiles.colors || []).slice(1)] : (S.profiles.colors || []);
  if (!p) color = 0; // nouveau profil : la suivante, sauf choix
  const swatches = el("div", { class: "profile-colors" }, ...choices.map(c => {
    const b = el("button", { type: "button", class: "profile-color" + (c ? "" : " main"), onclick: () => { color = c; mark(); } });
    if (c) b.style.background = profileColor({ color: c });
    b.color = c;
    b.setAttribute("aria-label", t.color);
    return b;
  }));
  const mark = () => { for (const x of swatches.children) x.setAttribute("aria-pressed", x.color === color); };
  mark();
  const line = (title, text, control) => el("label", { class: "row" }, el("div", {}, el("p", { class: "name" }, title), text ? el("p", { class: "small soft" }, text) : null), control);
  const kidOnly = el("div", { class: "profile-kid" }, chips, line(t.unknown, t.unknownText, unknown));
  const show = () => { kidOnly.hidden = !kid.checked; };
  kid.addEventListener("change", show);
  show();
  const save = button(t.save, async () => {
    const body = { name: name.value.trim(), age: kid.checked ? age : undefined, unknown: kid.checked && unknown.checked, color };
    if (phone) {
      if (await send("POST", "/api/devices/" + encodeURIComponent(phone.id) + "/offer", { ...body, create: true })) { answered = true; d.close(); }
      return;
    }
    const path = main ? "/api/main-profile" : "/api/profiles" + (p ? "/" + encodeURIComponent(p.id) : "");
    if (await send("POST", path, body)) d.close();
  }, "main");
  if (phone) save.textContent = t.offerCreate;
  // Garder le profil de départ : la proposition ne revient plus (de même si la fenêtre est fermée sans répondre).
  const keep = () => { if (!answered) { answered = true; send("POST", "/api/devices/" + encodeURIComponent(phone.id) + "/offer", { create: false }); } };
  const ready = () => { save.disabled = !main && !name.value.trim(); };
  name.addEventListener("input", ready);
  name.addEventListener("keydown", e => { if (e.key === "Enter" && !save.disabled) save.click(); });
  ready();
  const remove = p && !main ? button(t.delete, () => { d.close(); ask(`${t.deleteAsk(p.name)} ${t.deleteText}`, t.delete, () => send("DELETE", "/api/profiles/" + encodeURIComponent(p.id))); }, "quiet danger") : null;
  const d = el("dialog", { class: "profile-dialog", onclose: () => { if (phone) keep(); d.remove(); } },
    el("h2", { class: "section" }, phone ? t.offerTitle(phone.name) : p ? t.edit : t.add),
    phone ? el("p", { class: "small soft" }, t.offerText) : null,
    name,
    el("div", { class: "row profile-color-row" }, el("p", { class: "name" }, t.color), swatches),
    line(t.kid, t.kidSub, kid),
    kidOnly,
    el("div", { class: "head" }, remove, el("span", { class: "grow" }),
      phone ? button(t.offerKeep(profileName(profileMain())), () => { keep(); d.close(); }, "quiet") : button(T.cancel, () => d.close(), "quiet"), save));
  document.body.append(d);
  d.showModal();
  name.focus();
}

// phoneProfile : le profil d'un téléphone relié (seulement s'il y a des profils), dans la liste des téléphones et dans la
// carte des profils. Un autre choisi ici : le téléphone passe sur ce profil (tout de suite s'il est ouvert, sinon à sa
// prochaine ouverture) ; ce qu'il regarde va dans ce profil, et il en reçoit le « Reprendre » et les « vu ».
function phoneProfile(d) {
  const list = profileList();
  if (!list.length) return null;
  const t = T.profiles, n = phoneNow(d);
  const options = [["", profileName(profileMain())], ...list.map(p => [p.id, p.name])];
  const pick = picker(t.phone, options, profileById(n.id) ? n.id : "", v => send("POST", "/api/devices/" + encodeURIComponent(d.id) + "/profile", { profile: v }), "end");
  pick.title = t.phoneText;
  if (n.pending) pick.title = `${t.pending} · ${t.phoneText}`;
  return el("div", { class: "phone-profile" }, el("span", { class: "small soft" }, t.title), pick);
}
