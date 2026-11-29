package webauth

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// maxHighlightsBody caps a Highlight batch. It is the same cap as a Lookup batch;
// a batch of long Highlights is split by the plugin.
const maxHighlightsBody = 1 << 20

// HighlightStore records the Highlights the KOReader plugin sends. It is
// separate from auth.DeviceStore: it holds the learner's Highlights, not
// credentials.
type HighlightStore interface {
	// RecordHighlights stores the batch's Highlights under the owner's Document
	// digests on behalf of the Device and counts the stored and removed ones.
	RecordHighlights(ctx context.Context, ownerID, deviceID string, batch domain.HighlightBatch, at time.Time) (domain.HighlightReceipt, error)
}

var (
	errHighlightsInvalid  = deviceError{Code: domain.KosyncInvalidFields, Message: "Invalid highlight batch."}
	errHighlightsTooLarge = deviceError{Code: domain.KosyncInvalidFields, Message: "Highlight batch too large."}
)

type koreaderHighlights struct {
	store HighlightStore
	now   func() time.Time
}

// postHighlights stores a batch of Highlights. A Highlight is a signal only: it
// is kept under its Document digest and changes nothing else.
func (k koreaderHighlights) postHighlights(w http.ResponseWriter, r *http.Request) {
	identity, ok := DeviceFromContext(r.Context())
	if !ok {
		writeDeviceJSON(w, http.StatusUnauthorized, errUnauthorized)
		return
	}
	var wire struct {
		Documents []struct {
			Digest  string `json:"digest"`
			Title   string `json:"title"`
			Authors string `json:"authors"`
		} `json:"documents"`
		Upserts []struct {
			Digest     string `json:"digest"`
			Key        string `json:"key"`
			CreatedAt  string `json:"created_at"`
			UpdatedAt  string `json:"updated_at"`
			Pos0       string `json:"pos0"`
			Pos1       string `json:"pos1"`
			Text       string `json:"text"`
			TextEdited bool   `json:"text_edited"`
			Note       string `json:"note"`
			Chapter    string `json:"chapter"`
			Drawer     string `json:"drawer"`
			Color      string `json:"color"`
		} `json:"upserts"`
		Deletes []struct {
			Digest string `json:"digest"`
			Key    string `json:"key"`
		} `json:"deletes"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxHighlightsBody)).Decode(&wire); err != nil {
		if tooLarge, ok := errors.AsType[*http.MaxBytesError](err); ok && tooLarge != nil {
			writeDeviceJSON(w, http.StatusRequestEntityTooLarge, errHighlightsTooLarge)
			return
		}
		writeDeviceJSON(w, http.StatusBadRequest, errHighlightsInvalid)
		return
	}
	var batch domain.HighlightBatch
	for _, d := range wire.Documents {
		batch.Documents = append(batch.Documents, domain.PluginDocument{Digest: d.Digest, Title: d.Title, Authors: d.Authors})
	}
	for _, u := range wire.Upserts {
		created, createdErr := time.Parse(time.RFC3339, u.CreatedAt)
		updated, updatedErr := time.Parse(time.RFC3339, u.UpdatedAt)
		if createdErr != nil || updatedErr != nil {
			writeDeviceJSON(w, http.StatusBadRequest, errHighlightsInvalid)
			return
		}
		batch.Upserts = append(batch.Upserts, domain.Highlight{
			Digest: u.Digest, Key: u.Key, CreatedAt: created.UTC(), UpdatedAt: updated.UTC(),
			Pos0: u.Pos0, Pos1: u.Pos1, Text: u.Text, TextEdited: u.TextEdited,
			Note: u.Note, Chapter: u.Chapter, Drawer: u.Drawer, Color: u.Color,
		})
	}
	for _, d := range wire.Deletes {
		batch.Deletes = append(batch.Deletes, domain.HighlightDelete{Digest: d.Digest, Key: d.Key})
	}
	if err := batch.Validate(); err != nil {
		writeDeviceJSON(w, http.StatusBadRequest, errHighlightsInvalid)
		return
	}
	receipt, err := k.store.RecordHighlights(r.Context(), identity.OwnerID, identity.Device.ID, batch, k.now())
	if err != nil {
		log.Printf("koreader: record highlights: %v", err)
		writeDeviceJSON(w, http.StatusInternalServerError, errUnknown)
		return
	}
	writeDeviceJSON(w, http.StatusOK, struct {
		Upserted int `json:"upserted"`
		Deleted  int `json:"deleted"`
	}{receipt.Upserted, receipt.Deleted})
}
