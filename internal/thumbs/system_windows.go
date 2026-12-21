package thumbs

import (
	"context"
	"errors"
	"image"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	shell32        = windows.NewLazySystemDLL("shell32.dll")
	gdi32          = windows.NewLazySystemDLL("gdi32.dll")
	user32         = windows.NewLazySystemDLL("user32.dll")
	procCreateItem = shell32.NewProc("SHCreateItemFromParsingName")
	procGetObject  = gdi32.NewProc("GetObjectW")
	procGetDIBits  = gdi32.NewProc("GetDIBits")
	procDelete     = gdi32.NewProc("DeleteObject")
	procGetDC      = user32.NewProc("GetDC")
	procReleaseDC  = user32.NewProc("ReleaseDC")

	iidImageFactory = windows.GUID{Data1: 0xbcc18b79, Data2: 0xba16, Data3: 0x442f, Data4: [8]byte{0x80, 0xc4, 0x8a, 0x59, 0xc3, 0x0c, 0x46, 0x3b}}
)

const thumbnailOnly = 0x8 // SIIGBF_THUMBNAILONLY : une vraie image, jamais l'icône du type de fichier

// imageFactory est IShellItemImageFactory : QueryInterface, AddRef, Release, GetImage.
type imageFactory struct{ vtbl *[4]uintptr }

type bitmap struct {
	Type, Width, Height, WidthBytes int32
	Planes, BitsPixel               uint16
	Bits                            uintptr
}

type bitmapHeader struct {
	Size                   uint32
	Width, Height          int32
	Planes, BitCount       uint16
	Compression, SizeImage uint32
	XPels, YPels           int32
	ClrUsed, ClrImportant  uint32
	_                      [4]uint32
}

// fromSystem demande la miniature de l'Explorateur de fichiers.
func fromSystem(ctx context.Context, file, _ string) (image.Image, error) {
	type answer struct {
		img image.Image
		err error
	}
	ch := make(chan answer, 1)
	go func() {
		img, err := explorer(file)
		ch <- answer{img, err}
	}()
	select {
	case a := <-ch:
		return a.img, a.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func explorer(file string) (image.Image, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED); err != nil && !errors.Is(err, syscall.Errno(1)) { // 1 : déjà fait
		return nil, err
	}
	defer windows.CoUninitialize()
	p, err := windows.UTF16PtrFromString(file)
	if err != nil {
		return nil, err
	}
	var f *imageFactory
	if hr, _, _ := procCreateItem.Call(uintptr(unsafe.Pointer(p)), 0, uintptr(unsafe.Pointer(&iidImageFactory)), uintptr(unsafe.Pointer(&f))); hr != 0 || f == nil {
		return nil, ErrNone
	}
	defer syscall.SyscallN(f.vtbl[2], uintptr(unsafe.Pointer(f)))
	var bmp uintptr
	// SIZE est passé par valeur : deux entiers de 32 bits dans un seul registre (amd64 et arm64).
	if hr, _, _ := syscall.SyscallN(f.vtbl[3], uintptr(unsafe.Pointer(f)), uintptr(size|size<<32), thumbnailOnly, uintptr(unsafe.Pointer(&bmp))); hr != 0 || bmp == 0 {
		return nil, ErrNone
	}
	defer procDelete.Call(bmp)
	var b bitmap
	if n, _, _ := procGetObject.Call(bmp, unsafe.Sizeof(b), uintptr(unsafe.Pointer(&b))); n == 0 || b.Width < 1 || b.Height < 1 || b.Width > 4096 || b.Height > 4096 {
		return nil, ErrNone
	}
	img := image.NewRGBA(image.Rect(0, 0, int(b.Width), int(b.Height)))
	h := bitmapHeader{Size: 40, Width: b.Width, Height: -b.Height, Planes: 1, BitCount: 32} // hauteur négative : de haut en bas
	dc, _, _ := procGetDC.Call(0)
	defer procReleaseDC.Call(0, dc)
	if n, _, _ := procGetDIBits.Call(dc, bmp, 0, uintptr(b.Height), uintptr(unsafe.Pointer(&img.Pix[0])), uintptr(unsafe.Pointer(&h)), 0); n == 0 {
		return nil, ErrNone
	}
	for i := 0; i < len(img.Pix); i += 4 { // bleu, vert, rouge → rouge, vert, bleu
		img.Pix[i], img.Pix[i+2], img.Pix[i+3] = img.Pix[i+2], img.Pix[i], 255
	}
	return img, nil
}
