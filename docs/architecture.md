# Architecture

## Trois programmes
| Programme | Rôle |
|---|---|
| `tivicast-desktop` | Reste allumé : partage et icône près de l'horloge |
| `tivicast-window` | La fenêtre (Wails v3), lancée à la demande, terminée quand on la ferme |
| `tivicast-engine` | Le partage seul, sans rien d'affiché (serveur, NAS, essais) |

**Pourquoi la fenêtre est à part.** Mesuré le 2026-12-21 sur Ubuntu 26.04 (GNOME 50, Wayland) : une fenêtre Wails cachée garde
environ 260 Mo, et Wails charge GTK et WebKit dès le lancement, même sans fenêtre. Séparé, ce qui reste allumé tient dans
environ 17 Mo, sans aucun réveil du processeur au repos. L'icône utilise donc `fyne.io/systray`, sans bibliothèque graphique.

La fenêtre et l'icône parlent au partage par un socket local du compte de l'utilisateur (`internal/control`), jamais par
le réseau. La fenêtre attend le prochain changement (`/api/state?after=N`), elle n'interroge pas en boucle.

**Wails en mode `purego` sous Linux.** Pas de paquets de développement GTK/WebKit, et pas de compilateur C. Ce mode est
marqué « expérimental » par Wails. En cas de souci, retirer `purego` dans `scripts/build.sh` et installer
`libgtk-4-dev` et `libwebkitgtk-6.0-dev`.

## Dossiers du code
| Dossier | Contenu |
|---|---|
| `internal/catalog` | Liste des vidéos, gardée sur le disque ; numéros de changement ; identifiants stables |
| `internal/watch` | Surveillance par le système : inotify (Linux), tout l'arbre d'un coup (Windows), kqueue (macOS) |
| `internal/pairing` | Certificat, QR code, code tapé à la main, clés des téléphones |
| `internal/api` | Commandes en HTTPS et WebSocket |
| `internal/media` | Vidéo en HTTP par lien temporaire, avance rapide, en-têtes DLNA |
| `internal/lang` | Les phrases du programme en 23 langues, celles de l'appli mobile ; un test vérifie qu'il n'en manque aucune |
| `internal/thumbs` | Miniatures : affiche à côté du film, sinon `ffmpeg` déjà installé ou le système ; une à la fois, puis gardées |
| `internal/channels` | Chaînes de télé reçues des téléphones, une liste par téléphone, et leurs logos (réduits à 256 px : certains pèsent des dizaines de Mo une fois ouverts) |
| `internal/relay` | Adresse locale (127.0.0.1, clé au hasard) qui donne une chaîne au lecteur : en-têtes, HTTPS, une seule qualité |
| `internal/history` | Où l'on en est de chaque vidéo, en commun avec les téléphones reliés ; un historique par profil |
| `internal/profiles` | Les profils de la famille (comme `Profiles.kt` du téléphone), leur synchro, le profil de chaque téléphone relié, l'âge conseillé des titres |
| `internal/online` | Films et séries d'abonnement, des disques réseau et des sources libres |
| `internal/nas` | Lecture d'un fichier sur un partage réseau (SMB), lu d'avance par morceaux de 1 Mo ; recherche des appareils, connexion, parcours des dossiers |
| `internal/sources` | Listes de chaînes, abonnements et dossiers réseau ajoutés sur ce PC (écrans « Listes TV » et « Réseau »), en commun avec les téléphones |
| `internal/open` | Sources gratuites mêlées au catalogue : Arte, Plex, ARD, ZDF (listes TMDB du pays, gratuit ou avec pub), PeerTube (films du Blender Studio), Internet Archive ; gardées 24 h dans `sources-ouvertes/catalogues.json` |
| `internal/watchlist` | « À voir » : les titres mis de côté, une liste par profil (`a-voir.json`), réunie avec celle des téléphones (`POST /v1/watchlist`, le changement le plus récent gagne, retraits gardés un an) ; `/api/watchlist` pour la fenêtre |
| `internal/home` | « Mes favoris » de l'accueil (ordre, nom, icône, couleur), favoris du navigateur, et leur synchro avec les téléphones |
| `internal/mp4sub` | Ajoute une piste de sous-titres (tx3g) à un MP4 sans le recopier, comme `Mp4Subtitler.kt` du téléphone |
| `internal/tv` | Télés DLNA et Google Cast : recherche, lecture, pause, avance, volume ; un seul `Manager`, tenu par `engine`, partagé par la fenêtre et l'API |
| `internal/titles` | Titre deviné d'après le nom du fichier, puis fiche, affiche et épisodes de TMDB ; gardés sur le disque |
| `internal/safefs` | Ouvre un fichier du dossier partagé et rien d'autre (`os.Root`) |
| `internal/netx` | Filtre des adresses, annonce mDNS, changement de réseau |
| `internal/system` | Démarrage avec la session, veille, pare-feu, par système |
| `internal/engine` | Assemble tout |
| `internal/control` | Fenêtre et icône ↔ partage |
| `internal/client` | Imite l'appli : exemple à suivre pour Android et iPhone |
| `frontend` | Page de la fenêtre, HTML/CSS/JS sans outil ; `library.js` : la collection ; `channels.js` : les chaînes ; `tv.js` : choix de la télé et barre de lecture ; `sources.js` : écran « Réseau » ; `help.js` : l'aide « ? » |

## Choix à connaître
- **Rien n'est ouvert sur le réseau avant le premier dossier ou le premier téléphone relié** : c'est à ce moment que Windows pose sa question de pare-feu,
  après que la fenêtre l'a expliquée.
- **Un seul compteur** pour le catalogue et les événements. À chaque démarrage il saute d'un million : après une coupure de
  courant, un numéro déjà donné ne resservira pas.
- **Un film en cours de copie n'est pas montré** tant que sa date de modification bouge (2 s de calme).
- **Un film renommé ou déplacé** dans le même dossier partagé (même taille, date et type) garde son identifiant, même si le
  changement a été fait hors de l'appli.
- **Disque débranché** : ses vidéos restent dans le catalogue, le dossier est marqué indisponible.
- **Veille** : empêchée pendant la lecture, rendue 10 minutes après le dernier octet lu (télé restée en pause).
- **Les liens (symboliques, raccourcis) ne sont jamais suivis** dans un dossier partagé.
- **Affiches (TMDB)** : demandées par le programme, jamais par la page, et seulement quand la collection est ouverte. Quatre
  recherches à la fois, réponses gardées par langue, images limitées à 1 Go. La clé est publique, la même que celle de
  l'appli ; `TMDB_API_KEY` la remplace. Une vidéo dont le nom ne ressemble pas à un film va dans « Autres vidéos », et
  l'utilisateur peut corriger un titre mal reconnu.
  Une fois les titres trouvés, tout est gardé (fiches, images, épisodes présents) pour marcher sans Internet ;
  les données d'une vidéo partie sont effacées à l'ouverture suivante de la collection. Un disque débranché ne compte pas.
- **Lire sur ce PC** : jamais le programme par défaut les yeux fermés, un logiciel de montage s'attribue souvent les vidéos.
  Linux : catégorie « Player » exigée. Windows et macOS : nom d'un lecteur reconnu, sinon on demande avec quoi ouvrir.
  Aucun lecteur : on propose VLC. Le choix se change dans les réglages.
- **Chaînes** : le téléphone les donne à la liaison et à chaque changement, seulement si leur empreinte a changé. Une adresse peut
  contenir les identifiants d'un abonnement : fichier réservé à l'utilisateur, jamais dans le journal ni dans la page (qui
  ne connaît qu'un identifiant), effacé quand le téléphone est retiré. Le programme par défaut n'est jamais utilisé pour
  les ouvrir : pour une adresse, ce serait le navigateur. Une chaîne venue d'un site ouvre sa page.
  VLC installé par « snap » (Ubuntu) : AppArmor lui refuse ses propres connexions. La chaîne passe alors par `internal/relay`, dans
  une fenêtre VLC à part (`:demux=avformat`). Avant d'ouvrir un lecteur, on vérifie que la chaîne répond.
- **Choix sur les chaînes** (favori, masquée, réaffichée, retirée des récentes, renommée) : faits sur le PC, ils valent
  aussitôt (`chaines/choix.json`, `channels.Mine`) et partent au téléphone en ordres de `/v1/home` (`channel`, `remove`,
  `hide`, `unhide`, `forget`, `rename`). Chaque choix d'ici s'efface dès que la liste du téléphone l'a repris : c'est alors
  le téléphone qui le garde, et ce qu'on y change ensuite revient au PC. Le téléphone donne ses chaînes masquées
  (`hidden`) pour qu'on puisse les réafficher ici.
- **Programme des chaînes** (`internal/epg`) : comme `Epg.kt` du téléphone. Les guides XMLTV viennent des listes (celui
  choisi, celui d'un abonnement, ceux écrits en tête ; ceux du téléphone dans `guides` de `PUT /v1/channels`), plus le
  guide gratuit du pays en dernier recours. Lu en flux, résumé d'hier soir à demain dans `guides/*.v4.tsv`, relu
  toutes les 12 h ; heures recalées quand une source se trompe d'une heure (titres « 20h00 »). Chaîne reconnue par son
  `tvg-id`, sinon par son nom. `TIVICAST_SANS_GUIDE_GRATUIT` : les essais ne demandent rien à Internet.
- **100.64.0.0/10 est refusé** (Tailscale, opérateurs) : l'accès hors de chez soi est écarté par les specs.

- **Clés communes de l'historique** : `pc:<identifiant>` pour un fichier de ce PC, `smb:<appareil>/<chemin>` pour un partage,
  sinon l'adresse. Le relevé le plus récent gagne. Chaque profil a le sien (`historique.json` pour celui de départ, comme
  avant les profils ; `historique-<id>.json` pour les autres).
- **Profils** (`internal/profiles`, `POST /v1/profiles`, champ `profile` de `POST /v1/history`) : la liste est celle du
  téléphone (`id`, `name`, `age` -1 ou 6/10/12/16, `color` ARGB, `unknown`, `gone`), plus `at` (dernier changement) pour
  que le plus récent gagne quand le PC et le téléphone changent tous deux un profil ; un supprimé l'est partout. Le
  téléphone l'échange à la liaison, à chaque changement et à `profiles_changed`, puis la recopie sur sa télé. Le profil
  de départ (`main` : nom vide = « Principal », couleur 0 = celle de l'appli, enfant ou pas) se modifie comme les autres,
  ne se supprime pas, et s'échange de même (le plus grand `at` gagne). Le profil choisi reste propre à chaque appareil
  (`profils.json`, `current`, pour ce PC). Un téléphone, c'est un profil : son historique va dans le profil qu'il dit
  avoir choisi ; un téléphone d'avant les profils : celui de départ. Les réglages du PC montrent sous chaque profil qui
  l'utilise (ce PC, chaque téléphone) et peuvent changer celui d'un téléphone : la demande (`phones.<id>.asked/want`)
  part dans `switch` de `/v1/profiles` (les téléphones sont prévenus par `profiles_changed`), le téléphone y passe et le
  dit ; elle est faite quand il annonce ce profil. À partir du deuxième téléphone relié, la fenêtre propose de lui créer
  son profil (`phones.<id>.offer`, `POST /api/devices/{id}/offer`) : créé, il lui est demandé aussitôt ; refusé, plus
  proposé ; le premier garde celui de départ. Le téléphone n'échange l'historique d'un autre profil qu'avec un PC qui a
  répondu à `/v1/profiles` (un ancien PC le mêlerait au sien). Profil enfant : la fenêtre ne montre que les titres de
  la maison (dossiers, disques réseau) dont l'âge conseillé TMDB (le plus strict du pays et des États-Unis, demandé
  seulement s'il y a un profil enfant, `affiches/ages.json`) est connu et pas au-dessus, l'inconnu s'il l'a permis ;
  ni abonnements, ni films libres, ni chaînes, ni favoris. Les chaînes récemment regardées restent communes à tous les
  profils adultes du PC.
- **Télé lancée depuis le PC, pilotée par le téléphone** : `GET /v1/cast` (titre, état, place, volume, nom de la télé, début `since` de la lecture ; jamais
  l'adresse de la vidéo) et `POST /v1/cast/{toggle|seek|stop|volume}`. L'événement `cast_changed` ne part que si le téléphone ne
  peut pas le deviner (autre vidéo, état, volume, saut) : entre deux, il fait avancer la place lui-même. Marche aussi en pause du partage.
  Si le téléphone a sa propre lecture (même en pause), il ne la coupe pas : un bandeau « Rejoindre la lecture » propose celle du PC
  (`tv` + `since` la distinguent : écartée, elle ne revient pas) et part quand elle s'arrête.
- **Position dans le lecteur** : lue par MPRIS sous Linux, par la page locale de VLC sous Windows ; inconnue sous macOS.
- **Navigateur** (`cmd/tivicast-window/browser.go`, `browser.js`) : chaque site s'ouvre dans une fenêtre à part, jamais
  dans la page de l'appli. Tout ce que cette fenêtre demande au serveur interne (`wails://`, donc `/api/`) est refusé
  d'après le numéro de la fenêtre, que Wails écrit lui-même : essayé, un site arrive bien à y envoyer une demande
  `no-cors` (un `POST /api/quit`, par exemple), que seul ce filtre arrête. Une barre ajoutée à chaque page (cadre principal) repère les vidéos comme le téléphone (adresses
  .m3u8/.mpd/.mp4…, balises `video`, listes HLS reconnues à leur contenu, pubs écartées) et envoie la vidéo choisie,
  avec Referer, Origin, User-Agent et les cookies du même site, à `/api/browser/play`. Le site peut écrire les mêmes
  messages que la barre : rien n'en sort de plus qu'un clic sur la barre (lire une vidéo, un favori), et le programme
  qui partage refuse les adresses de ce PC. Le lecteur d'un autre site dans un cadre : la barre propose de l'ouvrir en
  grand. Favoris : `favoris-web.json`, jamais montrés aux sites.
- **Sources en commun avec le téléphone** (`internal/sources`, `GET /v1/sources`) : ce qui est ajouté, renommé ou retiré
  sur le PC devient un ordre numéroté (`at` ne fait que monter) ; le téléphone applique ceux qu'il n'a pas vus, puis
  donne avec `PUT /v1/library` ses listes, ses dossiers (`lists`, `roots`) et le dernier ordre appliqué (`seen`). Une
  source présente à l'envoi précédent et absente du suivant a été retirée sur le téléphone : le PC la retire aussi, sauf
  si un de ses ordres plus récent que `seen` en parle. Mêmes identifiants des deux côtés : « l » + empreinte de l'adresse
  pour une liste en ligne, « s » + empreinte de appareil|port|chemin pour un dossier. Tant que le téléphone n'a pas
  appliqué un ordre, la fenêtre montre déjà le résultat. Mots de passe (abonnement, dossier) : fichiers réservés à
  l'utilisateur, jamais dans le journal ni dans la page. Les listes de ce PC passent dans `internal/channels` et
  `internal/online` sous le pseudo-téléphone `ce-pc`, qui ne part jamais.
- **Sources gratuites** (`internal/open`, `GET|POST /api/services`) : Arte, Plex, ARD et ZDF viennent de TMDB
  (`discover` avec `with_watch_providers` et `free|ads`, films et séries, pays du PC ; pour Plex, chaque titre est
  vérifié gratuit), PeerTube de la chaîne `blender_open_movies`, Internet Archive de ses collections tenues. Leurs
  titres se mêlent aux miens sur l'accueil et dans Rechercher (repère de la source en haut à droite de l'affiche).
  Arte, Plex, ARD, ZDF s'ouvrent dans le navigateur du PC (`POST /api/services/{id}/page` donne l'adresse : recherche
  d'Arte, page `watch.plex.tv`, recherches ARD et ZDF) ; PeerTube et Internet Archive se lisent sur la télé comme un
  film en ligne. Choix en commun avec le téléphone : il l'envoie dans `PUT /v1/library` (`open`), le PC le change par
  un ordre `kind: "open"` (même règle `at`/`seen`) ; « Films libres » passe par le même ordre (`source: "FREE"`).
- **Pubs dans le navigateur** : le bloqueur (fenêtres ouvertes par script) est coupé par défaut sur Arte, Plex, ARD et
  ZDF ; « Bloquer les pubs sur ce site » le règle site par site (`webprefs.json`, `Sites`).
- **Favoris de l'accueil en commun** (`internal/home`, `GET /v1/home`, champ `home` de `PUT /v1/library`) : même
  principe d'ordres et de `seen`. Le protocole parle en clés du téléphone (`f:` dossier, `c:` adresse de la chaîne,
  `s:` clé du site, `a:` ambiance) ; le PC les traduit (`c:` identifiant de la chaîne, `s:` adresse du site) dans
  `toPhone` / `toPC`. Ordre, nom, icône, couleur, ajout et retrait de site, retrait de chaîne, de dossier ou
  d'ambiance. Les dossiers favoris viennent du téléphone ; seuls les dossiers partagés s'ouvrent sur le PC (pas les
  serveurs DLNA). Une ambiance ne passe que par son identifiant : son contenu reste sur l'appareil qui l'a créée.
- **Réseau (NAS)** (`sources.js`, `internal/control/sources.go`) : un clic sur une vidéo d'un dossier la lit sur la télé
  choisie ou sur ce PC (clic droit : choisir, reprendre, recommencer, marquer vu), avec la clé commune `smb:` de
  l'historique. L'étoile à côté du titre d'un dossier le met dans « Mes favoris » : gardé dans `Mine` de `internal/home`
  et envoyé au téléphone en ordre `folder` de `/v1/home` (un téléphone qui ne le connaît pas encore l'ignore) ; il quitte
  `Mine` dès que la liste du téléphone le contient.
- **Sous-titres intégrés** (`internal/mp4sub`, réglage `noEmbedSubs`, actif par défaut comme sur le téléphone) : pour une
  télé DLNA et une vidéo MP4 (fichier de ce PC, d'un partage ou d'Internet), l'index est lu une fois et réécrit avec une
  piste de texte ; la télé reçoit `/s/<clé>/<nom>.mp4` (`Streams.OpenEmbedded`), fait de morceaux de l'original (lus par
  blocs de 2 Mo) et de morceaux en mémoire, sans réencodage. Refait à chaque choix ou décalage de sous-titres. Les
  sous-titres séparés restent annoncés (description, `CaptionInfo.sec`, `<nom>.srt` à côté). MP4 fragmenté, autre
  format, direct ou Google Cast : la vidéo part telle quelle.
- **Nouvelle version** (`internal/update`, `drawUpdate` de `app.js`) : au plus une fois par jour (au lancement si la
  dernière demande date de plus d'un jour, puis chaque jour ; une heure après un échec), le partage demande
  `api.github.com/repos/guillaumerollando/tivicast-desktop/releases/latest` (sans rien d'autre que la version dans
  `User-Agent`). Jamais pour une version de développement (`0.1.0-dev…`). Une version plus récente paraît dans
  `GET /api/state` (`update`) : un encart dans le coin de la fenêtre, « Télécharger » ouvre `rollandostudio.com/tivicast/pc/`
  (`POST /api/open/update`), la croix le ferme (`POST /api/update/dismiss` `{version}`) jusqu'à la version suivante.
  Retenu dans `nouvelle-version.json` du dossier de données. Rien n'est téléchargé ni installé.
- **Personnalisation** (réglages `accent`, `oled`) : la couleur et le noir intégral du téléphone (`Look.kt`), réservés au
  pack soutien ; sans lui, `POST /api/settings` les refuse (`pack_soutien`) et la fenêtre reste en ambre d'origine,
  sans effacer le choix. Les mêmes sur le PC et ses téléphones reliés (`POST /v1/look`, `internal/config/look.go`) :
  chacun garde la date du dernier choix (`lookAt` ; `look_at` du téléphone), le plus récent gagne, le téléphone à
  égalité (et quand aucun n'a de date : c'est lui la référence) ; un choix dans la fenêtre prévient les téléphones
  (`look_changed`), un choix repris d'un téléphone aussi (les autres téléphones reliés le reprennent). Noir intégral
  (`:root.oled` de `style.css`) : fond noir partout, surfaces presque noires comme le téléphone ; aucune couleur de
  fond grise écrite en dur dans les feuilles de style (`--hover`, `--press`, `--rail-bg`, `--bg-rgb`, `--glass-rgb`).
- **Fenêtre ↔ partage, routes ajoutées** (`internal/control`, socket local, jamais sur le réseau) :
  | Route | Rôle |
  |---|---|
  | `POST /api/cast/subtitle` `{value}` | Sous-titres de la vidéo sur la télé (-1 : aucun) ; la vidéo repart là où elle en était |
  | `POST /api/cast/subtitle/file` `{path}` | Ajoute un fichier de sous-titres (chemin absolu), choisi aussitôt |
  | `POST /api/cast/subtitle/delay` `{value}` ou `{reset}` | Décale de ± secondes (pas de 0,1 s, ± 60 s) ; appuis rapprochés regroupés |
  | `POST /api/cast/subtitle/done` | Réglage refermé : la lecture reprend s'il l'avait mise en pause |
  | `GET /api/sources/hosts/{id}/list?path=` | Contenu d'un dossier ; vidéos avec `pos`, `dur`, `done`, `resume` ; `fav`, `favKey` du dossier |
  | `POST /api/sources/hosts/{id}/watch` `{path, restart, here}` | Lit une vidéo du partage sur la télé choisie ou sur ce PC |
  | `POST /api/sources/hosts/{id}/seen` `{paths, done}` | Marque vu / pas vu |
  | `POST /api/sources/hosts/{id}/favorite` `{path, title, on}` | Met un dossier dans « Mes favoris » ou l'en retire |
  | `POST /api/tv/add` `{address}` | Ajoute une télé par son adresse IP (ports et chemins habituels d'une description DLNA) et la choisit ; `tele_introuvable` sinon |
  | `POST /api/tv/disconnect` | Arrête ce que ce PC y lisait et ne choisit plus de télé |
  | `GET /api/help` | Pour l'aide : adresses IPv4 privées de ce PC (`ips`) |
  | `POST /api/settings` | En plus : `embed` (sous-titres intégrés), `accent` et `oled` (pack soutien) |

  `GET /api/state` donne aussi `embed`, `look` (`pack`, `accent`, `oled`), et dans `cast` le format (`mime`) et la
  façon d'envoyer (`via` : « DLNA » ou « Google Cast »).
- **Longues listes** : `content-visibility` sur les vignettes, sans fondu d'image. À remesurer avant d'y toucher.

## Pas encore fait
- Recherche tapée dans tout TMDB (aujourd'hui : seulement les catalogues chargés) ; liaison directe avec l'appli Tivicast de la télé ; ambiance.
- macOS : événement de mise en veille, FSEvents à la place de kqueue (gourmand au-delà de quelques milliers de fichiers).
- Bouton « Noter » : quand la page du projet aura de quoi noter.
- V2 : miniatures. V3 : tri depuis le téléphone.
