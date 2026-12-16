package main

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/igormaneschy/aurelia/internal/ipc"
)

func TestMaterializeUploadedImagesSavesWorkspaceCopyBeforeConversion(t *testing.T) {
	var pngBuffer bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 1, 1))
	img.Set(0, 0, color.RGBA{R: 255, A: 255})
	if err := png.Encode(&pngBuffer, img); err != nil {
		t.Fatal(err)
	}
	png := pngBuffer.Bytes()
	dir := t.TempDir()
	uploads, err := ipc.NewUploadManager(filepath.Join(dir, "tmp"))
	if err != nil {
		t.Fatal(err)
	}
	id, err := uploads.Begin("foto.png", "image", "image/png", int64(len(png)))
	if err != nil {
		t.Fatal(err)
	}
	if err := uploads.WriteChunk(id, 1, png); err != nil {
		t.Fatal(err)
	}
	if _, err := uploads.Finish(id); err != nil {
		t.Fatal(err)
	}
	cwd := filepath.Join(dir, "workspace")
	msgImages := []ipc.IPCImage{{UploadID: id, MediaType: "image/png"}}
	copied, err := materializeUploadedImages(context.Background(), cwd, msgImages, uploads)
	if err != nil {
		t.Fatalf("materializeUploadedImages: %v", err)
	}
	if len(copied) != 1 || copied[0].FinalName != "foto.png" || copied[0].Size != int64(len(png)) {
		t.Fatalf("copied = %#v", copied)
	}
	saved, err := os.ReadFile(filepath.Join(cwd, "uploads", "foto.png"))
	if err != nil {
		t.Fatalf("read saved image: %v", err)
	}
	if string(saved) != string(png) {
		t.Fatal("saved image bytes differ from uploaded bytes")
	}
	// The upload remains available for convertIPCImages, which consumes it.
	converted, err := convertIPCImages(msgImages, 0, uploads)
	if err != nil || len(converted) != 1 {
		t.Fatalf("convertIPCImages = %#v err=%v", converted, err)
	}
	if _, err := uploads.Get(id); err == nil {
		t.Fatal("upload should have been consumed by convertIPCImages")
	}
}
