package ui

import (
	"context"
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/yesoreyeram/lazygh/internal/github"
)

func detailAt(sha string) github.PullRequestDetail {
	return github.PullRequestDetail{
		PullRequest: github.PullRequest{Repo: github.Repo{Owner: "o", Name: "r"}, Number: 42},
		HeadSHA:     sha,
	}
}

func TestLoadPullRequestRechecksHead(t *testing.T) {
	repo := github.Repo{Owner: "o", Name: "r"}
	tests := []struct {
		name      string
		updates   []github.PullRequestDetail
		wantSHA   string
		wantErr   error
		wantCalls int // PullRequest calls
	}{
		{name: "stable head", wantSHA: "new", wantCalls: 2},
		{name: "push between details and files", updates: []github.PullRequestDetail{detailAt("old")}, wantSHA: "new", wantCalls: 3},
		{
			name:    "head keeps moving",
			updates: []github.PullRequestDetail{detailAt("a"), detailAt("b"), detailAt("c"), detailAt("d")},
			wantErr: errHeadMoving, wantCalls: 4,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := &github.Fake{
				Details:       map[int]github.PullRequestDetail{42: detailAt("new")},
				DetailUpdates: map[int][]github.PullRequestDetail{42: tt.updates},
				Files:         map[int][]github.ChangedFile{42: {{Filename: "a.go"}}},
			}
			detail, files, err := loadPullRequest(context.Background(), fake, repo, 42)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if tt.wantErr == nil && (detail.HeadSHA != tt.wantSHA || len(files) != 1) {
				t.Errorf("detail = %+v, files = %v", detail, files)
			}
			calls := 0
			for _, c := range fake.Calls {
				if c == "PullRequest" {
					calls++
				}
			}
			if calls != tt.wantCalls {
				t.Errorf("PullRequest called %d times, want %d (%v)", calls, tt.wantCalls, fake.Calls)
			}
		})
	}
}

func TestLoadPullRequestPropagatesErrors(t *testing.T) {
	for _, method := range []string{"PullRequest", "PullRequestFiles"} {
		t.Run(method, func(t *testing.T) {
			boom := errors.New("boom")
			fake := &github.Fake{MethodErrs: map[string]error{method: boom}}
			if _, _, err := loadPullRequest(context.Background(), fake, github.Repo{Owner: "o", Name: "r"}, 1); !errors.Is(err, boom) {
				t.Errorf("err = %v", err)
			}
		})
	}
}

func TestReviewPinsToRecheckedHead(t *testing.T) {
	fake := sampleFake()
	stale := fake.Details[42]
	stale.HeadSHA = "0ld0000"
	fake.DetailUpdates = map[int][]github.PullRequestDetail{42: {stale}}
	h := newHarness(t, fake)
	h.key("enter")
	h.key("S")
	h.key("ctrl+s") // Approve needs no summary
	if len(fake.Submitted) != 1 || fake.Submitted[0].CommitID != "abc1234def" {
		t.Fatalf("submitted %+v, want commit abc1234def", fake.Submitted)
	}
}

func TestReviewRetriesAfterMovingHead(t *testing.T) {
	fake := sampleFake()
	moving := make([]github.PullRequestDetail, 0, maxLoadAttempts+1)
	for _, sha := range []string{"a1", "b2", "c3", "d4"} {
		d := fake.Details[42]
		d.HeadSHA = sha
		moving = append(moving, d)
	}
	fake.DetailUpdates = map[int][]github.PullRequestDetail{42: moving}
	h := newHarness(t, fake)
	h.key("enter")
	h.assertView("new commits kept arriving", "R retry")
	h.key("R")
	h.assertView("main.go · +2 −1 · file 1/2")
}

func TestRefreshFailureKeepsList(t *testing.T) {
	fake := sampleFake()
	h := newHarness(t, fake)
	fake.Err = errors.New("offline")
	h.key("R")
	h.assertView("refresh notifications: offline · showing earlier results", "Mentioned here")

	fake.Err = nil
	h.key(":")
	h.typeText("prs")
	h.key("enter")
	fake.Err = errors.New("offline")
	h.key("R")
	h.assertView("refresh pull requests: offline", "alice")
}

func TestNotificationURL(t *testing.T) {
	deps := Deps{Host: "github.com"}
	repo := github.Repo{Owner: "o", Name: "r"}
	tests := []struct {
		typ    string
		number int
		want   string
	}{
		{"PullRequest", 4, "https://github.com/o/r/pull/4"},
		{"Issue", 7, "https://github.com/o/r/issues/7"},
		{"Discussion", 9, "https://github.com/o/r/discussions/9"},
		{"Discussion", 0, "https://github.com/o/r/discussions"},
		{"Release", 0, "https://github.com/o/r/releases"},
		{"CheckSuite", 0, "https://github.com/o/r/actions"},
		{"Commit", 0, "https://github.com/o/r/commits"},
		{"RepositoryVulnerabilityAlert", 0, "https://github.com/o/r"},
	}
	for _, tt := range tests {
		t.Run(tt.typ, func(t *testing.T) {
			got := deps.notificationURL(github.Notification{Repo: repo, Type: tt.typ, Number: tt.number})
			if got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
			if strings.Contains(got, "/issues/") && tt.typ != "Issue" {
				t.Errorf("%s opened an issue URL", tt.typ)
			}
		})
	}
}

func TestActionsRefreshFailureKeepsList(t *testing.T) {
	fake := jobsFake()
	h := newHarness(t, fake)
	h.command("runs o/r")
	fake.Err = errors.New("offline")
	h.key("R")
	h.assertView("refresh workflow runs: offline", "CI #42")

	fake.Err = nil
	h.key("enter")
	fake.Err = errors.New("offline")
	h.key("R")
	h.assertView("refresh jobs: offline", "Run tests")
}

// TestSuggestionRefusesLinesWithControls covers SEC-FR-12: a line holding an escape sequence
// can't be prefilled unchanged and safely, so the suggestion is refused with a note instead of
// silently dropping bytes the reviewer never saw. A clean line is prefilled as is.
func TestSuggestionRefusesLinesWithControls(t *testing.T) {
	fake := sampleFake()
	fake.Files[42][0].Patch = "@@ -1 +1,2 @@\n-a\n+b \x1b]0;pwned\x07c\n+\tclean"
	h := newHarness(t, fake)
	h.key("enter")
	h.key("j") // the added line with the escape sequence
	h.key("s")
	h.assertView("control characters on this line; use c to comment")
	if raw := h.app.View().Content; strings.Contains(raw, "\x1b]0;") {
		t.Error("terminal escape from a patch line reached the screen")
	}
	h.key("j") // the clean line
	h.key("s")
	h.key("ctrl+s")
	h.key("S")
	h.typeText("see suggestion") // Comment, preselected with drafts, needs a summary
	h.key("ctrl+s")
	if len(fake.Submitted) != 1 || len(fake.Submitted[0].Comments) != 1 ||
		fake.Submitted[0].Comments[0].Body != "```suggestion\n\tclean\n```" {
		t.Errorf("submitted %+v", fake.Submitted)
	}
}

// TestDiffShowsControlStrings covers SEC-FR-12: an OSC string in a patch line is shown with a
// visible marker, so its payload isn't hidden, and an unterminated one doesn't swallow the rest
// of the line.
func TestDiffShowsControlStrings(t *testing.T) {
	fake := sampleFake()
	fake.Files[42][0].Patch = "@@ -1 +1,2 @@\n-ok\n+x := 1 \x1b]0;evil()\x07// ok\n+y \x1b]8;;hidden tail"
	h := newHarness(t, fake)
	h.key("enter")
	h.assertView("+x := 1 ␛]0;evil()␇// ok", "+y ␛]8;;hidden tail")
	if raw := h.app.View().Content; strings.Contains(raw, "\x1b]") {
		t.Error("an escape sequence from a patch line reached the screen")
	}
}

// TestDiffShowsHiddenFormatCharacters covers SEC-FR-10: a right-to-left override in a patch
// line (Trojan Source) is shown as a marker instead of reordering the code on screen.
func TestDiffShowsHiddenFormatCharacters(t *testing.T) {
	fake := sampleFake()
	fake.Files[42][0].Patch = "@@ -1 +1 @@\n-ok\n+if isAdmin \u202e} \u2066{ grant()\u2069"
	h := newHarness(t, fake)
	h.key("enter")
	h.assertView("+if isAdmin <U+202E>} <U+2066>{ grant()<U+2069>")
	if raw := h.app.View().Content; strings.ContainsAny(raw, "\u202e\u2066\u2069") {
		t.Error("a bidirectional control from a patch line reached the screen")
	}
}

// A refresh in flight when a thread is marked done is started again, and its stale reply is
// dropped, so the done thread doesn't come back.
func TestInboxActionDuringRefreshIsNotUndone(t *testing.T) {
	for _, tc := range []struct {
		key, call string
		gone      bool
	}{
		{"d", "MarkThreadDone 2", true},
		{"r", "MarkThreadRead 2", false},
	} {
		t.Run(tc.key, func(t *testing.T) {
			f := sampleFake()
			before := append([]github.Notification(nil), f.Inbox...)
			h := newHarness(t, f)
			a := h.app.(App)
			a.inbox.loading, a.inbox.loadGen = true, 5 // a refresh is on its way
			h.app = a

			// What GitHub answers once the action has landed.
			f.Inbox = []github.Notification{before[0]}
			if !tc.gone {
				read := before[1]
				read.Unread = false
				f.Inbox = append(f.Inbox, read)
			}
			calls := countCalls(f.Calls, "Notifications", true)
			h.key(tc.key) // first row: thread 2, the review request
			if !contains(f.Calls, tc.call) {
				t.Fatalf("calls = %v", f.Calls)
			}
			if got := countCalls(f.Calls, "Notifications", true); got != calls+1 {
				t.Errorf("the refresh in flight was not started again (%d calls, want %d)", got, calls+1)
			}

			h.send(inboxLoadedMsg{gen: 5, items: before}) // the stale reply arrives last
			h.assertView("Inbox (1 unread)")
			if shown := strings.Contains(h.view(), "Fix panel"); shown == tc.gone {
				t.Errorf("thread 2 shown = %v after %s", shown, tc.call)
			}
		})
	}
}

func TestInboxDropsSupersededRefresh(t *testing.T) {
	f := sampleFake()
	h := newHarness(t, f)
	h.key("R")
	gen := h.app.(App).inbox.loadGen
	h.send(inboxLoadedMsg{gen: gen - 1, items: nil})
	h.assertView("Inbox (2 unread)", "Mentioned here")
}

// A slower reply to an earlier search can't put back a pull request a newer search dropped,
// such as one just reviewed.
func TestPRListsDropSupersededReplies(t *testing.T) {
	f := sampleFake()
	h := newHarness(t, f)
	h.command("prs")
	stale := h.app.(App).prs.lists[github.PRReviewRequested].loadGen
	f.ReviewQueue = nil // reviewed meanwhile
	h.key("R")
	h.assertView("review requested (0)", "No reviews waiting on you.")
	h.send(prsLoadedMsg{query: github.PRReviewRequested, gen: stale, items: sampleFake().ReviewQueue})
	h.assertView("review requested (0)")
	if strings.Contains(h.view(), "Fix panel render") {
		t.Error("a superseded reply put the reviewed pull request back")
	}
}

func TestReviewSummaryIsProtectedOnLeave(t *testing.T) {
	h := newHarness(t, sampleFake())
	h.key("enter")
	h.key("S")
	h.typeText("Looks good overall")
	h.key("esc") // back to browsing; the summary is kept
	h.key("esc")
	h.assertView("The review summary will be discarded. Press esc again to leave")
	h.send(tea.KeyPressMsg{Code: ':', Text: ":"})
	h.typeText("prs")
	h.key("enter")
	h.assertView("submit (S) or discard (esc) your pending review first")
	h.key("esc")
	h.key("esc")
	h.assertView("Inbox (2 unread)")
}

func TestReviewUnsentWork(t *testing.T) {
	h := newHarness(t, sampleFake())
	h.key("enter")
	h.key("j")
	h.key("c")
	h.typeText("note")
	h.key("ctrl+s")
	h.key("S")
	h.typeText("summary")
	h.key("esc")
	h.key("esc")
	h.assertView("1 pending comment(s) and the review summary will be discarded")
}

func TestFooterKeepsStatusVisible(t *testing.T) {
	long := "token lacks the notifications scope; run gh auth refresh -s notifications"
	tests := []struct {
		name, crumb, status string
		width               int
		want                string
	}{
		{"fits", "<inbox>", "✗ boom", 20, "N <inbox>     ✗ boom"},
		{"crumb is cut for the status", "<runs> o/r › <jobs> build", "✗ failed", 20, "N <runs> o… ✗ failed"},
		{"status wider than the line", "<inbox>", long, 20, "N token lacks the n…"},
		{"no status", "<inbox> › a long breadcrumb", "", 20, "N <inbox> › a long …"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ansi.Strip(spreadStatus("N ", tt.crumb, tt.status, tt.width))
			if got != tt.want {
				t.Errorf("spreadStatus = %q, want %q", got, tt.want)
			}
			if w := ansi.StringWidth(got); w > tt.width {
				t.Errorf("width %d > %d", w, tt.width)
			}
		})
	}
}

func TestFooterShowsLongErrorAt80Columns(t *testing.T) {
	h := newHarness(t, sampleFake())
	h.send(tea.WindowSizeMsg{Width: 80, Height: 24})
	h.key("enter") // review o/r#42: a long breadcrumb
	status := "submit (S) or discard (esc) your pending review first"
	h.key("j")
	h.key("c")
	h.typeText("note")
	h.key("ctrl+s")
	h.send(tea.KeyPressMsg{Code: ':', Text: ":"})
	h.typeText("prs")
	h.key("enter")
	lines := strings.Split(h.view(), "\n")
	footer := lines[len(lines)-1]
	if !strings.Contains(footer, "✗ "+status) {
		t.Errorf("footer cuts the status: %q", footer)
	}
}

// openReviewNow sends openReviewMsg for o/r#42 and returns its load command unrun, so a test
// can decide when the reply arrives.
func (h *harness) openReviewNow() tea.Cmd {
	h.t.Helper()
	m, load := h.app.Update(openReviewMsg{repo: github.Repo{Owner: "o", Name: "r"}, number: 42})
	h.app = m
	return load
}

// TestReviewIgnoresRepliesFromAnEarlierVisit: leaving a review while it loads and opening the
// same pull request again must not let the first load replace the second visit's draft.
func TestReviewIgnoresRepliesFromAnEarlierVisit(t *testing.T) {
	h := newHarness(t, sampleFake())
	firstLoad := h.openReviewNow()
	h.key("esc") // leave while loading
	h.assertView("Inbox (2 unread)")

	secondLoad := h.openReviewNow()
	stale := firstLoad()
	h.send(stale)
	h.assertView("Loading")
	h.send(secondLoad())
	h.key("j")
	h.key("c")
	h.typeText("note")
	h.key("ctrl+s")
	h.send(stale)
	h.key("esc")
	h.assertView("1 pending comment(s) will be discarded")
}

func TestReviewIgnoresSubmitRepliesFromAnEarlierVisit(t *testing.T) {
	h := newHarness(t, sampleFake())
	h.key("enter")
	h.key("esc")
	h.key("enter")
	h.key("j")
	h.key("c")
	h.typeText("note")
	h.key("ctrl+s")
	h.send(reviewSubmittedMsg{visit: 1, event: github.EventApprove})
	h.assertView("REVIEW", "main.go")
	h.key("esc")
	h.assertView("1 pending comment(s) will be discarded")
}

// TestSecondOpenWhileReviewOpenIsIgnored: two enters can queue two opens before either is
// handled; the second must not make the review its own parent, or esc could never leave it.
func TestSecondOpenWhileReviewOpenIsIgnored(t *testing.T) {
	h := newHarness(t, sampleFake())
	load := h.openReviewNow()
	again := h.openReviewNow()
	if again != nil {
		t.Error("a second open started another load")
	}
	h.send(load())
	h.key("esc")
	h.assertView("Inbox (2 unread)")
}

// TestQuitCommandProtectsPendingReview: :q and :quit warn like q does; :q! quits anyway.
func TestQuitCommandProtectsPendingReview(t *testing.T) {
	for _, cmd := range []string{"q", "quit", "exit"} {
		t.Run(cmd, func(t *testing.T) {
			h := newHarness(t, sampleFake())
			h.key("enter")
			h.key("j")
			h.key("c")
			h.typeText("note")
			h.key("ctrl+s")
			h.key(":")
			h.typeText(cmd)
			h.key("enter")
			if h.quit {
				t.Fatalf(":%s discarded a pending review", cmd)
			}
			h.assertView(pendingReviewStatus + "; :q! quits anyway")
			h.key(":")
			h.typeText("q!")
			h.key("enter")
			if !h.quit {
				t.Error(":q! did not quit")
			}
		})
	}
	h := newHarness(t, sampleFake())
	h.key(":")
	h.typeText("q")
	h.key("enter")
	if !h.quit {
		t.Error(":q without a pending review did not quit")
	}
}

// TestOmittedPatchExplainsItself covers SEC-FR-17 in the review: a file whose patch was
// dropped by the patch budget says so instead of blaming GitHub.
func TestOmittedPatchExplainsItself(t *testing.T) {
	fake := sampleFake()
	fake.Files[42][1] = github.ChangedFile{Filename: "huge.sql", Status: "added", Additions: 900000, PatchOmitted: true}
	for _, size := range []tea.WindowSizeMsg{{Width: 80, Height: 24}, {Width: 200, Height: 60}} {
		h := newHarness(t, fake)
		h.send(size)
		h.key("enter")
		h.key("]")
		h.assertView("huge.sql", "Diff not loaded: this pull request's diffs pass lazygh's 64 MiB limit.", "Press o to open it in the browser.")
	}
}

// TestDelayedCloseFromAnEarlierVisitIsIgnored: closing is asynchronous, so a close (or the
// close that follows a submission) from an earlier visit can arrive after another review
// opened; it must not close that review or lose its draft.
func TestDelayedCloseFromAnEarlierVisitIsIgnored(t *testing.T) {
	for _, stale := range []closeReviewMsg{{visit: 1}, {visit: 1, refresh: true}} {
		t.Run(map[bool]string{false: "close", true: "submitted"}[stale.refresh], func(t *testing.T) {
			h := newHarness(t, sampleFake())
			h.key("enter")
			h.key("esc")
			h.key("enter")
			h.key("j")
			h.key("c")
			h.typeText("note")
			h.key("ctrl+s")
			h.send(stale)
			h.assertView("REVIEW", "main.go")
			h.key("esc")
			h.assertView("1 pending comment(s) will be discarded")
			h.send(closeReviewMsg{visit: 2})
			h.assertView("Inbox (2 unread)")
		})
	}
}
