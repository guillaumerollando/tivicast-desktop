package catalog

import (
	"path"
	"strings"
)

// Mêmes extensions et mêmes types que l'appli Tivicast (Mime.kt), pour qu'un film soit traité pareil des deux côtés.
var videoTypes = map[string]string{
	"mp4": "video/mp4", "m4v": "video/mp4", "mkv": "video/x-matroska", "webm": "video/webm",
	"ts": "video/mp2t", "m2ts": "video/mp2t", "mts": "video/mp2t", "avi": "video/x-msvideo", "divx": "video/x-msvideo",
	"mov": "video/quicktime", "wmv": "video/x-ms-wmv", "flv": "video/x-flv", "mpg": "video/mpeg", "mpeg": "video/mpeg",
	"vob": "video/mpeg", "3gp": "video/3gpp", "ogv": "video/ogg",
}

var subtitleTypes = map[string]string{
	"srt": "text/srt; charset=utf-8", "vtt": "text/vtt; charset=utf-8",
	"ass": "text/x-ssa; charset=utf-8", "ssa": "text/x-ssa; charset=utf-8",
}

func ext(name string) string { return strings.ToLower(strings.TrimPrefix(path.Ext(name), ".")) }

func isMedia(name string) bool {
	e := ext(name)
	return videoTypes[e] != "" || subtitleTypes[e] != ""
}

// IsVideo : un fichier que le catalogue montre comme vidéo.
func IsVideo(name string) bool { return videoTypes[ext(name)] != "" }

// SubtitleMime est le type d'un fichier de sous-titres.
func SubtitleMime(name string) string { return subtitleTypes[ext(name)] }

// subtitleFor : « Film.fr.srt » va avec « Film.mkv ». Rend la langue écrite dans le nom (« fr »), s'il y en a une.
func subtitleFor(video, sub string) (lang string, ok bool) {
	base := strings.ToLower(strings.TrimSuffix(video, path.Ext(video)))
	s := strings.ToLower(strings.TrimSuffix(sub, path.Ext(sub)))
	if s == base {
		return "", true
	}
	rest, found := strings.CutPrefix(s, base+".")
	if !found || strings.ContainsAny(rest, " /") {
		return "", false
	}
	return rest, true
}
