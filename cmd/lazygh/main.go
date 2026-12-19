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
	"github.com/yesoreyeram/lazygh/internal/github"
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
	}
	apiHost, err := resolver.Host(*host)
	if err != nil {
		return err
	}
	creds, err := resolver.Resolve(apiHost)
	if err != nil {
		return err
	}
	client, err := github.NewREST(github.Options{Host: creds.Host, Token: creds.Token, Timeout: requestTimeout})
	if err != nil {
		return err
	}

	// The browser launcher's own output would corrupt the TUI, so discard it.
	launcher := browser.New("", io.Discard, io.Discard)
	app := ui.New(ui.Deps{
		Client:         client,
		Host:           creds.Host,
		OpenURL:        launcher.Browse,
		Now:            time.Now,
		RequestTimeout: requestTimeout,
	}, version.Version)

	if _, err := tea.NewProgram(app).Run(); err != nil {
		return fmt.Errorf("run TUI: %w", err)
	}
	return nil
}
