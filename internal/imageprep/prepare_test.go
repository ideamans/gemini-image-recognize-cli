package imageprep

import (
	"bytes"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"math/rand"
	"testing"
)

// noisyImage is deliberately incompressible: a flat gradient would encode to a
// few kilobytes at any size, so the ladder would never take a second step and
// the test would prove nothing.
func noisyImage(width, height int) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	random := rand.New(rand.NewSource(1))
	for y := range height {
		for x := range width {
			img.Set(x, y, color.RGBA{
				R: uint8(random.Intn(256)),
				G: uint8(random.Intn(256)),
				B: uint8(random.Intn(256)),
				A: 255,
			})
		}
	}
	return img
}

func encodePNG(t *testing.T, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func encodeJPEGBytes(t *testing.T, img image.Image, quality int) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: quality}); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestPreparePassesThroughWhenAlreadySmallEnough(t *testing.T) {
	data := encodeJPEGBytes(t, noisyImage(64, 48), 80)

	result, err := Prepare(data, Options{MaxBytes: 1 << 20})
	if err != nil {
		t.Fatal(err)
	}
	if result.Converted {
		t.Error("a small JPEG should be sent untouched")
	}
	if !bytes.Equal(result.Data, data) {
		t.Error("pass-through must not alter the bytes")
	}
	if result.MIMEType != "image/jpeg" {
		t.Errorf("mime = %q, want image/jpeg", result.MIMEType)
	}
	if len(result.Steps) != 1 || result.Steps[0].Action != "as-is" {
		t.Errorf("steps = %v, want a single as-is step", result.Steps)
	}
}

func TestPrepareResizesUntilItFits(t *testing.T) {
	data := encodePNG(t, noisyImage(1200, 900))

	const ceiling = 40 << 10
	result, err := Prepare(data, Options{MaxBytes: ceiling, MaxDimension: 1024})
	if err != nil {
		t.Fatal(err)
	}
	if !result.Converted {
		t.Error("an oversized PNG must be re-encoded")
	}
	if result.Bytes > ceiling {
		t.Errorf("result is %d bytes, over the %d ceiling", result.Bytes, ceiling)
	}
	if result.MIMEType != "image/jpeg" {
		t.Errorf("mime = %q, want image/jpeg", result.MIMEType)
	}
	if max(result.Width, result.Height) > 1024 {
		t.Errorf("result is %dx%d, over the 1024 cap", result.Width, result.Height)
	}
	if len(result.Steps) < 2 {
		t.Errorf("expected the ladder to take more than one step, got %v", result.Steps)
	}
	last := result.Steps[len(result.Steps)-1]
	if !last.Accepted {
		t.Error("the last step must be the accepted one")
	}
	for _, step := range result.Steps[:len(result.Steps)-1] {
		if step.Accepted {
			t.Error("only the last step may be marked accepted")
		}
	}
	if result.Source.Format != "png" || result.Source.Width != 1200 {
		t.Errorf("source = %+v, want the original png dimensions", result.Source)
	}
}

func TestPrepareCapsDimensionEvenWhenSmallEnough(t *testing.T) {
	data := encodeJPEGBytes(t, noisyImage(4000, 200), 40)

	result, err := Prepare(data, Options{MaxBytes: 10 << 20, MaxDimension: 512})
	if err != nil {
		t.Fatal(err)
	}
	if !result.Converted {
		t.Fatal("an over-wide image must be resized even when its byte size is fine")
	}
	if result.Width != 512 {
		t.Errorf("width = %d, want 512", result.Width)
	}
	if result.Height != 26 {
		t.Errorf("height = %d, want the aspect ratio preserved", result.Height)
	}
}

func TestPrepareConvertsFormatsTheAPIDoesNotAccept(t *testing.T) {
	var buf bytes.Buffer
	if err := gif.Encode(&buf, noisyImage(80, 60), nil); err != nil {
		t.Fatal(err)
	}

	result, err := Prepare(buf.Bytes(), Options{MaxBytes: 10 << 20})
	if err != nil {
		t.Fatal(err)
	}
	if !result.Converted || result.MIMEType != "image/jpeg" {
		t.Errorf("a GIF must be converted to JPEG, got converted=%v mime=%s", result.Converted, result.MIMEType)
	}
}

func TestPrepareForceJPEGReencodesAnAcceptableImage(t *testing.T) {
	data := encodeJPEGBytes(t, noisyImage(64, 48), 80)

	result, err := Prepare(data, Options{MaxBytes: 1 << 20, ForceJPEG: true})
	if err != nil {
		t.Fatal(err)
	}
	if !result.Converted {
		t.Error("--force-jpeg must re-encode even an acceptable image")
	}
}

func TestPrepareFlattensTransparencyOntoWhite(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 8, 8)) // fully transparent
	result, err := Prepare(encodePNG(t, img), Options{MaxBytes: 1 << 20, ForceJPEG: true})
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := jpeg.Decode(bytes.NewReader(result.Data))
	if err != nil {
		t.Fatal(err)
	}
	r, g, b, _ := decoded.At(4, 4).RGBA()
	if r>>8 < 250 || g>>8 < 250 || b>>8 < 250 {
		t.Errorf("transparent pixels became rgb(%d,%d,%d); they must flatten onto white, not black", r>>8, g>>8, b>>8)
	}
}

func TestPrepareFailsRatherThanShrinkingBelowTheFloor(t *testing.T) {
	data := encodePNG(t, noisyImage(800, 800))

	_, err := Prepare(data, Options{MaxBytes: 512, MinDimension: 320})
	if err == nil {
		t.Fatal("expected an error when the ceiling cannot be met")
	}
	if !bytes.Contains([]byte(err.Error()), []byte("--max-bytes")) {
		t.Errorf("the error should name the flag that fixes it, got: %v", err)
	}
}

func TestPrepareRejectsSomethingThatIsNotAnImage(t *testing.T) {
	if _, err := Prepare([]byte("this is not an image"), Options{}); err == nil {
		t.Fatal("expected an error for a non-image")
	}
	if _, err := Prepare(nil, Options{}); err == nil {
		t.Fatal("expected an error for an empty file")
	}
}

func TestPrepareRecognisesHEICWithoutDecodingIt(t *testing.T) {
	// A minimal ISO-BMFF header: size, "ftyp", brand.
	heic := append([]byte{0, 0, 0, 24}, []byte("ftypheic")...)
	heic = append(heic, make([]byte, 64)...)

	result, err := Prepare(heic, Options{MaxBytes: 1 << 20})
	if err != nil {
		t.Fatal(err)
	}
	if result.MIMEType != "image/heic" || result.Converted {
		t.Errorf("HEIC under the ceiling must pass through, got mime=%s converted=%v", result.MIMEType, result.Converted)
	}

	_, err = Prepare(heic, Options{MaxBytes: 8})
	if err == nil {
		t.Fatal("an oversized HEIC must fail with an explanation, not silently succeed")
	}
	if !bytes.Contains([]byte(err.Error()), []byte("sips")) {
		t.Errorf("the error should name a way out, got: %v", err)
	}
}

func TestLadderDescendsToTheFloorAndStops(t *testing.T) {
	steps := ladder(4000, 3000, Options{MaxDimension: 2048, Quality: 85, MinDimension: 320})
	if steps[0].dimension != 2048 || steps[0].quality != 85 {
		t.Errorf("first rung = %+v, want 2048 at q85", steps[0])
	}
	last := steps[len(steps)-1]
	if last.dimension != 320 {
		t.Errorf("last rung = %+v, want the floor", last)
	}
	for i := 1; i < len(steps); i++ {
		if steps[i].dimension > steps[i-1].dimension {
			t.Fatalf("the ladder went back up at %d: %v", i, steps)
		}
	}
}
