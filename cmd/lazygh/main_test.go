package main

import (
	"errors"
	"strings"
	"testing"

	"github.com/yesoreyeram/lazygh/internal/auth"
	"github.com/yesoreyeram/lazygh/internal/github"
	"github.com/yesoreyeram/lazygh/internal/ui"
)

func TestRunFlags(t *testing.T) {
	for _, args := range [][]string{{"--version"}, {"-h"}} {
		if err := run(args); err != nil {
			t.Errorf("run(%v) = %v", args, err)
		}
	}
	if err := run([]string{"--no-such-flag"}); err == nil {
		t.Error("unknown flag should fail")
	}
}

func TestHostContextsConnect(t *testing.T) {
	c := hostContexts{
		resolver: auth.Resolver{
			Getenv: func(k string) string { return map[string]string{auth.EnvVar: "env-token"}[k] },
			GHToken: func(h string) (string, string) {
				return map[string]string{"ghe.example.com": "ghe-token"}[h], "keyring"
			},
		},
		startHost: "github.com",
	}
	for _, host := range []string{"github.com", "ghe.example.com"} {
		if client, err := c.Connect(host); err != nil || client == nil {
			t.Errorf("Connect(%s) = %v, %v", host, client, err)
		}
	}
	_, err := c.Connect("other.example.com")
	if !errors.Is(err, auth.ErrNoToken) {
		t.Fatalf("Connect without a gh token = %v, want ErrNoToken (LAZYGH_TOKEN stays on its host)", err)
	}
	if strings.Contains(err.Error(), "env-token") {
		t.Errorf("error leaks the token: %v", err)
	}
}

func TestRunSessionsFollowsSwitches(t *testing.T) {
	fake := &github.Fake{}
	var hosts []string
	run := func(deps ui.Deps) (ui.Switch, bool, error) {
		hosts = append(hosts, deps.Host)
		switch len(hosts) {
		case 1:
			return ui.Switch{Host: "ghe.example.com", Client: fake}, true, nil
		case 2:
			if deps.Client != fake {
				t.Error("second session did not get the new client")
			}
			return ui.Switch{}, false, nil
		}
		t.Fatal("ran a session after the user quit")
		return ui.Switch{}, false, nil
	}
	if err := runSessions(ui.Deps{Host: "github.com"}, run); err != nil {
		t.Fatal(err)
	}
	if strings.Join(hosts, ",") != "github.com,ghe.example.com" {
		t.Errorf("sessions ran on %v", hosts)
	}

	boom := errors.New("boom")
	err := runSessions(ui.Deps{}, func(ui.Deps) (ui.Switch, bool, error) { return ui.Switch{Host: "x"}, true, boom })
	if !errors.Is(err, boom) {
		t.Errorf("err = %v, want the program's error", err)
	}
}
