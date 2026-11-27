package images

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"
)

// gradientJPEG returns a JPEG-encoded image of the given dimensions whose
// noise-like gradient makes the encoder produce a realistically large
// payload (flat images compress far better than real photos).
func gradientJPEG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{
				R: uint8((x * 7) % 256),
				G: uint8((y * 13) % 256),
				B: uint8((x + y) % 256),
				A: 255,
			})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatalf("encode test JPEG: %v", err)
	}
	return buf.Bytes()
}

// gradientPNG returns a PNG-encoded image with an alpha channel (JPEG
// output flattens it onto an opaque background).
func gradientPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.NRGBA{
				R: uint8((x * 7) % 256),
				G: uint8((y * 13) % 256),
				B: uint8((x + y) % 256),
				A: uint8(128 + (x+y)%128),
			})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode test PNG: %v", err)
	}
	return buf.Bytes()
}

func TestShrinkBase64_AlreadyFits(t *testing.T) {
	src := base64.StdEncoding.EncodeToString(gradientJPEG(t, 40, 40))
	out, err := ShrinkBase64(src, 10*1024*1024)
	if err != nil {
		t.Fatalf("ShrinkBase64() error: %v", err)
	}
	if out != src {
		t.Error("image already within budget must be returned unchanged")
	}
}

func TestShrinkBase64_FitsBudget(t *testing.T) {
	// ~280 KB binary → ~374 KB base64; budget 96 KB base64 (~72 KB binary).
	src := base64.StdEncoding.EncodeToString(gradientJPEG(t, 2400, 1600))
	if len(src) < 300*1024 {
		t.Fatalf("test fixture too small to exercise shrinking: %d bytes", len(src))
	}

	out, err := ShrinkBase64(src, 96*1024)
	if err != nil {
		t.Fatalf("ShrinkBase64() error: %v", err)
	}
	if len(out) > 96*1024 {
		t.Fatalf("shrunk to %d base64 bytes, want <= %d", len(out), 96*1024)
	}

	raw, err := base64.StdEncoding.DecodeString(out)
	if err != nil {
		t.Fatalf("shrunk output is not valid base64: %v", err)
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("shrunk output is not a valid JPEG: %v", err)
	}
	// The output must remain useful for vision input, not degenerate.
	if cfg.Width < 128 || cfg.Height < 64 {
		t.Fatalf("shrunk image degenerated to %dx%d", cfg.Width, cfg.Height)
	}
	if cfg.Width >= 2400 {
		t.Error("shrunk image should have reduced dimensions")
	}
}

func TestShrinkBase64_QualityOnlyKeepsDimensions(t *testing.T) {
	// Smooth photo: lowering JPEG quality alone must fit the budget without
	// touching dimensions (noisy gradients still halve dimensions instead).
	img := image.NewRGBA(image.Rect(0, 0, 800, 600))
	for y := 0; y < 600; y++ {
		for x := 0; x < 800; x++ {
			v := uint8((x + y) / 2)
			img.Set(x, y, color.RGBA{R: v, G: v, B: uint8(255 - int(v)/2), A: 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatalf("encode fixture: %v", err)
	}
	src := base64.StdEncoding.EncodeToString(buf.Bytes())

	out, err := ShrinkBase64(src, 48*1024)
	if err != nil {
		t.Fatalf("ShrinkBase64() error: %v", err)
	}
	if len(out) > 48*1024 {
		t.Fatalf("shrunk to %d base64 bytes, want <= %d", len(out), 48*1024)
	}
	raw, err := base64.StdEncoding.DecodeString(out)
	if err != nil {
		t.Fatalf("invalid base64: %v", err)
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("shrunk output is not a valid JPEG: %v", err)
	}
	if cfg.Width != 800 || cfg.Height != 600 {
		t.Fatalf("dimensions changed without need: %dx%d, want 800x600", cfg.Width, cfg.Height)
	}
}

func TestShrinkBase64_UndecodableReturnsOriginal(t *testing.T) {
	// WEBP cannot be decoded by the stdlib — the input must be passed
	// through untouched so the transport guard remains the final arbiter.
	webp := base64.StdEncoding.EncodeToString([]byte("RIFF\xff\xff\xff\xffWEBPVP8 fake-for-test"))
	out, err := ShrinkBase64(webp, 1024)
	if err != nil {
		t.Fatalf("ShrinkBase64() error: %v", err)
	}
	if out != webp {
		t.Error("undecodable image must be returned unchanged")
	}
}

func TestShrinkBase64_PNGWithAlphaFlattensToJPEG(t *testing.T) {
	pngBytes := gradientPNG(t, 1200, 800)
	src := base64.StdEncoding.EncodeToString(pngBytes)

	out, err := ShrinkBase64(src, 48*1024)
	if err != nil {
		t.Fatalf("ShrinkBase64() error: %v", err)
	}
	if len(out) > 48*1024 {
		t.Fatalf("shrunk to %d base64 bytes, want <= %d", len(out), 48*1024)
	}
	raw, err := base64.StdEncoding.DecodeString(out)
	if err != nil {
		t.Fatalf("invalid base64: %v", err)
	}
	if _, err := validateImageContent(raw); err != nil {
		t.Fatalf("shrunk output failed structural validation: %v", err)
	}
}
