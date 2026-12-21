package github

import (
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/cli/go-gh/v2/pkg/api"

	"github.com/yesoreyeram/lazygh/internal/auth"
)

// maxSSOHeaderLen bounds the X-GitHub-SSO value that is parsed at all.
const maxSSOHeaderLen = 1024

var (
	// ssoPath is the only path an SSO authorization link may have: /orgs/<org>/sso.
	ssoPath = regexp.MustCompile(`^/orgs/[A-Za-z0-9](?:[A-Za-z0-9-]{0,38})/sso$`)
	// ssoRequestID is the value of the authorization_request parameter.
	ssoRequestID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,256}$`)
)

// SSOError reports a request GitHub refused because an organization enforces SAML single
// sign-on and the token isn't authorized for it (AUTH-FR-07). URL is the organization's
// authorization page on the configured host, or empty when GitHub sent no usable link.
type SSOError struct {
	URL string
	Err error
}

func (e *SSOError) Error() string {
	return "an organization enforces SAML SSO and the token isn't authorized for it; " + e.Fix()
}

// Fix says how to authorize the token.
func (e *SSOError) Fix() string {
	if e.URL == "" {
		return "authorize the token for the organization from your GitHub token settings"
	}
	return "authorize it at " + e.URL
}

func (e *SSOError) Unwrap() error { return e.Err }

// asSSOError recognises a 403 that carries "X-GitHub-SSO: required". The link in the header is
// only shown, never requested, and only when it points at the organization's SSO page on host;
// anything else is dropped (AUTH-FR-07, SEC-FR-03).
func asSSOError(err error, host string) (*SSOError, bool) {
	var httpErr *api.HTTPError
	if !errors.As(err, &httpErr) || httpErr.StatusCode != http.StatusForbidden {
		return nil, false
	}
	link, required := parseSSOHeader(httpErr.Headers.Get("X-Github-Sso"), host)
	if !required {
		return nil, false
	}
	return &SSOError{URL: link, Err: err}, true
}

// parseSSOHeader reads an X-GitHub-SSO value such as
// "required; url=https://github.com/orgs/octo/sso?authorization_request=AbC". It reports
// whether SSO authorization is required and returns the link rebuilt from validated parts, or
// "" when the link is missing or isn't https://<host>/orgs/<org>/sso.
func parseSSOHeader(value, host string) (link string, required bool) {
	if len(value) > maxSSOHeaderLen {
		return "", false
	}
	parts := strings.Split(value, ";")
	if !strings.EqualFold(strings.TrimSpace(parts[0]), "required") {
		return "", false
	}
	for _, part := range parts[1:] {
		if raw, ok := strings.CutPrefix(strings.TrimSpace(part), "url="); ok {
			return ssoLink(raw, host), true
		}
	}
	return "", true
}

// ssoLink validates raw as https://<host>/orgs/<org>/sso with at most an authorization_request
// parameter and returns it rebuilt from those parts, or "".
func ssoLink(raw, host string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Fragment != "" || u.Opaque != "" {
		return ""
	}
	if host == "" || !strings.EqualFold(u.Host, host) || !ssoPath.MatchString(u.Path) {
		return ""
	}
	query, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return ""
	}
	link := "https://" + strings.ToLower(host) + u.Path
	switch {
	case len(query) == 0:
		return link
	case len(query) == 1 && len(query["authorization_request"]) == 1:
		id := query.Get("authorization_request")
		if !ssoRequestID.MatchString(id) {
			return ""
		}
		return link + "?authorization_request=" + id
	default:
		return ""
	}
}

// ClassicTokenError reports a notifications request refused because the token is a
// fine-grained PAT or a GitHub App token, which the notifications API doesn't accept
// (AUTH-FR-08).
type ClassicTokenError struct {
	Err error
}

func (e *ClassicTokenError) Error() string {
	return "fine-grained and GitHub App tokens can't read notifications; " + e.Fix()
}

// Fix says how to get a token the notifications API accepts.
func (e *ClassicTokenError) Fix() string {
	return "use a classic token: gh auth login, or a classic PAT with the " +
		strings.Join(auth.RequiredScopes, ", ") + " scopes"
}

func (e *ClassicTokenError) Unwrap() error { return e.Err }

// classifyClassicOnly turns a 403 without X-OAuth-Scopes into a *ClassicTokenError. Only the
// notifications endpoints use it: elsewhere such a 403 means the token lacks a permission.
func classifyClassicOnly(err error) error {
	var httpErr *api.HTTPError
	if !errors.As(err, &httpErr) || httpErr.StatusCode != http.StatusForbidden {
		return err
	}
	if _, classic := httpErr.Headers["X-Oauth-Scopes"]; classic {
		return err
	}
	var ssoErr *SSOError
	if errors.As(err, &ssoErr) {
		return err
	}
	return &ClassicTokenError{Err: err}
}
