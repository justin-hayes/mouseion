package objectstore

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
)

const defaultListLimit = 1000

// S3Options configures an S3-compatible object store. Endpoint is the base URL
// of the store (for example http://garage:3900); requests use path-style
// addressing so any S3-compatible store works.
type S3Options struct {
	Endpoint        string
	Bucket          string
	Region          string
	AccessKeyID     string
	SecretAccessKey string
}

// S3OptionsError reports one invalid S3Options field. Field is the option
// name (endpoint, bucket, region, accessKeyID or secretAccessKey), and Reason
// says what is wrong with it.
type S3OptionsError struct {
	Field  string
	Reason string
}

func (e *S3OptionsError) Error() string {
	return "objectstore: " + e.Reason
}

// NewS3 returns a Store backed by an S3-compatible bucket through
// aws-sdk-go-v2. The concrete type stays unexported so callers depend on the
// Store seam.
func NewS3(options S3Options) (Store, error) { //nolint:iface // returns the Store seam; the concrete S3 type stays unexported
	if err := ValidateS3Options(options); err != nil {
		return nil, err
	}
	cfg, err := awsconfig.LoadDefaultConfig(context.Background(),
		awsconfig.WithRegion(options.Region),
		awsconfig.WithCredentialsProvider(credentials.NewStaticCredentialsProvider(options.AccessKeyID, options.SecretAccessKey, "")),
	)
	if err != nil {
		return nil, fmt.Errorf("objectstore: load AWS config: %w", err)
	}
	client := s3.NewFromConfig(cfg, func(o *s3.Options) {
		o.BaseEndpoint = aws.String(strings.TrimRight(options.Endpoint, "/"))
		o.UsePathStyle = true
	})
	return &s3Store{client: client, bucket: options.Bucket}, nil
}

// ValidateS3Options checks that every setting is present and that Endpoint is
// an http or https URL. NewS3 and the server's environment configuration both
// use this one validator.
func ValidateS3Options(options S3Options) error {
	if strings.TrimSpace(options.Endpoint) == "" {
		return &S3OptionsError{Field: "endpoint", Reason: "endpoint is required"}
	}
	parsed, err := url.Parse(options.Endpoint)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return &S3OptionsError{Field: "endpoint", Reason: "endpoint must be an http or https URL"}
	}
	if strings.TrimSpace(options.Bucket) == "" {
		return &S3OptionsError{Field: "bucket", Reason: "bucket is required"}
	}
	if strings.TrimSpace(options.Region) == "" {
		return &S3OptionsError{Field: "region", Reason: "region is required"}
	}
	if strings.TrimSpace(options.AccessKeyID) == "" {
		return &S3OptionsError{Field: "accessKeyID", Reason: "access key id is required"}
	}
	if strings.TrimSpace(options.SecretAccessKey) == "" {
		return &S3OptionsError{Field: "secretAccessKey", Reason: "secret access key is required"}
	}
	return nil
}

type s3Store struct {
	client *s3.Client
	bucket string
}

func (s *s3Store) Put(ctx context.Context, key string, data []byte) error {
	_, err := s.client.PutObject(ctx, &s3.PutObjectInput{
		Bucket:        aws.String(s.bucket),
		Key:           aws.String(key),
		Body:          bytes.NewReader(data),
		ContentLength: aws.Int64(int64(len(data))),
	})
	if err != nil {
		return fmt.Errorf("objectstore: put %q: %w", key, err)
	}
	return nil
}

func (s *s3Store) Get(ctx context.Context, key string) ([]byte, error) {
	output, err := s.client.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		if isNotFound(err) {
			return nil, fmt.Errorf("%w: %s", ErrNotFound, key)
		}
		return nil, fmt.Errorf("objectstore: get %q: %w", key, err)
	}
	data, readErr := io.ReadAll(output.Body)
	closeErr := output.Body.Close()
	if readErr != nil {
		return nil, fmt.Errorf("objectstore: read %q: %w", key, readErr)
	}
	if closeErr != nil {
		return nil, fmt.Errorf("objectstore: close %q: %w", key, closeErr)
	}
	return data, nil
}

func (s *s3Store) Head(ctx context.Context, key string) (Object, error) {
	output, err := s.client.HeadObject(ctx, &s3.HeadObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		if isNotFound(err) {
			return Object{}, fmt.Errorf("%w: %s", ErrNotFound, key)
		}
		return Object{}, fmt.Errorf("objectstore: head %q: %w", key, err)
	}
	return Object{
		Key:          key,
		Size:         aws.ToInt64(output.ContentLength),
		LastModified: aws.ToTime(output.LastModified),
	}, nil
}

func (s *s3Store) Delete(ctx context.Context, key string) error {
	_, err := s.client.DeleteObject(ctx, &s3.DeleteObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(key),
	})
	if err != nil && !isNotFound(err) {
		return fmt.Errorf("objectstore: delete %q: %w", key, err)
	}
	return nil
}

func (s *s3Store) List(ctx context.Context, request ListRequest) (ListPage, error) {
	input := &s3.ListObjectsV2Input{
		Bucket: aws.String(s.bucket),
		Prefix: aws.String(request.Prefix),
	}
	if request.Limit > 0 {
		limit := min(request.Limit, defaultListLimit)
		input.MaxKeys = aws.Int32(int32(limit))
	}
	if request.Cursor != "" {
		input.ContinuationToken = aws.String(request.Cursor)
	}
	output, err := s.client.ListObjectsV2(ctx, input)
	if err != nil {
		return ListPage{}, fmt.Errorf("objectstore: list %q: %w", request.Prefix, err)
	}
	objects := make([]Object, 0, len(output.Contents))
	for _, item := range output.Contents {
		key := aws.ToString(item.Key)
		if key == "" {
			continue
		}
		objects = append(objects, Object{
			Key:          key,
			Size:         aws.ToInt64(item.Size),
			LastModified: aws.ToTime(item.LastModified),
		})
	}
	page := ListPage{Objects: objects}
	if aws.ToBool(output.IsTruncated) {
		page.NextCursor = aws.ToString(output.NextContinuationToken)
	}
	return page, nil
}

func (s *s3Store) CheckBucket(ctx context.Context) error {
	_, err := s.client.HeadBucket(ctx, &s3.HeadBucketInput{Bucket: aws.String(s.bucket)})
	if err != nil {
		return fmt.Errorf("objectstore: check bucket %q: %w", s.bucket, err)
	}
	return nil
}

// isNotFound reports whether an S3 error means the object or bucket is
// absent. HEAD responses carry no body, so the error may surface as NotFound,
// a smithy API error code, or a bare 404 response error.
func isNotFound(err error) bool {
	if err == nil {
		return false
	}
	if _, ok := errors.AsType[*types.NoSuchKey](err); ok {
		return true
	}
	if _, ok := errors.AsType[*types.NotFound](err); ok {
		return true
	}
	if _, ok := errors.AsType[*types.NoSuchBucket](err); ok {
		return true
	}
	var apiErr interface{ ErrorCode() string }
	if errors.As(err, &apiErr) {
		switch apiErr.ErrorCode() {
		case "NoSuchKey", "NoSuchBucket", "NotFound":
			return true
		}
	}
	var statusErr interface{ HTTPStatusCode() int }
	if errors.As(err, &statusErr) && statusErr.HTTPStatusCode() == http.StatusNotFound {
		return true
	}
	return false
}
