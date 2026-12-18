//go:build integration

package testutil

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/objectstore"
	"github.com/justin-hayes/mouseion/internal/objectstore/objectstoretest"
	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"
)

// Garage test server settings. The defaults satisfy Garage's import format:
// the access key ID is GK followed by 24 lowercase hex characters, and the
// secret is 64 lowercase hex characters.
const (
	garageImage           = "dxflrs/garage:v2.6.0"
	garageReuseName       = "mouseion-test-garage-2.6"
	garageBucket          = "mouseion"
	garageRegion          = "garage"
	garageAccessKeyID     = "GK0123456789abcdef01234567"
	garageSecretAccessKey = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	garageRPCSecret       = "1111111111111111111111111111111111111111111111111111111111111111"
	garageAdminToken      = "2222222222222222222222222222222222222222222222222222222222222222"
)

// garageConfigTOML is the single-node Garage configuration the test container
// runs with; it mirrors the repository's garage.toml.
const garageConfigTOML = `metadata_dir = "/var/lib/garage/meta"
data_dir = "/var/lib/garage/data"
db_engine = "sqlite"
replication_factor = 1
rpc_bind_addr = "[::]:3901"
rpc_public_addr = "127.0.0.1:3901"

[s3_api]
s3_region = "garage"
api_bind_addr = "[::]:3900"

[admin]
api_bind_addr = "[::]:3903"
`

// GarageConfig is the S3 configuration of the shared Garage test container.
type GarageConfig struct {
	Endpoint        string
	Bucket          string
	Region          string
	AccessKeyID     string
	SecretAccessKey string
}

// S3Options returns the options that connect to the shared Garage container.
func (g GarageConfig) S3Options() objectstore.S3Options {
	return objectstore.S3Options{
		Endpoint:        g.Endpoint,
		Bucket:          g.Bucket,
		Region:          g.Region,
		AccessKeyID:     g.AccessKeyID,
		SecretAccessKey: g.SecretAccessKey,
	}
}

// Store opens a Store on the shared Garage bucket confined to a fresh key
// prefix, so parallel tests are isolated from each other and from earlier
// runs. It removes the test's objects when the test finishes.
func (g GarageConfig) Store(t *testing.T) objectstore.Store {
	t.Helper()
	store, err := objectstore.NewS3(g.S3Options())
	require.NoError(t, err)
	prefix := fmt.Sprintf("test-%s-%d/", randomSuffix(), garageStoreCounter.Add(1))
	scoped := objectstoretest.Scoped(store, prefix)
	Cleanup(t, "garage objects", func() error { return deleteGarageObjects(scoped) })
	return scoped
}

// deleteGarageObjects removes every object under a scoped store's prefix.
func deleteGarageObjects(store objectstore.Store) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	keys, err := listGarageKeys(ctx, store)
	if err != nil {
		return err
	}
	for _, key := range keys {
		if err := store.Delete(ctx, key); err != nil {
			return err
		}
	}
	return nil
}

func listGarageKeys(ctx context.Context, store objectstore.Store) ([]string, error) {
	var keys []string
	cursor := ""
	for {
		page, err := store.List(ctx, objectstore.ListRequest{Prefix: "", Limit: 100, Cursor: cursor})
		if err != nil {
			return nil, err
		}
		for _, object := range page.Objects {
			keys = append(keys, object.Key)
		}
		if page.NextCursor == "" {
			return keys, nil
		}
		cursor = page.NextCursor
	}
}

var garageStoreCounter atomic.Uint64

var garageServer struct {
	sync.Mutex
	resolved bool
	config   GarageConfig
}

// Garage starts or reuses the named Testcontainers Garage server and returns
// its S3 settings. Like Postgres, the container persists between runs; remove
// it with `docker rm -fv mouseion-test-garage-2.6` when its config or image
// changes.
func Garage(t *testing.T, ctx context.Context) GarageConfig {
	t.Helper()
	garageServer.Lock()
	defer garageServer.Unlock()
	if garageServer.resolved {
		return garageServer.config
	}
	// The named server is shared across package processes; leave it alive for
	// the next process instead of letting Ryuk reap it at process exit.
	require.NoError(t, os.Setenv("TESTCONTAINERS_RYUK_DISABLED", "true")) //nolint:usetesting // t.Setenv panics in a parallel test and would end with the test
	container, err := testcontainers.Run(ctx, garageImage,
		testcontainers.WithReuseByName(garageReuseName),
		testcontainers.WithExposedPorts("3900/tcp"),
		testcontainers.WithFiles(testcontainers.ContainerFile{
			Reader:            strings.NewReader(garageConfigTOML),
			ContainerFilePath: "/etc/garage.toml",
			FileMode:          0o644,
		}),
		testcontainers.WithEnv(map[string]string{
			"GARAGE_RPC_SECRET":         garageRPCSecret,
			"GARAGE_ADMIN_TOKEN":        garageAdminToken,
			"GARAGE_DEFAULT_ACCESS_KEY": garageAccessKeyID,
			"GARAGE_DEFAULT_SECRET_KEY": garageSecretAccessKey,
			"GARAGE_DEFAULT_BUCKET":     garageBucket,
		}),
		testcontainers.WithCmd("/garage", "server", "--single-node", "--default-bucket"),
		testcontainers.WithWaitStrategy(wait.ForListeningPort("3900/tcp").WithStartupTimeout(60*time.Second)),
	)
	if err != nil {
		t.Fatalf("start Garage test container (needs Docker and dxflrs/garage:v2.6.0): %v", err)
	}
	endpoint, err := container.PortEndpoint(ctx, "3900/tcp", "http")
	if err != nil {
		t.Fatalf("get Garage test container endpoint: %v", err)
	}
	config := GarageConfig{
		Endpoint:        endpoint,
		Bucket:          garageBucket,
		Region:          garageRegion,
		AccessKeyID:     garageAccessKeyID,
		SecretAccessKey: garageSecretAccessKey,
	}
	if err := waitForGarageBucket(ctx, config); err != nil {
		t.Fatalf("Garage test container did not become ready: %v", err)
	}
	garageServer.config = config
	garageServer.resolved = true
	return config
}

// waitForGarageBucket polls HeadBucket until the Garage bucket from
// --default-bucket exists and the S3 API accepts the configured key.
func waitForGarageBucket(ctx context.Context, config GarageConfig) error {
	store, err := objectstore.NewS3(config.S3Options())
	if err != nil {
		return err
	}
	waitCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	for {
		err := store.CheckBucket(waitCtx)
		if err == nil {
			return nil
		}
		select {
		case <-waitCtx.Done():
			return fmt.Errorf("check bucket %q: %w", config.Bucket, err)
		case <-time.After(100 * time.Millisecond):
		}
	}
}
