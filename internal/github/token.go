package github

// TokenKind is what GitHub's response headers reveal about the token in use (AUTH-FR-08).
type TokenKind int

const (
	// TokenKindUnknown means no successful response has been seen yet.
	TokenKindUnknown TokenKind = iota
	// TokenKindClassic is a classic PAT or an OAuth app token (such as gh's): every response
	// carries X-OAuth-Scopes, possibly empty.
	TokenKindClassic
	// TokenKindScopeless is a fine-grained PAT or a GitHub App token: responses carry no
	// X-OAuth-Scopes header, and the notifications API refuses them.
	TokenKindScopeless
)

// recordedKind reads the token kind from a successful response's headers. Error responses are
// ignored: a proxy or an outage page may lack GitHub's headers whatever the token.
func recordedKind(status int, hasScopesHeader bool) TokenKind {
	switch {
	case status < 200 || status > 299:
		return TokenKindUnknown
	case hasScopesHeader:
		return TokenKindClassic
	default:
		return TokenKindScopeless
	}
}
