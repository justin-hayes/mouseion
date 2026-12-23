//go:build integration

package objectstore_test

import (
	"context"
	"os"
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
	settings := []struct {
		name  string
		value string
	}{
		{name: "MOUSEION_TEST_S3_ENDPOINT", value: os.Getenv("MOUSEION_TEST_S3_ENDPOINT")},
		{name: "MOUSEION_TEST_S3_BUCKET", value: os.Getenv("MOUSEION_TEST_S3_BUCKET")},
		{name: "MOUSEION_TEST_S3_REGION", value: os.Getenv("MOUSEION_TEST_S3_REGION")},
		{name: "MOUSEION_TEST_S3_ACCESS_KEY_ID", value: os.Getenv("MOUSEION_TEST_S3_ACCESS_KEY_ID")},
		{name: "MOUSEION_TEST_S3_SECRET_ACCESS_KEY", value: os.Getenv("MOUSEION_TEST_S3_SECRET_ACCESS_KEY")},
	}
	var missing []string
	for _, setting := range settings {
		if setting.value == "" {
			missing = append(missing, setting.name)
		}
	}
	if len(missing) == len(settings) {
		t.Skip("set MOUSEION_TEST_S3_ENDPOINT, MOUSEION_TEST_S3_BUCKET, MOUSEION_TEST_S3_REGION, MOUSEION_TEST_S3_ACCESS_KEY_ID and MOUSEION_TEST_S3_SECRET_ACCESS_KEY to run the contract against an external store")
	}
	if len(missing) > 0 {
		t.Fatalf("external S3 store contract is missing settings: %s", strings.Join(missing, ", "))
	}
	config := testutil.GarageConfig{
		Endpoint:        settings[0].value,
		Bucket:          settings[1].value,
		Region:          settings[2].value,
		AccessKeyID:     settings[3].value,
		SecretAccessKey: settings[4].value,
	}
	runContract(t, config.Store)
}
