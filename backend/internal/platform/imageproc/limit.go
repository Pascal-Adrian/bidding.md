package imageproc

import "context"

// MaxConcurrent is how many images the whole process decodes at the same time, listing photos
// and profile photos together. A decoded image takes at most Limits.MaxDecodedBytes (90 MB
// for both callers), and turning a JPEG upright copies it once more, so uploads can use about
// 360 MB at most, however many arrive at once.
const MaxConcurrent = 2

// slots has one entry per image being decoded. It is shared by every caller on purpose: the
// memory budget belongs to the process, not to one module.
var slots = make(chan struct{}, MaxConcurrent)

// CleanLimited is Clean, run only when one of the MaxConcurrent slots is free. It waits for a
// slot and gives up with ctx's error if the request is cancelled meanwhile.
func CleanLimited(ctx context.Context, data []byte, info Info) ([]byte, Info, error) {
	select {
	case slots <- struct{}{}:
		defer func() { <-slots }()
	case <-ctx.Done():
		return nil, info, ctx.Err()
	}
	return Clean(data, info)
}
