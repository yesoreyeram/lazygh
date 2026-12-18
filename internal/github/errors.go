package github

import (
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"github.com/cli/go-gh/v2/pkg/api"

	"github.com/yesoreyeram/lazygh/internal/auth"
)

// maxAcceptedScopes bounds how many scope names are taken from a response header.
const maxAcceptedScopes = 8

// scopeName matches GitHub OAuth scope names such as repo, read:org or repo_deployment. Header
// values that don't match are dropped, so only plain scope names reach error messages.
var scopeName = regexp.MustCompile(`^[a-z][a-z_]*(:[a-z_]+)?$`)

// ScopeError reports a request GitHub refused because the token lacks every OAuth scope GitHub
// accepts for it (the X-Accepted-OAuth-Scopes response header). Callers degrade the feature
// and show Error, which says which scope to add.
type ScopeError struct {
	// Needed are the scopes GitHub accepts for the request; any one of them is enough.
	Needed []string
	Err    error
}

func (e *ScopeError) Error() string {
	return fmt.Sprintf("token lacks the %s scope; run %s", e.Scopes(), e.FixCommand())
}

// Scopes lists the accepted scopes for display, e.g. "notifications or repo".
func (e *ScopeError) Scopes() string { return strings.Join(e.Needed, " or ") }

// FixCommand is the gh command that adds the first accepted scope to gh's token.
func (e *ScopeError) FixCommand() string { return "gh auth refresh -s " + e.Needed[0] }

func (e *ScopeError) Unwrap() error { return e.Err }

// IsNotFound reports whether err is GitHub's 404, for example for a job log that GitHub
// hasn't published yet.
func IsNotFound(err error) bool {
	var httpErr *api.HTTPError
	return errors.As(err, &httpErr) && httpErr.StatusCode == http.StatusNotFound
}

// classifyScopeError turns a 403 or 404 into a *ScopeError when the token was granted none of
// the scopes GitHub accepts for the request. Fine-grained tokens report no granted scopes, so
// their errors are returned unchanged.
func classifyScopeError(err error) error {
	var httpErr *api.HTTPError
	if !errors.As(err, &httpErr) {
		return err
	}
	if httpErr.StatusCode != http.StatusForbidden && httpErr.StatusCode != http.StatusNotFound {
		return err
	}
	grantedHeader, classic := httpErr.Headers["X-Oauth-Scopes"]
	if !classic || len(grantedHeader) == 0 {
		return err
	}
	accepted := acceptedScopes(httpErr.Headers.Get("X-Accepted-Oauth-Scopes"))
	if len(accepted) == 0 {
		return err
	}
	granted := splitScopes(grantedHeader[0])
	for _, s := range accepted {
		if auth.HasScope(granted, s) {
			return err
		}
	}
	return &ScopeError{Needed: accepted, Err: err}
}

// acceptedScopes parses X-Accepted-OAuth-Scopes, keeping only well-formed scope names.
func acceptedScopes(header string) []string {
	var out []string
	for _, s := range splitScopes(header) {
		if len(out) == maxAcceptedScopes {
			break
		}
		if scopeName.MatchString(s) {
			out = append(out, s)
		}
	}
	return out
}
