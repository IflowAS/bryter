package main

import (
	"fmt"
	"os"

	tea "charm.land/bubbletea/v2"
)

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "serve":
			// Must work even without a config file.
			runServe(os.Args[2:])
			return
		case "supervise":
			// Internal: the detached minder behind "up"; see supervise.go.
			runSupervise(os.Args[2:])
			return
		}
		os.Exit(runCLI(os.Args[1:]))
	}

	os.Exit(runTUI())
}

func runTUI() int {
	cfg, _, err := loadConfig()
	if err != nil {
		fmt.Fprintf(os.Stderr, "bryter: %v\n", err)
		return 1
	}

	mgr := newManager(cfg)
	dbs := newDBs(cfg.Databases)
	defer func() {
		for _, db := range dbs {
			db.Close()
		}
	}()

	p := tea.NewProgram(newModel(cfg, mgr, dbs))
	go func() {
		mgr.checkPorts() // so autostart skips servers already running elsewhere
		mgr.autostart()
		mgr.watchPorts()
	}()

	_, runErr := p.Run()

	// Processes are supervised independently of this program, so quitting the
	// TUI leaves them running on purpose.
	mgr.Refresh()
	if n := mgr.runningCount(); n > 0 {
		fmt.Fprintf(os.Stderr, "%d process(es) still running — \"bryter status\" to see them, \"bryter down --all\" to stop them.\n", n)
	}

	if runErr != nil {
		fmt.Fprintf(os.Stderr, "bryter: %v\n", runErr)
		return 1
	}
	return 0
}
