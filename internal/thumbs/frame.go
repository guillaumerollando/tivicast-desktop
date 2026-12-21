package thumbs

import (
	"context"
	"image"
)

// Frame rend une image d'une vidéo quelconque (l'album photo y prend la vignette de ses vidéos), faite comme les
// miniatures des vidéos du catalogue : ffmpeg s'il est là, sinon le programme de miniatures du système.
func Frame(ctx context.Context, file, mime string) (image.Image, error) {
	return fromSystem(ctx, file, mime)
}
