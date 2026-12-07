//go:build integration

// Integration tests run the assembled application against a real Postgres
// (testcontainers) and a fake Graphene door served in-process. Run with
// `make test-db` (TEMPORAL_DEBUG=1 go test -tags=integration -race
// ./cmd/... -p 1: the test env's patience for the race detector, see the
// Makefile). Excluded from the default `go test ./...`.
package application

import (
	"context"
	"errors"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	s3types "github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"

	"github.com/gopherex/xlog"

	"github.com/stroppy-io/stroppy-cloud/internal/infrastructure/blobs"
	"github.com/stroppy-io/stroppy-cloud/internal/infrastructure/postgres"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/exec"
)

// testDB is the shared, migrated connection to the throwaway Postgres. Tests
// isolate by fresh uuids/slugs, so one database serves the package.
var (
	testDB *postgres.Client
	// victoriaLogsURL/victoriaMetricsURL are the real telemetry stores.
	victoriaLogsURL, victoriaMetricsURL string
	// minio is the package registry's blob store for the whole run (one
	// S3-compatible container, one bucket: like one server).
	minio   s3Store
	testLog = xlog.NewConsole(xlog.WithLevel(xlog.WarnLevel), xlog.WithWriter(os.Stderr))
)

const integrationPackWorker = "pack-exec-integration-worker"

func TestMain(m *testing.M) {
	// The test binary doubles as the executor worker. Start no test stores in that process.
	if len(os.Args) > 1 && os.Args[1] == integrationPackWorker {
		if err := exec.Main(os.Args[2:], os.Stdin, os.Stdout); err != nil {
			os.Exit(3)
		}

		os.Exit(0)
	}

	ctx := context.Background()
	container, err := tcpostgres.Run(ctx, "postgres:17-alpine",
		tcpostgres.WithDatabase("stroppy"),
		tcpostgres.WithUsername("stroppy"),
		tcpostgres.WithPassword("stroppy"),
		testcontainers.WithWaitStrategy(
			wait.ForLog("database system is ready to accept connections").
				WithOccurrence(2).WithStartupTimeout(90*time.Second)),
	)
	if err != nil {
		panic("start postgres container: " + err.Error())
	}
	host, err := container.Host(ctx)
	if err != nil {
		panic("container host: " + err.Error())
	}
	port, err := container.MappedPort(ctx, "5432/tcp")
	if err != nil {
		panic("container port: " + err.Error())
	}
	portNum, err := strconv.Atoi(port.Port())
	if err != nil {
		panic("container port: " + err.Error())
	}
	cfg := postgres.Config{Host: host, Port: portNum, User: "stroppy", Password: "stroppy", Database: "stroppy", SSLMode: "disable", QueryLogLevel: "error"}
	db, err := postgres.New(ctx, &cfg, testLog)
	if err != nil {
		panic("connect: " + err.Error())
	}
	if err := db.Migrate(ctx); err != nil {
		panic("migrate: " + err.Error())
	}
	testDB = db
	minio, err = startS3(ctx)
	if err != nil {
		panic("start minio: " + err.Error())
	}

	vl, vlURL, err := startStore(ctx, "victoriametrics/victoria-logs:v1.52.0", "9428/tcp", "-retentionPeriod=30d")
	if err != nil {
		panic("start victoria-logs: " + err.Error())
	}
	vm, vmURL, err := startStore(ctx, "victoriametrics/victoria-metrics:v1.151.0", "8428/tcp", "-search.latencyOffset=0s", "-search.disableCache", "-retentionPeriod=30d")
	if err != nil {
		panic("start victoria-metrics: " + err.Error())
	}
	victoriaLogsURL, victoriaMetricsURL = vlURL, vmURL

	code := m.Run()

	db.Close()
	_ = container.Terminate(ctx)
	_ = vl.Terminate(ctx)
	_ = vm.Terminate(ctx)
	_ = minio.container.Terminate(ctx)
	os.Exit(code)
}

// s3Image is the suite's S3: RustFS (S3-compatible; MinIO's own image is
// gone from Docker Hub), pinned by release.
const s3Image = "rustfs/rustfs:1.0.7"

// s3Store is the suite's MinIO: the container and its settings.
type s3Store struct {
	container testcontainers.Container
	blobs.Config
}

// startS3 runs one MinIO server for the suite and creates the bucket.
func startS3(ctx context.Context) (s3Store, error) {
	const access, secret = "stroppy", "stroppypassword"
	c, err := testcontainers.GenericContainer(ctx, testcontainers.GenericContainerRequest{
		ContainerRequest: testcontainers.ContainerRequest{
			Image: s3Image, ExposedPorts: []string{"9000/tcp"},
			Env:        map[string]string{"RUSTFS_ACCESS_KEY": access, "RUSTFS_SECRET_KEY": secret},
			WaitingFor: wait.ForHTTP("/health").WithPort("9000/tcp").WithStartupTimeout(90 * time.Second),
		},
		Started: true,
	})
	if err != nil {
		return s3Store{}, err
	}
	host, err := c.Host(ctx)
	if err != nil {
		return s3Store{}, err
	}
	port, err := c.MappedPort(ctx, "9000/tcp")
	if err != nil {
		return s3Store{}, err
	}
	cfg := blobs.Config{Endpoint: "http://" + host + ":" + port.Port(), Region: "us-east-1", Bucket: "stroppy-packs", PathStyle: true, AccessKey: access, SecretKey: secret}
	if err := createBucket(ctx, cfg); err != nil {
		return s3Store{}, err
	}
	return s3Store{container: c, Config: cfg}, nil
}

// createBucket makes the bucket once per suite ( BucketAlreadyOwnedByYou is fine).
func createBucket(ctx context.Context, cfg blobs.Config) error {
	client := s3.New(s3.Options{
		Region: cfg.Region, Credentials: credentials.NewStaticCredentialsProvider(cfg.AccessKey, cfg.SecretKey, ""),
		UsePathStyle: cfg.PathStyle, BaseEndpoint: aws.String(cfg.Endpoint),
	})
	_, err := client.CreateBucket(ctx, &s3.CreateBucketInput{Bucket: aws.String(cfg.Bucket)})
	var owned *s3types.BucketAlreadyOwnedByYou
	if err != nil && !errors.As(err, &owned) {
		return err
	}
	return nil
}

// startStore runs one Victoria store and answers its base URL.
func startStore(ctx context.Context, image, port string, args ...string) (testcontainers.Container, string, error) {
	c, err := testcontainers.GenericContainer(ctx, testcontainers.GenericContainerRequest{
		ContainerRequest: testcontainers.ContainerRequest{
			Image: image, Cmd: args, ExposedPorts: []string{port},
			WaitingFor: wait.ForHTTP("/health").WithPort(port).WithStartupTimeout(60 * time.Second),
		},
		Started: true,
	})
	if err != nil {
		return nil, "", err
	}
	host, err := c.Host(ctx)
	if err != nil {
		return nil, "", err
	}
	mapped, err := c.MappedPort(ctx, port)
	if err != nil {
		return nil, "", err
	}
	return c, "http://" + host + ":" + mapped.Port(), nil
}
