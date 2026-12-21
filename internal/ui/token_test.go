package ui

import (
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/yesoreyeram/lazygh/internal/github"
)

const ssoLink = "https://github.com/orgs/octo-org/sso?authorization_request=A1b2C3d4E5f6G7h8"

func ssoErr(link string) error {
	return &github.SSOError{URL: link, Err: errors.New("HTTP 403: Resource protected by organization SAML enforcement")}
}

func classicErr() error {
	return &github.ClassicTokenError{Err: errors.New("HTTP 403: Resource not accessible by personal access token")}
}

func TestTokenRefusalsDegradeEachFeature(t *testing.T) {
	tests := []struct {
		name   string
		method string
		err    error
		keys   []string
		want   []string
	}{
		{
			name:   "SSO refusal shows the authorization link",
			method: "PullRequest",
			err:    ssoErr(ssoLink),
			keys:   []string{"enter"},
			want: []string{
				"Can't show the pull request: an organization enforces SAML SSO",
				"and this token isn't authorized for it.",
				"Authorize it at:", ssoLink,
				"Then press R to retry or esc to go back.",
			},
		},
		{
			name:   "SSO refusal without a usable link",
			method: "PullRequests",
			err:    ssoErr(""),
			keys:   []string{":", "p", "r", "s", "enter"},
			want:   []string{"Can't show pull requests: an organization enforces SAML SSO", "Authorize it for the organization in your GitHub token settings."},
		},
		{
			name:   "fine-grained token on the inbox",
			method: "Notifications",
			err:    classicErr(),
			want: []string{
				"Can't show notifications: the notifications API needs a classic token.",
				"Fine-grained PATs and GitHub App tokens can't read notifications.",
				"Run gh auth login, or use a classic PAT with repo, read:org, notifications.",
				"Then press R to retry.",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := sampleFake()
			if tt.method == "Notifications" {
				fake.Inbox = nil
			}
			fake.MethodErrs = map[string]error{tt.method: tt.err}
			h := newHarness(t, fake)
			for _, k := range tt.keys {
				h.key(k)
			}
			h.assertView(tt.want...)
			if strings.Contains(h.view(), "HTTP 403") {
				t.Error("the raw API error should be replaced by the explanation")
			}
		})
	}
}

func TestTokenRefusalsInTheFooter(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want string
	}{
		{name: "SSO", err: ssoErr(ssoLink), want: "✗ an organization enforces SAML SSO and the token isn't authorized for it; authorize it at " + ssoLink},
		{name: "fine-grained token", err: classicErr(), want: "✗ fine-grained and GitHub App tokens can't read notifications; use a classic token"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := sampleFake()
			fake.MethodErrs = map[string]error{"MarkThreadDone": tt.err}
			h := newHarness(t, fake)
			h.send(tea.WindowSizeMsg{Width: 240, Height: 40})
			h.key("d")
			h.assertView(tt.want)
		})
	}
}

func TestScopelessTokenWarnsAtSignIn(t *testing.T) {
	tests := []struct {
		name string
		kind github.TokenKind
		warn bool
	}{
		{name: "fine-grained or app token", kind: github.TokenKindScopeless, warn: true},
		{name: "classic token", kind: github.TokenKindClassic, warn: false},
		{name: "not known yet", kind: github.TokenKindUnknown, warn: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := sampleFake()
			fake.GrantedScopes = nil
			fake.Kind = tt.kind
			h := newHarness(t, fake)
			if got := strings.Contains(h.view(), fineGrainedNote); got != tt.warn {
				t.Errorf("warning shown = %v, want %v:\n%s", got, tt.warn, h.view())
			}
		})
	}
}

func TestTokenRefusalsFitAt80x24(t *testing.T) {
	fake := sampleFake()
	fake.Inbox = nil
	fake.Kind = github.TokenKindScopeless
	fake.GrantedScopes = nil
	fake.MethodErrs = map[string]error{"Notifications": classicErr(), "PullRequest": ssoErr(ssoLink)}
	h := newHarness(t, fake)
	h.send(tea.WindowSizeMsg{Width: 80, Height: 24})
	assertFits(t, h, 80)
	h.assertView("Run gh auth login, or use a classic PAT with repo, read:org, notifications.")
	h.key(":")
	h.typeText("prs")
	h.key("enter")
	h.key("enter")
	assertFits(t, h, 80)
	h.assertView("Authorize it at:", ssoLink)
}
