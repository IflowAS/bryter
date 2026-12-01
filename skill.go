package main

import (
	_ "embed"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// "bryter skill" prints a SKILL.md describing this CLI to an AI agent. Like
// the completion scripts it avoids baking in anything the config decides: it
// points the agent at "bryter list --names" and "bryter status --json" for the
// names, so adding a server or a database never means regenerating it. The
// command and flag reference is cliUsage itself, substituted below, so that
// half cannot drift from the binary either.

//go:embed skill.md
var skillDoc string

const skillUsagePlaceholder = "{{usage}}"

func cmdSkill(f cliFlags) int {
	if len(f.args) > 0 {
		fmt.Fprintln(os.Stderr, "usage: bryter skill [--install [--project]]")
		return 2
	}
	doc := strings.ReplaceAll(skillDoc, skillUsagePlaceholder, strings.TrimRight(cliUsage, "\n"))
	if !f.has("--install") {
		fmt.Print(doc)
		return 0
	}

	dir, err := skillDir(f.has("--project"))
	if err != nil {
		return cliErr(err)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return cliErr(err)
	}
	path := filepath.Join(dir, "SKILL.md")
	if err := os.WriteFile(path, []byte(doc), 0o644); err != nil {
		return cliErr(err)
	}
	// Just the path, so that the command composes in a script.
	fmt.Println(path)
	return 0
}

// skillDir is the folder "--install" writes SKILL.md into: beside the project
// config with --project, otherwise the user's own skills folder.
func skillDir(project bool) (string, error) {
	if project {
		root, err := projectRoot()
		if err != nil {
			return "", err
		}
		return filepath.Join(root, ".claude", "skills", "bryter"), nil
	}
	base := expandHome(os.Getenv("CLAUDE_CONFIG_DIR"))
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		base = filepath.Join(home, ".claude")
	}
	return filepath.Join(base, "skills", "bryter"), nil
}

// projectRoot is the folder holding the project config, so that an installed
// skill lands with the bryter.toml it describes. Without a project config the
// working directory stands in, which is where someone running this means it.
func projectRoot() (string, error) {
	if path, err := configPath(); err == nil && isProjectConfig(path) {
		return filepath.Dir(path), nil
	}
	return os.Getwd()
}
