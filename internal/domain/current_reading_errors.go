package domain

import "errors"

// Sentinels every Current reading store returns for the same refusal. They live
// in domain so store contracts can assert on them without importing an adapter;
// the persistence package re-exports them under its own names.
var (
	ErrNotFound          = errors.New("persistence: not found")
	ErrInvalidTransition = errors.New("invalid state transition")

	// ErrVocabularyBrowseCountsPending and ErrVocabularyBrowseCountsUnavailable
	// refuse a reading change while the across-book counts are not usable.
	ErrVocabularyBrowseCountsPending     = errors.New("current vocabulary counts are being refreshed")
	ErrVocabularyBrowseCountsUnavailable = errors.New("current vocabulary counts are unavailable after repeated failures")
)
