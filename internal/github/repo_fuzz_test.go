package github

import (
	"strings"
	"testing"
)

// FuzzParseRepo checks that whatever ParseRepo accepts round-trips and is safe in an API path.
func FuzzParseRepo(f *testing.F) {
	for _, seed := range []string{"cli/go-gh", "a/b/c", "o/..", "o/r?x=1", "o/r%2F..", "ö/r", "o/r\x1b[2J"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, s string) {
		repo, err := ParseRepo(s)
		if err != nil {
			return
		}
		if repo.String() != s {
			t.Fatalf("ParseRepo(%q) round-trips to %q", s, repo.String())
		}
		path := repoPath(repo)
		if strings.Count(path, "/") != 2 || strings.ContainsAny(path, "?#%\\ ") || strings.Contains(path, "/../") || strings.HasSuffix(path, "/..") {
			t.Fatalf("unsafe path %q from %q", path, s)
		}
	})
}
