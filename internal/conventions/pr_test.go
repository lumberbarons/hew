package conventions

import (
	"reflect"
	"strings"
	"testing"
)

func TestPRComposeRendersSectionsThenTrailers(t *testing.T) {
	got := PRSections{
		What:    "Adds the pr command.",
		Why:     "The PR step was freeform.",
		Testing: "go test -race ./...",
		Risk:    "Two-way door; blast radius: the pr command.",
	}.Compose(PRTrailers{Fixes: []int{30}, Epics: []int{33}})
	want := `### What

Adds the pr command.

### Why

The PR step was freeform.

### Testing

go test -race ./...

### Risk

Two-way door; blast radius: the pr command.

Fixes #30
Part of #33`
	if got != want {
		t.Errorf("Compose() =\n%s\n\nwant\n%s", got, want)
	}
}

// A body an author already marked up must survive composition byte for
// byte, and the flags they left bare must come out marked up — the two
// halves of the same guarantee. The Fixes trailer is checked alongside
// because it is what the write path reads back out of the composed body.
func TestPRComposeCarriesMarkedUpTextVerbatim(t *testing.T) {
	got := PRSections{
		What:    "pr now sends `git rev-parse --abbrev-ref @{u}` as the head.",
		Why:     "The local name failed in a worktree.",
		Testing: "`go test -race ./...` is green.",
	}.Compose(PRTrailers{Fixes: []int{65}})
	want := `### What

pr now sends ` + "`git rev-parse --abbrev-ref @{u}`" + ` as the head.

### Why

The local name failed in a worktree.

### Testing

` + "`go test -race ./...`" + ` is green.

Fixes #65`
	if got != want {
		t.Errorf("Compose() =\n%s\n\nwant\n%s", got, want)
	}
	// The Fixes check trims backticks, so a marked-up body still resolves to
	// exactly one link.
	if refs := FixesReferences(got); !reflect.DeepEqual(refs, []int{65}) {
		t.Errorf("FixesReferences(Compose(...)) = %v, want [65]", refs)
	}
	// A body the author marked up properly draws no warning.
	if tokens := UnmarkedCodeText(got); len(tokens) != 0 {
		t.Errorf("UnmarkedCodeText(Compose(...)) = %v, want none", tokens)
	}
}

// pr fills an empty section from the issue body, so text create composed
// goes through Compose a second time. Neither pass may alter it.
func TestPRComposeIsStableOnAlreadyComposedText(t *testing.T) {
	issue := Sections{
		Fix:      "Send the upstream name via `--for`.",
		DoneWhen: []string{"pr passes `--for` through"},
	}.Compose()
	what := Section(issue, "Fix")
	if what != "Send the upstream name via `--for`." {
		t.Fatalf("Sections.Compose() altered the section: %q", what)
	}
	body := PRSections{What: what}.Compose(PRTrailers{Fixes: []int{65}})
	if !strings.Contains(body, what) {
		t.Errorf("re-composing changed the section:\nbody:\n%s\n\nwant it to contain %q", body, what)
	}
	if strings.Contains(body, "``") {
		t.Errorf("Compose() doubled a backtick:\n%s", body)
	}
}

// An absent section leaves no bare header behind — the same rule the issue
// template follows.
func TestPRComposeOmitsEmptySections(t *testing.T) {
	got := PRSections{Why: "  \n "}.Compose(PRTrailers{Fixes: []int{7}})
	if got != "Fixes #7" {
		t.Errorf("Compose() = %q, want just the trailer", got)
	}
	if strings.Contains(got, "###") {
		t.Errorf("Compose() kept an empty header: %q", got)
	}
}

func TestPRComposeOmitsEpicWhenAbsent(t *testing.T) {
	got := PRSections{What: "x"}.Compose(PRTrailers{Fixes: []int{7}})
	if strings.Contains(got, "Part of") {
		t.Errorf("Compose() invented an epic link: %q", got)
	}
	if !strings.HasSuffix(got, "Fixes #7") {
		t.Errorf("Compose() = %q, want it to end with the Fixes trailer", got)
	}
}

func TestPRSectionsIsZero(t *testing.T) {
	if !(PRSections{}).IsZero() {
		t.Error("empty PRSections reported non-zero")
	}
	for _, s := range []PRSections{{What: "a"}, {Why: "a"}, {Testing: "a"}, {Risk: "a"}} {
		if s.IsZero() {
			t.Errorf("%+v reported zero", s)
		}
	}
}

func TestFixesReferences(t *testing.T) {
	tests := []struct {
		name string
		body string
		want []int
	}{
		{"the trailer this tool writes", "### What\n\nx\n\nFixes #30", []int{30}},
		{"lowercase and other keywords", "closes #1 and resolved #2", []int{1, 2}},
		{"trailing punctuation", "Fixes #42.", []int{42}},
		{"markdown emphasis", "**Fixes** **#9**", []int{9}},
		{"no keyword means no link", "See #30 for context", nil},
		{"keyword must be a whole word", "prefixes #30", nil},
		{"keyword must be followed by a ref", "this fixes the bug", nil},
		{"a ref must be numeric", "Fixes #abc", nil},
		{"a bare hash is not a ref", "Fixes #", nil},
		{"keyword at the very end", "Fixes", nil},
		{"empty body", "", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := FixesReferences(tt.body); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("FixesReferences(%q) = %v, want %v", tt.body, got, tt.want)
			}
		})
	}
}

// FixesLine is what Compose writes, so FixesReferences must read it back —
// otherwise the one-Fixes guard could pass a body it just mis-parsed.
func TestFixesLineRoundTrips(t *testing.T) {
	body := PRSections{What: "x"}.Compose(PRTrailers{Fixes: []int{30}})
	if got := FixesReferences(body); !reflect.DeepEqual(got, []int{30}) {
		t.Errorf("FixesReferences(Compose(...)) = %v, want [30]", got)
	}
}

func TestSectionExtractsContent(t *testing.T) {
	body := `### Where

internal/cli

### Goal

Close the claim
lifecycle.

### Done when

- [ ] it works`
	if got := Section(body, "Goal"); got != "Close the claim\nlifecycle." {
		t.Errorf("Section(Goal) = %q", got)
	}
	if got := Section(body, "Where"); got != "internal/cli" {
		t.Errorf("Section(Where) = %q", got)
	}
	if got := Section(body, "Problem"); got != "" {
		t.Errorf("Section(Problem) = %q, want empty for an absent section", got)
	}
}

// The last section has no following header to stop at.
func TestSectionReadsTheFinalSection(t *testing.T) {
	if got := Section("### Goal\n\nship it", "Goal"); got != "ship it" {
		t.Errorf("Section(Goal) = %q, want ship it", got)
	}
}

func TestSectionEmptyWhenHeaderHasNoBody(t *testing.T) {
	if got := Section("### Goal\n\n### Approach\n\ndo it", "Goal"); got != "" {
		t.Errorf("Section(Goal) = %q, want empty", got)
	}
}

func TestFirstSectionPicksTheWordingThatIsPresent(t *testing.T) {
	body := "### Approach\n\nthin command"
	if got := FirstSection(body, "Fix", "Approach"); got != "thin command" {
		t.Errorf("FirstSection = %q, want thin command", got)
	}
	if got := FirstSection(body, "Problem", "Goal"); got != "" {
		t.Errorf("FirstSection = %q, want empty when neither wording is present", got)
	}
}

// Fix wins over Approach when a body carries both, so the result doesn't
// depend on which order they happen to appear in.
func TestFirstSectionPrefersTheEarlierName(t *testing.T) {
	body := "### Approach\n\nsecond\n\n### Fix\n\nfirst"
	if got := FirstSection(body, "Fix", "Approach"); got != "first" {
		t.Errorf("FirstSection = %q, want first", got)
	}
}

func TestFirstSectionSkipsHeadingsInIssueListItems(t *testing.T) {
	problem := SectionList([]string{"First symptom\n\n### Fix\n\nPrior workaround", "Second symptom"})
	body := Sections{Problem: problem, Fix: "Implement the real repair"}.Compose()
	if got := FirstSection(body, "Fix", "Approach"); got != "Implement the real repair" {
		t.Errorf("FirstSection(Fix, Approach) = %q, want the issue's Fix section", got)
	}
	if got := FirstSection(body, "Problem", "Goal"); got != problem {
		t.Errorf("FirstSection(Problem, Goal) = %q, want %q", got, problem)
	}
}

func TestIsConventionalBranch(t *testing.T) {
	for _, branch := range []string{"feat/x", "fix/x", "chore/x", "docs/x"} {
		if !IsConventionalBranch(branch) {
			t.Errorf("IsConventionalBranch(%q) = false", branch)
		}
	}
	for _, branch := range []string{"main", "wip", "feature/x", "feat-x"} {
		if IsConventionalBranch(branch) {
			t.Errorf("IsConventionalBranch(%q) = true", branch)
		}
	}
}

// PRTitle is where the changelog convention is enforced (#44), and every
// wrong answer either mis-files a release note or corrupts the subject a
// squash merge writes, so its rules are pinned directly.
func TestPRTitle(t *testing.T) {
	tests := []struct {
		name      string
		issueType string
		title     string
		want      string
	}{
		{"bug", "bug", "pr links the wrong issue", "fix: pr links the wrong issue"},
		{"enhancement", "enhancement", "reopen command", "feat: reopen command"},
		{"task", "task", "token-efficiency comparison", "chore: token-efficiency comparison"},
		{"untyped", "", "drive-by report", "drive-by report"},
		{"unknown type", "question", "from a label set we do not own", "from a label set we do not own"},
		{"already prefixed", "bug", "fix: filed with a prefix", "fix: filed with a prefix"},
		{"prefixed with a different type", "bug", "chore: filed with a prefix", "chore: filed with a prefix"},
		{"prefixed with a scope", "enhancement", "feat(cli): scoped", "feat(cli): scoped"},
		{"prefixed as breaking", "enhancement", "feat!: breaking", "feat!: breaking"},
		{"prefixed in mixed case", "bug", "Fix: crash on startup", "Fix: crash on startup"},
		{"colon that is not a prefix", "bug", "ready: sorts epics last", "fix: ready: sorts epics last"},
		{"prose containing a colon", "task", "document the rule: it is subtle", "chore: document the rule: it is subtle"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := PRTitle(tc.issueType, tc.title); got != tc.want {
				t.Errorf("PRTitle(%q, %q) = %q, want %q", tc.issueType, tc.title, got, tc.want)
			}
		})
	}
}

// PRTitle only derives three prefixes, but HasCommitPrefix must recognize
// every one it knows: a "docs:" title on an enhancement issue would
// otherwise be double-prefixed to "feat: docs: …", corrupting the very
// squash-merge subject the convention protects. Looping the list keeps a
// prefix from being added without its recognition being covered.
func TestPRTitleLeavesEveryKnownPrefixAlone(t *testing.T) {
	// Spelled out rather than ranged over CommitPrefixes: a loop over the
	// list under test drops the case along with the entry, so removing a
	// prefix would still pass. Pinning it also means adding a prefix fails
	// here until it is covered.
	want := []string{"feat", "fix", "chore", "docs", "refactor", "test", "perf", "build", "ci", "style", "revert"}
	if !reflect.DeepEqual(CommitPrefixes, want) {
		t.Fatalf("CommitPrefixes = %v, want %v", CommitPrefixes, want)
	}
	for _, prefix := range want {
		title := prefix + ": already prefixed"
		if got := PRTitle("enhancement", title); got != title {
			t.Errorf("PRTitle(enhancement, %q) = %q, want it unchanged", title, got)
		}
	}
}

// A single value is the shape every existing caller passes, so it must come
// back untouched — no bullet, no trimming — or their composed bodies change.
func TestSectionListSingleValueIsVerbatim(t *testing.T) {
	for _, in := range []string{"one paragraph", "  padded  ", "line one\nline two", "- already a bullet", ""} {
		if got := SectionList([]string{in}); got != in {
			t.Errorf("SectionList([%q]) = %q, want it unchanged", in, got)
		}
	}
	if got := SectionList(nil); got != "" {
		t.Errorf("SectionList(nil) = %q, want empty", got)
	}
}

func TestSectionListRendersSeveralValuesAsBullets(t *testing.T) {
	got := SectionList([]string{"`go build ./...` passes", "`golangci-lint run` is clean"})
	want := "- `go build ./...` passes\n- `golangci-lint run` is clean"
	if got != want {
		t.Errorf("SectionList() =\n%s\n\nwant\n%s", got, want)
	}
}

// A continuation line indented under its bullet stays part of that item; at
// column zero it would end the list and read as a stray paragraph.
func TestSectionListIndentsContinuationLines(t *testing.T) {
	got := SectionList([]string{"first\nsecond line", "third"})
	want := "- first\n  second line\n- third"
	if got != want {
		t.Errorf("SectionList() =\n%s\n\nwant\n%s", got, want)
	}
}

// An empty occurrence (an unset shell variable) must not leave a bare "- ",
// and once the blanks are gone one survivor is the single-value shape.
func TestSectionListDropsBlankValues(t *testing.T) {
	if got, want := SectionList([]string{"a", " ", "", "b"}), "- a\n- b"; got != want {
		t.Errorf("SectionList() = %q, want %q", got, want)
	}
	if got, want := SectionList([]string{"", "only"}), "only"; got != want {
		t.Errorf("SectionList() = %q, want %q", got, want)
	}
	if got := SectionList([]string{"", " "}); got != "" {
		t.Errorf("SectionList() = %q, want empty", got)
	}
}

func TestPRComposeRendersListUnderSectionHeader(t *testing.T) {
	got := PRSections{Testing: SectionList([]string{"build passes", "lint is clean"})}.Compose(PRTrailers{Fixes: []int{57}})
	want := "### Testing\n\n- build passes\n- lint is clean\n\nFixes #57"
	if got != want {
		t.Errorf("Compose() =\n%s\n\nwant\n%s", got, want)
	}
	// The composed list must survive the amend path's read-back of the section
	// (which reads to the next heading, trailer included).
	if sec := Section(got, "Testing"); sec != "- build passes\n- lint is clean\n\nFixes #57" {
		t.Errorf("Section(Testing) = %q, want the bullet list intact", sec)
	}
}

// An author who writes their own bullets for each value must not get "- - item".
func TestSectionListStripsBullets(t *testing.T) {
	got := SectionList([]string{"- build passes", "* lint clean", "plain"})
	if want := "- build passes\n- lint clean\n- plain"; got != want {
		t.Errorf("SectionList() =\n%s\n\nwant\n%s", got, want)
	}
}

func TestSectionListKeepsBlankContinuationLinesEmpty(t *testing.T) {
	got := SectionList([]string{"before:\n\nafter:", "x"})
	if want := "- before:\n\n  after:\n- x"; got != want {
		t.Errorf("SectionList() = %q, want %q", got, want)
	}
}

// ReviewSection reads bodies nobody templated, so it has to judge structure
// rather than a literal "### Name" line.
func TestReviewSection(t *testing.T) {
	for _, tc := range []struct {
		name string
		body string
		want string
	}{
		{"canonical header", "### Testing\n\nran the suite", "ran the suite"},
		{"indented top-level header", "  ### Testing\n\nran the suite", "ran the suite"},
		{"header inside a bullet", "### What\n\n- a change\n\n  ### Testing\n\n  old notes\n- another change", ""},
		{"bold label inside a bullet", "### What\n\n- a change\n\n  **Testing**\n\n  old notes\n- another change", ""},
		{"other heading level", "## Testing\n\nran the suite", "ran the suite"},
		{"bold line", "**Testing**\n\nran the suite", "ran the suite"},
		{"bold line with colon", "**Testing:**\n\nran the suite", "ran the suite"},
		{"stops at the next heading of any level", "## Testing\n\nran it\n\n# Notes\n\nunrelated", "ran it"},
		{"absent", "### What\n\nthings", ""},
		{"similar name", "### Test plan\n\nran the suite", ""},
		{"header inside a backtick fence", "### What\n\n```md\n### Testing\n\nran the suite\n```", ""},
		{"header inside a tilde fence", "~~~\n### Testing\n\nran the suite\n~~~", ""},
		{"fence that is not closed", "```\n### Testing\n\nran the suite", ""},
		{"fence of a different kind does not close", "```\n~~~\n### Testing\n\nran it\n```", ""},
		{"heading after a closed fence", "```\ncode\n```\n\n### Testing\n\nran it", "ran it"},
		{"fenced code inside the section is content", "### Testing\n\n```\ngo test ./...\n```", "```\ngo test ./...\n```"},
		{"heading in a fence inside the section does not end it", "### Testing\n\n```\n# comment\n```\n\nafter", "```\n# comment\n```\n\nafter"},
		{"closing trailer bounds an empty section", "### Testing\n\nFixes #30", ""},
		{"epic trailer bounds an empty section", "### Testing\n\nPart of #33", ""},
		{"trailers after content", "### Testing\n\nran it\n\nFixes #30\nPart of #33", "ran it"},
		{"prose starting with a keyword is content", "### Testing\n\nFixes the flaky case, verified by hand", "Fixes the flaky case, verified by hand"},
		{"heading-only first occurrence, real later one", "### Testing\n\n### What\n\nthings\n\n### Testing\n\nran it", "ran it"},
		{"empty trailing section", "### What\n\nthings\n\n### Testing\n", ""},
		{"case insensitive", "### TESTING\n\nran it", "ran it"},
		{"bold label of another section ends an empty one", "**Testing**\n\n**Risk**\n\nTwo-way.", ""},
		{"bold line that is not a section stays content", "**Testing**\n\n**Before:**\nfailed\n**After:**\npassed", "**Before:**\nfailed\n**After:**\npassed"},
		{"heading with a trailing colon", "## Testing:\n\nran it", "ran it"},
		{"indented line is code, not a heading", "### Testing\n\n    # make test", "# make test"},
		{"indented heading does not open a section", "    ### Testing\n\nran it", ""},
		{"inline triple backticks do not open a fence", "```x``` text\n\n### Testing\n\nran it", "ran it"},
		{"trailer inside a section does not drop what follows", "### Testing\n\nFixes #30\n\nran the suite", "ran the suite"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := ReviewSection(tc.body, "Testing"); got != tc.want {
				t.Errorf("ReviewSection(Testing) = %q, want %q", got, tc.want)
			}
		})
	}
}
