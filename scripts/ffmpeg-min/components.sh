# Ce que Tivicast demande à FFmpeg, et rien d'autre (lu par build.sh). À tenir à jour si le code appelle FFmpeg
# autrement (internal/ambiance : encoder.go, audio.go, ambiance.go ; cmd/tivicast-window/music.go pour « Ma musique »).
# Les miniatures et l'album photo n'utilisent pas ce FFmpeg (programme de miniatures du système).
FFMPEG_VERSION=8.1.4
FFMPEG_SHA256=8155bdaf6640bfcec206d543a152832d1737a225eb64edf7d9e4f912f0f04bac

# Entrées : images brutes sur pipe:0, son PCM par tcp://127.0.0.1 ; radios (mp3, aac) sur pipe:0 ; fichiers de
# « Ma musique » (file). Sorties : MPEG-TS sur pipe:1 (DLNA) ou HLS dans un dossier (Google Cast).
PROTOCOLS="file pipe tcp"
# Radios : -f mp3 / -f aac. « Ma musique » : *.mp3 *.m4a *.aac *.flac *.ogg *.opus *.wav. Ambiance : -f rawvideo, -f s16le.
DEMUXERS="rawvideo pcm_s16le mp3 aac mov flac ogg wav"
DECODERS="rawvideo pcm_s16le pcm_s24le pcm_s32le pcm_f32le pcm_u8 mp3float mp3 aac alac flac vorbis opus"
PARSERS="aac mpegaudio flac opus vorbis h264"
# H.264 : ajouté par cible (h264_mf sous Windows, h264_videotoolbox sous macOS). Son : AAC ; décodage : PCM s16le.
ENCODERS="aac pcm_s16le"
MUXERS="mpegts hls adts pcm_s16le"
BSFS="h264_mp4toannexb"
# -vf scale=… et les conversions que FFmpeg ajoute seul (format, aresample, aformat), -r 25 (fps).
FILTERS="scale format aresample aformat null anull fps trim atrim copy acopy setpts asetpts"
