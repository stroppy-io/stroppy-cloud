package application

import (
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/gopherex/xconf/contrib/sources/env"
)

func load(t *testing.T, vars ...string) *Config {
	t.Helper()
	t.Chdir(t.TempDir()) // no .env
	cfg, err := loadConfig(env.New(append(envOptions(), env.Environment(vars))...))
	require.NoError(t, err)
	return cfg
}

var required = []string{
	"STROPPY_INFRA_GRAPHENE_ADDRESS=graphene.stroppy.io:443",
	"STROPPY_INFRA_GRAPHENE_TOKEN=secret",
}

// archived is an installation with a telemetry archive.
var archived = slices.Concat(required, []string{
	"STROPPY_INFRA_PACKS_RUN_METRICS_URL=http://vm:8428",
	"STROPPY_INFRA_PACKS_VICTORIA_LOGS_URL=http://vl:9428",
	"STROPPY_INFRA_ARCHIVE_SHARED_TRACES_URL=http://vt:10428",
	"STROPPY_INFRA_ARCHIVE_METRICS_URL=http://archive-vm:8428",
	"STROPPY_INFRA_ARCHIVE_LOGS_URL=http://archive-vl:9428",
	"STROPPY_INFRA_ARCHIVE_TRACES_URL=http://archive-vt:10428",
})

func TestConfigArchive(t *testing.T) {
	t.Parallel()

	// No t.Chdir here (parallel): the repository root has no .env, and the
	// loader reads none elsewhere.
	archiveOf := func(vars []string) ArchiveConfig {
		cfg, err := loadConfig(env.New(append(envOptions(), env.Environment(vars))...))
		require.NoError(t, err)

		return cfg.Infra.Archive
	}

	none, kept := archiveOf(required), archiveOf(archived)
	require.False(t, none.enabled(), "no archive unless the installation has one")
	require.True(t, kept.enabled())
	require.Equal(t, []int64{80, 5, 15, 100}, []int64{kept.MetricsGB, kept.LogsGB, kept.TracesGB, kept.RunTracesMB})
	require.Equal(t, []int{80, 90}, []int{kept.WarnPercent, kept.StopPercent})
}

func TestConfigDefaults(t *testing.T) {
	// A variable the configuration no longer has (an installation that
	// still sets STROPPY_INFRA_REGISTRY_MIRROR) does not stop the server.
	cfg := load(t, append(required, "STROPPY_INFRA_REGISTRY_MIRROR=docker.stroppy.io")...)
	require.Equal(t, ":18347", cfg.HTTP.Addr)
	require.Equal(t, 2*time.Second, cfg.HTTP.WSPoll)
	require.Equal(t, 5*time.Second, cfg.HTTP.StopDelay)
	require.Equal(t, []string{"https://stroppy.io"}, cfg.HTTP.PublicCORSOrigins)
	require.Equal(t, "localhost", cfg.Infra.Postgres.Host)
	require.Equal(t, 5432, cfg.Infra.Postgres.Port)
	require.Equal(t, "warn", cfg.Infra.Postgres.QueryLogLevel)
	require.Equal(t, 10*time.Second, cfg.Infra.Graphene.CallTimeout)
	require.Equal(t, "stroppy-cloud", cfg.Auth.Issuer)
	require.Equal(t, "http://localhost:4433", cfg.Auth.KratosUpstream)
	require.Equal(t, "starttls", cfg.Mail.TLS)
	require.Equal(t, 10*time.Minute, cfg.Infra.Pipelines.Interval)
	require.Equal(t, "registry.stroppy.io/stroppy-io/distroless-static:nonroot@sha256:d62067879de890a1def9da0e7766b7d20810a5e5555cef8506b752437d7a3e88", cfg.Infra.Pipelines.BaseImage)
	require.Equal(t, calibImage, cfg.Infra.Packs.Run.Calibration.Image)
	require.True(t, cfg.Migrate)
	require.True(t, cfg.Trace.Enabled)
	require.False(t, cfg.Dev.Enabled())
}

// Development tokens are the sign-in of a Kratos-less installation on a
// loopback listener, nothing else: the start refuses them beside Kratos
// (the back door) and on a listener the world can reach. Through the real
// start path, loadConfig. Kratos-less means no JWKS source: the default
// upstream alone is not a sign-in.
func TestConfigDevTokensRefusals(t *testing.T) {
	t.Parallel()

	dev := "STROPPY_DEV_USERS=tok=dev@stroppy.local"
	loopback := "STROPPY_HTTP_ADDR=127.0.0.1:18347"

	// No t.Chdir here (parallel): the repository root has no .env, and the
	// loader reads none elsewhere.
	_, err := loadConfig(env.New(append(envOptions(), env.Environment(append(required, dev, loopback)))...))
	require.NoError(t, err)

	for _, refused := range [][]string{
		append(required, dev), // every interface
		append(required, dev, loopback, "STROPPY_AUTH_JWKS_FILE=/etc/jwks.json"), // beside Kratos
	} {
		_, err := loadConfig(env.New(append(envOptions(), env.Environment(refused))...))
		require.Error(t, err, refused)
		require.Contains(t, err.Error(), "STROPPY_DEV_USERS", refused)
	}
}

func TestConfigFromEnvironment(t *testing.T) {
	cfg := load(t, append(required,
		"STROPPY_HTTP_PUBLIC_URL=https://cloud.stroppy.io",
		"STROPPY_HTTP_PUBLIC_CORS_ORIGINS=https://stroppy.io,https://www.stroppy.io",
		"STROPPY_ADMIN_EMAILS=a@stroppy.io,b@stroppy.io",
		"STROPPY_INFRA_POSTGRES_HOST=db",
		"STROPPY_INFRA_POSTGRES_POOL_MAX_CONNS=20",
		"STROPPY_INFRA_POSTGRES_POOL_MAX_CONN_LIFETIME=1h",
		// A week-long default bound starts without naming the ceiling.
		"STROPPY_INFRA_PACKS_RUN_RUN_TIMEOUT=168h",
		"STROPPY_INFRA_GRAPHENE_INSECURE=true",
		"STROPPY_AUTH_ISSUER=iss",
		"STROPPY_AUTH_JWKS_FILE=/etc/jwks.json",
		"STROPPY_AUTH_KRATOS_PUBLIC_URL=https://cloud.stroppy.io/v1",
		"STROPPY_MIGRATE=false",
		"STROPPY_LOG_LEVEL=debug",
	)...)
	require.Equal(t, "https://cloud.stroppy.io", cfg.HTTP.PublicURL)
	require.Equal(t, []string{"https://stroppy.io", "https://www.stroppy.io"}, cfg.HTTP.PublicCORSOrigins)
	require.Equal(t, []string{"a@stroppy.io", "b@stroppy.io"}, cfg.AdminEmails)
	require.False(t, cfg.Dev.Enabled())
	require.Equal(t, "db", cfg.Infra.Postgres.Host)
	require.EqualValues(t, 20, cfg.Infra.Postgres.PoolMaxConns)
	require.Equal(t, time.Hour, cfg.Infra.Postgres.PoolMaxConnLifetime)
	require.True(t, cfg.Infra.Graphene.Insecure)
	require.Equal(t, "secret", cfg.Infra.Graphene.Token)
	require.Equal(t, "iss", cfg.Auth.Issuer)
	require.Equal(t, "/etc/jwks.json", cfg.Auth.JWKSFile)
	require.Equal(t, "https://cloud.stroppy.io/v1", cfg.Auth.KratosPublicURL)
	require.False(t, cfg.Migrate)
	require.Equal(t, "debug", cfg.Log.Level)
	require.Equal(t, 168*time.Hour, cfg.Infra.Packs.Run.RunTimeout)
	require.Equal(t, 168*time.Hour, cfg.Infra.Packs.Run.RunTimeoutMax)
}

func TestConfigRefusesBadValues(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, bad := range [][]string{
		{"STROPPY_INFRA_GRAPHENE_TOKEN=secret"}, // no address
		append(required, "STROPPY_LOG_LEVEL=loud"),
		append(required, "STROPPY_INFRA_POSTGRES_PORT=70000"),
		// An archive without its traces would mark runs as kept while a part
		// of them expires; one that warns after it stopped warns nobody.
		append(archived, "STROPPY_INFRA_ARCHIVE_TRACES_URL="),
		append(archived, "STROPPY_INFRA_PACKS_VICTORIA_LOGS_URL="),
		append(archived, "STROPPY_INFRA_ARCHIVE_WARN_PERCENT=95"),
		// A default run bound above the ceiling the installation names.
		append(required, "STROPPY_INFRA_PACKS_RUN_RUN_TIMEOUT=48h", "STROPPY_INFRA_PACKS_RUN_RUN_TIMEOUT_MAX=24h"),
	} {
		_, err := loadConfig(env.New(append(envOptions(), env.Environment(bad))...))
		require.Error(t, err, bad)
	}
}
