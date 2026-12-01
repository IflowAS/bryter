package main

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func procCfg(name, group string, port int) ProcConfig {
	return ProcConfig{Name: name, Group: group, Cmd: "true", Port: port}
}

func groupedCfg() *Config {
	return &Config{
		Servers: []ProcConfig{
			procCfg("orion-api", "orion", 8080),
			procCfg("orion-desktop", "orion", 8000),
			procCfg("atlas-api", "atlas", 55000),
			procCfg("atlas-web", "atlas", 9000),
			procCfg("loose-end", "", 7000),
		},
		Tunnels: []ProcConfig{
			procCfg("ngrok-desktop", "orion", 8000),
			procCfg("ngrok-atlas", "atlas", 9000),
		},
	}
}

func names(ps []*Process) []string {
	out := make([]string, len(ps))
	for i, p := range ps {
		out[i] = p.Cfg.Name
	}
	return out
}

func TestGroupsFollowConfigOrder(t *testing.T) {
	mgr := newManager(groupedCfg())
	if !mgr.Grouped() {
		t.Fatal("config uses groups but Grouped() is false")
	}
	var got []string
	for _, g := range mgr.Groups {
		got = append(got, g.Name)
	}
	if strings.Join(got, ",") != "orion,atlas,other" {
		t.Errorf("group order = %v", got)
	}
	// servers before tunnels inside a group, entries that name none last
	want := "orion-api,orion-desktop,ngrok-desktop,atlas-api,atlas-web,ngrok-atlas,loose-end"
	if got := strings.Join(names(mgr.Ordered()), ","); got != want {
		t.Errorf("Ordered()\n got %s\nwant %s", got, want)
	}
	// All() keeps its old shape, which autostart and the CLI rely on
	wantAll := "orion-api,orion-desktop,atlas-api,atlas-web,loose-end,ngrok-desktop,ngrok-atlas"
	if got := strings.Join(names(mgr.All()), ","); got != wantAll {
		t.Errorf("All() changed: %s", got)
	}
	if g := mgr.FindGroup("ATLAS"); g == nil || len(g.Procs) != 3 {
		t.Errorf("FindGroup is not case-insensitive: %v", g)
	}
	if mgr.FindGroup("nope") != nil {
		t.Error("FindGroup invented a group")
	}
}

func TestUngroupedConfigKeepsItsShape(t *testing.T) {
	cfg := &Config{
		Servers: []ProcConfig{procCfg("web", "", 8000), procCfg("api", "", 8001)},
		Tunnels: []ProcConfig{procCfg("ngrok", "", 8000)},
	}
	mgr := newManager(cfg)
	if mgr.Grouped() || len(mgr.Groups) != 0 {
		t.Fatal("a config without groups grew groups")
	}
	if got := strings.Join(names(mgr.Ordered()), ","); got != "web,api,ngrok" {
		t.Errorf("Ordered() = %s", got)
	}
	h := sectionHeaders(mgr)
	if h[0] != "SERVERS" || h[2] != "TUNNELS" || len(h) != 2 {
		t.Errorf("headers = %v, want SERVERS at 0 and TUNNELS at 2", h)
	}
	// only tunnels: no SERVERS heading, TUNNELS at the top
	only := newManager(&Config{Tunnels: []ProcConfig{procCfg("ngrok", "", 0)}})
	if h := sectionHeaders(only); len(h) != 1 || h[0] != "TUNNELS" {
		t.Errorf("tunnels-only headers = %v", h)
	}
}

func TestSectionHeadersPerGroup(t *testing.T) {
	mgr := newManager(groupedCfg())
	h := sectionHeaders(mgr)
	want := map[int]string{0: "ORION", 3: "ATLAS", 6: "OTHER"}
	if len(h) != len(want) {
		t.Fatalf("headers = %v", h)
	}
	for i, title := range want {
		if h[i] != title {
			t.Errorf("header at %d = %q, want %q", i, h[i], title)
		}
	}
}

func TestListShowsGroupsAndKinds(t *testing.T) {
	mgr := newManager(groupedCfg())
	m := newModel(&Config{Databases: []DBConfig{{Name: "d"}}}, mgr, nil)
	m.width, m.height = 60, 30
	out := ansi.Strip(m.renderList(40, 25, true))
	for _, want := range []string{"ORION", "ATLAS", "OTHER", "orion-api", "ngrok-desktop", "tunnel"} {
		if !strings.Contains(out, want) {
			t.Errorf("list missing %q:\n%s", want, out)
		}
	}
	if strings.Index(out, "ORION") > strings.Index(out, "ATLAS") {
		t.Error("groups are out of order on screen")
	}
	// a tunnel is marked only where a group mixes the two kinds
	plain := newModel(&Config{Databases: []DBConfig{{Name: "d"}}},
		newManager(&Config{Servers: []ProcConfig{procCfg("web", "", 8000)}, Tunnels: []ProcConfig{procCfg("ngrok", "", 8000)}}), nil)
	plain.width, plain.height = 60, 30
	if out := ansi.Strip(plain.renderList(40, 20, true)); strings.Contains(out, "tunnel") {
		t.Errorf("kind marker shown without groups:\n%s", out)
	}
}

func TestGroupNameValidation(t *testing.T) {
	for _, bad := range []string{"all", "servers", "Tunnels", "web"} {
		cfg := &Config{Servers: []ProcConfig{procCfg("web", bad, 8000)}}
		if err := validateGroups(cfg); err == nil {
			t.Errorf("group %q was accepted", bad)
		}
	}
	cfg := &Config{Servers: []ProcConfig{procCfg("web", "orion", 8000)}}
	if err := validateGroups(cfg); err != nil {
		t.Errorf("ordinary group rejected: %v", err)
	}
}
