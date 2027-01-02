package dbconfig_test

import (
	"strings"
	"testing"
	"time"

	"github.com/iota-uz/iota-sdk/pkg/config"
	"github.com/iota-uz/iota-sdk/pkg/config/providers/static"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/dbconfig"
)

// validValues returns a static map that produces a fully valid Config.
func validValues() map[string]any {
	return map[string]any{
		"db.name":                       "testdb",
		"db.host":                       "127.0.0.1",
		"db.port":                       "5432",
		"db.user":                       "alice",
		"db.password":                   "s3cret",
		"db.migrationsdir":              "migrations",
		"db.pool.maxconns":              int32(32),
		"db.pool.minconns":              int32(8),
		"db.pool.maxconnlifetime":       time.Hour,
		"db.pool.maxconnlifetimejitter": 6 * time.Minute,
		"db.pool.maxconnidletime":       15 * time.Minute,
		"db.pool.healthcheckperiod":     time.Minute,
		"db.pool.connecttimeout":        10 * time.Second,
	}
}

func buildSource(t *testing.T, values map[string]any) config.Source {
	t.Helper()
	src, err := config.Build(static.New(values))
	if err != nil {
		t.Fatalf("config.Build: %v", err)
	}
	return src
}

func TestUnmarshalRoundTrip(t *testing.T) {
	t.Parallel()

	src := buildSource(t, validValues())

	var cfg dbconfig.Config
	if err := src.Unmarshal("db", &cfg); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}

	if cfg.Name != "testdb" {
		t.Errorf("Name: got %q, want %q", cfg.Name, "testdb")
	}
	if cfg.Host != "127.0.0.1" {
		t.Errorf("Host: got %q, want %q", cfg.Host, "127.0.0.1")
	}
	if cfg.Port != "5432" {
		t.Errorf("Port: got %q, want %q", cfg.Port, "5432")
	}
	if cfg.User != "alice" {
		t.Errorf("User: got %q, want %q", cfg.User, "alice")
	}
	if cfg.Password != "s3cret" {
		t.Errorf("Password: got %q, want %q", cfg.Password, "s3cret")
	}
	if cfg.MigrationsDir != "migrations" {
		t.Errorf("MigrationsDir: got %q, want %q", cfg.MigrationsDir, "migrations")
	}
	if cfg.Pool.MaxConns != 32 {
		t.Errorf("Pool.MaxConns: got %d, want 32", cfg.Pool.MaxConns)
	}
	if cfg.Pool.MinConns != 8 {
		t.Errorf("Pool.MinConns: got %d, want 8", cfg.Pool.MinConns)
	}
	if cfg.Pool.MaxConnLifetime != time.Hour {
		t.Errorf("Pool.MaxConnLifetime: got %v, want 1h", cfg.Pool.MaxConnLifetime)
	}
	if cfg.Pool.ConnectTimeout != 10*time.Second {
		t.Errorf("Pool.ConnectTimeout: got %v, want 10s", cfg.Pool.ConnectTimeout)
	}
}

func TestConnectionString(t *testing.T) {
	t.Parallel()

	cfg := dbconfig.Config{
		Name:     "mydb",
		Host:     "db.example.com",
		Port:     "5433",
		User:     "bob",
		Password: "hunter2",
	}

	want := "host=db.example.com port=5433 user=bob dbname=mydb password=hunter2 sslmode=disable"
	got := cfg.ConnectionString()
	if got != want {
		t.Errorf("ConnectionString:\n got  %q\n want %q", got, want)
	}
}

func TestPoolConfig_HappyPath(t *testing.T) {
	t.Parallel()

	cfg := dbconfig.Config{
		Name:     "testdb",
		Host:     "localhost",
		Port:     "5432",
		User:     "postgres",
		Password: "postgres",
		Pool: dbconfig.PoolTuning{
			MaxConns:       32,
			MinConns:       4,
			ConnectTimeout: 10 * time.Second,
		},
	}

	poolCfg, err := cfg.PoolConfig()
	if err != nil {
		t.Fatalf("PoolConfig: unexpected error: %v", err)
	}
	if poolCfg.MaxConns != 32 {
		t.Errorf("MaxConns: got %d, want 32", poolCfg.MaxConns)
	}
	if poolCfg.MinConns != 4 {
		t.Errorf("MinConns: got %d, want 4", poolCfg.MinConns)
	}
	if poolCfg.AfterConnect == nil {
		t.Error("AfterConnect hook must be set")
	}
}

func TestPoolConfig_MaxConnsZero(t *testing.T) {
	t.Parallel()

	cfg := dbconfig.Config{
		Pool: dbconfig.PoolTuning{
			MaxConns:       0,
			ConnectTimeout: 10 * time.Second,
		},
	}
	_, err := cfg.PoolConfig()
	if err == nil {
		t.Fatal("expected error for MaxConns=0, got nil")
	}
}

func TestPoolConfig_MinConnsExceedsMax(t *testing.T) {
	t.Parallel()

	cfg := dbconfig.Config{
		Pool: dbconfig.PoolTuning{
			MaxConns:       4,
			MinConns:       8,
			ConnectTimeout: 10 * time.Second,
		},
	}
	_, err := cfg.PoolConfig()
	if err == nil {
		t.Fatal("expected error when MinConns > MaxConns, got nil")
	}
}

func TestPoolConfig_ZeroConnectTimeout(t *testing.T) {
	t.Parallel()

	cfg := dbconfig.Config{
		Pool: dbconfig.PoolTuning{
			MaxConns:       8,
			MinConns:       2,
			ConnectTimeout: 0,
		},
	}
	_, err := cfg.PoolConfig()
	if err == nil {
		t.Fatal("expected error for ConnectTimeout=0, got nil")
	}
}

func TestPoolConfig_TLS(t *testing.T) {
	t.Parallel()

	load := func(t *testing.T, mode string) *dbconfig.Config {
		t.Helper()
		values := validValues()
		values["db.host"] = "db.example.com"
		if mode != "" {
			values["db.sslmode"] = mode
		}
		src, err := config.Build(static.New(values))
		if err != nil {
			t.Fatal(err)
		}
		cfg, err := config.Register[dbconfig.Config](config.NewRegistry(src))
		if err != nil {
			t.Fatal(err)
		}
		return cfg
	}

	plain, err := load(t, "").PoolConfig()
	if err != nil {
		t.Fatal(err)
	}
	if plain.ConnConfig.TLSConfig != nil {
		t.Error("the default mode must not use TLS")
	}

	verified, err := load(t, "verify-full").PoolConfig()
	if err != nil {
		t.Fatal(err)
	}
	tlsConfig := verified.ConnConfig.TLSConfig
	if tlsConfig == nil || tlsConfig.InsecureSkipVerify || tlsConfig.ServerName != "db.example.com" {
		t.Errorf("verify-full must check the certificate and the host name, got %+v", tlsConfig)
	}
	if len(verified.ConnConfig.Fallbacks) != 0 {
		t.Error("verify-full must not fall back to another mode")
	}

	for _, password := range []string{"", "two words", `quote's \ back`, "tab\there"} {
		cfg := load(t, "verify-full")
		cfg.Password = password
		poolCfg, err := cfg.PoolConfig()
		if err != nil {
			t.Fatalf("password %q: %v", password, err)
		}
		if poolCfg.ConnConfig.Password != password {
			t.Errorf("password %q arrived as %q", password, poolCfg.ConnConfig.Password)
		}
		if poolCfg.ConnConfig.TLSConfig == nil || poolCfg.ConnConfig.TLSConfig.InsecureSkipVerify || len(poolCfg.ConnConfig.Fallbacks) != 0 {
			t.Errorf("password %q must not change the TLS mode", password)
		}
	}

	if _, err := load(t, "on").PoolConfig(); err == nil {
		t.Error("an unknown sslmode must be refused")
	}

	missing := load(t, "verify-full")
	missing.SSLRootCert = "/no such dir/it's-ca.pem"
	if _, err := missing.PoolConfig(); err == nil || !strings.Contains(err.Error(), "CA") {
		t.Errorf("a CA file that cannot be read must be reported, got %v", err)
	}
}
