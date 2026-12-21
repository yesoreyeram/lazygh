package main

import (
	"strings"
	"testing"
	"testing/fstest"
)

const sha = "0123456789abcdef0123456789abcdef01234567"

func TestCheckYAML(t *testing.T) {
	step := func(s string) string { return "jobs:\n  a:\n    steps:\n" + s + "\n" }
	tests := []struct {
		name string
		yaml string
		ok   bool
	}{
		{"pinned with version comment", step("      - uses: actions/checkout@" + sha + " # v7.0.1"), true},
		{"pinned, key after name", step("      - name: x\n        uses: actions/checkout@" + sha + " # v7"), true},
		{"quoted value pinned", step("      - uses: \"actions/checkout@" + sha + "\" # v7"), true},
		{"local action", step("      - uses: ./.github/actions/setup"), true},
		{"docker image", step("      - uses: docker://alpine:3.22"), true},
		{"commented-out step", step("      # - uses: actions/checkout@v7"), true},
		{"reusable workflow pinned", "jobs:\n  a:\n    uses: o/r/.github/workflows/x.yml@" + sha + " # v1\n", true},
		{"uses as a value isn't a key", step("      - run: \"echo uses: actions/checkout@v7\""), true},
		{"multiple documents", step("      - uses: a/b@"+sha+" # v1") + "---\n" + step("      - uses: c/d@"+sha+" # v2"), true},

		{"tag", step("      - uses: actions/checkout@v7"), false},
		{"branch", step("      - uses: actions/checkout@main"), false},
		{"sha without version comment", step("      - uses: actions/checkout@" + sha), false},
		{"short sha", step("      - uses: actions/checkout@0123456 # v7"), false},
		{"uppercase sha", step("      - uses: actions/checkout@" + strings.ToUpper(sha) + " # v7"), false},
		{"flow mapping", step("      - {uses: actions/checkout@v7}"), false},
		{"double-quoted key", step("      - \"uses\": actions/checkout@v7"), false},
		{"single-quoted key", step("      - 'uses': actions/checkout@v7"), false},
		{"escaped key", step("      - \"\\u0075ses\": actions/checkout@main"), false},
		{"hex-escaped key", step("      - \"\\x75ses\": actions/checkout@main"), false},
		{"value on the next line", step("      - uses:\n          actions/checkout@v7"), false},
		{"block scalar", step("      - uses: >-\n          actions/checkout@v7"), false},
		{"alias to an unpinned ref", "x: &ref actions/checkout@v7\n" + step("      - uses: *ref"), false},
		{"key behind an alias", "k: &k uses\n" + step("      - *k : actions/checkout@v7"), false},
		{"explicit complex key", step("      - ? uses\n        : actions/checkout@v7"), false},
		{"merge key brings in an unpinned step", "base: &base {uses: actions/checkout@v7}\n" + step("      - <<: *base"), false},
		{"tagged value", step("      - uses: !!binary YWN0aW9ucy9jaGVja291dEB2Nw=="), false},
		{"mapping as a key", step("      - {uses: x}: y"), false},
		{"not YAML", "jobs: [\n", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			problems := checkYAML([]byte(tt.yaml))
			if ok := len(problems) == 0; ok != tt.ok {
				t.Errorf("ok = %v, want %v; problems: %v\n%s", ok, tt.ok, problems, tt.yaml)
			}
		})
	}
}

func TestCheckDirReportsFileAndLine(t *testing.T) {
	fsys := fstest.MapFS{
		"workflows/ci.yml":       {Data: []byte("jobs:\n  a:\n    steps:\n      - uses: actions/checkout@v7\n")},
		"workflows/ok.yaml":      {Data: []byte("jobs:\n  a:\n    steps:\n      - uses: a/b@" + sha + " # v1\n")},
		"actions/x/action.yml":   {Data: []byte("runs:\n  steps:\n    - uses: a/b@main\n")},
		"workflows/notes.md":     {Data: []byte("uses: actions/checkout@v7")},
		"dependabot.yml.example": {Data: []byte("uses: actions/checkout@v7")},
	}
	problems, err := checkDir(fsys)
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(problems, "\n")
	for _, want := range []string{"actions/x/action.yml:3:", "workflows/ci.yml:4:"} {
		if !strings.Contains(got, want) {
			t.Errorf("problems %q lack %q", got, want)
		}
	}
	if len(problems) != 2 {
		t.Errorf("problems = %v, want 2", problems)
	}
}

// FuzzCheckYAML checks that no input crashes the checker.
func FuzzCheckYAML(f *testing.F) {
	f.Add("jobs:\n  a:\n    steps:\n      - uses: actions/checkout@v7\n")
	f.Add("a: &a [*a]\n")
	f.Add("? {uses: x}\n: y\n")
	f.Fuzz(func(_ *testing.T, data string) {
		checkYAML([]byte(data))
	})
}
