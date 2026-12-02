package domain

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMyBookWorkflowBucketIsTheProjectionBucket(t *testing.T) {
	tests := []struct {
		name   string
		bucket ReadingBucket
		want   MyBookBucket
	}{
		{name: "Started", bucket: ReadingBucketStarted, want: MyBookBucketStarted},
		{name: "On hold", bucket: ReadingBucketOnHold, want: MyBookBucketOnHold},
		{name: "To Read", bucket: ReadingBucketToRead, want: MyBookBucketToRead},
		{name: "Read", bucket: ReadingBucketRead, want: MyBookBucketRead},
		{name: "a legacy current reading renders Started", bucket: "", want: MyBookBucketStarted},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			book := MyBook{ReadingBucket: tc.bucket, Disposition: BookDispositionInbox, IsCurrentReading: true, CompletionCount: 1}
			assert.Equal(t, tc.want, book.WorkflowBucket())
		})
	}
}

func TestMyBookCanMarkPreviouslyReadOnlyForToRead(t *testing.T) {
	chosen := func(book MyBook) MyBook {
		book.Book.LanguageState = LanguageChosen
		return book
	}
	tests := []struct {
		name string
		book MyBook
		want bool
	}{
		{name: "To Read", book: chosen(MyBook{ReadingBucket: ReadingBucketToRead}), want: true},
		{name: "Started", book: chosen(MyBook{ReadingBucket: ReadingBucketStarted}), want: false},
		{name: "On hold", book: chosen(MyBook{ReadingBucket: ReadingBucketOnHold}), want: false},
		{name: "Read", book: chosen(MyBook{ReadingBucket: ReadingBucketRead}), want: false},
		{name: "unchosen language", book: MyBook{ReadingBucket: ReadingBucketToRead}, want: false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, tc.book.CanMarkPreviouslyRead())
		})
	}
}

func TestMyBookBucketBrowseFiltersMatchTheStoredSelection(t *testing.T) {
	read := MyBook{ReadingBucket: ReadingBucketRead, Disposition: BookDispositionInbox}
	bucket := read.WorkflowBucket()
	assert.True(t, bucket.MatchesBrowseFilter("", false))
	assert.True(t, bucket.MatchesBrowseFilter("", true))
	assert.False(t, bucket.MatchesBrowseFilter(BookDispositionToRead, false))
	assert.Equal(t, BookDispositionInbox, read.Disposition, "the bucket never rewrites the stored disposition")

	toRead := MyBook{ReadingBucket: ReadingBucketToRead}.WorkflowBucket()
	assert.True(t, toRead.MatchesBrowseFilter(BookDispositionToRead, false))
	assert.False(t, toRead.MatchesBrowseFilter("", true))
}

func TestBookWithoutAProjectionBucketIsRejected(t *testing.T) {
	unchosen := MyBook{Disposition: BookDispositionInbox}
	_, ok := unchosen.ChosenBucket()
	assert.False(t, ok)
	require.ErrorIs(t, unchosen.ValidateMembership(), ErrBookNotChosen)

	assert.NoError(t, (MyBook{ReadingBucket: ReadingBucketToRead}).ValidateMembership())
	assert.NoError(t, (MyBook{ReadingBucket: ReadingBucketRead}).ValidateMembership())
	assert.NoError(t, (MyBook{ReadingBucket: ReadingBucketStarted}).ValidateMembership())
}

func TestBookDispositionValidateAcceptsOnlyInboxAndToRead(t *testing.T) {
	assert.NoError(t, BookDispositionInbox.Validate(), "the stored Inbox value still means not To Read")
	assert.NoError(t, BookDispositionToRead.Validate())
	assert.Error(t, BookDisposition("set_aside").Validate(), "retired Set Aside disposition is unknown")
}
