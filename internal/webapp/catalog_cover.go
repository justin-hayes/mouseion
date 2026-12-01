package webapp

import (
	"bytes"
	"net/http"
	"strings"
	"time"
)

// serveCoverImage writes a retained cover after the owner-scoped read: a
// private revalidated response with a content-hash validator.
func serveCoverImage(w http.ResponseWriter, r *http.Request, name, mediaType, contentHash string, image []byte) {
	etag := `"` + strings.ReplaceAll(contentHash, `"`, "") + `"`
	w.Header().Set("Cache-Control", "private, no-cache")
	w.Header().Set("ETag", etag)
	w.Header().Set("Content-Type", mediaType)
	if strings.TrimSpace(r.Header.Get("If-None-Match")) == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(image))
}
