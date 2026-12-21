package auth

import (
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

// ErrInvalidHost means a configured host is not a plain hostname (with an optional port).
var ErrInvalidHost = errors.New("invalid GitHub host")

const (
	maxHostnameLen = 253
	maxLabelLen    = 63
)

// ParseHost validates a configured host and returns it in canonical form: lower case, without
// scheme, path or trailing slash, so "https://GHE.example.com/" and "ghe.example.com" are the same
// host. It accepts only an http(s) scheme, a DNS hostname or IPv4 address and an optional port.
// Userinfo, queries, fragments and backslashes are rejected: "github.com@attacker.example" would otherwise
// send the token to attacker.example. An empty value returns "" and no error.
func ParseHost(raw string) (string, error) {
	h := strings.TrimSpace(raw)
	if h == "" {
		return "", nil
	}
	if i := strings.IndexAny(h, "@?#\\"); i >= 0 {
		return "", invalidHost(fmt.Sprintf("%q is not allowed in a host", h[i]))
	}
	u, err := url.Parse(withScheme(strings.ToLower(h)))
	if err != nil {
		return "", invalidHost("not a hostname")
	}
	if err := checkAuthority(u); err != nil {
		return "", invalidHost(err.Error())
	}
	return u.Host, nil
}

// withScheme prefixes https:// when h has no scheme so url.Parse reads h as an authority.
func withScheme(h string) string {
	if strings.HasPrefix(h, "https://") || strings.HasPrefix(h, "http://") {
		return h
	}
	return "https://" + h
}

func checkAuthority(u *url.URL) error {
	switch {
	case u.Scheme != "https" && u.Scheme != "http":
		return errors.New("only http and https are allowed")
	case u.Opaque != "":
		return errors.New("not a hostname")
	case u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "":
		return errors.New("user info, query and fragment are not allowed")
	}
	if err := checkHostname(u.Hostname()); err != nil {
		return err
	}
	return checkPort(u.Port(), u.Host)
}

// checkHostname accepts dot-separated labels of letters, digits and hyphens (which covers IPv4).
func checkHostname(name string) error {
	if name == "" || len(name) > maxHostnameLen {
		return errors.New("hostname is empty or too long")
	}
	for label := range strings.SplitSeq(name, ".") {
		if !validLabel(label) {
			return errors.New("a hostname label is empty, too long or has characters other than letters, digits and hyphens")
		}
	}
	return nil
}

func validLabel(label string) bool {
	if label == "" || len(label) > maxLabelLen || label[0] == '-' || label[len(label)-1] == '-' {
		return false
	}
	for i := range len(label) {
		c := label[i]
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '-' {
			return false
		}
	}
	return true
}

// checkPort accepts no port or a decimal port in 1..65535. hostport guards against a bare
// trailing colon, which url.URL.Port reports as no port.
func checkPort(port, hostport string) error {
	if port == "" {
		if strings.HasSuffix(hostport, ":") {
			return errors.New("empty port")
		}
		return nil
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 || strings.HasPrefix(port, "0") {
		return errors.New("the port is not a number from 1 to 65535")
	}
	return nil
}

// invalidHost reports why a host was refused without repeating it: a mistyped host can hold
// credentials (user:token@host, ?access_token=…), and the error is printed at startup.
// Reasons only name a fixed rule or a single refused character.
func invalidHost(reason string) error {
	return fmt.Errorf("%w: %s", ErrInvalidHost, reason)
}
