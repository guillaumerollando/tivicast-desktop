// Package apierr : les erreurs de l'API. Chaque erreur a un code stable (voir openapi.yaml), que l'appli traduit en une
// phrase et une action. Le message n'est là que pour le journal et le débogage.
package apierr

import (
	"encoding/json"
	"errors"
	"net/http"
)

// Error est une erreur à code stable.
type Error struct {
	Status  int    `json:"-"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *Error) Error() string { return e.Code + " : " + e.Message }

func add(status int, code, message string) *Error { return &Error{status, code, message} }

var (
	BadRequest     = add(http.StatusBadRequest, "demande_invalide", "La demande n'est pas valable.")
	AuthRequired   = add(http.StatusUnauthorized, "appareil_inconnu", "Il manque la clé de cet appareil.")
	DeviceRemoved  = add(http.StatusUnauthorized, "appareil_retire", "Cet appareil n'est plus relié à ce PC.")
	PairingClosed  = add(http.StatusForbidden, "appairage_ferme", "Aucun code n'est affiché sur le PC, ou il a déjà servi.")
	PairingExpired = add(http.StatusForbidden, "appairage_expire", "Le code affiché sur le PC a expiré.")
	PairingWrong   = add(http.StatusForbidden, "code_incorrect", "Le code ne correspond pas à celui du PC.")
	TooManyTries   = add(http.StatusTooManyRequests, "trop_d_essais", "Trop d'essais : il faut afficher un nouveau code.")
	NotFound       = add(http.StatusNotFound, "introuvable", "Cette adresse n'existe pas.")
	FileNotFound   = add(http.StatusNotFound, "fichier_introuvable", "Ce fichier n'est plus sur le PC.")
	FolderNotFound = add(http.StatusNotFound, "dossier_introuvable", "Ce dossier n'existe plus sur le PC.")
	DiskMissing    = add(http.StatusServiceUnavailable, "disque_absent", "Le disque de ce dossier n'est pas branché.")
	AccessDenied   = add(http.StatusForbidden, "acces_refuse", "Le PC n'a pas le droit de lire ce fichier ou ce dossier.")
	Paused         = add(http.StatusServiceUnavailable, "partage_en_pause", "Le partage est en pause sur le PC.")
	TVGone         = add(http.StatusBadGateway, "tele_injoignable", "La télé ne répond pas.")
	VersionTooOld  = add(http.StatusUpgradeRequired, "version_trop_ancienne", "L'appli est trop ancienne pour ce PC.")
	FolderShared   = add(http.StatusConflict, "dossier_deja_partage", "Ce dossier est déjà partagé, ou contenu dans un dossier partagé.")
	FolderTooBroad = add(http.StatusBadRequest, "dossier_trop_large", "Choisis un dossier précis, pas tout le disque du système.")
	PackLocked     = add(http.StatusForbidden, "pack_soutien", "Réservé au pack soutien, acheté dans l'appli Tivicast d'un téléphone relié.")
	Internal       = add(http.StatusInternalServerError, "erreur_interne", "Le programme du PC a rencontré une erreur.")
)

// From retrouve l'erreur à code stable, ou « erreur_interne ».
func From(err error) *Error {
	var e *Error
	if errors.As(err, &e) {
		return e
	}
	return Internal
}

// Write répond {"error": {"code": …, "message": …}}.
func Write(w http.ResponseWriter, err error) {
	e := From(err)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(e.Status)
	_ = json.NewEncoder(w).Encode(map[string]*Error{"error": e})
}
