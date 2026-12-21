//go:build !linux && !windows && !darwin

package thumbs

import (
	"context"
	"image"
)

func fromSystem(context.Context, string, string) (image.Image, error) { return nil, ErrNone }
