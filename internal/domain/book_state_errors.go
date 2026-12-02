package domain

import "errors"

// Sentinels for the expected-revision protocol that Book disposition writes
// use. They live in domain so store contracts can assert on them; the
// persistence package re-exports them under its own names.
var (
	ErrStaleBookDisposition = errors.New("book disposition changed since this page was loaded")
	// ErrBookIsCurrentReading refuses marking the Book a reading is on as
	// Previously read, or restoring it as Read, because either would rewrite
	// the reading. Remove does not refuse the Current reading.
	ErrBookIsCurrentReading = errors.New("book is the current reading")
	// ErrPreviouslyReadIneligible refuses the My Books assertion for a Book that
	// is not an unstarted To Read Book.
	ErrPreviouslyReadIneligible = errors.New("only an unstarted To Read Book can be marked previously read")
	// ErrBookNotChosen refuses a state that would leave an active My Books
	// member neither To Read nor Read. My Books holds only chosen Books.
	ErrBookNotChosen = errors.New("book is neither To Read nor read")
)
