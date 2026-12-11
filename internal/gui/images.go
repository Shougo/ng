package gui

import (
	"image"
	"image/draw"

	"github.com/Shougo/ng/internal/glr"
)

// imageTexture is the texture of an image placed with vim.ui.img.
type imageTexture struct {
	img image.Image  // the image the texture was made from
	tex *glr.Texture // nil if the GL refused it
}

// DrawImage implements paint.ImageDrawer. Textures are made on first use
// and kept until the image is deleted or replaced (see dropImages).
func (a *App) DrawImage(id uint32, img image.Image, src, dst image.Rectangle) {
	it, ok := a.imageTex[id]
	if !ok || it.img != img {
		if ok {
			a.gl.Delete(it.tex)
		}
		b := img.Bounds()
		rgba := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
		draw.Draw(rgba, rgba.Bounds(), img, b.Min, draw.Src)
		// nil when the GL refuses the texture (larger than its maximum
		// size): remembered so as not to try on every frame.
		it = imageTexture{img, a.gl.NewTexture(b.Dx(), b.Dy(), true, rgba.Pix)}
		a.imageTex[id] = it
	}
	if it.tex == nil {
		return
	}
	b := img.Bounds()
	a.gl.Draw(it.tex,
		float32(src.Min.X-b.Min.X), float32(src.Min.Y-b.Min.Y), float32(src.Dx()), float32(src.Dy()),
		float32(dst.Min.X), float32(dst.Min.Y), float32(dst.Dx()), float32(dst.Dy()), glr.White)
}

// dropImages frees the textures of images that were deleted or replaced.
func (a *App) dropImages() {
	for id, it := range a.imageTex {
		if a.scr.Graphics.Image(id) != it.img {
			a.gl.Delete(it.tex)
			delete(a.imageTex, id)
		}
	}
}
