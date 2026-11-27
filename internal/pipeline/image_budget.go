package pipeline

import (
	"encoding/json"
	"log"

	"github.com/igormaneschy/aurelia/internal/bridge"
	"github.com/igormaneschy/aurelia/pkg/images"
)

// requestSizeHeadroom absorbs the difference between the estimated and the
// final JSON encoding of the request, so a shrunk payload always passes the
// bridge transport guard with margin to spare.
const requestSizeHeadroom = 8 * 1024

// shrinkImagesToFit downsamples inline image attachments until the
// serialized request fits within the bridge transport limit. Photos taken
// in Telegram commonly exceed the limit on their own; the model only needs
// a fraction of the pixels, so a box-average downscale keeps the image
// readable for vision while making the request deliverable.
//
// Images the stdlib cannot re-encode (e.g. WEBP) are left unchanged; the
// bridge guard's ErrRequestTooLarge remains the final, user-facing guard.
func shrinkImagesToFit(req *bridge.Request) {
	if req == nil || len(req.Options.Images) == 0 {
		return
	}
	budget := bridge.MaxBridgeRequestBytes - requestSizeHeadroom

	for attempt := 0; attempt < 4; attempt++ {
		payload, err := json.Marshal(req)
		if err != nil {
			// Execute surfaces the marshal error itself; nothing to shrink.
			return
		}
		if len(payload) <= budget {
			return
		}

		excess := len(payload) - budget
		if !shrinkOnce(req.Options.Images, excess) {
			log.Printf("pipeline: could not shrink image attachments enough to fit the bridge request limit (payload=%d limit=%d)", len(payload), bridge.MaxBridgeRequestBytes)
			return
		}
	}
}

// shrinkOnce trims the image attachments by the given excess bytes,
// distributing the cut proportionally to each image's current size. It
// reports whether the total base64 payload actually got smaller.
func shrinkOnce(attachments []bridge.ImageAttachment, excess int) bool {
	total := 0
	for _, img := range attachments {
		total += len(img.Data)
	}
	if total == 0 || excess <= 0 {
		return false
	}

	targetTotal := total - excess
	shrunkTotal := 0
	for i, img := range attachments {
		// Split the shared budget proportionally, floored at a small
		// minimum so a big image never starves the others entirely.
		share := (targetTotal*len(img.Data))/total - 1
		if share < 2*1024 {
			share = 2 * 1024
		}
		out, err := images.ShrinkBase64(img.Data, share)
		if err != nil {
			log.Printf("pipeline: shrinking image %d failed, keeping original: %v", i, err)
			out = img.Data
		}
		attachments[i].Data = out
		shrunkTotal += len(out)
	}
	return shrunkTotal < total
}
