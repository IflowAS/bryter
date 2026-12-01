package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"
)

type Config struct {
	// DB is the old single-database form, kept so existing configs keep
	// working. loadConfig folds it into Databases, which is what everything
	// else reads.
	DB        DBConfig     `toml:"db"`
	Databases []DBConfig   `toml:"databases"`
	Servers   []ProcConfig `toml:"servers"`
	Tunnels   []ProcConfig `toml:"tunnels"`

	// HideOutput starts the TUI with the output pane hidden, so the process
	// list has the whole screen. "o" toggles it either way.
	HideOutput bool `toml:"hide_output"`

	// Root is the folder holding a project config; empty for the user config.
	Root string `toml:"-"`
}

type DBConfig struct {
	Name                   string `toml:"name"`
	Driver                 string `toml:"driver"`
	Host                   string `toml:"host"`
	Port                   int    `toml:"port"`
	Database               string `toml:"database"`
	Auth                   string `toml:"auth"`
	User                   string `toml:"user"`
	PasswordEnv            string `toml:"password_env"`
	Encrypt                *bool  `toml:"encrypt"`
	TrustServerCertificate bool   `toml:"trust_server_certificate"`
	MaxRows                int    `toml:"max_rows"`
}

// normalize fills in the defaults and rejects what cannot be used. Several of
// the defaults depend on the driver, so it is settled first.
func (d *DBConfig) normalize() error {
	switch d.Driver = strings.ToLower(d.Driver); d.Driver {
	case "", "mssql", "sqlserver":
		d.Driver = driverSQLServer
	case "postgres", "postgresql", "pg":
		d.Driver = driverPostgres
	case "mysql", "mariadb":
		// MariaDB speaks the MySQL protocol, so one driver covers both.
		d.Driver = driverMySQL
	default:
		return fmt.Errorf("driver must be one of sqlserver, postgres, mysql, mariadb, got %q", d.Driver)
	}
	if d.Port == 0 {
		d.Port = defaultPort(d.Driver)
	}
	switch d.Auth = strings.ToLower(d.Auth); d.Auth {
	case "":
		// Only SQL Server can log in through the Azure CLI.
		if d.Driver == driverSQLServer {
			d.Auth = "azcli"
		} else {
			d.Auth = "sql"
		}
	case "sql":
	case "azcli":
		if d.Driver != driverSQLServer {
			return fmt.Errorf("auth = \"azcli\" needs driver = \"sqlserver\", not %q", d.Driver)
		}
	default:
		return fmt.Errorf("auth must be \"sql\" or \"azcli\", got %q", d.Auth)
	}
	if d.PasswordEnv == "" && d.Driver == driverSQLServer {
		// Kept for SQL Server, where a "sql" login always needs a password.
		// Elsewhere an empty password_env means "no password", as local
		// trust and peer logins expect.
		d.PasswordEnv = "BRYTER_DB_PASSWORD"
	}
	if d.MaxRows <= 0 {
		d.MaxRows = 500
	}
	if d.Name == "" {
		switch {
		case d.Database != "":
			d.Name = d.Database
		case d.Host != "":
			d.Name = d.Host
		default:
			d.Name = "db"
		}
	}
	return nil
}

// label names a database in an error raised before its name is settled.
func (d *DBConfig) label(i int) string {
	if d.Name != "" {
		return fmt.Sprintf("%q", d.Name)
	}
	return fmt.Sprintf("#%d", i+1)
}

type ProcConfig struct {
	Name      string `toml:"name"`
	Group     string `toml:"group"`
	Cmd       string `toml:"cmd"`
	Dir       string `toml:"dir"`
	Port      int    `toml:"port"`
	Autostart bool   `toml:"autostart"`
}

const defaultConfig = `# bryter configuration
# Run "bryter config" to print this file's path.
#
# Everything below is an example. Replace it with your own servers, tunnels and
# databases — the names, paths and ports here are placeholders.

# Start with the output pane hidden, leaving the process list the whole screen
# (handy on a phone, or when you only watch the status). "o" toggles it.
# hide_output = true

# Databases appear in the SQL screen in the order listed; the first one is
# selected when bryter opens, and ctrl+n cycles through the rest.
# "name" is what the SQL screen shows and what "query --db <name>" takes;
# it defaults to the database name.
# "driver" is sqlserver (the default), postgres, mysql or mariadb. It decides
# the default port (1433/5432/3306) and how encrypt/trust_server_certificate
# are passed on. auth = "azcli" is SQL Server only; the others log in with
# "user" and the password from "password_env".

# A shared test server, named by IP here because it is not in every machine's
# DNS. A hostname works just as well.

[[databases]]
name = "test"
host = "192.0.2.10"
port = 1433
database = "AppDev"
# auth = "azcli" (default): log in as yourself via the Azure CLI (run "az login" once); user/password_env are ignored.
# auth = "sql": log in as "user" with the password from the "password_env" variable.
auth = "azcli"
user = "sa"
# The password is read from this environment variable and is never stored here.
password_env = "BRYTER_DB_PASSWORD"
encrypt = true
# Set this when the server has a self-signed certificate, so its chain cannot
# be verified.
trust_server_certificate = true
max_rows = 500

# A second server, for example Postgres on your own machine. Leave out
# password_env entirely for a local login that needs no password:
# [[databases]]
# name = "localhost"
# driver = "postgres"
# host = "localhost"
# database = "app"
# user = "postgres"
# password_env = "BRYTER_LOCAL_DB_PASSWORD"

# Commands run through "sh -c" on Linux/macOS and "cmd /C" on Windows.
# A leading ~ in any argument is expanded on every platform; other shell syntax
# ($VARS, &&, pipes) follows the rules of that platform's shell.
# "dir" is an optional working directory. "port" is used to detect a server already running outside bryter (tunnels: informational).
# Set autostart = true on anything you want launched when bryter opens.

[[servers]]
name = "api"
cmd  = "dotnet run --project ~/Projects/example/api/src/Example.Api"
port = 8080

[[servers]]
name = "admin-api"
cmd  = "dotnet run --project ~/Projects/example/api/src/Example.Admin.Api"
port = 8081

[[servers]]
name = "desktop"
dir  = "~/Projects/example/frontend"
cmd  = "npm run dev"
port = 8000

[[servers]]
name = "mobile"
dir  = "~/Projects/example/frontend"
cmd  = "npm run dev:mobile"
port = 9000

[[servers]]
name = "admin"
dir  = "~/Projects/example/admin"
cmd  = "npm run dev"
port = 5173

# A folder of static files, served by bryter itself — no PHP or Python needed.
[[servers]]
name = "static"
cmd  = "bryter serve ~/Projects/example/public 8989"
port = 8989

# ngrok needs "--log stdout" so it prints instead of drawing its own UI.
# bryter picks the public URL out of the log and shows it in the list.

[[tunnels]]
name = "ngrok-desktop"
cmd  = "ngrok http 8000 --host-header=localhost --log stdout"
port = 8000

[[tunnels]]
name = "ngrok-mobile"
cmd  = "ngrok http 9000 --host-header=localhost --log stdout"
port = 9000
`

// projectConfigName gives a folder, such as a checkout, servers of its own.
const projectConfigName = "bryter.toml"

// configPath is, in order: $BRYTER_CONFIG; the nearest bryter.toml in the
// working directory or one of its parents; the user config.
func configPath() (string, error) {
	if p := os.Getenv("BRYTER_CONFIG"); p != "" {
		return filepath.Abs(expandHome(p))
	}
	if wd, err := os.Getwd(); err == nil {
		for dir := wd; ; dir = filepath.Dir(dir) {
			p := filepath.Join(dir, projectConfigName)
			if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
				return p, nil
			}
			if filepath.Dir(dir) == dir {
				break
			}
		}
	}
	return userConfigPath()
}

// userConfigPath is ~/.config on Linux (honouring XDG_CONFIG_HOME),
// ~/Library/Application Support on macOS and %AppData% on Windows.
func userConfigPath() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "bryter", "config.toml"), nil
}

// isProjectConfig reports whether path is a project's config rather than the
// user config. A project keeps its own state and resolves its dirs against the
// folder the config is in.
func isProjectConfig(path string) bool {
	user, err := userConfigPath()
	return err != nil || path != user
}

// loadConfig reads the config file, writing the default one first if the user
// config is missing.
func loadConfig() (*Config, string, error) {
	path, err := configPath()
	if err != nil {
		return nil, "", err
	}
	project := isProjectConfig(path)
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		if project {
			// Only $BRYTER_CONFIG can name a project config that isn't there.
			return nil, path, fmt.Errorf("BRYTER_CONFIG is %s, which does not exist", path)
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return nil, path, err
		}
		if err := os.WriteFile(path, []byte(defaultConfig), 0o644); err != nil {
			return nil, path, err
		}
	}

	var cfg Config
	if _, err := toml.DecodeFile(path, &cfg); err != nil {
		return nil, path, fmt.Errorf("parsing %s: %w", path, err)
	}

	// A [db] table is the first database; [[databases]] follow it. With
	// neither, one unconfigured entry keeps the SQL screen explainable.
	if cfg.DB.Host != "" || len(cfg.Databases) == 0 {
		cfg.Databases = append([]DBConfig{cfg.DB}, cfg.Databases...)
	}
	dbNames := map[string]bool{}
	for i := range cfg.Databases {
		d := &cfg.Databases[i]
		if err := d.normalize(); err != nil {
			return nil, path, fmt.Errorf("%s: database %s: %w", path, d.label(i), err)
		}
		if dbNames[d.Name] {
			return nil, path, fmt.Errorf("%s: duplicate database name %q", path, d.Name)
		}
		dbNames[d.Name] = true
	}

	if len(cfg.Servers)+len(cfg.Tunnels) == 0 {
		return nil, path, fmt.Errorf("%s: no servers or tunnels configured", path)
	}
	seen := map[string]bool{}
	for _, list := range [][]ProcConfig{cfg.Servers, cfg.Tunnels} {
		for _, p := range list {
			if p.Name == "" || p.Cmd == "" {
				return nil, path, fmt.Errorf("%s: every server/tunnel needs a name and a cmd", path)
			}
			if seen[p.Name] {
				return nil, path, fmt.Errorf("%s: duplicate name %q", path, p.Name)
			}
			seen[p.Name] = true
		}
	}
	if err := validateGroups(&cfg); err != nil {
		return nil, path, fmt.Errorf("%s: %w", path, err)
	}

	// A project's commands run in the project folder unless they name a dir,
	// and a relative dir is taken from there too, not from wherever bryter
	// was started.
	if project {
		cfg.Root = filepath.Dir(path)
		for _, list := range [][]ProcConfig{cfg.Servers, cfg.Tunnels} {
			for i := range list {
				if dir := expandHome(list[i].Dir); !filepath.IsAbs(dir) {
					list[i].Dir = filepath.Join(cfg.Root, dir)
				}
			}
		}
	}
	return &cfg, path, nil
}

// validateGroups rejects group names that could not be typed on the command
// line without meaning something else: a group is selected there just like a
// name, so it may not be spelled like a built-in selector or like an entry.
func validateGroups(cfg *Config) error {
	names := map[string]bool{}
	groups := map[string]string{}
	for _, list := range [][]ProcConfig{cfg.Servers, cfg.Tunnels} {
		for _, p := range list {
			names[strings.ToLower(p.Name)] = true
			if p.Group != "" {
				groups[strings.ToLower(p.Group)] = p.Group
			}
		}
	}
	for lower, name := range groups {
		if groupArgs[lower] {
			return fmt.Errorf("group %q is a reserved word — all, servers and tunnels already select whole groups", name)
		}
		if names[lower] {
			return fmt.Errorf("group %q has the same name as a server or tunnel", name)
		}
	}
	return nil
}

func expandHome(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, p[1:])
		}
	}
	return p
}
