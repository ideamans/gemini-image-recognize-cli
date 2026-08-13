package imageprep

import (
	"image"
	"image/color"
	"image/draw"

	xdraw "golang.org/x/image/draw"
)

// scaleToLongestSide downscales so that the longest side is at most longest.
// It never upscales: enlarging an image adds bytes and no information.
func scaleToLongestSide(img image.Image, longest int) image.Image {
	bounds := img.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	current := max(width, height)
	if longest <= 0 || current <= longest {
		return img
	}

	scale := float64(longest) / float64(current)
	newWidth := max(1, int(float64(width)*scale+0.5))
	newHeight := max(1, int(float64(height)*scale+0.5))

	dst := image.NewRGBA(image.Rect(0, 0, newWidth, newHeight))
	// CatmullRom keeps small text legible at a downscale; the cheaper kernels
	// smear it, and legible text is the point of this tool.
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), img, bounds, xdraw.Over, nil)
	return dst
}

// flattenAlpha composites onto white. JPEG has no alpha channel, and encoding a
// transparent PNG directly produces black where the background was.
func flattenAlpha(img image.Image) image.Image {
	if opaque, ok := img.(interface{ Opaque() bool }); ok && opaque.Opaque() {
		return img
	}
	bounds := img.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, bounds.Dx(), bounds.Dy()))
	draw.Draw(dst, dst.Bounds(), &image.Uniform{C: color.White}, image.Point{}, draw.Src)
	draw.Draw(dst, dst.Bounds(), img, bounds.Min, draw.Over)
	return dst
}

// applyOrientation applies an EXIF orientation value (1-8) to the pixels.
func applyOrientation(img image.Image, orientation int) image.Image {
	if orientation <= 1 || orientation > 8 {
		return img
	}
	bounds := img.Bounds()
	width, height := bounds.Dx(), bounds.Dy()

	swap := orientation >= 5
	dstWidth, dstHeight := width, height
	if swap {
		dstWidth, dstHeight = height, width
	}
	dst := image.NewRGBA(image.Rect(0, 0, dstWidth, dstHeight))

	for y := range height {
		for x := range width {
			var dx, dy int
			switch orientation {
			case 2: // mirrored horizontally
				dx, dy = width-1-x, y
			case 3: // rotated 180
				dx, dy = width-1-x, height-1-y
			case 4: // mirrored vertically
				dx, dy = x, height-1-y
			case 5: // mirrored horizontally then rotated 270 CW
				dx, dy = y, x
			case 6: // rotated 90 CW
				dx, dy = height-1-y, x
			case 7: // mirrored horizontally then rotated 90 CW
				dx, dy = height-1-y, width-1-x
			case 8: // rotated 270 CW
				dx, dy = y, width-1-x
			}
			dst.Set(dx, dy, img.At(bounds.Min.X+x, bounds.Min.Y+y))
		}
	}
	return dst
}
