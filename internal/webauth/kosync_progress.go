package webauth

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"strconv"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// maxKosyncBody caps a progress push. KOReader's body is a few hundred bytes;
// the cap leaves room for the bounded metadata and nothing more.
const maxKosyncBody = 16 << 10

// KosyncProgressStore records and reads the progress KOReader pushes. It is
// separate from auth.DeviceStore: it holds Document progress, not credentials.
type KosyncProgressStore interface {
	// RecordKosyncPush stores the push as the owner's progress for its Document
	// digest on behalf of the Device. Last write wins.
	RecordKosyncPush(ctx context.Context, ownerID, deviceID string, push domain.KosyncPush, at time.Time) error
	// KosyncProgress returns the owner's last push for the Document digest, or
	// domain.ErrNotFound when none was pushed.
	KosyncProgress(ctx context.Context, ownerID, document string) (domain.KosyncProgress, error)
}

// The reference server's refusal bodies for a bad push.
var kosyncErrors = map[int]deviceError{
	domain.KosyncInvalidFields:       {Code: domain.KosyncInvalidFields, Message: "Invalid request"},
	domain.KosyncDocumentMissing:     {Code: domain.KosyncDocumentMissing, Message: "Field 'document' not provided."},
	domain.KosyncDocumentNotServable: {Code: domain.KosyncDocumentNotServable, Message: "Field 'document' contains characters the read route cannot serve."},
}

type kosyncProgress struct {
	store    KosyncProgressStore
	resolver LookupResolver
	now      func() time.Time
}

// putProgress stores KOReader's push. A push is a signal only: it records the
// last progress for a Document digest and changes nothing else.
func (k kosyncProgress) putProgress(w http.ResponseWriter, r *http.Request) {
	identity, ok := DeviceFromContext(r.Context())
	if !ok {
		writeDeviceJSON(w, http.StatusUnauthorized, errUnauthorized)
		return
	}
	push, err := decodeKosyncPush(http.MaxBytesReader(w, r.Body, maxKosyncBody))
	if err == nil {
		err = push.Validate()
	}
	if err != nil {
		var refused *domain.KosyncError
		if !errors.As(err, &refused) {
			refused = &domain.KosyncError{Code: domain.KosyncInvalidFields}
		}
		writeDeviceJSON(w, http.StatusForbidden, kosyncErrors[refused.Code])
		return
	}
	at := k.now()
	if err := k.store.RecordKosyncPush(r.Context(), identity.OwnerID, identity.Device.ID, push, at); err != nil {
		log.Printf("kosync: record push: %v", err)
		writeDeviceJSON(w, http.StatusInternalServerError, errUnknown)
		return
	}
	// A push links a Book that carries the digest, so the document's Lookups
	// that waited for the link can resolve. Queueing is a cheap read when there
	// are none; a failure is logged and never fails the push.
	if k.resolver != nil {
		if err := k.resolver.EnqueueLookupResolution(r.Context(), identity.OwnerID, []string{push.Document}); err != nil {
			log.Printf("kosync: queue Lookup resolution: %v", err)
		}
	}
	writeDeviceJSON(w, http.StatusOK, struct {
		Document  string `json:"document"`
		Timestamp int64  `json:"timestamp"`
	}{push.Document, at.Unix()})
}

// getProgress answers the last push for the Document, or {} when there is none.
func (k kosyncProgress) getProgress(w http.ResponseWriter, r *http.Request) {
	identity, ok := DeviceFromContext(r.Context())
	if !ok {
		writeDeviceJSON(w, http.StatusUnauthorized, errUnauthorized)
		return
	}
	document := r.PathValue("document")
	// The reference server's get_progress refuses a document that is not a
	// valid key with 403 and error 2004; a digest that could never have been
	// pushed gets the same answer.
	if !domain.KosyncDocumentReadable(document) {
		writeDeviceJSON(w, http.StatusForbidden, kosyncErrors[domain.KosyncDocumentMissing])
		return
	}
	progress, err := k.store.KosyncProgress(r.Context(), identity.OwnerID, document)
	switch {
	case errors.Is(err, domain.ErrNotFound):
		writeDeviceJSON(w, http.StatusOK, struct{}{})
	case err != nil:
		log.Printf("kosync: read progress: %v", err)
		writeDeviceJSON(w, http.StatusInternalServerError, errUnknown)
	default:
		writeDeviceJSON(w, http.StatusOK, struct {
			Document   string  `json:"document"`
			Percentage float64 `json:"percentage"`
			Progress   string  `json:"progress"`
			Device     string  `json:"device"`
			DeviceID   string  `json:"device_id"`
			Timestamp  int64   `json:"timestamp"`
		}{progress.Document, progress.Percentage, progress.Progress, progress.Device, progress.DeviceID, progress.PushedAt.Unix()})
	}
}

// decodeKosyncPush reads KOReader's JSON body. A field of the wrong type is
// read as absent, so Validate reports it with the reference code.
func decodeKosyncPush(body io.Reader) (domain.KosyncPush, error) {
	var raw struct {
		Document   any            `json:"document"`
		Progress   any            `json:"progress"`
		Percentage any            `json:"percentage"`
		Device     any            `json:"device"`
		DeviceID   any            `json:"device_id"`
		Metadata   map[string]any `json:"metadata"`
	}
	if err := json.NewDecoder(body).Decode(&raw); err != nil {
		return domain.KosyncPush{}, &domain.KosyncError{Code: domain.KosyncInvalidFields}
	}
	push := domain.KosyncPush{Percentage: -1}
	push.Document = stringField(raw.Document)
	push.Progress = stringField(raw.Progress)
	push.Device = stringField(raw.Device)
	push.DeviceID = stringField(raw.DeviceID)
	switch v := raw.Percentage.(type) {
	case float64:
		push.Percentage = v
	case string:
		// The reference server applies Lua's tonumber, which reads numeric strings.
		if f, err := strconv.ParseFloat(v, 64); err == nil {
			push.Percentage = f
		}
	}
	for key, dst := range map[string]*string{"title": &push.Metadata.Title, "authors": &push.Metadata.Authors, "filename": &push.Metadata.Filename} {
		value, present := raw.Metadata[key]
		if !present || value == nil {
			continue
		}
		text, isString := value.(string)
		if !isString {
			return domain.KosyncPush{}, &domain.KosyncError{Code: domain.KosyncInvalidFields}
		}
		*dst = text
	}
	return push, nil
}

// stringField is v when it is a JSON string and "" otherwise.
func stringField(v any) string {
	if text, ok := v.(string); ok {
		return text
	}
	return ""
}
