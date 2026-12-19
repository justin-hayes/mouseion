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
	// no link that several of the owner's Books carry, each with those Books, or
	// that statistics report under several titles, newest push first.
	ListAmbiguousDocuments(ctx context.Context, owner string) ([]domain.AmbiguousDocument, error)
	// ResolveAmbiguousDocument links an ambiguous Document to the Book the
	// owner chose as a confirmed link: one of the Books that carry it, or for a
	// digest statistics report under several titles, any Book in their Reading.
	// domain.ErrNotFound refuses a Document nobody pushed or that was dismissed,
	// a digest that is ambiguous neither way, and a Book that is not a valid
	// choice; domain.ErrDocumentAlreadyLinked refuses a linked digest.
	ResolveAmbiguousDocument(ctx context.Context, owner, digest, bookID string) error
}

// ambiguousDocumentNotice and ambiguousDocumentRemedy are the copy an
// ambiguous row shows; the remedy is the spec's wording.
const (
	ambiguousDocumentNotice = "This document matches several of your Books"
	ambiguousDocumentRemedy = "reset this book's settings in KOReader (long-press the book file, choose Reset, and keep document settings ticked) and open it again"
)

// AmbiguousDocumentsView is the ambiguous documents section of the Devices page.
type AmbiguousDocumentsView struct {
	Rows []AmbiguousDocumentRow
}

// AmbiguousDocumentRow is one ambiguous document and the Books the learner
// chooses from: the Books that carry it, or for a document statistics report
// under several titles (TitleAmbiguous) every Book in their Reading, with the
// Titles recorded.
type AmbiguousDocumentRow struct {
	UnlinkedDocumentRow
	Candidates     []UnlinkedBookOption
	TitleAmbiguous bool
	Titles         []string
}

// ambiguousDocumentsView builds the section. books are the Books in the
// learner's Reading, offered for a document reported under several titles.
func ambiguousDocumentsView(documents []domain.AmbiguousDocument, books []domain.MyBook, now time.Time) AmbiguousDocumentsView {
	view := AmbiguousDocumentsView{Rows: make([]AmbiguousDocumentRow, len(documents))}
	for i, document := range documents {
		row := AmbiguousDocumentRow{
			UnlinkedDocumentRow: unlinkedDocumentRow(document.UnlinkedDocument, now),
			TitleAmbiguous:      document.TitleAmbiguous, Titles: document.Titles,
		}
		for _, candidate := range document.Candidates {
			row.Candidates = append(row.Candidates, UnlinkedBookOption{ID: candidate.BookID, Title: candidate.Title})
		}
		if document.TitleAmbiguous {
			for _, book := range books {
				row.Candidates = append(row.Candidates, UnlinkedBookOption{ID: book.Book.ID, Title: myBookDisplayTitle(book)})
			}
		}
		view.Rows[i] = row
	}
	return view
}
