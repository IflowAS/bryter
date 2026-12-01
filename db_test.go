package main

import (
	"context"
	"database/sql"
	"net"
	"strings"
	"testing"
	"time"
)

func cfg(t *testing.T, c DBConfig) DBConfig {
	t.Helper()
	if err := c.normalize(); err != nil {
		t.Fatalf("normalize: %v", err)
	}
	return c
}

func TestDriverAliasesAndPorts(t *testing.T) {
	cases := map[string]struct {
		driver string
		port   int
		auth   string
	}{
		"":           {driverSQLServer, 1433, "azcli"},
		"mssql":      {driverSQLServer, 1433, "azcli"},
		"SQLServer":  {driverSQLServer, 1433, "azcli"},
		"postgres":   {driverPostgres, 5432, "sql"},
		"postgresql": {driverPostgres, 5432, "sql"},
		"pg":         {driverPostgres, 5432, "sql"},
		"mysql":      {driverMySQL, 3306, "sql"},
		"MariaDB":    {driverMySQL, 3306, "sql"},
	}
	for in, want := range cases {
		c := cfg(t, DBConfig{Driver: in, Host: "h", Database: "d"})
		if c.Driver != want.driver || c.Port != want.port || c.Auth != want.auth {
			t.Errorf("%q → driver %q port %d auth %q; want %q %d %q",
				in, c.Driver, c.Port, c.Auth, want.driver, want.port, want.auth)
		}
	}
	if err := (&DBConfig{Driver: "oracle"}).normalize(); err == nil {
		t.Error("unknown driver accepted")
	}
	if err := (&DBConfig{Driver: "postgres", Auth: "azcli"}).normalize(); err == nil {
		t.Error("azcli accepted on postgres")
	}
	// an explicit port survives
	if c := cfg(t, DBConfig{Driver: "postgres", Port: 6000, Host: "h"}); c.Port != 6000 {
		t.Errorf("explicit port lost: %d", c.Port)
	}
}

func boolp(b bool) *bool { return &b }

func TestDSNs(t *testing.T) {
	t.Setenv("PW", "s3cr3t")

	// SQL Server, azcli: unchanged from before multi-driver support
	d := newDB(cfg(t, DBConfig{Name: "t", Host: "h", Database: "AppDev", Auth: "azcli", TrustServerCertificate: true}))
	drv, dsn, err := d.dsn()
	if err != nil {
		t.Fatal(err)
	}
	if drv != "azuresql" {
		t.Errorf("azcli driver = %q", drv)
	}
	for _, want := range []string{"sqlserver://h:1433", "fedauth=ActiveDirectoryAzCli", "encrypt=true", "TrustServerCertificate=true", "app+name=bryter"} {
		if !strings.Contains(dsn, want) {
			t.Errorf("mssql dsn missing %q: %s", want, dsn)
		}
	}

	// Postgres TLS matrix
	for _, tc := range []struct {
		enc   *bool
		trust bool
		want  string
	}{
		{nil, false, "sslmode=prefer"},
		{boolp(false), false, "sslmode=disable"},
		{boolp(true), true, "sslmode=require"},
		{boolp(true), false, "sslmode=verify-full"},
	} {
		d := newDB(cfg(t, DBConfig{Driver: "postgres", Host: "h", Database: "app", User: "u", PasswordEnv: "PW", Encrypt: tc.enc, TrustServerCertificate: tc.trust}))
		drv, dsn, err := d.dsn()
		if err != nil {
			t.Fatal(err)
		}
		if drv != "pgx" {
			t.Errorf("postgres driver = %q", drv)
		}
		if !strings.Contains(dsn, tc.want) {
			t.Errorf("postgres dsn: want %q, got %s", tc.want, dsn)
		}
		for _, want := range []string{"postgres://u:s3cr3t@h:5432/app", "connect_timeout=30", "application_name=bryter"} {
			if !strings.Contains(dsn, want) {
				t.Errorf("postgres dsn missing %q: %s", want, dsn)
			}
		}
	}

	// MySQL TLS matrix
	for _, tc := range []struct {
		enc   *bool
		trust bool
		want  string
	}{
		{nil, false, "tls=preferred"},
		{boolp(false), false, "tls=false"},
		{boolp(true), true, "tls=skip-verify"},
		{boolp(true), false, "tls=true"},
	} {
		d := newDB(cfg(t, DBConfig{Driver: "mariadb", Host: "h", Database: "app", User: "u", PasswordEnv: "PW", Encrypt: tc.enc, TrustServerCertificate: tc.trust}))
		drv, dsn, err := d.dsn()
		if err != nil {
			t.Fatal(err)
		}
		if drv != "mysql" {
			t.Errorf("mysql driver = %q", drv)
		}
		if !strings.Contains(dsn, tc.want) {
			t.Errorf("mysql dsn: want %q, got %s", tc.want, dsn)
		}
		for _, want := range []string{"u:s3cr3t@tcp(h:3306)/app", "parseTime=true", "timeout=30s"} {
			if !strings.Contains(dsn, want) {
				t.Errorf("mysql dsn missing %q: %s", want, dsn)
			}
		}
	}

	// A missing password variable is reported, not silently empty
	d = newDB(cfg(t, DBConfig{Driver: "postgres", Host: "h", User: "u", PasswordEnv: "DEFINITELY_NOT_SET"}))
	if _, _, err := d.dsn(); err == nil || !strings.Contains(err.Error(), "DEFINITELY_NOT_SET") {
		t.Errorf("missing password not reported: %v", err)
	}
	// No password_env at all is allowed (local trust/peer logins)
	d = newDB(cfg(t, DBConfig{Driver: "postgres", Host: "h", User: "u"}))
	if _, dsn, err := d.dsn(); err != nil || !strings.Contains(dsn, "postgres://u@h:5432") {
		t.Errorf("passwordless postgres: %v %s", err, dsn)
	}
	// ...but SQL Server still defaults the variable, as it always did
	if c := cfg(t, DBConfig{Host: "h"}); c.PasswordEnv != "BRYTER_DB_PASSWORD" {
		t.Errorf("mssql password_env default lost: %q", c.PasswordEnv)
	}
}

// TestDriversRegistered proves each DSN reaches its own driver: every driver is
// pointed at a socket that accepts and hangs up, so the error that comes back
// is the driver's own protocol complaint rather than "unknown driver".
func TestDriversRegistered(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			// Hang up at once: every driver then fails in milliseconds
			// instead of waiting out its connect timeout.
			c.Close()
		}
	}()
	port := ln.Addr().(*net.TCPAddr).Port

	t.Setenv("PW", "x")
	for _, driver := range []string{"sqlserver", "postgres", "mysql"} {
		c := cfg(t, DBConfig{Driver: driver, Host: "127.0.0.1", Port: port, Database: "d", User: "u", Auth: "sql", PasswordEnv: "PW", Encrypt: boolp(false)})
		d := newDB(c)
		drv, dsn, err := d.dsn()
		if err != nil {
			t.Fatal(err)
		}
		conn, err := sql.Open(drv, dsn)
		if err != nil {
			t.Fatalf("%s: sql.Open: %v", driver, err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		err = conn.PingContext(ctx)
		cancel()
		conn.Close()
		if err == nil {
			t.Errorf("%s: ping to a mute socket succeeded?", driver)
			continue
		}
		if strings.Contains(err.Error(), "unknown driver") {
			t.Errorf("%s: driver not registered: %v", driver, err)
		}
		t.Logf("%-10s %-8s → %v", driver, drv, err)
	}
}

func TestFormatBinaryColumns(t *testing.T) {
	uuid := []byte{0x01, 0x23, 0x45, 0x67, 0x89, 0xab, 0xcd, 0xef, 0x01, 0x23, 0x45, 0x67, 0x89, 0xab, 0xcd, 0xef}
	if got := formatCell(uuid, "UUID"); got != "01234567-89AB-CDEF-0123-456789ABCDEF" {
		t.Errorf("postgres uuid = %q", got)
	}
	if got := formatCell([]byte{0xde, 0xad}, "BYTEA"); got != "0xdead" {
		t.Errorf("bytea = %q", got)
	}
	if got := formatCell([]byte{0x00, 0x01}, "LONGBLOB"); got != "0x0001" {
		t.Errorf("longblob = %q", got)
	}
	if got := formatCell([]byte("hello"), "TEXT"); got != "hello" {
		t.Errorf("mysql text = %q", got)
	}
}
