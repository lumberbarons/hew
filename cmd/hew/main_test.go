package main

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	ucli "github.com/urfave/cli/v3"

	appcli "github.com/lumberbarons/hew/internal/cli"
	"github.com/lumberbarons/hew/internal/conventions"
	"github.com/lumberbarons/hew/internal/model"
	"github.com/lumberbarons/hew/internal/plan"
)

// setupCommands are one-time/setup verbs the agent-facing primer deliberately
// omits; they aren't part of the issue-work loop it documents.
var setupCommands = map[string]bool{
	"prime":   true, // prime IS the primer; it doesn't list itself
	"init":    true,
	"hooks":   true,
	"migrate": true,
}

// primerGlobalFlags are documented once in the primer as "All take --json",
// not repeated in every entry.
var primerGlobalFlags = map[string]bool{
	"json": true,
	"repo": true,
}

// omittedFlags are deliberately absent from the terse primer, keyed by
// command so an exemption for one command can't hide the same flag drifting
// undocumented on another.
var omittedFlags = map[string]bool{
	"create --edit":      true, // interactive, not for agents
	"start --force":      true, // escape hatch
	"apply --checkpoint": true, // plumbing; the default is right
	"apply --file":       true, // the plan is the argument the primer teaches; --file is the same input
	"apply --state":      true, // deprecated spelling of --checkpoint
	"list --closed":      true, // deprecated spelling of --state closed, which the primer teaches instead
	"apply --throttle":   true, // plumbing; the default is right
	// The closed-target refusal names --closed as the remedy at the moment it
	// fires, so the primer doesn't spend budget teaching an escape hatch the
	// tool already hands you.
	"set --closed":     true,
	"block --closed":   true,
	"unblock --closed": true,
	"pr --amend":       true, // existing-PR refusal names the revision path
	"pr --body-file":   true, // long-form escape hatch; the composed body is the point
	"pr --base":        true, // the repo default is right outside release branches
	// epic create's body flags mirror create's exactly; the primer shows the
	// epic-typical --goal/--done-when form and the long-form escape hatch.
	"epic create --where":          true,
	"epic create --problem":        true,
	"epic create --fix":            true,
	"epic create --approach":       true,
	"epic create --open-questions": true,
	"epic create --edit":           true, // interactive, not for agents
	// draft takes create's section flags verbatim; the primer entry says
	// "same section flags" rather than restating them.
	"draft --where":          true,
	"draft --problem":        true,
	"draft --goal":           true,
	"draft --fix":            true,
	"draft --approach":       true,
	"draft --open-questions": true,
	"draft --done-when":      true,
}

type leaf struct {
	name    string
	topName string
	flags   []ucli.Flag
}

func leaves(cmd *ucli.Command, top string) []leaf {
	if len(cmd.Commands) == 0 {
		return []leaf{{name: cmd.Name, topName: top, flags: cmd.Flags}}
	}
	var out []leaf
	for _, sub := range cmd.Commands {
		t := top
		if t == "" {
			t = sub.Name
		}
		out = append(out, leaves(sub, t)...)
	}
	return out
}

// primerCommandEntries splits the primer's Commands section into one entry
// per command, keyed by the qualified command name ("ready", "epic create").
// Scoping the checks to a command's own entry is what makes them honest: a
// whole-primer substring search would pass on incidental prose matches
// ("untriaged" contains "triage") or on the same flag documented for a
// different command.
func primerCommandEntries(t *testing.T, primer string) map[string]string {
	t.Helper()
	_, section, found := strings.Cut(primer, "Commands:")
	if !found {
		t.Fatal("primer has no Commands section")
	}
	var entries []string
	for frag := range strings.SplitSeq(section, "|") {
		frag = strings.TrimSpace(frag)
		if frag == "" {
			continue
		}
		// A fragment starting with a dash is the tail of a bracketed
		// alternative ("[--completed | --duplicate-of M]"), not a command —
		// rejoin it with its entry.
		if strings.HasPrefix(frag, "-") && len(entries) > 0 {
			entries[len(entries)-1] += " " + frag
			continue
		}
		entries = append(entries, frag)
	}
	isWord := regexp.MustCompile(`^[a-z]+$`).MatchString
	out := map[string]string{}
	for _, e := range entries {
		fields := strings.Fields(e)
		key := fields[0]
		if len(fields) > 1 && isWord(fields[1]) {
			key += " " + fields[1] // subcommand entry, e.g. "epic create"
		}
		out[key] = e
	}
	return out
}

// TestPrimerMatchesCommandSurface is the cross-check that keeps the primers
// honest: every agent-facing command must have its own entry in the primer's
// Commands section, and every agent-facing flag must appear in that
// command's entry (or be an explicit deliberate omission), so the
// hand-written cheatsheet can't silently drift from the real surface. The
// local primer is held to the same surface minus the commands that need
// GitHub.
func TestPrimerMatchesCommandSurface(t *testing.T) {
	for _, tc := range []struct {
		name   string
		primer string
		// absent are the commands this backend has no use for; the primer must
		// not send an agent to them.
		absent map[string]bool
	}{
		{"github", conventions.PrimerStatic, nil},
		{"local", conventions.PrimerLocal, map[string]bool{"pr": true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			entries := primerCommandEntries(t, tc.primer)
			if strings.Contains(entries["epic create"], "--outcome") {
				t.Errorf("epic create does not accept --outcome: %q", entries["epic create"])
			}
			for _, lf := range leaves(root(), "") {
				if setupCommands[lf.topName] {
					continue
				}
				qualified := lf.name
				if lf.topName != lf.name {
					qualified = lf.topName + " " + lf.name
				}
				entry, ok := entries[qualified]
				if tc.absent[qualified] {
					if ok {
						t.Errorf("primer documents %q, which this backend cannot run: %q", qualified, entry)
					}
					continue
				}
				if !ok {
					t.Errorf("primer's Commands section omits %q", qualified)
					continue
				}
				for _, fl := range lf.flags {
					name := fl.Names()[0]
					if primerGlobalFlags[name] || omittedFlags[qualified+" --"+name] {
						continue
					}
					if !regexp.MustCompile(`--` + regexp.QuoteMeta(name) + `\b`).MatchString(entry) {
						t.Errorf("primer entry for %q omits flag --%s: %q", qualified, name, entry)
					}
				}
			}
		})
	}
}

// findCommand walks the command tree by name path (e.g. "epic", "status").
func findCommand(t *testing.T, cmd *ucli.Command, path ...string) *ucli.Command {
	t.Helper()
	for _, name := range path {
		var next *ucli.Command
		for _, c := range cmd.Commands {
			if c.Name == name {
				next = c
				break
			}
		}
		if next == nil {
			t.Fatalf("command %q not found under %q", name, cmd.Name)
		}
		cmd = next
	}
	return cmd
}

// TestEpicListAliasReachesStatus pins the alias the workflow reaches for:
// `hew epic list` is how agents guess the epic rollup, and it must land on
// status rather than "No help topic for 'list'".
func TestEpicListAliasReachesStatus(t *testing.T) {
	app := root()
	var invoked bool
	findCommand(t, app, "epic", "status").Action = func(_ context.Context, cmd *ucli.Command) error {
		invoked = true
		return nil
	}
	if err := app.Run(context.Background(), []string{"hew", "epic", "list"}); err != nil {
		t.Fatalf("run: %v", err)
	}
	if !invoked {
		t.Fatal("hew epic list did not reach the status action")
	}
}

// TestHooksRequireAgent pins the hook verbs' usage guard.
func TestHooksRequireAgent(t *testing.T) {
	for _, args := range [][]string{
		{"hew", "hooks", "install"},
		{"hew", "hooks", "remove"},
		{"hew", "hooks", "install", "other"},
	} {
		err := root().Run(context.Background(), args)
		if appcli.ExitCode(err) != appcli.ExitUsage {
			t.Errorf("%v exit = %d, err = %v", args, appcli.ExitCode(err), err)
		}
	}
}

// TestRepoFlagReachesCommand covers #25: the global --repo must reach the
// command in either position. Before the fix, `hew --repo owner/name <cmd>`
// parsed without error but the leaf's own shadowing --repo flag stayed empty,
// so writes silently went to the git-remote-detected repo. Actions are swapped
// for capture functions so the real flag wiring is exercised without a GitHub
// client.
func TestRepoFlagReachesCommand(t *testing.T) {
	const want = "octo/hello"
	cases := []struct {
		name string
		path []string
		args []string
	}{
		{"read before subcommand", []string{"list"}, []string{"hew", "--repo", want, "list"}},
		{"read after subcommand", []string{"list"}, []string{"hew", "list", "--repo", want}},
		{"write before subcommand", []string{"create"}, []string{"hew", "--repo", want, "create", "--type", "task", "--title", "t"}},
		{"write after subcommand", []string{"create"}, []string{"hew", "create", "--repo", want, "--type", "task", "--title", "t"}},
		{"nested subcommand", []string{"epic", "status"}, []string{"hew", "--repo", want, "epic", "status"}},
		{"apply before subcommand", []string{"apply"}, []string{"hew", "--repo", want, "apply", "plan.jsonl"}},
		{"apply after subcommand", []string{"apply"}, []string{"hew", "apply", "--repo", want, "plan.jsonl"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			app := root()
			var got string
			findCommand(t, app, tc.path...).Action = func(_ context.Context, cmd *ucli.Command) error {
				got = cmd.String("repo")
				return nil
			}
			if err := app.Run(context.Background(), tc.args); err != nil {
				t.Fatalf("run %v: %v", tc.args, err)
			}
			if got != want {
				t.Errorf("run %v: repo = %q, want %q", tc.args, got, want)
			}
		})
	}
}

// TestJSONFlagReachesCommand: --json shares the same declared-once-at-root
// wiring as --repo and would be silently dropped by the same shadowing bug.
func TestJSONFlagReachesCommand(t *testing.T) {
	cases := []struct {
		name string
		path []string
		args []string
	}{
		{"before subcommand", []string{"ready"}, []string{"hew", "--json", "ready"}},
		{"after subcommand", []string{"ready"}, []string{"hew", "ready", "--json"}},
		{"apply before subcommand", []string{"apply"}, []string{"hew", "--json", "apply", "plan.jsonl"}},
		{"apply after subcommand", []string{"apply"}, []string{"hew", "apply", "--json", "plan.jsonl"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			app := root()
			var got bool
			findCommand(t, app, tc.path...).Action = func(_ context.Context, cmd *ucli.Command) error {
				got = cmd.Bool("json")
				return nil
			}
			if err := app.Run(context.Background(), tc.args); err != nil {
				t.Fatalf("run %v: %v", tc.args, err)
			}
			if !got {
				t.Errorf("run %v: json = false, want true", tc.args)
			}
		})
	}
}

// TestNoCommandRedeclaresGlobalFlag walks the whole command tree: the flags
// in globalFlags() (--json, --repo) belong to the root alone, and any other
// command declaring them shadows the root's parsed value with an empty one
// (#25, #155). The reach tests only cover the commands they name, so this is what catches the next
// command added with `append(globalFlags(), ...)`.
func TestNoCommandRedeclaresGlobalFlag(t *testing.T) {
	global := map[string]bool{}
	for _, f := range globalFlags() {
		for _, name := range f.Names() {
			global[name] = true
		}
	}
	var walk func(cmd *ucli.Command, path string)
	walk = func(cmd *ucli.Command, path string) {
		if path != "" {
			for _, f := range cmd.Flags {
				for _, name := range f.Names() {
					if global[name] {
						t.Errorf("%s redeclares global flag --%s; declare it on the root only", path, name)
					}
				}
			}
		}
		for _, sub := range cmd.Commands {
			walk(sub, strings.TrimSpace(path+" "+sub.Name))
		}
	}
	walk(root(), "")
}

// TestClosedOverrideFlagReachesCommand covers #39: the closed-target guard is
// only escapable if --closed actually arrives at the command enforcing it. The
// refusal names the flag by way of remedy, so a flag declared here but never
// read would leave the caller following an instruction that does nothing.
func TestClosedOverrideFlagReachesCommand(t *testing.T) {
	cases := []struct {
		name string
		args []string
	}{
		{"set", []string{"hew", "set", "1", "--closed", "--priority", "P1"}},
		{"block", []string{"hew", "block", "1", "--closed", "--on", "2"}},
		{"unblock", []string{"hew", "unblock", "1", "--closed", "--from", "2"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			app := root()
			var got bool
			findCommand(t, app, tc.name).Action = func(_ context.Context, cmd *ucli.Command) error {
				got = cmd.Bool("closed")
				return nil
			}
			if err := app.Run(context.Background(), tc.args); err != nil {
				t.Fatalf("run %v: %v", tc.args, err)
			}
			if !got {
				t.Errorf("run %v: closed = false, want true", tc.args)
			}
		})
	}
}

// TestHookFormatFlagReachesCommand: the cursor hook install writes
// `hew prime --hook-format cursor`, so the flag must actually reach prime's
// options — a flag declared but never read would leave Cursor parsing bare
// primer text and dropping it as a JSON error.
func TestHookFormatFlagReachesCommand(t *testing.T) {
	app := root()
	var got string
	findCommand(t, app, "prime").Action = func(_ context.Context, cmd *ucli.Command) error {
		got = cmd.String("hook-format")
		return nil
	}
	if err := app.Run(context.Background(), []string{"hew", "prime", "--hook-format", "cursor"}); err != nil {
		t.Fatalf("run: %v", err)
	}
	if got != "cursor" {
		t.Errorf("hook-format = %q, want cursor", got)
	}
}

// TestDoneWhenTakesItemsVerbatim covers #47: --done-when values are prose, so
// a comma inside one is punctuation, not a separator. urfave's default slice
// splitting turned a single item into several, silently corrupting the
// checklist. The list flags whose values really are lists of tokens must keep
// splitting, so the two behaviors are asserted together.
func TestDoneWhenTakesItemsVerbatim(t *testing.T) {
	app := root()
	var doneWhen, areas []string
	var children []int
	findCommand(t, app, "create").Action = func(_ context.Context, cmd *ucli.Command) error {
		doneWhen = cmd.StringSlice("done-when")
		areas = cmd.StringSlice("area")
		return nil
	}
	findCommand(t, app, "epic", "create").Action = func(_ context.Context, cmd *ucli.Command) error {
		doneWhen = cmd.StringSlice("done-when")
		children = cmd.IntSlice("children")
		return nil
	}

	want := []string{"alpha, beta", "gamma"}
	args := []string{"hew", "create", "--type", "task", "--title", "t",
		"--done-when", "alpha, beta", "--done-when", "gamma", "--area", "cli,render"}
	if err := app.Run(context.Background(), args); err != nil {
		t.Fatalf("run %v: %v", args, err)
	}
	if !slices.Equal(doneWhen, want) {
		t.Errorf("create done-when = %q, want %q", doneWhen, want)
	}
	if want := []string{"cli", "render"}; !slices.Equal(areas, want) {
		t.Errorf("create area = %q, want %q (comma lists must still split)", areas, want)
	}

	// epic create shares bodyFlags with create, so it must behave the same.
	args = []string{"hew", "epic", "create", "--title", "t",
		"--done-when", "alpha, beta", "--done-when", "gamma", "--children", "1,2"}
	if err := app.Run(context.Background(), args); err != nil {
		t.Fatalf("run %v: %v", args, err)
	}
	if !slices.Equal(doneWhen, want) {
		t.Errorf("epic create done-when = %q, want %q", doneWhen, want)
	}
	if want := []int{1, 2}; !slices.Equal(children, want) {
		t.Errorf("epic create children = %v, want %v (comma lists must still split)", children, want)
	}
}

// TestOpenQuestionsFlowFromTheFlagToTheSections pins the wiring no library
// test reaches: --open-questions is prose like --done-when, so a comma inside
// one question is punctuation, and sectionsFromFlags must hand the items to the
// shared composer on both create and draft.
func TestOpenQuestionsFlowFromTheFlagToTheSections(t *testing.T) {
	app := root()
	var got conventions.Sections
	capture := func(_ context.Context, cmd *ucli.Command) error {
		got = sectionsFromFlags(cmd)
		return nil
	}
	findCommand(t, app, "create").Action = capture
	findCommand(t, app, "draft").Action = capture

	want := []string{"Which command, if any, filters ideas?", "How does hewd browse them?"}
	for _, args := range [][]string{
		{"hew", "create", "--type", "idea", "--title", "t", "--problem", "p",
			"--open-questions", want[0], "--open-questions", want[1]},
		{"hew", "draft", "--problem", "p",
			"--open-questions", want[0], "--open-questions", want[1]},
	} {
		got = conventions.Sections{}
		if err := app.Run(context.Background(), args); err != nil {
			t.Fatalf("run %v: %v", args, err)
		}
		if !slices.Equal(got.OpenQuestions, want) {
			t.Errorf("%s open-questions = %q, want %q", args[1], got.OpenQuestions, want)
		}
	}
}

func TestIssueProseSectionFlags(t *testing.T) {
	commands := [][]string{{"create"}, {"epic", "create"}, {"draft"}}
	sections := []struct {
		flag    string
		heading string
	}{
		{"where", "Where"},
		{"problem", "Problem"},
		{"goal", "Goal"},
		{"fix", "Fix"},
		{"approach", "Approach"},
	}
	cases := []struct {
		name   string
		values []string
		body   string
	}{
		{"single", []string{"- First, with a comma\n- Second"}, "- First, with a comma\n- Second"},
		{"repeated", []string{"First, with a comma\ncontinuation", "Second"}, "- First, with a comma\n  continuation\n- Second"},
	}

	for _, command := range commands {
		for _, section := range sections {
			for _, tc := range cases {
				t.Run(strings.Join(command, " ")+"/"+section.flag+"/"+tc.name, func(t *testing.T) {
					var args []string
					for _, value := range tc.values {
						args = append(args, "--"+section.flag, value)
					}
					var got string
					_, err := runLeaf(t, command, args, func(cmd *ucli.Command) {
						got = sectionsFromFlags(cmd).Compose()
					})
					if err != nil {
						t.Fatal(err)
					}
					if want := "### " + section.heading + "\n\n" + tc.body; got != want {
						t.Errorf("body = %q, want %q", got, want)
					}
				})
			}
		}
	}
}

func TestDraftRepeatedSectionsStillRejectMixedWordings(t *testing.T) {
	for _, pair := range [][2]string{{"--problem", "--goal"}, {"--fix", "--approach"}} {
		t.Run(pair[0], func(t *testing.T) {
			args := []string{"hew", "draft", pair[0], "First", pair[0], "Second", pair[1], "Other wording"}
			err := root().Run(context.Background(), args)
			want := pair[0] + " and " + pair[1] + " are mutually exclusive"
			if appcli.ExitCode(err) != appcli.ExitUsage || !strings.Contains(fmt.Sprint(err), want) {
				t.Errorf("err = %v, want usage error with %q", err, want)
			}
		})
	}
}

// TestCreateAndApplyComposeIdenticalBodies pins the other half of #47: the
// same checklist input must produce the same body whichever path files the
// issue. done-when is a JSON array in a plan, so apply never split it; create
// did, and the mismatch was invisible until a later `hew show`.
func TestCreateAndApplyComposeIdenticalBodies(t *testing.T) {
	app := root()
	var fromFlags conventions.Sections
	findCommand(t, app, "create").Action = func(_ context.Context, cmd *ucli.Command) error {
		fromFlags = sectionsFromFlags(cmd)
		return nil
	}
	args := []string{"hew", "create", "--type", "task", "--title", "t",
		"--done-when", "alpha, beta", "--done-when", "gamma"}
	if err := app.Run(context.Background(), args); err != nil {
		t.Fatalf("run %v: %v", args, err)
	}

	planLine := `{"id":"a","title":"t","type":"task","done-when":["alpha, beta","gamma"]}`
	entries, err := plan.Parse(strings.NewReader(planLine))
	if err != nil {
		t.Fatalf("parse plan: %v", err)
	}
	if got, want := fromFlags.Compose(), entries[0].Sections.Compose(); got != want {
		t.Errorf("create composed:\n%s\n\napply composed:\n%s", got, want)
	}
	if n := strings.Count(fromFlags.Compose(), "- [ ] "); n != 2 {
		t.Errorf("composed body has %d checklist items, want 2:\n%s", n, fromFlags.Compose())
	}
}

// TestPrimerFactsTrackCode ties the primer's load-bearing numbers to the code
// that defines them, so changing a value without updating the prose fails.
func TestPrimerFactsTrackCode(t *testing.T) {
	primer := conventions.PrimerStatic
	if want := fmt.Sprintf("exit %d", appcli.ExitClaimed); !strings.Contains(primer, want) {
		t.Errorf("primer must state the claimed exit code as %q", want)
	}
	if want := fmt.Sprintf("exit %d", appcli.ExitClaimedByYou); !strings.Contains(primer, want) {
		t.Errorf("primer must state the claimed-by-you exit code as %q", want)
	}
	if want := "default " + model.DefaultPriority.String(); !strings.Contains(primer, want) {
		t.Errorf("primer must state the default priority as %q", want)
	}
}

// TestStartHelpNamesClaimAndRead pins the discoverability fix: an agent
// reading `hew start --help` learns that --json already carries the issue
// body and that --show is the compact-text equivalent, so it does not follow
// the claim with a separate show.
func TestStartHelpNamesClaimAndRead(t *testing.T) {
	start := findCommand(t, root(), "start")
	for _, want := range []string{"--show", "--json", "body"} {
		if !strings.Contains(start.Description, want) {
			t.Errorf("start help should mention %q: %q", want, start.Description)
		}
	}
	if !slices.ContainsFunc(start.Flags, func(f ucli.Flag) bool { return slices.Contains(f.Names(), "show") }) {
		t.Error("start has no --show flag")
	}
}

// TestApplyHelpGivesEachFieldItsShape: the plan rejects a list where a single
// number belongs, so help has to say which fields take which.
func TestApplyHelpGivesEachFieldItsShape(t *testing.T) {
	help := findCommand(t, root(), "apply").Description
	for field, shape := range map[string]string{
		"discovered-from": "not a list",
		"blocked-by":      "list of",
		"parent":          "one local id",
		"areas":           "list of strings",
		"done-when":       "list of strings",
		"title":           "string, required",
	} {
		var line string
		for _, l := range strings.Split(help, "\n") {
			if strings.HasPrefix(strings.TrimSpace(l), field+" ") {
				line = l
				break
			}
		}
		if line == "" {
			t.Errorf("apply help has no line for field %q:\n%s", field, help)
		} else if !strings.Contains(line, shape) {
			t.Errorf("apply help line for %q = %q, want it to say %q", field, line, shape)
		}
	}
}

// TestPRLayoutGuidanceIsOneText pins #180: the line-per-claim layout for
// Testing and Risk is stated once, in the constants the missing-section
// warnings carry, and `pr --help` and the README repeat it verbatim, so the
// three surfaces cannot drift into giving an agent different advice.
func TestPRLayoutGuidanceIsOneText(t *testing.T) {
	readme, err := os.ReadFile("../../README.md")
	if err != nil {
		t.Fatal(err)
	}
	help := findCommand(t, root(), "pr").Description
	for name, guidance := range map[string]string{
		"testing": conventions.PRTestingGuidance,
		"risk":    conventions.PRRiskGuidance,
	} {
		if !strings.Contains(help, guidance) {
			t.Errorf("pr --help does not carry the %s guidance verbatim: %q", name, guidance)
		}
		if !strings.Contains(string(readme), guidance) {
			t.Errorf("README does not carry the %s guidance verbatim: %q", name, guidance)
		}
	}
}

// TestPRSectionFlagsAreRepeatable pins #57: --what, --why, --testing and --risk take
// each occurrence verbatim (a comma is punctuation, as with --done-when) and
// several of them compose a bullet list, while one value stays a plain
// paragraph so existing callers' bodies do not change.
func TestPRSectionFlagsAreRepeatable(t *testing.T) {
	app := root()
	var got conventions.PRSections
	var set []string
	findCommand(t, app, "pr").Action = func(_ context.Context, cmd *ucli.Command) error {
		got = prSectionsFromFlags(cmd)
		set = prSectionFlagsSet(cmd)
		return nil
	}

	args := []string{"hew", "pr",
		"--what", "wired, then tested", "--what", "docs",
		"--why", "one paragraph, commas intact",
		"--testing", "build passes", "--testing", "lint, vet clean", "--testing", "tests pass",
		"--risk", "two-way door", "--risk", "small blast radius"}
	if err := app.Run(context.Background(), args); err != nil {
		t.Fatalf("run %v: %v", args, err)
	}
	want := conventions.PRSections{
		What:    "- wired, then tested\n- docs",
		Why:     "one paragraph, commas intact",
		Testing: "- build passes\n- lint, vet clean\n- tests pass",
		Risk:    "- two-way door\n- small blast radius",
	}
	if got != want {
		t.Errorf("sections = %+v, want %+v", got, want)
	}
	if want := []string{"what", "why", "testing", "risk"}; !slices.Equal(set, want) {
		t.Errorf("flags set = %v, want %v", set, want)
	}

	// An explicitly empty value still counts as set, so --amend can remove a section.
	app = root()
	findCommand(t, app, "pr").Action = func(_ context.Context, cmd *ucli.Command) error {
		got = prSectionsFromFlags(cmd)
		set = prSectionFlagsSet(cmd)
		return nil
	}
	args = []string{"hew", "pr", "--testing", ""}
	if err := app.Run(context.Background(), args); err != nil {
		t.Fatalf("run %v: %v", args, err)
	}
	if got.Testing != "" || !slices.Equal(set, []string{"testing"}) {
		t.Errorf("empty --testing: sections = %+v, set = %v", got, set)
	}
}

// TestPRForIsRepeatable pins #134: --for declares the set a PR closes, one
// flag per issue, and a single --for stays a single issue.
func TestPRForIsRepeatable(t *testing.T) {
	for name, tc := range map[string]struct {
		args []string
		want []int
	}{
		"none":    {nil, nil},
		"one":     {[]string{"--for", "46"}, []int{46}},
		"several": {[]string{"--for", "46", "--for", "50"}, []int{46, 50}},
		"comma":   {[]string{"--for", "46,50"}, []int{46, 50}},
	} {
		t.Run(name, func(t *testing.T) {
			app := root()
			var got []int
			findCommand(t, app, "pr").Action = func(_ context.Context, cmd *ucli.Command) error {
				got = cmd.IntSlice("for")
				return nil
			}
			if err := app.Run(context.Background(), append([]string{"hew", "pr"}, tc.args...)); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("for = %v, want %v", got, tc.want)
			}
		})
	}
}
