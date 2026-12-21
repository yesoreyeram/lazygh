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
	// GHKnownHosts lists the hosts gh has credentials for (auth.KnownHosts from go-gh in
	// production). It feeds the :ctx host list (AUTH-FR-06).
	GHKnownHosts func() []string
}

// Host picks the host: the flag value, then GH_HOST, then gh's default, then github.com. The
// first non-empty source must be a valid host (ParseHost); an invalid value is an error rather
// than a silent fall-through, so a typo never sends the token somewhere unexpected.
func (r Resolver) Host(flagHost string) (string, error) {
	for _, c := range r.hostCandidates(flagHost) {
		h, err := ParseHost(c.value)
		if err != nil {
			return "", fmt.Errorf("%s: %w", c.source, err)
		}
		if h != "" {
			return h, nil
		}
	}
	return DefaultHost, nil
}

// hostSource is one place a host can come from, in priority order.
type hostSource struct{ source, value string }

func (r Resolver) hostCandidates(flagHost string) []hostSource {
	candidates := []hostSource{{source: "--host", value: flagHost}}
	if r.Getenv != nil {
		candidates = append(candidates, hostSource{source: "GH_HOST", value: r.Getenv("GH_HOST")})
	}
	if r.GHDefaultHost != nil {
		h, source := r.GHDefaultHost()
		candidates = append(candidates, hostSource{source: "gh default host (" + source + ")", value: h})
	}
	return candidates
}

// Resolve returns credentials for host, trying LAZYGH_TOKEN first and then gh's sources.
func (r Resolver) Resolve(host string) (Credentials, error) {
	return r.resolve(host, true)
}

// resolve looks the token up; withEnv says whether LAZYGH_TOKEN may be used for host.
func (r Resolver) resolve(host string, withEnv bool) (Credentials, error) {
	if withEnv && r.Getenv != nil {
		if v := strings.TrimSpace(r.Getenv(EnvVar)); v != "" {
			return Credentials{Host: host, Token: NewToken(v), Source: EnvVar}, nil
		}
	}
	if r.GHToken != nil {
		if v, source := r.GHToken(host); strings.TrimSpace(v) != "" {
			return Credentials{Host: host, Token: NewToken(strings.TrimSpace(v)), Source: source}, nil
		}
	}
	if !withEnv {
		return Credentials{}, fmt.Errorf("%w for %s: run `gh auth login --hostname %s`", ErrNoToken, host, host)
	}
	return Credentials{}, fmt.Errorf("%w for %s: run `gh auth login --hostname %s` or set %s", ErrNoToken, host, host, EnvVar)
}

// RequiredScopes are the classic OAuth scopes lazygh needs for every feature.
var RequiredScopes = []string{"repo", "read:org", "notifications"}

// MissingScopes returns the required scopes absent from granted. Fine-grained tokens report no
// scopes at all; for them nothing is reported here and features fail with API errors instead.
func MissingScopes(granted []string) []string {
	if len(granted) == 0 {
		return nil
	}
	var missing []string
	for _, s := range RequiredScopes {
		if !HasScope(granted, s) {
			missing = append(missing, s)
		}
	}
	return missing
}

// impliedBy lists, for a scope, the broader scopes that include it.
var impliedBy = map[string][]string{
	// The notifications API accepts either scope.
	"notifications":   {"repo"},
	"public_repo":     {"repo"},
	"repo:status":     {"repo"},
	"repo_deployment": {"repo"},
	"repo:invite":     {"repo"},
	"security_events": {"repo"},
	"read:org":        {"write:org", "admin:org"},
	"write:org":       {"admin:org"},
	"read:discussion": {"write:discussion"},
}

// HasScope reports whether granted includes want, directly or through a broader scope
// (repo includes public_repo, admin:org includes read:org).
func HasScope(granted []string, want string) bool {
	for _, g := range granted {
		g = strings.TrimSpace(g)
		if g == want {
			return true
		}
		for _, broader := range impliedBy[want] {
			if g == broader {
				return true
			}
		}
	}
	return false
}
