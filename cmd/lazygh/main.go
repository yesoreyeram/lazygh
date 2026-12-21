// Command lazygh is a k9s-style terminal UI for GitHub.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	tea "charm.land/bubbletea/v2"
	ghauth "github.com/cli/go-gh/v2/pkg/auth"
	"github.com/cli/go-gh/v2/pkg/browser"

	"github.com/yesoreyeram/lazygh/internal/auth"
	"github.com/yesoreyeram/lazygh/internal/ui"
	"github.com/yesoreyeram/lazygh/internal/version"
)

const requestTimeout = 30 * time.Second

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "lazygh:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	flags := flag.NewFlagSet("lazygh", flag.ContinueOnError)
	host := flags.String("host", "", "GitHub host, e.g. github.com or ghe.example.com (default: $GH_HOST or gh's default)")
	showVersion := flags.Bool("version", false, "print the version and exit")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if *showVersion {
		fmt.Println("lazygh", version.Version)
		return nil
	}

	resolver := auth.Resolver{
		Getenv:        os.Getenv,
		GHToken:       ghauth.TokenForHost,
		GHDefaultHost: ghauth.DefaultHost,
		GHKnownHosts:  ghauth.KnownHosts,
	}
	apiHost, err := resolver.Host(*host)
	if err != nil {
		return err
	}
	contexts := hostContexts{resolver: resolver, startHost: apiHost, timeout: requestTimeout}
	client, err := contexts.Connect(apiHost)
	if err != nil {
		return err
	}

	// The browser launcher's own output would corrupt the TUI, so discard it.
	launcher := browser.New("", io.Discard, io.Discard)
	deps := ui.Deps{
		Client:         client,
		Host:           apiHost,
		OpenURL:        launcher.Browse,
		Now:            time.Now,
		RequestTimeout: requestTimeout,
		Contexts:       contexts,
	}
	return runSessions(deps, runProgram)
}

// runProgram runs the TUI until it quits and reports the host chosen with :ctx, if any.
func runProgram(deps ui.Deps) (ui.Switch, bool, error) {
	final, err := tea.NewProgram(ui.New(deps, version.Version)).Run()
	if err != nil {
		return ui.Switch{}, false, fmt.Errorf("run TUI: %w", err)
	}
	app, ok := final.(ui.App)
	if !ok {
		return ui.Switch{}, false, nil
	}
	next, switched := app.Next()
	return next, switched, nil
}
