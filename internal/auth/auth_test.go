package auth

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

const secret = "ghp_supersecretvalue"

func TestTokenNeverFormatsItsValue(t *testing.T) {
	tok := NewToken(secret)
	creds := Credentials{Host: "github.com", Token: tok, Source: "env"}
	for _, format := range []string{"%v", "%+v", "%#v", "%s", "%q", "%x", "%d"} {
		for _, value := range []any{tok, &tok, creds, &creds} {
			if out := fmt.Sprintf(format, value); strings.Contains(out, secret) {
				t.Errorf("%s of %T leaked the token: %s", format, value, out)
			}
		}
	}
	if tok.Value() != secret {
		t.Errorf("Value() = %q", tok.Value())
	}
}

func TestResolve(t *testing.T) {
	tests := []struct {
		name       string
		env        map[string]string
		ghToken    string
		wantSource string
		wantErr    bool
	}{
		{name: "lazygh env wins", env: map[string]string{EnvVar: " a "}, ghToken: "b", wantSource: EnvVar},
		{name: "falls back to gh", ghToken: "b", wantSource: "oauth_token"},
		{name: "nothing found", wantErr: true},
		{name: "blank values ignored", env: map[string]string{EnvVar: "  "}, ghToken: " ", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := Resolver{
				Getenv:  func(k string) string { return tt.env[k] },
				GHToken: func(string) (string, string) { return tt.ghToken, "oauth_token" },
			}
			creds, err := r.Resolve("github.com")
			if tt.wantErr {
				if !errors.Is(err, ErrNoToken) {
					t.Fatalf("err = %v, want ErrNoToken", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if creds.Source != tt.wantSource || strings.TrimSpace(creds.Token.Value()) != creds.Token.Value() {
				t.Errorf("got source %q, token not trimmed or wrong", creds.Source)
			}
		})
	}
}

func TestHost(t *testing.T) {
	tests := []struct {
		name, flag, env, gh, want string
	}{
		{name: "flag wins", flag: "https://GHE.example.com/", env: "x.io", gh: "y.io", want: "ghe.example.com"},
		{name: "GH_HOST next", env: "x.io", gh: "y.io", want: "x.io"},
		{name: "gh default next", gh: "y.io", want: "y.io"},
		{name: "github.com last", want: DefaultHost},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := Resolver{
				Getenv:        func(k string) string { return map[string]string{"GH_HOST": tt.env}[k] },
				GHDefaultHost: func() (string, string) { return tt.gh, "config" },
			}
			if got := r.Host(tt.flag); got != tt.want {
				t.Errorf("Host() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestMissingScopes(t *testing.T) {
	tests := []struct {
		granted []string
		want    string
	}{
		{granted: nil, want: ""},
		{granted: []string{"repo", "read:org", "notifications"}, want: ""},
		{granted: []string{"repo", "admin:org"}, want: ""},
		{granted: []string{"public_repo", "notifications"}, want: "repo,read:org"},
		{granted: []string{"gist"}, want: "repo,read:org,notifications"},
		{granted: []string{" repo ", "write:org", "notifications"}, want: ""},
	}
	for _, tt := range tests {
		if got := strings.Join(MissingScopes(tt.granted), ","); got != tt.want {
			t.Errorf("MissingScopes(%v) = %q, want %q", tt.granted, got, tt.want)
		}
	}
}

func TestHasScope(t *testing.T) {
	tests := []struct {
		name    string
		granted []string
		want    string
		has     bool
	}{
		{name: "direct", granted: []string{"notifications"}, want: "notifications", has: true},
		{name: "repo includes notifications", granted: []string{"repo"}, want: "notifications", has: true},
		{name: "repo includes public_repo", granted: []string{"repo"}, want: "public_repo", has: true},
		{name: "admin:org includes read:org", granted: []string{"admin:org"}, want: "read:org", has: true},
		{name: "admin:org includes write:org", granted: []string{"admin:org"}, want: "write:org", has: true},
		{name: "narrower does not include broader", granted: []string{"public_repo"}, want: "repo", has: false},
		{name: "read:org does not include write:org", granted: []string{"read:org"}, want: "write:org", has: false},
		{name: "nothing granted", granted: nil, want: "repo", has: false},
		{name: "no prefix matching", granted: []string{"repo"}, want: "rep", has: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := HasScope(tt.granted, tt.want); got != tt.has {
				t.Errorf("HasScope(%v, %q) = %v, want %v", tt.granted, tt.want, got, tt.has)
			}
		})
	}
}
