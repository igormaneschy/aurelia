package images

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
)

// shrinkMinEdge is the smallest output edge the resampler will produce.
// Below this the image stops being useful for vision input, so shrinking
// stops and the caller falls back to the transport guard's error.
const shrinkMinEdge = 96

// maxShrinkPixels bounds the decoded pixel count (40 MP) before a full
// decode: a small compressed PNG can expand to gigabytes of pixels, and
// images beyond this size are re-encoded by the sender, not by us.
const maxShrinkPixels = 40 << 20

// shrinkQualities are the JPEG quality levels tried for one size step,
// from best to worst. Dimensions halve after the last level still fails.
var shrinkQualities = []int{85, 70, 55, 40, 25}

// ShrinkBase64 re-encodes a base64 image so its base64 encoding is at most
// maxBase64Len bytes, lowering JPEG quality and halving dimensions as
// needed. Inputs that already fit are returned unchanged, as are formats
// that cannot be safely re-encoded here (WEBP has no stdlib decoder; very
// large images skip the decode) — the transport size guard remains the
// final arbiter for those.
//
// Output is always JPEG: photos stay faithful and PNG transparency is
// flattened onto an opaque background, which is fine for vision input.
func ShrinkBase64(data string, maxBase64Len int) (string, error) {
	if maxBase64Len <= 0 || len(data) <= maxBase64Len {
		return data, nil
	}
	binaryBudget := maxBase64Len / 4 * 3 // base64 inflates by 4/3

	raw, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		return data, fmt.Errorf("decode base64 image: %w", err)
	}
	src, err := decodeForShrink(raw)
	if err != nil {
		return data, nil
	}

	// Best quality at the original size.
	for _, q := range shrinkQualities {
		encoded, err := encodeJPEG(src, q)
		if err != nil {
			return data, fmt.Errorf("re-encode image: %w", err)
		}
		if len(encoded) <= binaryBudget {
			return base64.StdEncoding.EncodeToString(encoded), nil
		}
	}

	// Quality alone was not enough — halve dimensions and retry from the
	// best quality until the image fits or degenerates.
	width, height := src.Bounds().Dx(), src.Bounds().Dy()
	for width > shrinkMinEdge && height > shrinkMinEdge {
		width, height = width/2, height/2
		if width < shrinkMinEdge {
			width = shrinkMinEdge
		}
		if height < shrinkMinEdge {
			height = shrinkMinEdge
		}
		for _, q := range shrinkQualities {
			encoded, err := encodeJPEG(resampleBox(src, width, height), q)
			if err != nil {
				return data, fmt.Errorf("re-encode image: %w", err)
			}
			if len(encoded) <= binaryBudget {
				return base64.StdEncoding.EncodeToString(encoded), nil
			}
		}
	}
	return data, nil
}

// decodeForShrink decodes raw image bytes into an opaque image ready for
// JPEG re-encoding. WEBP has no stdlib decoder and pixel counts beyond
// maxShrinkPixels are refused — both surface as errors so the caller
// passes the original through unchanged.
func decodeForShrink(raw []byte) (image.Image, error) {
	if len(raw) >= 12 && string(raw[:4]) == "RIFF" && string(raw[8:12]) == "WEBP" {
		return nil, fmt.Errorf("WEBP cannot be re-encoded by the stdlib")
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("read image header: %w", err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width*cfg.Height > maxShrinkPixels {
		return nil, fmt.Errorf("image %dx%d exceeds the re-encode pixel budget", cfg.Width, cfg.Height)
	}

	img := decodeAny(raw)
	switch v := img.(type) {
	case nil:
		return nil, fmt.Errorf("unsupported image format")
	case *image.YCbCr, *image.Gray, *image.CMYK:
		// JPEG-family decoders produce opaque images; encode as-is.
		return v, nil
	default:
		return flattenOntoWhite(v), nil
	}
}

// decodeAny tries the stdlib decoders, returning nil when none match.
func decodeAny(raw []byte) image.Image {
	if img, err := jpeg.Decode(bytes.NewReader(raw)); err == nil {
		return img
	}
	if img, err := png.Decode(bytes.NewReader(raw)); err == nil {
		return img
	}
	if img, err := gif.Decode(bytes.NewReader(raw)); err == nil {
		return img
	}
	return nil
}

// flattenOntoWhite renders src onto an opaque white canvas so PNG/GIF
// alpha never turns black in the JPEG output.
func flattenOntoWhite(src image.Image) *image.RGBA {
	bounds := src.Bounds()
	flat := image.NewRGBA(image.Rect(0, 0, bounds.Dx(), bounds.Dy()))
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			r, g, b, a := src.At(x, y).RGBA()
			switch a {
			case 0xffff:
				flat.SetRGBA(x-bounds.Min.X, y-bounds.Min.Y, color.RGBA{
					R: uint8(r >> 8), G: uint8(g >> 8), B: uint8(b >> 8), A: 255,
				})
			case 0:
				flat.SetRGBA(x-bounds.Min.X, y-bounds.Min.Y, color.RGBA{R: 255, G: 255, B: 255, A: 255})
			default:
				// Composite onto white: out = src*a + 255*(1-a).
				fa := float64(a) / 0xffff
				flat.SetRGBA(x-bounds.Min.X, y-bounds.Min.Y, color.RGBA{
					R: uint8(255 - fa*float64(255-(r>>8))),
					G: uint8(255 - fa*float64(255-(g>>8))),
					B: uint8(255 - fa*float64(255-(b>>8))),
					A: 255,
				})
			}
		}
	}
	return flat
}

// encodeJPEG renders src as JPEG with the given quality. src is expected
// opaque (see decodeForShrink / resampleBox invariants).
func encodeJPEG(src image.Image, quality int) ([]byte, error) {
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, src, &jpeg.Options{Quality: quality}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// resampleBox downscales src to width×height with a box-average filter:
// every destination pixel is the mean of the source block it covers.
// Dependency-free and deterministic; adequate quality for vision input.
func resampleBox(src image.Image, width, height int) image.Image {
	if width < 1 || height < 1 {
		return src
	}
	bounds := src.Bounds()
	srcW, srcH := bounds.Dx(), bounds.Dy()
	if width >= srcW && height >= srcH {
		return src
	}
	dst := image.NewRGBA(image.Rect(0, 0, width, height))
	for dy := 0; dy < height; dy++ {
		sy0 := dy * srcH / height
		sy1 := (dy + 1) * srcH / height
		if sy1 <= sy0 {
			sy1 = sy0 + 1
		}
		for dx := 0; dx < width; dx++ {
			sx0 := dx * srcW / width
			sx1 := (dx + 1) * srcW / width
			if sx1 <= sx0 {
				sx1 = sx0 + 1
			}
			var r, g, b, a, n uint64
			for sy := sy0; sy < sy1; sy++ {
				for sx := sx0; sx < sx1; sx++ {
					cr, cg, cb, ca := src.At(bounds.Min.X+sx, bounds.Min.Y+sy).RGBA()
					r += uint64(cr)
					g += uint64(cg)
					b += uint64(cb)
					a += uint64(ca)
					n++
				}
			}
			dst.SetRGBA(dx, dy, color.RGBA{
				R: uint8(r / n >> 8),
				G: uint8(g / n >> 8),
				B: uint8(b / n >> 8),
				A: uint8(a / n >> 8),
			})
		}
	}
	return dst
}
