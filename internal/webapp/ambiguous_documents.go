package webapp

import (
	"context"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// AmbiguousDocumentStore lists the learner's ambiguous Documents and resolves
// one to the Book they choose.
type AmbiguousDocumentStore interface {
	// ListAmbiguousDocuments lists the owner's undismissed pushed Documents with
	// no link that several of the owner's Books carry, each with those Books,
	// newest push first.
	ListAmbiguousDocuments(ctx context.Context, owner string) ([]domain.AmbiguousDocument, error)
	// ResolveAmbiguousDocument links an ambiguous Document to the Book the
	// owner chose as a confirmed link. domain.ErrNotFound refuses a Document
	// nobody pushed or that was dismissed, a digest fewer than two Books carry,
	// and a Book that does not carry it; domain.ErrDocumentAlreadyLinked refuses
	// a linked digest.
	ResolveAmbiguousDocument(ctx context.Context, owner, digest, bookID string) error
}

// ambiguousDocumentNotice and ambiguousDocumentRemedy are the copy an
// ambiguous row shows; the remedy is the spec's wording.
const (
	ambiguousDocumentNotice = "This document matches several of your Books"
	ambiguousDocumentRemedy = "reset this book's settings in KOReader (Book information → Reset settings) and open it again"
)

// AmbiguousDocumentsView is the ambiguous documents section of the Devices page.
type AmbiguousDocumentsView struct {
	Rows []AmbiguousDocumentRow
}

// AmbiguousDocumentRow is one ambiguous document and the Books that carry it.
type AmbiguousDocumentRow struct {
	UnlinkedDocumentRow
	Candidates []UnlinkedBookOption
}

func ambiguousDocumentsView(documents []domain.AmbiguousDocument, now time.Time) AmbiguousDocumentsView {
	view := AmbiguousDocumentsView{Rows: make([]AmbiguousDocumentRow, len(documents))}
	for i, document := range documents {
		row := AmbiguousDocumentRow{UnlinkedDocumentRow: unlinkedDocumentRow(document.UnlinkedDocument, now)}
		for _, candidate := range document.Candidates {
			row.Candidates = append(row.Candidates, UnlinkedBookOption{ID: candidate.BookID, Title: candidate.Title})
		}
		view.Rows[i] = row
	}
	return view
}
