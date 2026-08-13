# The image pipeline

What happens to a file between the disk and the API. Everything here is
observable: run any command with `--dry-run`, or read `.image` in
`--format json`.

## The ladder

1. **Read the header** to learn the format and the pixel dimensions. Nothing is
   decoded yet — a 200 MB TIFF is not unpacked just to find out it is a TIFF.
2. **Send it untouched** when all three hold: the format is one the API accepts
   (JPEG, PNG, WebP, HEIC, HEIF), the file is at or under `--max-bytes`, and the
   longest side is at or under `--max-dimension`. This is the common case for
   screenshots and web images, and it is why PNG text stays crisp.
3. **Otherwise re-encode to JPEG**, longest side capped at `--max-dimension`, at
   `--quality`. If that is still over `--max-bytes`, try the same size at a
   lower quality, then drop the longest side to three quarters and repeat, down
   to `--min-dimension`.
4. **Fail** rather than shrink below `--min-dimension`. An image too small to
   read is worse than an error, because it produces a confident, wrong index
   entry.

Resolution is given up before quality on each rung, because losing pixels costs
less legible text than JPEG artefacts do.

```
$ gemini-image-recognize recognize poster.png --max-bytes 60KB --max-dimension 1024 --dry-run
source: png 922x1408 251.0 KiB
send:   image/jpeg 503x768 58.7 KiB
  step: jpeg 671x1024 q85 -> 147.6 KiB (too large)
  step: jpeg 671x1024 q60 -> 93.3 KiB (too large)
  step: jpeg 503x768 q85 -> 94.1 KiB (too large)
  step: jpeg 503x768 q60 -> 58.7 KiB (accepted)
```

## Defaults, and when to move them

| Flag | Default | Move it when |
| --- | --- | --- |
| `--max-bytes` | `4MiB` | Rarely. It is well under the API's request ceiling and leaves room for base64. |
| `--max-dimension` | `2048` | Raise it for dense documents where small print matters; `0` disables the cap. Lower it to cut cost — Gemini tiles images, so fewer pixels means fewer input tokens. |
| `--quality` | `85` | Lower for photographs, never for text. |
| `--min-dimension` | `320` | Lower only if you would rather have a vague answer than an error. |
| `--force-jpeg` | off | When you want every request identical in format regardless of what came in. |

**`--max-bytes` counts the raw image, not the request.** The image travels
base64-encoded, which adds about a third; 4 MiB of JPEG is about 5.3 MiB on the
wire.

## Formats

| Format | Handling |
| --- | --- |
| JPEG, PNG, WebP | sent untouched when they fit, otherwise re-encoded to JPEG |
| HEIC, HEIF | **pass-through only** — the API accepts them, but this CLI cannot decode them (no pure-Go decoder exists), so an oversized one is an error naming `sips` / `magick` |
| GIF, TIFF, BMP | always re-encoded to JPEG; the API does not accept them directly |
| animated GIF | the first frame only |
| anything else | `unrecognised image format` |

An oversized HEIC is the one case with no automatic way out. Convert it first:

```bash
sips -s format jpeg photo.heic --out photo.jpg      # macOS
magick photo.heic photo.jpg                         # ImageMagick
```

## Two things that are done for you

- **EXIF orientation is applied when re-encoding.** A phone photo stores its
  pixels sideways and a rotation flag next to them; the flag is lost the moment
  the image is re-encoded. Without this a portrait photo reaches the model on its
  side, and the description reads like it. Pass-through images keep their EXIF
  and the API applies it.
- **Transparency is flattened onto white.** JPEG has no alpha channel, and a
  transparent PNG encoded naively goes black exactly where the background was —
  which turns a logo into a silhouette.

## Reading images from stdin

`-` as the path reads the image from stdin, which is how to describe something
that never touches the disk:

```bash
curl -fsSL https://example.com/photo.jpg | gemini-image-recognize recognize -
```

Stdin cannot be both the image and `--files-from -`, and the CLI says so rather
than reading half of each.
