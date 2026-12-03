package main

import (
	"context"
	"database/sql"
	"encoding/hex"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/go-sql-driver/mysql"
	_ "github.com/jackc/pgx/v5/stdlib"
	mssql "github.com/microsoft/go-mssqldb"
	"github.com/microsoft/go-mssqldb/azuread"
)

// The drivers bryter can talk to. MariaDB speaks the MySQL protocol, so the
// config accepts "mariadb" as another name for driverMySQL.
const (
	driverSQLServer = "sqlserver"
	driverPostgres  = "postgres"
	driverMySQL     = "mysql"
)

func defaultPort(driver string) int {
	switch driver {
	case driverPostgres:
		return 5432
	case driverMySQL:
		return 3306
	default:
		return 1433
	}
}

const connectTimeout = 30 * time.Second

type DB struct {
	cfg  DBConfig
	conn *sql.DB
}

type QueryResult struct {
	Columns   []string
	Rows      [][]string
	Truncated bool
	Duration  time.Duration
	Err       error
}

func newDB(cfg DBConfig) *DB { return &DB{cfg: cfg} }

// newDBs builds a handle per configured database, in config order.
func newDBs(cfgs []DBConfig) []*DB {
	out := make([]*DB, 0, len(cfgs))
	for _, c := range cfgs {
		out = append(out, newDB(c))
	}
	return out
}

// Cfg is what the SQL screen reports about the connection it is using.
func (d *DB) Cfg() DBConfig { return d.cfg }

func (d *DB) Name() string { return d.cfg.Name }

// Target is the "driver · who@host/database" line shown above the query input.
func (d *DB) Target() string {
	who := d.cfg.User
	switch {
	case d.cfg.Auth == "azcli":
		who = "az login"
	case who == "":
		who = "(no user)"
	}
	return fmt.Sprintf("%s · %s@%s:%d/%s", d.cfg.Driver, who, d.cfg.Host, d.cfg.Port, d.cfg.Database)
}

func (d *DB) Close() {
	if d.conn != nil {
		d.conn.Close()
	}
}

func (d *DB) open() (*sql.DB, error) {
	if d.conn != nil {
		return d.conn, nil
	}
	driver, dsn, err := d.dsn()
	if err != nil {
		return nil, err
	}
	conn, err := sql.Open(driver, dsn)
	if err != nil {
		return nil, err
	}
	conn.SetMaxOpenConns(2)
	conn.SetConnMaxIdleTime(5 * time.Minute)
	d.conn = conn
	return conn, nil
}

// dsn builds the driver name and connection string for the configured server.
func (d *DB) dsn() (string, string, error) {
	switch d.cfg.Driver {
	case driverPostgres:
		return d.postgresDSN()
	case driverMySQL:
		return d.mysqlDSN()
	default:
		return d.sqlServerDSN()
	}
}

// password reads the login password from the environment. An entry with no
// password_env connects without one, which is how local trust/peer logins work.
func (d *DB) password() (string, error) {
	if d.cfg.PasswordEnv == "" {
		return "", nil
	}
	pass := os.Getenv(d.cfg.PasswordEnv)
	if pass == "" {
		return "", fmt.Errorf("environment variable %s is not set (export it before starting bryter)", d.cfg.PasswordEnv)
	}
	return pass, nil
}

// encrypted reports whether the connection must be encrypted. Unset means the
// driver's own habit: SQL Server encrypts, the others take what the server offers.
func (d *DB) encrypted() (on, explicit bool) {
	if d.cfg.Encrypt != nil {
		return *d.cfg.Encrypt, true
	}
	return d.cfg.Driver == driverSQLServer, false
}

func (d *DB) sqlServerDSN() (string, string, error) {
	encrypt, _ := d.encrypted()

	q := url.Values{}
	q.Set("database", d.cfg.Database)
	q.Set("encrypt", strconv.FormatBool(encrypt))
	q.Set("TrustServerCertificate", strconv.FormatBool(d.cfg.TrustServerCertificate))
	q.Set("connection timeout", strconv.Itoa(int(connectTimeout.Seconds())))
	q.Set("app name", "bryter")

	u := &url.URL{
		Scheme: "sqlserver",
		Host:   fmt.Sprintf("%s:%d", d.cfg.Host, d.cfg.Port),
	}
	driver := "sqlserver"
	if d.cfg.Auth == "azcli" {
		// Token comes from `az account get-access-token`; fetched per new connection.
		q.Set("fedauth", azuread.ActiveDirectoryAzCli)
		driver = azuread.DriverName
	} else {
		pass, err := d.password()
		if err != nil {
			return "", "", err
		}
		u.User = url.UserPassword(d.cfg.User, pass)
	}
	u.RawQuery = q.Encode()
	return driver, u.String(), nil
}

func (d *DB) postgresDSN() (string, string, error) {
	pass, err := d.password()
	if err != nil {
		return "", "", err
	}
	encrypt, explicit := d.encrypted()
	// sslmode "prefer" is what psql does: TLS when the server offers it.
	sslmode := "prefer"
	switch {
	case explicit && !encrypt:
		sslmode = "disable"
	case encrypt && d.cfg.TrustServerCertificate:
		sslmode = "require" // encrypted, certificate not checked
	case encrypt:
		sslmode = "verify-full"
	}

	q := url.Values{}
	q.Set("sslmode", sslmode)
	q.Set("connect_timeout", strconv.Itoa(int(connectTimeout.Seconds())))
	q.Set("application_name", "bryter")

	u := &url.URL{
		Scheme:   "postgres",
		Host:     fmt.Sprintf("%s:%d", d.cfg.Host, d.cfg.Port),
		Path:     "/" + d.cfg.Database,
		RawQuery: q.Encode(),
	}
	if d.cfg.User != "" {
		if pass != "" {
			u.User = url.UserPassword(d.cfg.User, pass)
		} else {
			u.User = url.User(d.cfg.User)
		}
	}
	return "pgx", u.String(), nil
}

func (d *DB) mysqlDSN() (string, string, error) {
	pass, err := d.password()
	if err != nil {
		return "", "", err
	}
	encrypt, explicit := d.encrypted()
	tls := "preferred"
	switch {
	case explicit && !encrypt:
		tls = "false"
	case encrypt && d.cfg.TrustServerCertificate:
		tls = "skip-verify"
	case encrypt:
		tls = "true"
	}

	c := mysql.NewConfig()
	c.User = d.cfg.User
	c.Passwd = pass
	c.Net = "tcp"
	c.Addr = fmt.Sprintf("%s:%d", d.cfg.Host, d.cfg.Port)
	c.DBName = d.cfg.Database
	c.TLSConfig = tls
	c.Timeout = connectTimeout
	// Without this, DATE and DATETIME arrive as raw bytes rather than times.
	c.ParseTime = true
	return "mysql", c.FormatDSN(), nil
}

// Query runs an arbitrary statement and returns the first result set as strings.
// The return value is named so the deferred timing below writes to the result
// the caller receives, not to a copy already on its way out.
func (d *DB) Query(ctx context.Context, query string, maxRows int) (res QueryResult) {
	start := time.Now()
	defer func() { res.Duration = time.Since(start) }()

	conn, err := d.open()
	if err != nil {
		res.Err = err
		return res
	}
	rows, err := conn.QueryContext(ctx, query)
	if err != nil {
		res.Err = d.explain(err)
		return res
	}
	defer rows.Close()

	cols, err := rows.Columns()
	if err != nil {
		res.Err = err
		return res
	}
	res.Columns = cols
	types := make([]string, len(cols))
	if cts, err := rows.ColumnTypes(); err == nil {
		for i, ct := range cts {
			types[i] = ct.DatabaseTypeName()
		}
	}

	vals := make([]any, len(cols))
	ptrs := make([]any, len(cols))
	for i := range vals {
		ptrs[i] = &vals[i]
	}
	for rows.Next() {
		if len(res.Rows) >= maxRows {
			res.Truncated = true
			break
		}
		if err := rows.Scan(ptrs...); err != nil {
			res.Err = err
			return res
		}
		row := make([]string, len(cols))
		for i, v := range vals {
			row[i] = formatCell(v, types[i])
		}
		res.Rows = append(res.Rows, row)
	}
	if !res.Truncated {
		res.Err = rows.Err()
	}
	return res
}

// explain adds a next step to the two az-login failures people actually hit.
func (d *DB) explain(err error) error {
	if d.cfg.Auth != "azcli" {
		return err
	}
	msg := err.Error()
	switch {
	case strings.Contains(msg, "AzureCLICredential"):
		hint := "Could not get a token from the Azure CLI. Install it, run `az login`, and check `az account show` is the right tenant."
		if os.Getenv(d.cfg.PasswordEnv) != "" {
			hint += fmt.Sprintf(" To use the SQL login from %s instead, set auth = \"sql\" for this database in the config.", d.cfg.PasswordEnv)
		}
		return fmt.Errorf("%w\n\n%s", err, hint)
	case strings.Contains(msg, "token-identified principal"):
		return fmt.Errorf("%w\n\nThe Azure CLI login worked, but your account is not a user in %s. Ask a DB admin to run CREATE USER [you@example.com] FROM EXTERNAL PROVIDER.", err, d.cfg.Database)
	}
	return err
}

func formatCell(v any, dbType string) string {
	switch x := v.(type) {
	case nil:
		return "NULL"
	case []byte:
		return formatBytes(x, dbType)
	case string:
		return sanitize(x)
	case time.Time:
		if x.Hour() == 0 && x.Minute() == 0 && x.Second() == 0 && x.Nanosecond() == 0 {
			return x.Format("2006-01-02")
		}
		return x.Format("2006-01-02 15:04:05")
	case bool:
		if x {
			return "1"
		}
		return "0"
	default:
		return fmt.Sprint(x)
	}
}

// formatBytes renders a []byte column according to its SQL type: GUIDs as
// GUID strings, binary as 0x-hex, and anything else as text if it is clean UTF-8.
func formatBytes(b []byte, dbType string) string {
	switch strings.ToUpper(dbType) {
	case "UNIQUEIDENTIFIER":
		// SQL Server stores the first three groups little-endian; this undoes that.
		var u mssql.UniqueIdentifier
		if err := u.Scan(b); err == nil {
			return u.String()
		}
	case "UUID":
		// Postgres hands over the 16 bytes in reading order.
		if len(b) == 16 {
			return fmt.Sprintf("%X-%X-%X-%X-%X", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
		}
	case "BINARY", "VARBINARY", "IMAGE", "TIMESTAMP", "ROWVERSION",
		"BYTEA", "BLOB", "TINYBLOB", "MEDIUMBLOB", "LONGBLOB":
		return hexCell(b)
	}
	if utf8.Valid(b) && isCleanText(string(b)) {
		return sanitize(string(b))
	}
	return hexCell(b)
}

const maxHexBytes = 32

func hexCell(b []byte) string {
	if len(b) > maxHexBytes {
		return fmt.Sprintf("0x%s… (%d bytes)", hex.EncodeToString(b[:maxHexBytes]), len(b))
	}
	return "0x" + hex.EncodeToString(b)
}

func isCleanText(s string) bool {
	for _, r := range s {
		if r != '\t' && r != '\n' && r != '\r' && !unicode.IsPrint(r) {
			return false
		}
	}
	return true
}

// sanitize keeps text from breaking the table: collapse line breaks, drop control chars.
func sanitize(s string) string {
	if !strings.ContainsFunc(s, func(r rune) bool { return r < ' ' || r == 0x7f || !utf8.ValidRune(r) }) {
		return s
	}
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\n' || r == '\r' || r == '\t':
			return ' '
		case r < ' ' || r == 0x7f || r == utf8.RuneError:
			return -1
		}
		return r
	}, s)
}
