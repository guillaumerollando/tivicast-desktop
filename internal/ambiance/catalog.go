// Package ambiance : le mode Ambiance, comme sur le téléphone. La télé devient un cadre vivant : de belles photos qui
// défilent sans fin en plein écran, avec un fondu lent et un zoom très doux, l'heure par-dessus, et une radio en fond si on
// veut ; ou un visualiseur de la musique. Le tout en une seule vidéo en direct que la télé lit comme une chaîne : le PC
// dessine chaque image, FFmpeg l'encode (H.264 + AAC) en MPEG-TS continu (DLNA) ou en HLS en direct (Google Cast).
//
// Photos : celles choisies dans l'écran Photos, ou des photos libres de Wikimedia Commons (images de qualité, choisies par
// la communauté ; textures d'ambientCG), créditées dans un coin comme leur licence le demande. Radio : l'annuaire libre
// Radio Browser. Rien n'est envoyé d'autre que le thème ou le style demandé.
package ambiance

// Theme : d'où viennent les images. Category : catégories de Wikimedia Commons séparées par « | » ; « /* » à la fin prend
// aussi les sous-catégories.
type Theme struct {
	ID       string
	Category string
}

// Les thèmes, dans l'ordre du téléphone.
var Themes = []Theme{
	{"MINE", ""},
	{"LANDSCAPES", "Featured pictures of landscapes"},
	{"MOUNTAINS", "Featured pictures of mountains"},
	{"LAKES", "Featured pictures of lakes"},
	{"FORESTS", "Featured pictures of forests"},
	{"CITIES", "Featured pictures of cityscapes"},
	// Le ciel : astronomie, galaxies, aurores boréales, Voie lactée, Lune (images remarquables).
	{"SPACE", "Featured pictures of astronomy|Featured pictures of galaxies|Featured pictures of aurora|Featured pictures of the Milky Way|" +
		"Featured pictures of the Moon"},
	// Gros plans de matières photographiées par ambientCG (CC0) pour la 3D : seules les photos « Color » sont prises.
	{"TEXTURES", "Marble textures by ambientCG|Granite textures by ambientCG|Onyx textures by ambientCG|Travertine textures by ambientCG|Terrazzo textures by ambientCG|Concrete textures by ambientCG|Brick textures by ambientCG|Painted bricks textures by ambientCG|Painted plaster textures by ambientCG|Plaster textures by ambientCG|Rock textures by ambientCG|Moss textures by ambientCG|Bark textures by ambientCG|Wood textures by ambientCG|Planks textures by ambientCG|Leather textures by ambientCG|Fabric textures by ambientCG|Glazed terracotta textures by ambientCG|Lava textures by ambientCG|Ice textures by ambientCG|Paving stone textures by ambientCG|Rust textures by ambientCG|Paint textures by ambientCG|Tiles by ambientCG|Wicker textures by ambientCG|Bamboo textures by ambientCG|Roofing tiles textures by ambientCG|Thatched roof textures by ambientCG|Painted wood textures by ambientCG|Metal textures by ambientCG"},
	// Art : peintures, sculptures, bas-reliefs, vitraux, mosaïques, céramiques et photo d'art (images remarquables).
	{"MUSEUM", "Featured pictures of paintings/*|Featured pictures from the Google Art Project|Featured pictures from the Cleveland Museum of Art|" +
		"Featured pictures of sculptures|Featured pictures of statues|Featured pictures of reliefs|Featured pictures of stained glass|" +
		"Featured pictures of mosaics|Featured pictures of ceramics|Featured abstract photos|Featured pictures of light painting|" +
		"Featured minimalist photos|Featured still-life photographs|Featured pictures with multiple exposure|" +
		"Featured pictures with intentional camera movement|Featured pictures of light art|Featured pictures of graffiti"},
	// Un peu de tout : chaque photo vient d'un thème tiré au hasard.
	{"MIX", ""},
	// Pas de photos : un visualiseur de la musique, dessiné en direct.
	{"VISUALIZER", ""},
}

// mixed : les thèmes où pioche « Aléatoire » (toutes les photos du catalogue, pas les miennes).
var mixed = []string{"LANDSCAPES", "MOUNTAINS", "LAKES", "FORESTS", "CITIES", "SPACE", "TEXTURES", "MUSEUM"}

func themeByID(id string) (Theme, bool) {
	for _, t := range Themes {
		if t.ID == id {
			return t, true
		}
	}
	return Theme{}, false
}

// Station : une radio. Meta : identifiant Radio France du titre en cours (leurs flux ne le portent pas).
type Station struct {
	Name    string `json:"name"`
	URL     string `json:"url"`
	Country string `json:"country,omitempty"`
	Logo    string `json:"logo,omitempty"`
	Meta    int    `json:"-"`
}

// soma : une radio SomaFM (MP3 128 kb/s) ; rf : une radio de Radio France (MP3 128 kb/s).
func soma(name, id string) Station {
	return Station{Name: "SomaFM " + name, URL: "https://ice1.somafm.com/" + id + "-128-mp3"}
}
func rf(name, id string, meta int) Station {
	return Station{Name: name, URL: "https://icecast.radiofrance.fr/" + id + "-midfi.mp3", Meta: meta}
}
func st(name, url string) Station { return Station{Name: name, URL: url} }

// Mood : un style de musique (étiquettes de l'annuaire), ou pas de musique. Picks : radios triées sur le volet (sans
// pub, avec le titre du morceau), essayées dans l'ordre ; sans elles, les plus écoutées de l'annuaire.
type Mood struct {
	ID    string
	Tags  []string
	Picks []Station
}

// Radios triées sur le volet par Guillaume (2026-12-03), les mêmes que sur le téléphone : joignables partout, sans pub,
// avec le titre du morceau, 128 kb/s ou plus. Radio France (FIP, France Musique) glisse parfois une pub au début de
// chaque écoute : gardée pour sa qualité, jamais en premier.
var Moods = []Mood{
	{ID: "NONE"},
	{ID: "LOUNGE", Tags: []string{"chillout", "lounge"}, Picks: []Station{
		soma("Groove Salad", "groovesalad"), soma("Secret Agent", "secretagent"), soma("Illinois Street Lounge", "illstreet"),
		soma("Groove Salad Classic", "gsclassic"), soma("Lush", "lush")}},
	// Musique seulement, sans voix entre les morceaux d'abord (Radio Swiss annonce les morceaux : en dernier).
	{ID: "JAZZ", Tags: []string{"smooth jazz", "jazz"}, Picks: []Station{
		st("Linn Jazz", "http://radio.linn.co.uk:8000/autodj"), soma("Sonic Universe", "sonicuniverse"),
		st("Jazz24", "https://knkx-live-a.edge.audiocdn.com/6285_128k"), rf("FIP Jazz", "fipjazz", 65),
		rf("France Musique La Jazz", "francemusiquelajazz", 405), st("Radio Swiss Jazz", "https://stream.srg-ssr.ch/m/rsj/mp3_128")}},
	{ID: "CLASSICAL", Tags: []string{"classical"}, Picks: []Station{
		st("Linn Classical", "http://radio.linn.co.uk:8004/autodj"), st("Venice Classic Radio", "https://uk2.streamingpulse.com/ssl/vcr1"),
		st("YourClassical Relax", "https://relax.stream.publicradio.org/relax.mp3"),
		rf("France Musique Classique Plus", "francemusiqueclassiqueplus", 0), rf("France Musique Baroque", "francemusiquebaroque", 408),
		rf("France Musique Easy Classique", "francemusiqueeasyclassique", 0)}},
	{ID: "LOFI", Tags: []string{"lofi", "lo-fi"}, Picks: []Station{
		st("NIA Radio Lo-Fi", "https://radio.nia.nc/radio/8020/lofi-hq-stream.aac"),
		st("Chillofi", "http://streams.dez.ovh:8000/radio.mp3"), st("LoFi Radio", "http://live.lofiradio.ru:8000/lofi_mp3_320"),
		st("Nightride FM Chillsynth", "https://stream.nightride.fm/chillsynth.mp3")}},
	{ID: "AMBIENT", Tags: []string{"ambient"}, Picks: []Station{
		soma("Drone Zone", "dronezone"), st("Ambient Sleeping Pill", "https://radio.stereoscenic.com/asp-h"),
		soma("Deep Space One", "deepspaceone"), soma("Synphaera", "synphaera"), st("Ambient Modern", "https://radio.stereoscenic.com/mod-h")}},
	{ID: "PIANO", Tags: []string{"piano"}, Picks: []Station{
		st("YourClassical Peaceful Piano", "https://peacefulpiano.stream.publicradio.org/peacefulpiano.mp3"),
		rf("France Musique Piano Zen", "francemusiquepianozen", 410)}},
	// Rap des années 90 d'abord (choix de Guillaume).
	{ID: "HIPHOP", Tags: []string{"hiphop", "hip-hop", "rap"}, Picks: []Station{
		st("90s90s HipHop & Rap", "http://streams.90s90s.de/hiphop/mp3-192/streams.90s90s.de/"),
		st("West Coast – G-Funk & Hip-Hop", "https://r.bgp.rodeo/listen/west_coast/radio.mp3"),
		st("215god's Classic Mixtape", "https://mptserver.online/listen/215godcmh/radio.mp3"),
		rf("FIP Hip-Hop", "fiphiphop", 95), soma("Fluid", "fluid")}},
	{ID: "REGGAE", Tags: []string{"reggae", "dub"}, Picks: []Station{
		st("La Grosse Radio Reggae", "https://hd.lagrosseradio.info/lagrosseradio-reggae-192.mp3"),
		soma("Heavyweight Reggae", "reggae"), st("Alpha Boys School Radio", "https://alphaboys-live.streamguys1.com/alphaboys.mp3"),
		st("Rastapuls", "http://radio.rastapuls.com:8000/rastapuls"), rf("FIP Reggae", "fipreggae", 71)}},
	// Électronique franche : d'abord dance et house qui bougent, puis techno ; la drum and bass ensuite.
	{ID: "ELECTRO", Tags: []string{"electronic", "electro"}, Picks: []Station{
		st("Intense Radio (dance)", "https://secure.live-streams.nl/main"),
		st("Deep Radio (house)", "http://stream.deep.radio/hd"),
		st("Techno.FM", "http://stream.techno.fm/radio.mp3"),
		st("DnBRadio", "https://azura.drmnbss.org/listen/dnbradio/radio.mp3"),
		st("Jungletrain.net", "http://stream1.jungletrain.net:8000/"),
		soma("cliqhop idm", "cliqhop"),
		st("Radio Caprice Dark Techno", "http://79.111.14.76:9139/"),
		st("PsyStream", "http://radio.psymusic.co.uk:8040/radio1_192k.mp3"), rf("FIP Electro", "fipelectro", 74)}},
	// La radio choisie par l'utilisateur (« Mes radios »), et les morceaux du PC (« Ma musique »).
	{ID: "MY_RADIO"},
	{ID: "MY_MUSIC"},
}

func moodByID(id string) (Mood, bool) {
	for _, m := range Moods {
		if m.ID == id {
			return m, true
		}
	}
	return Mood{}, false
}

// Les visualiseurs, du plus réactif au plus calme (ordre du téléphone).
var VizStyles = []string{"BARS", "CIRCLE", "WAVE", "STARS", "TUNNEL", "RINGS", "MANDALA", "GROOVY", "HILLS", "LIGHTS",
	"SYNTHWAVE", "DISCO", "MEMPHIS", "JAPAN_SEA", "CUTOUTS", "STAINED_GLASS", "KALEIDO", "LAVA", "JELLYFISH", "MAGIC_FIRE",
	"NEBULA", "LIGHT_HEART", "LIGHT_DANCE"}

// Color : couleur du mode Ambiance (tuile, fenêtre) : un bleu-vert profond, à part des actions.
const Color = 0xFF16A3B8

// Idea : une ambiance toute faite, avec la durée de chaque photo ou visualiseur (longue pour les ambiances calmes).
type Idea struct {
	Theme   string   `json:"theme"`
	Mood    string   `json:"mood"`
	Seconds int      `json:"seconds"`
	Color   uint32   `json:"color"`
	Viz     []string `json:"viz,omitempty"`
}

// Ideas : par ordre d'intérêt probable, en alternant visualiseur et photos (choix de Guillaume, 2026-12-03).
var Ideas = []Idea{
	{"VISUALIZER", "LOFI", 90, 0xFF8E5BD6, []string{"JAPAN_SEA", "CUTOUTS", "LAVA", "JELLYFISH"}},
	{"MUSEUM", "CLASSICAL", 180, 0xFFB8862F, nil},
	{"VISUALIZER", "HIPHOP", 60, 0xFFE0603A, []string{"BARS", "CIRCLE", "GROOVY", "SYNTHWAVE", "MEMPHIS"}},
	{"CITIES", "JAZZ", 120, 0xFF2E5FB8, nil},
	// Psyché et hypnotique (choix de Guillaume).
	{"VISUALIZER", "ELECTRO", 60, 0xFFD6338F, []string{"KALEIDO", "TUNNEL", "MANDALA", "LIGHT_HEART"}},
	{"LANDSCAPES", "REGGAE", 90, 0xFF2E9E57, nil},
	{"LAKES", "PIANO", 180, 0xFF4F6E8F, nil},
	{"FORESTS", "AMBIENT", 180, 0xFF2F8C7A, nil},
	{"SPACE", "LOUNGE", 120, 0xFFC25A7C, nil},
}

// sameSet : mêmes visualiseurs, sans tenir compte de l'ordre.
func sameSet(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	in := map[string]bool{}
	for _, x := range a {
		in[x] = true
	}
	for _, x := range b {
		if !in[x] {
			return false
		}
	}
	return true
}

// Matches : les réglages sont-ils ceux de cette idée ?
func (i Idea) Matches(theme, mood string, viz []string) bool {
	return theme == i.Theme && mood == i.Mood && (i.Viz == nil || sameSet(viz, i.Viz))
}

// Durations : les durées du curseur, de 10 secondes à 1 heure, pas de plus en plus larges.
var Durations = []int{10, 15, 20, 30, 45, 60, 90, 120, 180, 240, 300, 360, 420, 480, 540, 600, 900, 1200, 1800, 2700, 3600}
