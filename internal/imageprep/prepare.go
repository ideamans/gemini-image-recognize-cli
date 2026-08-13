// Package imageprep gets an image under a byte ceiling before it is sent to
// the API.
//
// The ladder is deliberately explicit rather than a solver: send the original
// untouched when it is already small enough and in a format the API accepts,
// otherwise re-encode to JPEG, and only then start halving the resolution. Each
// attempt is recorded so that `--dry-run` and `--format json` can show why an
// image arrived at the size it did.
package imageprep

import (
	"bytes"
	"fmt"
	"image"
	"image/jpeg"
	"strings"

	// Decoders. All are pure Go: the release builds with CGO_ENABLED=0 and
	// must run on a machine with no image libraries installed.
	_ "image/gif"
	_ "image/png"

	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/tiff"
	_ "golang.org/x/image/webp"
)

// Defaults for the ladder. MaxBytes counts the raw image, not the base64 the
// request carries — base64 adds about a third on top.
const (
	DefaultMaxBytes     int64 = 4 << 20 // 4 MiB
	DefaultMaxDimension       = 2048
	DefaultQuality            = 85
	DefaultMinDimension       = 320
	maxAttempts               = 24
)

// Options controls the ladder.
type Options struct {
	// MaxBytes is the ceiling for the bytes actually sent.
	MaxBytes int64
	// MaxDimension caps the longest side even when the image is already small
	// enough. 0 means no cap.
	MaxDimension int
	// Quality is the JPEG quality of the first re-encode attempt.
	Quality int
	// MinDimension is the floor the ladder will not go below; failing is
	// better than sending something unreadable.
	MinDimension int
	// ForceJPEG re-encodes even when the original would have been accepted
	// as is.
	ForceJPEG bool
}

// WithDefaults fills in zero values.
func (o Options) WithDefaults() Options {
	if o.MaxBytes <= 0 {
		o.MaxBytes = DefaultMaxBytes
	}
	if o.Quality <= 0 {
		o.Quality = DefaultQuality
	}
	if o.MinDimension <= 0 {
		o.MinDimension = DefaultMinDimension
	}
	return o
}

// Source describes the file as it was on disk.
type Source struct {
	Bytes    int64  `json:"bytes"`
	Format   string `json:"format"`
	MIMEType string `json:"mime_type"`
	Width    int    `json:"width"`
	Height   int    `json:"height"`
}

// Step is one attempt of the ladder.
type Step struct {
	Action   string `json:"action"`
	Width    int    `json:"width"`
	Height   int    `json:"height"`
	Quality  int    `json:"quality,omitempty"`
	Bytes    int64  `json:"bytes"`
	Accepted bool   `json:"accepted"`
}

// String renders a step for the human-readable dry run.
func (s Step) String() string {
	quality := ""
	if s.Quality > 0 {
		quality = fmt.Sprintf(" q%d", s.Quality)
	}
	verdict := "too large"
	if s.Accepted {
		verdict = "accepted"
	}
	return fmt.Sprintf("%s %dx%d%s -> %s (%s)", s.Action, s.Width, s.Height, quality, humanBytes(s.Bytes), verdict)
}

// Result is what will be sent.
type Result struct {
	Data     []byte `json:"-"`
	MIMEType string `json:"mime_type"`
	Bytes    int64  `json:"bytes"`
	Width    int    `json:"width"`
	Height   int    `json:"height"`
	Quality  int    `json:"quality,omitempty"`
	// Converted is false when the original bytes are sent untouched.
	Converted bool   `json:"converted"`
	Source    Source `json:"source"`
	Steps     []Step `json:"steps"`
}

// nativeMIME maps the decoded format name to the MIME type the Gemini API
// accepts for it. Formats absent from this map are always re-encoded.
var nativeMIME = map[string]string{
	"jpeg": "image/jpeg",
	"png":  "image/png",
	"webp": "image/webp",
	"heic": "image/heic",
	"heif": "image/heif",
}

// Prepare returns the bytes to send for one image.
func Prepare(data []byte, opts Options) (*Result, error) {
	opts = opts.WithDefaults()

	source, err := describe(data)
	if err != nil {
		return nil, err
	}

	mime, native := nativeMIME[source.Format]
	withinBytes := source.Bytes <= opts.MaxBytes
	withinDimension := opts.MaxDimension <= 0 || source.Width == 0 ||
		max(source.Width, source.Height) <= opts.MaxDimension

	if native && withinBytes && withinDimension && !opts.ForceJPEG {
		step := Step{Action: "as-is", Width: source.Width, Height: source.Height, Bytes: source.Bytes, Accepted: true}
		return &Result{
			Data:     data,
			MIMEType: mime,
			Bytes:    source.Bytes,
			Width:    source.Width,
			Height:   source.Height,
			Source:   source,
			Steps:    []Step{step},
		}, nil
	}

	// HEIC/HEIF cannot be decoded without a C library, so the only thing that
	// can be done with an oversized one is to say so precisely.
	if source.Format == "heic" || source.Format == "heif" {
		return nil, fmt.Errorf("%s is %s, over the %s limit, and HEIC/HEIF cannot be resized by this CLI (no pure-Go decoder exists); convert it first, e.g. `sips -s format jpeg in.heic --out out.jpg` or `magick in.heic out.jpg`",
			strings.ToUpper(source.Format), humanBytes(source.Bytes), humanBytes(opts.MaxBytes))
	}

	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("decode %s image: %w", source.Format, err)
	}
	// A JPEG's stored pixels are unrotated; the orientation lives in EXIF and
	// is lost the moment it is re-encoded. Apply it now or the model reads a
	// sideways photo.
	if source.Format == "jpeg" {
		img = applyOrientation(img, orientationFromEXIF(data))
	}

	bounds := img.Bounds()
	steps := make([]Step, 0, 8)
	var smallest *Step

	for _, attempt := range ladder(bounds.Dx(), bounds.Dy(), opts) {
		encoded, width, height, err := encodeJPEG(img, attempt.dimension, attempt.quality)
		if err != nil {
			return nil, err
		}
		size := int64(len(encoded))
		step := Step{Action: "jpeg", Width: width, Height: height, Quality: attempt.quality, Bytes: size}
		if size <= opts.MaxBytes {
			step.Accepted = true
			steps = append(steps, step)
			return &Result{
				Data:      encoded,
				MIMEType:  "image/jpeg",
				Bytes:     size,
				Width:     width,
				Height:    height,
				Quality:   attempt.quality,
				Converted: true,
				Source:    source,
				Steps:     steps,
			}, nil
		}
		steps = append(steps, step)
		if smallest == nil || size < smallest.Bytes {
			last := step
			smallest = &last
		}
	}

	detail := ""
	if smallest != nil {
		detail = fmt.Sprintf("; the smallest attempt was %s at %dx%d q%d",
			humanBytes(smallest.Bytes), smallest.Width, smallest.Height, smallest.Quality)
	}
	return nil, fmt.Errorf("could not get the image under %s without going below %dpx%s; raise --max-bytes or lower --min-dimension",
		humanBytes(opts.MaxBytes), opts.MinDimension, detail)
}

type attempt struct {
	dimension int
	quality   int
}

// ladder is the fixed sequence of (longest side, quality) pairs to try. Each
// rung drops the longest side to three quarters of the previous one, and every
// rung is tried at the requested quality before a lower one, because losing
// pixels costs less legible text than losing quality does.
func ladder(width, height int, opts Options) []attempt {
	longest := max(width, height)
	start := longest
	if opts.MaxDimension > 0 && start > opts.MaxDimension {
		start = opts.MaxDimension
	}
	if start < opts.MinDimension {
		start = min(longest, opts.MinDimension)
	}

	lower := opts.Quality - 25
	if lower < 45 {
		lower = 45
	}

	attempts := make([]attempt, 0, maxAttempts)
	dimension := start
	for len(attempts) < maxAttempts {
		attempts = append(attempts, attempt{dimension: dimension, quality: opts.Quality})
		if lower < opts.Quality {
			attempts = append(attempts, attempt{dimension: dimension, quality: lower})
		}
		if dimension <= opts.MinDimension {
			break
		}
		next := dimension * 3 / 4
		if next < opts.MinDimension {
			next = opts.MinDimension
		}
		dimension = next
	}
	return attempts
}

// describe reads the header only. A 200 MB TIFF should not be fully decoded
// just to learn that it is a TIFF.
func describe(data []byte) (Source, error) {
	source := Source{Bytes: int64(len(data))}
	if len(data) == 0 {
		return source, fmt.Errorf("the image is empty")
	}
	if brand, ok := sniffHEIF(data); ok {
		source.Format = brand
		source.MIMEType = nativeMIME[brand]
		return source, nil
	}
	config, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return source, fmt.Errorf("unrecognised image format: %w (supported: JPEG, PNG, WebP, GIF, TIFF, BMP, and HEIC/HEIF pass-through)", err)
	}
	source.Format = format
	source.MIMEType = mimeForFormat(format)
	source.Width = config.Width
	source.Height = config.Height
	return source, nil
}

func mimeForFormat(format string) string {
	if mime, ok := nativeMIME[format]; ok {
		return mime
	}
	return "image/" + format
}

// sniffHEIF recognises the ISO-BMFF container HEIC/HEIF use. They cannot be
// decoded here, but the API accepts them directly, so recognising one is what
// makes an iPhone photo work without conversion.
func sniffHEIF(data []byte) (string, bool) {
	if len(data) < 12 || string(data[4:8]) != "ftyp" {
		return "", false
	}
	switch string(data[8:12]) {
	case "heic", "heix", "hevc", "hevx":
		return "heic", true
	case "mif1", "msf1", "heim", "heis", "hevm", "hevs":
		return "heif", true
	}
	return "", false
}

func encodeJPEG(img image.Image, longest, quality int) ([]byte, int, int, error) {
	scaled := scaleToLongestSide(img, longest)
	flattened := flattenAlpha(scaled)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, flattened, &jpeg.Options{Quality: quality}); err != nil {
		return nil, 0, 0, fmt.Errorf("encode JPEG: %w", err)
	}
	bounds := flattened.Bounds()
	return buf.Bytes(), bounds.Dx(), bounds.Dy(), nil
}

func humanBytes(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MiB", float64(n)/float64(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KiB", float64(n)/float64(1<<10))
	default:
		return fmt.Sprintf("%d B", n)
	}
}

// HumanBytes formats a byte count for human-readable output.
func HumanBytes(n int64) string { return humanBytes(n) }
