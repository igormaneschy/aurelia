package pipeline

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"strings"
	"testing"

	"github.com/igormaneschy/aurelia/internal/bridge"
)

// gradientJPEG builds a real (decodable) JPEG large enough to exceed the
// bridge budget, mirroring a full-resolution Telegram photo.
func gradientJPEG(t *testing.T, w, h int) string {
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
	return base64.StdEncoding.EncodeToString(buf.Bytes())
}

func oversizeFixtureRequest(t *testing.T) bridge.Request {
	t.Helper()
	img := gradientJPEG(t, 2400, 1600)
	return bridge.Request{
		Command: "query",
		Prompt:  "sim pode atualizar os valores na receita",
		Options: bridge.RequestOptions{
			SystemPrompt: strings.Repeat("S", 64*1024),
			Images: []bridge.ImageAttachment{
				{Data: img, MediaType: "image/jpeg"},
				{Data: img, MediaType: "image/jpeg"},
			},
		},
	}
}

func TestShrinkImagesToFit_ReducesPayloadUnderLimit(t *testing.T) {
	req := oversizeFixtureRequest(t)
	before, err := json.Marshal(req)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if len(before) <= bridge.MaxBridgeRequestBytes {
		t.Fatalf("fixture is not oversized: %d bytes", len(before))
	}

	shrinkImagesToFit(&req)

	after, err := json.Marshal(req)
	if err != nil {
		t.Fatalf("marshal after shrink: %v", err)
	}
	if len(after) > bridge.MaxBridgeRequestBytes {
		t.Fatalf("payload still %d bytes after shrinking, want <= %d", len(after), bridge.MaxBridgeRequestBytes)
	}
	// The images must survive shrinking (count preserved).
	if len(req.Options.Images) != 2 {
		t.Fatalf("images lost during shrinking: %d remain", len(req.Options.Images))
	}
	for i, img := range req.Options.Images {
		if img.Data == "" {
			t.Fatalf("image %d lost its data", i)
		}
	}
}

func TestShrinkImagesToFit_SmallRequestUntouched(t *testing.T) {
	req := bridge.Request{
		Command: "query",
		Prompt:  "hello",
		Options: bridge.RequestOptions{
			SystemPrompt: "tiny",
			Images: []bridge.ImageAttachment{
				{Data: base64.StdEncoding.EncodeToString([]byte("small-bytes")), MediaType: "image/jpeg"},
			},
		},
	}
	original := req.Options.Images[0].Data

	shrinkImagesToFit(&req)

	if req.Options.Images[0].Data != original {
		t.Error("image of an already-small request must be returned unchanged")
	}
}

func TestShrinkImagesToFit_NoImagesNoop(t *testing.T) {
	req := bridge.Request{Command: "query", Prompt: "text only"}
	before, err := json.Marshal(req)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	shrinkImagesToFit(&req)

	after, err := json.Marshal(req)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if string(before) != string(after) {
		t.Error("request without images must not be modified")
	}
}
