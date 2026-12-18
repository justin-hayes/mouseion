package objectstore

import (
	"errors"
	"net/http"
	"testing"

	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func validS3Options() S3Options {
	return S3Options{
		Endpoint:        "http://garage:3900",
		Bucket:          "mouseion",
		Region:          "garage",
		AccessKeyID:     "GK0123456789abcdef01234567",
		SecretAccessKey: "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
	}
}

func TestNewS3ValidatesOptions(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		mutate func(*S3Options)
		want   string
	}{
		"missing endpoint":    {mutate: func(o *S3Options) { o.Endpoint = "" }, want: "endpoint is required"},
		"bad endpoint":        {mutate: func(o *S3Options) { o.Endpoint = "garage:3900" }, want: "endpoint must be an http or https URL"},
		"unparsable endpoint": {mutate: func(o *S3Options) { o.Endpoint = "://bad" }, want: "endpoint must be an http or https URL"},
		"missing bucket":      {mutate: func(o *S3Options) { o.Bucket = "  " }, want: "bucket is required"},
		"missing region":      {mutate: func(o *S3Options) { o.Region = "" }, want: "region is required"},
		"missing key":         {mutate: func(o *S3Options) { o.AccessKeyID = "" }, want: "access key id is required"},
		"missing secret":      {mutate: func(o *S3Options) { o.SecretAccessKey = "" }, want: "secret access key is required"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			options := validS3Options()
			tc.mutate(&options)
			store, err := NewS3(options)
			require.ErrorContains(t, err, tc.want)
			assert.Nil(t, store)
		})
	}
}

func TestNewS3BuildsAStore(t *testing.T) {
	t.Parallel()
	store, err := NewS3(validS3Options())
	require.NoError(t, err)
	require.NotNil(t, store)
}

type fakeAPIError struct{ code string }

func (e fakeAPIError) Error() string     { return e.code }
func (e fakeAPIError) ErrorCode() string { return e.code }

type fakeStatusError struct{ status int }

func (e fakeStatusError) Error() string       { return "status" }
func (e fakeStatusError) HTTPStatusCode() int { return e.status }

func TestIsNotFound(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		err  error
		want bool
	}{
		"nil":               {err: nil, want: false},
		"other error":       {err: errors.New("boom"), want: false},
		"NoSuchKey":         {err: &types.NoSuchKey{}, want: true},
		"NotFound":          {err: &types.NotFound{}, want: true},
		"NoSuchBucket":      {err: &types.NoSuchBucket{}, want: true},
		"code NoSuchKey":    {err: fakeAPIError{code: "NoSuchKey"}, want: true},
		"code NotFound":     {err: fakeAPIError{code: "NotFound"}, want: true},
		"code NoSuchBucket": {err: fakeAPIError{code: "NoSuchBucket"}, want: true},
		"other API code":    {err: fakeAPIError{code: "AccessDenied"}, want: false},
		"status 404":        {err: fakeStatusError{status: http.StatusNotFound}, want: true},
		"status 403":        {err: fakeStatusError{status: http.StatusForbidden}, want: false},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, isNotFound(tc.err))
		})
	}
}
