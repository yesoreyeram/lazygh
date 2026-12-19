// Package auth resolves GitHub credentials and keeps tokens out of logs and errors.
package auth

import (
	"fmt"
	"io"
)

const redacted = "[REDACTED]"

// Token holds a GitHub token. Every formatting path redacts the value, so a token can't leak
// through fmt, %v, %+v, %#v, %s or %q. Call Value only where the token is sent to GitHub.
type Token struct {
	value string
}

// NewToken wraps a raw token value.
func NewToken(value string) Token {
	return Token{value: value}
}

// Value returns the raw token. Only the HTTP client should call it.
func (t Token) Value() string {
	return t.value
}

// IsZero reports whether the token is empty.
func (t Token) IsZero() bool {
	return t.value == ""
}

// String redacts the token.
func (t Token) String() string {
	return redacted
}

// GoString redacts the token for %#v.
func (t Token) GoString() string {
	return redacted
}

// Format redacts the token for every fmt verb.
func (t Token) Format(f fmt.State, _ rune) {
	_, _ = io.WriteString(f, redacted)
}
