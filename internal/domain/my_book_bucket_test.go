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
		{name: "no projection bucket", bucket: "", want: MyBookBucketNone},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			book := MyBook{ReadingBucket: tc.bucket}
			assert.Equal(t, tc.want, book.WorkflowBucket())
		})
	}
}

func TestMyBookCanMarkPreviouslyReadOnlyForToRead(t *testing.T) {
	tests := []struct {
		name string
		book MyBook
		want bool
	}{
		{name: "To Read", book: MyBook{Book: Book{LanguageTag: "de"}, ReadingBucket: ReadingBucketToRead}, want: true},
		{name: "Started", book: MyBook{Book: Book{LanguageTag: "de"}, ReadingBucket: ReadingBucketStarted}, want: false},
		{name: "On hold", book: MyBook{Book: Book{LanguageTag: "de"}, ReadingBucket: ReadingBucketOnHold}, want: false},
		{name: "Read", book: MyBook{Book: Book{LanguageTag: "de"}, ReadingBucket: ReadingBucketRead}, want: false},
		{name: "no language tag", book: MyBook{ReadingBucket: ReadingBucketToRead}, want: false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, tc.book.CanMarkPreviouslyRead())
		})
	}
}

func TestMyBookBucketBrowseFiltersMatchTheStoredSelection(t *testing.T) {
	read := MyBook{ReadingBucket: ReadingBucketRead}
	bucket := read.WorkflowBucket()
	assert.True(t, bucket.MatchesBrowseFilter("", false))
	assert.True(t, bucket.MatchesBrowseFilter("", true))
	assert.False(t, bucket.MatchesBrowseFilter(string(MyBookBucketToRead), false))

	toRead := MyBook{ReadingBucket: ReadingBucketToRead}.WorkflowBucket()
	assert.True(t, toRead.MatchesBrowseFilter(string(MyBookBucketToRead), false))
	assert.False(t, toRead.MatchesBrowseFilter("", true))
}

func TestBookWithoutAProjectionBucketIsRejected(t *testing.T) {
	unchosen := MyBook{}
	_, ok := unchosen.ChosenBucket()
	assert.False(t, ok)
	require.ErrorIs(t, unchosen.ValidateMembership(), ErrBookNotChosen)

	assert.NoError(t, (MyBook{ReadingBucket: ReadingBucketToRead}).ValidateMembership())
	assert.NoError(t, (MyBook{ReadingBucket: ReadingBucketRead}).ValidateMembership())
	assert.NoError(t, (MyBook{ReadingBucket: ReadingBucketStarted}).ValidateMembership())
}
