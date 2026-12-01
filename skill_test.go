package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// skillText is what "bryter skill" prints.
func skillText() string {
	return strings.ReplaceAll(skillDoc, skillUsagePlaceholder, strings.TrimRight(cliUsage, "\n"))
}

func TestSkillDocFrontmatter(t *testing.T) {
	doc := skillText()
	if !strings.HasPrefix(doc, "---\nname: bryter\n") {
		t.Fatalf("SKILL.md must open with frontmatter naming the skill, got %.40q", doc)
	}
	end := strings.Index(doc[4:], "\n---\n")
	if end < 0 {
		t.Fatal("frontmatter is never closed")
	}
	if !strings.Contains(doc[:end], "description: ") {
		t.Error("frontmatter needs a description, which is what makes an agent reach for the skill")
	}
}

func TestSkillDocCarriesUsage(t *testing.T) {
	doc := skillText()
	if strings.Contains(doc, skillUsagePlaceholder) {
		t.Errorf("%s was left unsubstituted", skillUsagePlaceholder)
	}
	// The reference section is cliUsage itself, so the two cannot drift.
	for _, line := range []string{"bryter up [name...]", "bryter query <sql>", "--max-rows <n>"} {
		if !strings.Contains(doc, line) {
			t.Errorf("the usage block is missing %q", line)
		}
	}
}

// The things an agent gets wrong unprompted: opening the TUI and never
// returning, following a log forever, and writing a password into the config.
func TestSkillDocWarnsAboutTheTraps(t *testing.T) {
	doc := skillText()
	for _, want := range []string{"--follow", "TUI", "password", "down --all"} {
		if !strings.Contains(doc, want) {
			t.Errorf("SKILL.md should mention %q", want)
		}
	}
}

func TestSkillDirUser(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join("~", "elsewhere"))
	dir, err := skillDir(false)
	if err != nil {
		t.Fatal(err)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("no home directory")
	}
	if want := filepath.Join(home, "elsewhere", "skills", "bryter"); dir != want {
		t.Errorf("skillDir(false) = %q, want %q", dir, want)
	}
}

// --project installs beside the bryter.toml it describes, not in whichever
// folder the command happened to run in.
func TestSkillDirProject(t *testing.T) {
	root := t.TempDir()
	cfg := filepath.Join(root, projectConfigName)
	if err := os.WriteFile(cfg, []byte("[[servers]]\nname = \"api\"\ncmd = \"x\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BRYTER_CONFIG", cfg)

	dir, err := skillDir(true)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(root, ".claude", "skills", "bryter"); dir != want {
		t.Errorf("skillDir(true) = %q, want %q", dir, want)
	}
}
