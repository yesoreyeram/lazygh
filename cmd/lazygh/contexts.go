package main

import (
	"fmt"
	"time"

	"github.com/yesoreyeram/lazygh/internal/auth"
	"github.com/yesoreyeram/lazygh/internal/github"
	"github.com/yesoreyeram/lazygh/internal/ui"
)

// hostContexts lists gh's hosts and connects to one for :ctx (AUTH-FR-06).
type hostContexts struct {
	resolver auth.Resolver
	// startHost is the host lazygh started on, the only one LAZYGH_TOKEN is sent to.
	startHost string
	timeout   time.Duration
}

func (c hostContexts) Hosts(current string) []string {
	return c.resolver.Hosts(current)
}

func (c hostContexts) Connect(host string) (github.Client, error) {
	creds, err := c.resolver.ResolveSwitch(host, c.startHost)
	if err != nil {
		return nil, err
	}
	client, err := github.NewREST(github.Options{Host: creds.Host, Token: creds.Token, Timeout: c.timeout})
	if err != nil {
		return nil, fmt.Errorf("connect to %s: %w", host, err)
	}
	return client, nil
}

// session runs one TUI program on deps and returns the context chosen with :ctx, if any.
type session func(deps ui.Deps) (ui.Switch, bool, error)

// runSessions runs programs until one ends without switching hosts. Each switch starts a
// fresh program, so no state or in-flight reply carries over from the previous host.
func runSessions(deps ui.Deps, run session) error {
	for {
		next, switched, err := run(deps)
		if err != nil || !switched {
			return err
		}
		deps.Client, deps.Host = next.Client, next.Host
	}
}
