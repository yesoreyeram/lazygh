package auth

import (
	"errors"
	"fmt"
	"strings"
)

// DefaultHost is used when no host is configured anywhere.
const DefaultHost = "github.com"

// EnvVar names lazygh's own token environment variable; it wins over every other source.
const EnvVar = "LAZYGH_TOKEN"

// ErrNoToken means no source had a token for the host.
var ErrNoToken = errors.New("no GitHub token found")

// Credentials are the resolved host and token, plus where the token came from.
type Credentials struct {
	Host   string
	Token  Token
	Source string
}

// Resolver finds credentials. Its dependencies are injected so resolution is testable without
// touching the real environment or gh's config.
type Resolver struct {
	// Getenv reads an environment variable (os.Getenv in production).
	Getenv func(key string) string
	// GHToken looks a token up the way gh does: GH_TOKEN, GITHUB_TOKEN, GH_ENTERPRISE_TOKEN,
	// gh's config file and the OS keyring (auth.TokenForHost from go-gh in production).
	GHToken func(host string) (token, source string)
	// GHDefaultHost returns gh's default host (auth.DefaultHost from go-gh in production).
	GHDefaultHost func() (host, source string)
}

// Host picks the host: the flag value, then GH_HOST, then gh's default, then github.com.
func (r Resolver) Host(flagHost string) string {
	if h := normalizeHost(flagHost); h != "" {
		return h
	}
	if r.Getenv != nil {
		if h := normalizeHost(r.Getenv("GH_HOST")); h != "" {
			return h
		}
	}
	if r.GHDefaultHost != nil {
		if h, _ := r.GHDefaultHost(); normalizeHost(h) != "" {
			return normalizeHost(h)
		}
	}
	return DefaultHost
}

// Resolve returns credentials for host, trying LAZYGH_TOKEN first and then gh's sources.
func (r Resolver) Resolve(host string) (Credentials, error) {
	if r.Getenv != nil {
		if v := strings.TrimSpace(r.Getenv(EnvVar)); v != "" {
			return Credentials{Host: host, Token: NewToken(v), Source: EnvVar}, nil
		}
	}
	if r.GHToken != nil {
		if v, source := r.GHToken(host); strings.TrimSpace(v) != "" {
			return Credentials{Host: host, Token: NewToken(strings.TrimSpace(v)), Source: source}, nil
		}
	}
	return Credentials{}, fmt.Errorf("%w for %s: run `gh auth login --hostname %s` or set %s", ErrNoToken, host, host, EnvVar)
}

// normalizeHost strips a scheme, path and trailing slash so "https://ghe.example.com/" and
// "ghe.example.com" mean the same host.
func normalizeHost(h string) string {
	h = strings.TrimSpace(strings.ToLower(h))
	h = strings.TrimPrefix(h, "https://")
	h = strings.TrimPrefix(h, "http://")
	if i := strings.IndexByte(h, '/'); i >= 0 {
		h = h[:i]
	}
	return h
}

// RequiredScopes are the classic OAuth scopes lazygh needs for every feature.
var RequiredScopes = []string{"repo", "read:org", "notifications"}

// MissingScopes returns the required scopes absent from granted. Fine-grained tokens report no
// scopes at all; for them nothing is reported here and features fail with API errors instead.
func MissingScopes(granted []string) []string {
	if len(granted) == 0 {
		return nil
	}
	has := make(map[string]bool, len(granted))
	for _, s := range granted {
		has[strings.TrimSpace(s)] = true
	}
	var missing []string
	for _, s := range RequiredScopes {
		if has[s] || (s == "read:org" && (has["admin:org"] || has["write:org"])) {
			continue
		}
		missing = append(missing, s)
	}
	return missing
}
