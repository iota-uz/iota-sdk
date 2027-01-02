// Package dbconfig provides typed configuration for the PostgreSQL database
// connection and connection-pool tuning. It is a stdconfig package intended
// to be registered via config.Register[dbconfig.Config].
package dbconfig

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// PoolTuning groups all pgxpool tuning parameters under the "pool" sub-key.
type PoolTuning struct {
	MaxConns              int32         `koanf:"maxconns"              default:"32"`
	MinConns              int32         `koanf:"minconns"              default:"8"`
	MaxConnLifetime       time.Duration `koanf:"maxconnlifetime"       default:"1h"`
	MaxConnLifetimeJitter time.Duration `koanf:"maxconnlifetimejitter" default:"6m"`
	MaxConnIdleTime       time.Duration `koanf:"maxconnidletime"       default:"15m"`
	HealthCheckPeriod     time.Duration `koanf:"healthcheckperiod"     default:"1m"`
	ConnectTimeout        time.Duration `koanf:"connecttimeout"        default:"10s"`
}

// Config holds all database connection and pool-tuning settings.
// Env prefix: "db" (e.g. DB_HOST → db.host, DB_POOL_MAX_CONNS → db.pool.maxconns).
type Config struct {
	Name     string `koanf:"name"          default:"iota_erp"`
	Host     string `koanf:"host"          default:"localhost"`
	Port     string `koanf:"port"          default:"5432"`
	User     string `koanf:"user"          default:"postgres"`
	Password string `koanf:"password"      default:"postgres"  secret:"true"`
	// SSLMode is the libpq sslmode: disable, allow, prefer, require, verify-ca or verify-full.
	// Only verify-full proves the identity of the server.
	SSLMode string `koanf:"sslmode" default:"disable"`
	// SSLRootCert is the path of the CA certificate for verify-ca and verify-full.
	SSLRootCert   string     `koanf:"sslrootcert"`
	MigrationsDir string     `koanf:"migrationsdir" default:"migrations"`
	Pool          PoolTuning `koanf:"pool"`
}

// ConfigPrefix returns the koanf prefix for dbconfig ("db").
func (Config) ConfigPrefix() string { return "db" }

// ConnectionString returns a libpq-style connection string. An empty SSLMode is "disable".
func (c *Config) ConnectionString() string {
	mode := c.SSLMode
	if mode == "" {
		mode = "disable"
	}
	conn := fmt.Sprintf(
		"host=%s port=%s user=%s dbname=%s password=%s sslmode=%s",
		quote(c.Host), quote(c.Port), quote(c.User), quote(c.Name), quote(c.Password), quote(mode),
	)
	if c.SSLRootCert != "" {
		conn += " sslrootcert=" + quote(c.SSLRootCert)
	}
	return conn
}

// quote leaves plain values as they are. An unquoted empty value or one with a
// space would swallow the settings that follow it.
func quote(value string) string {
	if value != "" && !strings.ContainsAny(value, " \t\r\n\v\f'\\") {
		return value
	}
	return "'" + strings.NewReplacer(`\`, `\\`, `'`, `\'`).Replace(value) + "'"
}

// PoolConfig returns a fully configured *pgxpool.Config derived from the
// connection string and pool-tuning fields.
//
// Validation: MaxConns > 0, MinConns <= MaxConns, ConnectTimeout > 0.
// The AfterConnect hook sets idle_in_transaction_session_timeout to 120s.
func (c *Config) PoolConfig() (*pgxpool.Config, error) {
	if c.Pool.MaxConns <= 0 {
		return nil, fmt.Errorf("dbconfig: pool.maxconns must be positive, got %d", c.Pool.MaxConns)
	}
	if c.Pool.MinConns > c.Pool.MaxConns {
		return nil, fmt.Errorf(
			"dbconfig: pool.minconns (%d) must not exceed pool.maxconns (%d)",
			c.Pool.MinConns, c.Pool.MaxConns,
		)
	}
	if c.Pool.ConnectTimeout <= 0 {
		return nil, fmt.Errorf(
			"dbconfig: pool.connecttimeout must be positive, got %s",
			c.Pool.ConnectTimeout,
		)
	}

	cfg, err := pgxpool.ParseConfig(c.ConnectionString())
	if err != nil {
		return nil, fmt.Errorf("dbconfig: parse connection string: %w", err)
	}

	cfg.MaxConns = c.Pool.MaxConns
	cfg.MinConns = c.Pool.MinConns
	cfg.MaxConnLifetime = c.Pool.MaxConnLifetime
	cfg.MaxConnLifetimeJitter = c.Pool.MaxConnLifetimeJitter
	cfg.MaxConnIdleTime = c.Pool.MaxConnIdleTime
	cfg.HealthCheckPeriod = c.Pool.HealthCheckPeriod
	cfg.ConnConfig.ConnectTimeout = c.Pool.ConnectTimeout

	cfg.AfterConnect = func(ctx context.Context, conn *pgx.Conn) error {
		_, err := conn.Exec(ctx, "SET idle_in_transaction_session_timeout = '120s'")
		return err
	}

	return cfg, nil
}
