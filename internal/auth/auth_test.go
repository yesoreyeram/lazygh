package auth

import (
	"errors"
	"fmt"
	"slices"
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
		name, flag, env, gh, want, wantErr string
	}{
		{name: "flag wins", flag: "https://GHE.example.com/", env: "x.io", gh: "y.io", want: "ghe.example.com"},
		{name: "GH_HOST next", env: "x.io", gh: "y.io", want: "x.io"},
		{name: "gh default next", gh: "y.io", want: "y.io"},
		{name: "github.com last", want: DefaultHost},
		{name: "invalid flag is an error, not a fall-through", flag: "github.com@evil.example", env: "x.io", wantErr: "--host"},
		{name: "invalid GH_HOST is an error", env: "x.io?y", wantErr: "GH_HOST"},
		{name: "invalid gh default is an error", gh: "a b", wantErr: "gh default host"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := Resolver{
				Getenv:        func(k string) string { return map[string]string{"GH_HOST": tt.env}[k] },
				GHDefaultHost: func() (string, string) { return tt.gh, "config" },
			}
			got, err := r.Host(tt.flag)
			if tt.wantErr != "" {
				if !errors.Is(err, ErrInvalidHost) || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("Host() error = %v, want ErrInvalidHost naming %q", err, tt.wantErr)
				}
				return
			}
			if err != nil || got != tt.want {
				t.Errorf("Host() = %q, %v, want %q", got, err, tt.want)
			}
		})
	}
}

func TestParseHost(t *testing.T) {
	tests := []struct {
		in, want string
		wantErr  bool
	}{
		{in: "", want: ""},
		{in: "  ", want: ""},
		{in: "github.com", want: "github.com"},
		{in: "GitHub.com", want: "github.com"},
		{in: "https://ghe.example.com/", want: "ghe.example.com"},
		{in: "http://ghe.example.com/api/v3", want: "ghe.example.com"},
		{in: "ghe.example.com:8443", want: "ghe.example.com:8443"},
		{in: "10.0.0.7", want: "10.0.0.7"},
		{in: "localhost", want: "localhost"},
		// Authority tricks that would redirect the token.
		{in: "github.com@attacker.example", wantErr: true},
		{in: "https://user:pw@github.com", wantErr: true},
		{in: "github.com?x=@attacker.example", wantErr: true},
		{in: "github.com#@attacker.example", wantErr: true},
		{in: "github.com?", wantErr: true},
		{in: "github.com#", wantErr: true},
		{in: `github.com\@attacker.example`, wantErr: true},
		// Not hostnames.
		{in: "ftp://github.com", wantErr: true},
		{in: "javascript:alert(1)", wantErr: true},
		{in: "-bad.example", wantErr: true},
		{in: "bad-.example", wantErr: true},
		{in: "a..b", wantErr: true},
		{in: "under_score.example", wantErr: true},
		{in: "space host", wantErr: true},
		{in: "[::1]", wantErr: true},
		{in: "github.com:", wantErr: true},
		{in: "github.com:0", wantErr: true},
		{in: "github.com:65536", wantErr: true},
		{in: "github.com:08", wantErr: true},
		{in: "gith\x1b]0;x\x07ub.com", wantErr: true},
		{in: strings.Repeat("a", 64) + ".com", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			got, err := ParseHost(tt.in)
			if tt.wantErr {
				if !errors.Is(err, ErrInvalidHost) {
					t.Fatalf("ParseHost(%q) = %q, %v, want ErrInvalidHost", tt.in, got, err)
				}
				return
			}
			if err != nil || got != tt.want {
				t.Errorf("ParseHost(%q) = %q, %v, want %q", tt.in, got, err, tt.want)
			}
		})
	}
}

func TestParseHostErrorsDontRepeatTheHost(t *testing.T) {
	const secret = "ghp_dummy0000000000000000000000000000"
	for _, in := range []string{
		"https://user:" + secret + "@ghe.example.com",
		"ghe.example.com?access_token=" + secret,
		"ghe.example.com#" + secret,
		secret + ".example.com",
		"ghe.example.com:" + secret,
		"https://" + secret + ":x@ghe.example.com",
	} {
		_, err := ParseHost(in)
		if !errors.Is(err, ErrInvalidHost) {
			t.Fatalf("ParseHost(%q) error = %v, want ErrInvalidHost", in, err)
		}
		if strings.Contains(err.Error(), "dummy") || strings.Contains(err.Error(), "ghp_") {
			t.Errorf("ParseHost(%q) error repeats the credential: %v", in, err)
		}
	}
	r := Resolver{
		Getenv:        func(k string) string { return map[string]string{"GH_HOST": "ghe.example.com?token=" + secret}[k] },
		GHDefaultHost: func() (string, string) { return "", "" },
	}
	if _, err := r.Host(""); err == nil || strings.Contains(err.Error(), "dummy") {
		t.Errorf("Host() error = %v, want one that names GH_HOST without the value", err)
	}
}

// FuzzParseHost checks that an accepted host is canonical, stable and only made of hostname
// characters, so nothing accepted can carry userinfo, a path or a query into the API URL.
func FuzzParseHost(f *testing.F) {
	for _, seed := range []string{"github.com", "https://GHE.example.com/", "a@b", "h:8443", "x?#", "[::1]:1"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, in string) {
		got, err := ParseHost(in)
		if err != nil || got == "" {
			return
		}
		if strings.Trim(got, "abcdefghijklmnopqrstuvwxyz0123456789.-:") != "" {
			t.Fatalf("ParseHost(%q) = %q contains non-hostname characters", in, got)
		}
		again, err := ParseHost(got)
		if err != nil || again != got {
			t.Fatalf("ParseHost(%q) = %q, but ParseHost(%q) = %q, %v", in, got, got, again, err)
		}
	})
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

func TestHosts(t *testing.T) {
	tests := []struct {
		name    string
		known   []string
		current string
		want    []string
	}{
		{name: "current only", current: "github.com", want: []string{"github.com"}},
		{name: "sorted and deduplicated", known: []string{"ghe.example.com", "github.com", "GitHub.com"}, current: "github.com", want: []string{"ghe.example.com", "github.com"}},
		{name: "canonical form", known: []string{"https://GHE.example.com/"}, current: "github.com", want: []string{"ghe.example.com", "github.com"}},
		{name: "invalid entries dropped", known: []string{"github.com@evil.example", "", "a b", "ghe.example.com:8443"}, current: "github.com", want: []string{"ghe.example.com:8443", "github.com"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := Resolver{GHKnownHosts: func() []string { return tt.known }}
			if got := r.Hosts(tt.current); !slices.Equal(got, tt.want) {
				t.Errorf("Hosts() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestResolveSwitchKeepsEnvTokenOnItsHost(t *testing.T) {
	ghTokens := map[string]string{"ghe.example.com": "ghe-token"}
	r := Resolver{
		Getenv:  func(k string) string { return map[string]string{EnvVar: secret}[k] },
		GHToken: func(h string) (string, string) { return ghTokens[h], "keyring" },
	}
	tests := []struct {
		name, host, wantSource, wantToken string
		wantErr                           bool
	}{
		{name: "start host uses the env token", host: "github.com", wantSource: EnvVar, wantToken: secret},
		{name: "other host uses gh's token", host: "ghe.example.com", wantSource: "keyring", wantToken: "ghe-token"},
		{name: "other host without a gh token fails", host: "other.example.com", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			creds, err := r.ResolveSwitch(tt.host, "github.com")
			if tt.wantErr {
				if !errors.Is(err, ErrNoToken) {
					t.Fatalf("err = %v, want ErrNoToken", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if creds.Source != tt.wantSource || creds.Token.Value() != tt.wantToken || creds.Host != tt.host {
				t.Errorf("got %s from %s for %s", creds.Token, creds.Source, creds.Host)
			}
		})
	}
}
