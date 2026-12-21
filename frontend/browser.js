"use strict";
// Navigateur web : il s'ouvre dans sa propre fenêtre, jamais dans cette page (voir cmd/tivicast-window/browser.go).
// La barre ajoutée aux pages y repère les vidéos et propose « Lire sur la télé » ou « Lire ici ».

// openBrowser ouvre le navigateur sur une adresse (un favori), ou sur la page de recherche sans adresse.
function openBrowser(url = "") {
  return fetch("/window/browser", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ url }) });
}

// browserFavorites rend les sites gardés en favoris depuis la barre du navigateur : [{url, title}], le plus récent d'abord.
async function browserFavorites() {
  const r = await fetch("/api/browser/favorites");
  return r.ok ? r.json() : [];
}

// removeBrowserFavorite retire un site des favoris.
function removeBrowserFavorite(url) {
  return fetch("/api/browser/favorites", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ URL: url, Remove: true }) });
}
