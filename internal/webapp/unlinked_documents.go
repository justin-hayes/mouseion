package webapp

import (
	"context"
	"fmt"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// UnlinkedDocumentStore lists the learner's Unlinked documents and links one
// to a Book they choose.
type UnlinkedDocumentStore interface {
	// ListUnlinkedDocuments lists the owner's undismissed pushed Documents that
	// no Document link joins to a Book and that at most one of the owner's Books
	// carries, newest push first.
	ListUnlinkedDocuments(ctx context.Context, owner string) ([]domain.UnlinkedDocument, error)
	// LinkUnlinkedDocument links a pushed Document to a Book in the owner's
	// Reading as a confirmed link. domain.ErrNotFound refuses a Document nobody
	// pushed or that was dismissed and a Book outside the owner's Reading;
	// domain.ErrDocumentAlreadyLinked refuses a linked digest.
	LinkUnlinkedDocument(ctx context.Context, owner, digest, bookID string) error
	// DismissUnlinkedDocument hides an Unlinked document for good. A digest
	// nobody pushed, another owner's, a linked one and a dismissed one are
	// domain.ErrNotFound.
	DismissUnlinkedDocument(ctx context.Context, owner, digest string, at time.Time) error
}

// shortDigestLength is how much of a Document digest names an untitled
// document: enough to tell two apart, short enough for a compact layout.
const shortDigestLength = 8

// untitledDocument heads an Unlinked document whose push sent no title.
const untitledDocument = "Untitled document"

// UnlinkedDocumentsView is the Unlinked documents section of the Devices page.
// Books are the Books in Reading a document can be linked to.
type UnlinkedDocumentsView struct {
	Rows  []UnlinkedDocumentRow
	Books []UnlinkedBookOption
}

// UnlinkedDocumentRow is one Unlinked document as the page shows it.
type UnlinkedDocumentRow struct {
	Digest      string
	Heading     string
	ShortDigest string
	// Authors and Filename are empty when the push sent no metadata.
	Authors string
	// Untitled is set when the push sent no title; the row then shows the
	// shortened digest.
	Untitled bool
	// HasPosition is false for a document only the KOReader plugin registered:
	// nothing was pushed, so the row shows no position.
	HasPosition bool
	Percent     string
	DeviceName  string
	// PushedAt is the last push; Age is how long before the page was served.
	PushedAt time.Time
	Age      string
	// SuggestedBookID and SuggestedBookTitle name the one Book in Reading whose
	// title matches the document's; both are empty when none does. Showing it
	// links nothing: only the Link POST does.
	SuggestedBookID, SuggestedBookTitle string
}

// UnlinkedBookOption is a Book in Reading offered in a Link picker.
type UnlinkedBookOption struct {
	ID, Title string
}

func unlinkedDocumentsView(documents []domain.UnlinkedDocument, books []domain.MyBook, now time.Time) UnlinkedDocumentsView {
	view := UnlinkedDocumentsView{Rows: make([]UnlinkedDocumentRow, len(documents))}
	for i, document := range documents {
		view.Rows[i] = unlinkedDocumentRow(document, now)
	}
	if len(documents) == 0 {
		return view
	}
	titles := make([]domain.Book, len(books))
	for i, book := range books {
		titles[i] = book.Book
		view.Books = append(view.Books, UnlinkedBookOption{ID: book.Book.ID, Title: myBookDisplayTitle(book)})
	}
	for i, document := range documents {
		if id, ok := domain.SuggestBook(document.Title, titles); ok {
			view.Rows[i].SuggestedBookID = id
			view.Rows[i].SuggestedBookTitle = view.optionTitle(id)
		}
	}
	return view
}

func (v UnlinkedDocumentsView) optionTitle(bookID string) string {
	for _, book := range v.Books {
		if book.ID == bookID {
			return book.Title
		}
	}
	return ""
}

func unlinkedDocumentRow(document domain.UnlinkedDocument, now time.Time) UnlinkedDocumentRow {
	row := UnlinkedDocumentRow{
		Digest: document.Digest, Heading: document.Title, ShortDigest: shortDigest(document.Digest),
		Authors: document.Authors, Percent: fmt.Sprintf("%d%%", domain.ReadingPosition{Fraction: document.Percentage}.Percent()),
		HasPosition: document.HasPosition,
		DeviceName:  document.DeviceName, PushedAt: document.LastPushedAt, Age: positionAge(document.LastPushedAt, now),
	}
	if row.Heading == "" {
		row.Untitled = true
		row.Heading = untitledDocument
	}
	return row
}

func shortDigest(digest string) string {
	if len(digest) <= shortDigestLength {
		return digest
	}
	return digest[:shortDigestLength]
}
