package main

import (
	"context"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"

	"github.com/igormaneschy/aurelia/internal/bridge"
	"github.com/igormaneschy/aurelia/internal/ipc"
	"github.com/igormaneschy/aurelia/pkg/images"
)

// materializeUploadedImages copies chunk-uploaded images into <cwd>/uploads/
// before convertIPCImages consumes the temporary upload. This keeps the bytes
// the model sees available to the agent/user as a real workspace file too.
func materializeUploadedImages(ctx context.Context, cwd string, ipcImages []ipc.IPCImage, uploads *ipc.UploadManager) ([]copiedAttachment, error) {
	if uploads == nil || len(ipcImages) == 0 {
		return nil, nil
	}
	uploadsDir := filepath.Join(cwd, "uploads")
	if err := os.MkdirAll(uploadsDir, 0o750); err != nil {
		return nil, fmt.Errorf("create uploads dir: %w", err)
	}
	var copied []copiedAttachment
	var created []string
	for i, img := range ipcImages {
		if img.UploadID == "" {
			continue
		}
		upload, err := uploads.Get(img.UploadID)
		if err != nil {
			rollbackCreated(created)
			return nil, fmt.Errorf("image[%d]: upload: %w", i, err)
		}
		if upload.Kind != "image" {
			rollbackCreated(created)
			return nil, fmt.Errorf("image[%d]: upload kind %q is not an image", i, upload.Kind)
		}
		dest, err := uniqueUploadPath(uploadsDir, upload.Name)
		if err != nil {
			rollbackCreated(created)
			return nil, fmt.Errorf("image %s: %w", upload.Name, err)
		}
		n, err := copyFileNoFollow(ctx, upload.Path, dest, ipc.MaxAttachmentBytes)
		if err != nil {
			rollbackCreated(created)
			return nil, fmt.Errorf("image %s: %w", upload.Name, err)
		}
		created = append(created, dest)
		copied = append(copied, copiedAttachment{
			OriginalName: upload.Name,
			FinalName:    filepath.Base(dest),
			Size:         n,
		})
	}
	return copied, nil
}

// aggregateIPCImageSize returns the total byte size of all path-based and
// inline images in the slice, reading file sizes via Lstat (not full reads).
// Paths that are symlinks or non-regular files are reported as errors;
// the caller must not proceed with them.
func aggregateIPCImageSize(ipcImages []ipc.IPCImage) (int, error) {
	var total int
	for _, img := range ipcImages {
		if img.Path != "" {
			fi, err := os.Lstat(img.Path)
			if err != nil {
				return 0, fmt.Errorf("image %s: %w", img.Path, err)
			}
			if fi.Mode()&os.ModeSymlink != 0 {
				return 0, fmt.Errorf("image %s: %w", img.Path, images.ErrSymlinkRejected)
			}
			if !fi.Mode().IsRegular() {
				return 0, fmt.Errorf("image %s: not a regular file", img.Path)
			}
			total += int(fi.Size())
		}
		// Inline Data is already in memory — count its raw bytes.
		// (The base64 data size is a loose proxy for decoded image size,
		// but we use raw string length to be consistent with IPC validation.)
		total += len(img.Data)
	}
	return total, nil
}

// convertIPCImages converts IPCImage slice to bridge.ImageAttachment slice.
// Path images are read with TOCTOU-safe validation; inline base64 data is used
// directly; chunked uploads are read from the daemon temp dir and removed.
// Aggregate size is checked before any file is fully read.
func convertIPCImages(ipcImages []ipc.IPCImage, maxBytes int, uploads *ipc.UploadManager) ([]bridge.ImageAttachment, error) {
	if len(ipcImages) == 0 {
		return nil, nil
	}

	if maxBytes <= 0 {
		maxBytes = images.DefaultMaxBytes
	}

	aggSize, err := aggregateIPCImageSize(ipcImages)
	if err != nil {
		return nil, fmt.Errorf("image check: %w", err)
	}
	if aggSize > ipc.MaxTotalImageBytes {
		return nil, fmt.Errorf("total image size %d bytes exceeds %d byte limit",
			aggSize, ipc.MaxTotalImageBytes)
	}

	var attachments []bridge.ImageAttachment
	var uploadBytes int64
	for i, img := range ipcImages {
		switch {
		case img.UploadID != "":
			if uploads == nil {
				return nil, fmt.Errorf("image[%d]: chunked uploads unavailable", i)
			}
			upload, err := uploads.Take(img.UploadID)
			if err != nil {
				return nil, fmt.Errorf("image[%d]: upload: %w", i, err)
			}
			uploadBytes += upload.Size
			if uploadBytes > ipc.MaxTotalImageBytes {
				_ = os.Remove(upload.Path)
				return nil, fmt.Errorf("total uploaded image size %d bytes exceeds %d byte limit",
					uploadBytes, ipc.MaxTotalImageBytes)
			}
			if upload.Kind != "image" {
				_ = os.Remove(upload.Path)
				return nil, fmt.Errorf("image[%d]: upload kind %q is not an image", i, upload.Kind)
			}
			data, mimeType, readErr := images.ReadImageSafely(upload.Path, maxBytes)
			_ = os.Remove(upload.Path)
			if readErr != nil {
				return nil, fmt.Errorf("image[%d]: %w", i, readErr)
			}
			attachments = append(attachments, bridge.ImageAttachment{
				Data:      base64.StdEncoding.EncodeToString(data),
				MediaType: mimeType,
			})
		case img.Path != "":
			// ReadImageSafely opens with O_NOFOLLOW, validates structure via
			// image decode, and reads from the same fd. MIME is detected from
			// content; the client-supplied MediaType is ignored.
			data, mimeType, err := images.ReadImageSafely(img.Path, maxBytes)
			if err != nil {
				return nil, fmt.Errorf("image[%d]: %w", i, err)
			}
			encoded := base64.StdEncoding.EncodeToString(data)
			attachments = append(attachments, bridge.ImageAttachment{
				Path:      img.Path,
				Data:      encoded,
				MediaType: mimeType,
			})
		case img.Data != "":
			attachments = append(attachments, bridge.ImageAttachment{
				Data:      img.Data,
				MediaType: img.MediaType,
			})
		}
	}
	return attachments, nil
}
