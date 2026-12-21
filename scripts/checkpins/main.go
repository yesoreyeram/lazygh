// Command checkpins enforces SEC-NFR-06: every third-party action referenced from the YAML
// files under a directory (default .github) is pinned to a full commit SHA, with the version it
// resolves to in a trailing comment for Dependabot (uses: owner/repo@<40 hex> # v7). Local
// actions (./path) and docker:// images are out of scope.
//
// The files are parsed as YAML, so every spelling of a `uses` key (quoted, escaped, in a flow
// mapping, behind an alias or a complex key) is decoded before it is checked; a file that
// doesn't parse fails the check.
package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

var (
	pinnedRef      = regexp.MustCompile(`^[^@\s]+@[0-9a-f]{40}$`)
	versionComment = regexp.MustCompile(`^#\s*v\d`)
)

func main() {
	root := ".github"
	if len(os.Args) > 1 {
		root = os.Args[1]
	}
	problems, err := checkDir(os.DirFS(root))
	if err != nil {
		fmt.Fprintln(os.Stderr, "checkpins:", err)
		os.Exit(2)
	}
	if len(problems) > 0 {
		fmt.Fprintln(os.Stderr, "Actions must be pinned by commit SHA with a version comment (SEC-NFR-06):")
		for _, p := range problems {
			fmt.Fprintln(os.Stderr, "  "+filepath.Join(root, p))
		}
		os.Exit(1)
	}
	fmt.Println("all actions pinned by SHA")
}

// checkDir checks every .yml and .yaml file in fsys and returns one line per problem.
func checkDir(fsys fs.FS) ([]string, error) {
	var problems []string
	err := fs.WalkDir(fsys, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !isYAML(path) {
			return nil
		}
		data, err := fs.ReadFile(fsys, path)
		if err != nil {
			return fmt.Errorf("read %s: %w", path, err)
		}
		for _, p := range checkYAML(data) {
			problems = append(problems, path+":"+p)
		}
		return nil
	})
	return problems, err
}

func isYAML(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	return ext == ".yml" || ext == ".yaml"
}

// checkYAML returns the problems in one YAML stream, as "line: reason".
func checkYAML(data []byte) []string {
	dec := yaml.NewDecoder(strings.NewReader(string(data)))
	var problems []string
	for {
		var doc yaml.Node
		err := dec.Decode(&doc)
		if errors.Is(err, io.EOF) {
			return problems
		}
		if err != nil {
			return append(problems, "0: not valid YAML: "+err.Error())
		}
		problems = append(problems, walk(&doc, map[*yaml.Node]bool{})...)
	}
}

// walk checks every `uses` key of every mapping below n. Seen guards against alias cycles.
func walk(n *yaml.Node, seen map[*yaml.Node]bool) []string {
	if n == nil || seen[n] {
		return nil
	}
	seen[n] = true
	var problems []string
	if n.Kind == yaml.MappingNode {
		for i := 0; i+1 < len(n.Content); i += 2 {
			if key := resolve(n.Content[i]); key.Kind != yaml.ScalarNode || key.Value == "uses" {
				problems = append(problems, checkUses(key, n.Content[i+1])...)
			}
		}
	}
	for _, child := range n.Content {
		problems = append(problems, walk(child, seen)...)
	}
	return append(problems, walk(n.Alias, seen)...)
}

// checkUses checks the value of a `uses` key. A key that isn't a plain scalar (a mapping or
// sequence used as a key) can't be read as a name, so it is refused too.
func checkUses(key, value *yaml.Node) []string {
	at := func(n *yaml.Node, reason string) []string { return []string{fmt.Sprintf("%d: %s", n.Line, reason)} }
	if key.Kind != yaml.ScalarNode {
		return at(key, "complex mapping keys aren't allowed")
	}
	ref := resolve(value)
	if ref.Kind != yaml.ScalarNode || ref.Tag != "!!str" {
		return at(value, "uses must be a string")
	}
	if strings.HasPrefix(ref.Value, "./") || strings.HasPrefix(ref.Value, "docker://") {
		return nil
	}
	if !pinnedRef.MatchString(ref.Value) {
		return at(value, fmt.Sprintf("%q is not pinned to a full commit SHA", ref.Value))
	}
	if !versionComment.MatchString(strings.TrimSpace(value.LineComment)) {
		return at(value, fmt.Sprintf("%q has no '# vN' version comment", ref.Value))
	}
	return nil
}

// resolve follows an alias to the node it names.
func resolve(n *yaml.Node) *yaml.Node {
	for n.Kind == yaml.AliasNode && n.Alias != nil {
		n = n.Alias
	}
	return n
}
