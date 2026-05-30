// Command lazymender is a terminal UI for managing a Mender device fleet:
// browsing devices, uploading artifacts, creating deployments, and running a
// sequential "configure then deploy" workflow against a freshly accepted robot.
package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/scarydemon/lazymender/internal/config"
	"github.com/scarydemon/lazymender/internal/mock"
	"github.com/scarydemon/lazymender/internal/tui"
)

func main() {
	var (
		cfgPath     = flag.String("config", "", "path to config file (default: $XDG_CONFIG_HOME/lazymender/config.toml)")
		printConfig = flag.Bool("print-config-example", false, "print an example config file and exit")
		mockMode    = flag.Bool("mock", false, "run against a built-in in-memory mock Mender server (no real environment or PAT needed)")
	)
	flag.Parse()

	if *printConfig {
		fmt.Print(config.Example())
		return
	}

	if *mockMode {
		runMock(*cfgPath)
		return
	}

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "lazymender:", err)
		fmt.Fprintln(os.Stderr, "\nRun 'lazymender -print-config-example' to see a sample config.")
		fmt.Fprintln(os.Stderr, "Or try 'lazymender -mock' to explore with a built-in fake server.")
		os.Exit(1)
	}

	if err := tui.Run(cfg); err != nil {
		fmt.Fprintln(os.Stderr, "lazymender:", err)
		os.Exit(1)
	}
}

// runMock starts the in-process mock server and points the TUI at it. Any
// profiles from an existing config are reused; otherwise demo profiles are
// injected so the Sequential Deploy wizard works out of the box.
func runMock(cfgPath string) {
	srv := mock.Start()
	defer srv.Close()

	cfg, err := config.Load(cfgPath)
	if err != nil {
		cfg = &config.Config{}
		if p, perr := config.DefaultProfilesPath(); perr == nil {
			cfg.SetProfilesPath(p)
		}
	}
	cfg.ServerURL = srv.URL()
	cfg.PAT = "mock-token"
	if len(cfg.Profiles) == 0 {
		cfg.Profiles = config.DemoProfiles()
	}

	fmt.Fprintln(os.Stderr, "lazymender: running against in-memory mock server at", srv.URL())
	if err := tui.Run(cfg); err != nil {
		fmt.Fprintln(os.Stderr, "lazymender:", err)
		os.Exit(1)
	}
}
