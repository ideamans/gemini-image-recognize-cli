package imageprep

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"testing"
)

// withEXIFOrientation splices an APP1 Exif segment carrying one orientation tag
// into a JPEG, right after the SOI marker.
func withEXIFOrientation(t *testing.T, jpegData []byte, orientation uint16) []byte {
	t.Helper()

	tiff := new(bytes.Buffer)
	tiff.WriteString("II")                                  // little endian
	binary.Write(tiff, binary.LittleEndian, uint16(42))     // magic
	binary.Write(tiff, binary.LittleEndian, uint32(8))      // offset of IFD0
	binary.Write(tiff, binary.LittleEndian, uint16(1))      // one entry
	binary.Write(tiff, binary.LittleEndian, uint16(0x0112)) // Orientation
	binary.Write(tiff, binary.LittleEndian, uint16(3))      // SHORT
	binary.Write(tiff, binary.LittleEndian, uint32(1))      // count
	binary.Write(tiff, binary.LittleEndian, orientation)    // value, stored inline
	binary.Write(tiff, binary.LittleEndian, uint16(0))      // padding of the value field
	binary.Write(tiff, binary.LittleEndian, uint32(0))      // no next IFD

	payload := append([]byte("Exif\x00\x00"), tiff.Bytes()...)

	segment := []byte{0xFF, 0xE1}
	segment = binary.BigEndian.AppendUint16(segment, uint16(len(payload)+2))
	segment = append(segment, payload...)

	out := append([]byte{}, jpegData[:2]...) // SOI
	out = append(out, segment...)
	return append(out, jpegData[2:]...)
}

func TestOrientationFromEXIF(t *testing.T) {
	base := encodeJPEGBytes(t, noisyImage(16, 8), 80)

	if got := orientationFromEXIF(base); got != 1 {
		t.Errorf("a JPEG without EXIF reported orientation %d, want 1", got)
	}
	for _, want := range []uint16{3, 6, 8} {
		if got := orientationFromEXIF(withEXIFOrientation(t, base, want)); got != int(want) {
			t.Errorf("orientation = %d, want %d", got, want)
		}
	}
	if got := orientationFromEXIF([]byte("not a jpeg")); got != 1 {
		t.Errorf("garbage reported orientation %d, want 1", got)
	}
}

func TestPrepareAppliesEXIFOrientationWhenReencoding(t *testing.T) {
	// A landscape image tagged "rotate 90 clockwise" must come out portrait.
	base := encodeJPEGBytes(t, noisyImage(40, 20), 80)
	data := withEXIFOrientation(t, base, 6)

	result, err := Prepare(data, Options{MaxBytes: 10 << 20, ForceJPEG: true})
	if err != nil {
		t.Fatal(err)
	}
	if result.Width != 20 || result.Height != 40 {
		t.Errorf("result is %dx%d, want 20x40 — the EXIF rotation was not applied",
			result.Width, result.Height)
	}
}

func TestApplyOrientationRotates90Clockwise(t *testing.T) {
	// A 2x1 image: left pixel red, right pixel blue. Rotated 90° clockwise the
	// red pixel ends up on top.
	src := image.NewRGBA(image.Rect(0, 0, 2, 1))
	src.Set(0, 0, color.RGBA{R: 255, A: 255})
	src.Set(1, 0, color.RGBA{B: 255, A: 255})

	got := applyOrientation(src, 6)
	if got.Bounds().Dx() != 1 || got.Bounds().Dy() != 2 {
		t.Fatalf("bounds = %v, want 1x2", got.Bounds())
	}
	if r, _, _, _ := got.At(0, 0).RGBA(); r>>8 != 255 {
		t.Error("the red pixel should be at the top after a 90° clockwise rotation")
	}
	if _, _, b, _ := got.At(0, 1).RGBA(); b>>8 != 255 {
		t.Error("the blue pixel should be at the bottom after a 90° clockwise rotation")
	}
}

func TestApplyOrientationLeavesNormalImagesAlone(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 4, 2))
	for _, orientation := range []int{0, 1, 9} {
		if got := applyOrientation(src, orientation); got != image.Image(src) {
			t.Errorf("orientation %d should have returned the image untouched", orientation)
		}
	}
}
