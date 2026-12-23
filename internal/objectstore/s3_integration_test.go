//go:build integration

package objectstore_test

import (
	"context"
	"os"
	"sort"
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/testutil"
)

func TestS3Contract(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	config := testutil.Garage(t, ctx)
	runContract(t, config.Store)
}

func TestS3ContractExternalStore(t *testing.T) {
	t.Parallel()
	endpoint := os.Getenv("MOUSEION_TEST_S3_ENDPOINT")
	bucket := os.Getenv("MOUSEION_TEST_S3_BUCKET")
	region := os.Getenv("MOUSEION_TEST_S3_REGION")
	accessKeyID := os.Getenv("MOUSEION_TEST_S3_ACCESS_KEY_ID")
	secretAccessKey := os.Getenv("MOUSEION_TEST_S3_SECRET_ACCESS_KEY")
	var missing []string
	for name, value := range map[string]string{
		"MOUSEION_TEST_S3_ENDPOINT":          endpoint,
		"MOUSEION_TEST_S3_BUCKET":            bucket,
		"MOUSEION_TEST_S3_REGION":            region,
		"MOUSEION_TEST_S3_ACCESS_KEY_ID":     accessKeyID,
		"MOUSEION_TEST_S3_SECRET_ACCESS_KEY": secretAccessKey,
	} {
		if value == "" {
			missing = append(missing, name)
		}
	}
	if len(missing) == 5 {
		t.Skip("set MOUSEION_TEST_S3_ENDPOINT, MOUSEION_TEST_S3_BUCKET, MOUSEION_TEST_S3_REGION, MOUSEION_TEST_S3_ACCESS_KEY_ID and MOUSEION_TEST_S3_SECRET_ACCESS_KEY to run the contract against an external store")
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		t.Fatalf("external S3 store contract is missing settings: %s", strings.Join(missing, ", "))
	}
	config := testutil.GarageConfig{
		Endpoint:        endpoint,
		Bucket:          bucket,
		Region:          region,
		AccessKeyID:     accessKeyID,
		SecretAccessKey: secretAccessKey,
	}
	runContract(t, config.Store)
}
