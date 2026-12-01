// Command hew is an agentic-first issue tracker CLI, on GitHub Issues or a
// local tracker. All behavior
// lives in internal/; this file is flag wiring — parsing, exit-code mapping,
// and editor invocation are delegated to internal packages so they can be
// tested.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	ucli "github.com/urfave/cli/v3"

	appcli "github.com/lumberbarons/hew/internal/cli"
	"github.com/lumberbarons/hew/internal/conventions"
	"github.com/lumberbarons/hew/internal/editor"
	"github.com/lumberbarons/hew/internal/gh"
	"github.com/lumberbarons/hew/internal/git"
	"github.com/lumberbarons/hew/internal/local"
	"github.com/lumberbarons/hew/internal/render"

	"github.com/cli/go-gh/v2/pkg/repository"
)

// version is stamped by goreleaser via ldflags.
var version = "dev"

func main() {
	os.Exit(run(context.Background(), os.Args, os.Stdout, os.Stderr))
}

// run executes hew and returns the process exit code, printing a failure to
// stderr exactly once. It is separate from main so the exit-code contract is
// testable end to end.
func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	cmd := root()
	cmd.Writer, cmd.ErrWriter = stdout, stderr
	// Without this the framework calls os.Exit itself for any ExitCoder it
	// raises, bypassing the exit-code mapping below.
	cmd.ExitErrHandler = func(context.Context, *ucli.Command, error) {}
	err := cmd.Run(ctx, args)
	if err == nil {
		return 0
	}
	fmt.Fprintln(stderr, err)
	return exitCode(err)
}

// exitCode is appcli.ExitCode plus the one thing only the framework can raise:
// an error that carries its own exit code (the help command's "No help topic"
// is exit 3). hew never builds one itself, so any that reaches here is a
// command-line mistake, and 3 is `start`'s "claimed by someone else" — it must
// read as usage (2) instead.
func exitCode(err error) int {
	// hew's own codes (start's 3, 5 and 6 among them) win over the framework
	// mapping, even if an ExitError ever grows an ExitCode method.
	var own *appcli.ExitError
	var coder ucli.ExitCoder
	if !errors.As(err, &own) && errors.As(err, &coder) {
		return appcli.ExitUsage
	}
	return appcli.ExitCode(err)
}

// usageError turns a flag-parse or required-flag failure into the usage exit
// code with one line and a pointer to --help. The framework's own handling
// prints the message twice, dumps the full help, and exits 1.
func usageError(_ context.Context, cmd *ucli.Command, err error, _ bool) error {
	return appcli.UsageError("%v; see `%s --help`", err, cmd.FullName())
}

// wireUsageErrors installs usageError on cmd and every command below it, since
// OnUsageError is looked up on the failing command alone.
func wireUsageErrors(cmd *ucli.Command) {
	cmd.OnUsageError = usageError
	for _, sub := range cmd.Commands {
		wireUsageErrors(sub)
	}
}

// groupAction is the action of a command that only dispatches to
// subcommands. With no further arguments it shows its help; with one, nothing
// matched it, so the framework default (help for an unknown topic, exit 3) is
// replaced by a usage error.
func groupAction(_ context.Context, cmd *ucli.Command) error {
	if cmd.Args().Present() {
		return appcli.UsageError("unknown command %q; see `%s --help`", cmd.Args().First(), cmd.FullName())
	}
	if cmd.Root() == cmd {
		// As the framework default does: a help-render failure is not a command failure.
		_ = ucli.ShowRootCommandHelp(cmd)
		return nil
	}
	return ucli.ShowSubcommandHelp(cmd)
}

// globalFlags are declared on the root command only. urfave/cli v3 flags
// are persistent by default, so they parse in either position (`hew
// --json ready` and `hew ready --json`) and leaf actions resolve them
// via lineage lookup. Re-declaring them on a leaf would shadow the root's
// parsed value with an empty one (#25), so leaves must not repeat them.
func globalFlags() []ucli.Flag {
	return []ucli.Flag{
		&ucli.BoolFlag{Name: "json", Usage: "structured output with a stable schema; list-shaped output is NDJSON (one object per line)"},
		&ucli.StringFlag{Name: "repo", Usage: "target `owner/name` (default: detect from git remote)"},
	}
}

// backendTarget is where a command would read and write. A local target
// carries the tracker directory and its stable id; a GitHub target carries
// the repository. Resolving it touches the filesystem and git only: no store
// is opened and no client is built, so `hew config` can ask without
// credentials or side effects.
type backendTarget struct {
	backend string
	tracker string
	id      string
	repo    gh.Repo
}

func (t backendTarget) local() bool { return t.tracker != "" }

// resolveTarget picks the backend every ordinary command uses: --repo always
// means GitHub; otherwise a `.hew/config.json` at the main checkout that says
// local selects the local store; a missing `.hew` or a config naming github is
// GitHub. A `.hew` that looks like a local tracker without a usable config is
// an error from LocateConfig, never GitHub.
//
// The local check runs first and from the filesystem, deliberately: a repo
// that never opted in must not pay for a git subprocess to learn it is not
// local. GitHub's own repository detection is the only git read a GitHub
// command needs.
func resolveTarget(cmd *ucli.Command) (backendTarget, error) {
	if cmd.String("repo") != "" {
		repo, err := resolveGitHubRepo(cmd, true)
		return backendTarget{backend: local.BackendGitHub, repo: repo}, err
	}
	tracker, cfg, isLocal, err := local.LocateConfig("")
	if err != nil {
		return backendTarget{}, err
	}
	if isLocal {
		return backendTarget{backend: local.BackendLocal, tracker: tracker, id: cfg.ID}, nil
	}
	repo, err := resolveGitHubRepo(cmd, true)
	return backendTarget{backend: local.BackendGitHub, repo: repo}, err
}

// resolveGitHubRepo is the GitHub-only half of the selection: --repo, or the
// git remote's repository. It never consults the local tracker, which is what
// lets `migrate local` target GitHub from a checkout that is still local;
// every other command reaches GitHub through resolveTarget, which consults the
// tracker first. offerLocal only changes the wording when no remote is found.
func resolveGitHubRepo(cmd *ucli.Command, offerLocal bool) (gh.Repo, error) {
	if spec := cmd.String("repo"); spec != "" {
		return appcli.ParseRepoSpec(spec)
	}
	current, err := repository.Current()
	if err != nil {
		return gh.Repo{}, appcli.RepoDetectError(err, offerLocal)
	}
	return gh.Repo{Owner: current.Owner, Name: current.Name}, nil
}

func buildApp(cmd *ucli.Command) (*appcli.App, error) {
	target, err := resolveTarget(cmd)
	if err != nil {
		return nil, err
	}
	if target.local() {
		return buildLocalApp(cmd, target.tracker)
	}
	return buildGitHubApp(cmd, target.repo)
}

// buildGitHubApp talks to GitHub for the resolved repository.
func buildGitHubApp(cmd *ucli.Command, repo gh.Repo) (*appcli.App, error) {
	client, err := gh.New(repo)
	if err != nil {
		return nil, err
	}
	app := newApp(cmd)
	app.Client = client
	app.PRs = client
	app.Repo = repo
	return app, nil
}

// buildMigrateLocalApp always targets GitHub, whatever the checkout's config
// says, except that a dry run with no target — no --repo and no git remote —
// gets an app with no client: the plan comes from issues.jsonl alone, and
// MigrateLocal refuses the one case that would need GitHub, a checkpoint to
// verify.
func buildMigrateLocalApp(cmd *ucli.Command) (*appcli.App, error) {
	repo, err := resolveGitHubRepo(cmd, false)
	if err != nil && cmd.Bool("dry-run") && cmd.String("repo") == "" {
		return newApp(cmd), nil
	}
	if err != nil {
		return nil, err
	}
	return buildGitHubApp(cmd, repo)
}

// buildLocalApp opens the local store at tracker. There are no pull requests
// to open, so PRs stays nil and `pr` refuses. The displayed repo is the main
// checkout's directory name, so every worktree of one repository reads alike.
func buildLocalApp(cmd *ucli.Command, tracker string) (*appcli.App, error) {
	store, err := local.Open(tracker, "")
	if err != nil {
		return nil, err
	}
	app := newApp(cmd)
	app.Client = store
	app.Repo = gh.Repo{Owner: "local", Name: filepath.Base(filepath.Dir(tracker))}
	// Checkpoints bind to the tracker's id, not the name above: the name is
	// what every worktree reads alike, and two checkouts can share it.
	app.RepoKey = "local/" + store.ID()
	app.Local = true
	return app, nil
}

// newApp carries what every backend shares: streams, output mode, and the
// injected editor and git state. The caller supplies the backend.
func newApp(cmd *ucli.Command) *appcli.App {
	return &appcli.App{
		Out:    os.Stdout,
		ErrOut: os.Stderr,
		JSON:   cmd.Bool("json"),
		// The TTY/NO_COLOR/TERM/FORCE_COLOR decision is made once, here,
		// against the real stdout; tests inject their own.
		Color: render.ColorEnabled(os.Stdout),
		Edit:  editor.Edit,
		Git:   git.Current,
	}
}

// numberArg parses the required positional issue number after fixedArgs has
// checked the command's argument count.
func numberArg(cmd *ucli.Command, usage string) (int, error) {
	return appcli.ParseIssueNumber(cmd.Args().First(), usage)
}

// fixedArgs wires validation ahead of app construction, so malformed input
// cannot reach GitHub or the filesystem. Search alone takes arbitrary words.
func fixedArgs(min, max int) ucli.BeforeFunc {
	return func(ctx context.Context, cmd *ucli.Command) (context.Context, error) {
		usage := strings.TrimSpace(cmd.FullName() + " " + cmd.ArgsUsage)
		if err := appcli.ValidateArgCount(cmd.Args().Slice(), min, max, usage); err != nil {
			return ctx, err
		}
		for _, name := range []string{"parent", "epic", "duplicate-of", "discovered-from"} {
			if cmd.IsSet(name) {
				if err := appcli.ValidateIssueNumbers(name, cmd.Int(name)); err != nil {
					return ctx, err
				}
			}
		}
		for _, name := range []string{"blocked-by", "children", "for", "on", "from"} {
			if cmd.IsSet(name) {
				if err := appcli.ValidateIssueNumbers(name, cmd.IntSlice(name)...); err != nil {
					return ctx, err
				}
			}
		}
		return ctx, nil
	}
}

func root() *ucli.Command {
	cmd := &ucli.Command{
		Name:    "hew",
		Usage:   "agentic-first issue tracker for coding agents, in GitHub Issues or a local .hew tracker",
		Version: version,
		Flags:   globalFlags(),
		Action:  groupAction,
		Commands: []*ucli.Command{
			primeCmd(), readyCmd(), listCmd(), showCmd(), searchCmd(),
			createCmd(), draftCmd(), startCmd(), releaseCmd(), triageCmd(), setCmd(), prCmd(), closeCmd(),
			reopenCmd(), blockCmd(), unblockCmd(), epicCmd(), applyCmd(), configCmd(),
			initCmd(), hooksCmd(), migrateCmd(),
		},
	}
	wireUsageErrors(cmd)
	return cmd
}

func primeCmd() *ucli.Command {
	return &ucli.Command{
		Name:  "prime",
		Usage: "session-start context: conventions, ready work, live state",
		Flags: []ucli.Flag{
			&ucli.StringFlag{Name: "hook-format", Usage: "emit for a session-start hook instead of text: `cursor` JSON-wraps the primer in additional_context"},
		},
		Before: fixedArgs(0, 0),
		Action: func(ctx context.Context, cmd *ucli.Command) error {
			app, err := buildApp(cmd)
			if err != nil {
				return err
			}
			return app.Prime(ctx, appcli.PrimeOpts{HookFormat: cmd.String("hook-format")})
		},
	}
}

// limitFlag is --limit for the list-shaped reads. The semantics are shared —
// 0 for all, truncation warns on stderr — and only the default differs:
// ready caps its queue, while list and search print everything unless asked.
func limitFlag(def int) *ucli.IntFlag {
	return &ucli.IntFlag{
		Name:  "limit",
		Value: def,
		Usage: "print at most `N` issues (0 for all); truncation warns on stderr",
	}
}

// searchLimitFlag is limitFlag worded for search, where the backend returns
// one capped page: 0 lifts --limit, not that cap.
func searchLimitFlag() *ucli.IntFlag {
	f := limitFlag(0)
	f.Usage = "print at most `N` matches (0 for everything the backend returned); truncation warns on stderr"
	return f
}

func readyCmd() *ucli.Command {
	return &ucli.Command{
		Name:   "ready",
		Usage:  "open, non-epic, triaged issues with zero open blockers, priority-sorted",
		Flags:  []ucli.Flag{limitFlag(appcli.DefaultReadyLimit)},
		Before: fixedArgs(0, 0),
		Action: func(ctx context.Context, cmd *ucli.Command) error {
			app, err := buildApp(cmd)
			if err != nil {
				return err
			}
			return app.Ready(ctx, appcli.ReadyOpts{Limit: cmd.Int("limit")})
		},
	}
}

func listCmd() *ucli.Command {
	return &ucli.Command{
		Name:  "list",
		Usage: "list issues (open by default)",
		Flags: []ucli.Flag{
			&ucli.StringFlag{Name: "label", Usage: "only issues with this label (case-insensitive)"},
			&ucli.StringFlag{Name: "type", Usage: "only issues whose normalized type is `TYPE` (bug, enhancement, task or idea)"},
			&ucli.IntFlag{Name: "epic", Usage: "only children of epic `N`"},
			&ucli.BoolFlag{Name: "no-epic", Usage: "only issues outside every epic: no parent and not an epic"},
			&ucli.StringFlag{Name: "state", Usage: "issue state: `open`, closed, or all"},
			&ucli.BoolFlag{Name: "closed", Hidden: true, Usage: "deprecated: use --state closed"},
			&ucli.BoolFlag{Name: "bodies", Usage: "include issue bodies (requires --json) for single-call dedup"},
			limitFlag(0),
		},
		Before: before(fixedArgs(0, 0), noteDeprecated("closed", "--state closed")),
		Action: func(ctx context.Context, cmd *ucli.Command) error {
			app, err := buildApp(cmd)
			if err != nil {
				return err
			}
			return app.List(ctx, appcli.ListOpts{
				Label:  cmd.String("label"),
				Type:   cmd.String("type"),
				Epic:   cmd.Int("epic"),
				NoEpic: cmd.Bool("no-epic"),
				State:  cmd.String("state"),
				Closed: cmd.Bool("closed"),
				Bodies: cmd.Bool("bodies"),
				Limit:  cmd.Int("limit"),
			})
		},
	}
}

func showCmd() *ucli.Command {
	return &ucli.Command{
		Name:      "show",
		Usage:     "issue detail: body, deps, parent, children, recent comments",
		ArgsUsage: "<n>",
		Before:    fixedArgs(1, 1),
		Action: func(ctx context.Context, cmd *ucli.Command) error {
			n, err := numberArg(cmd, "hew show <n>")
			if err != nil {
				return err
			}
			app, err := buildApp(cmd)
			if err != nil {
				return err
			}
			return app.Show(ctx, n)
		},
	}
}

func searchCmd() *ucli.Command {
	return &ucli.Command{
		Name:      "search",
		Usage:     "text search over open and closed issues — dedupe before filing",
		ArgsUsage: "<terms>",
		Flags: []ucli.Flag{
			&ucli.StringFlag{Name: "state", Usage: "narrow to `open` or closed issues (default all)"},
			searchLimitFlag(),
		},
		Action: func(ctx context.Context, cmd *ucli.Command) error {
			app, err := buildApp(cmd)
			if err != nil {
				return err
			}
			return app.Search(ctx, appcli.SearchOpts{
				Terms: strings.Join(cmd.Args().Slice(), " "),
				State: cmd.String("state"),
				Limit: cmd.Int("limit"),
			})
		},
	}
}

// sectionFlags compose the issue body template. They are shared by create,
// epic create and draft so the three accept exactly the same section input.
func sectionFlags() []ucli.Flag {
	return []ucli.Flag{
		&proseSliceFlag{Name: "where", Usage: "where the work lives (repeat for a bullet list)"},
		&proseSliceFlag{Name: "problem", Usage: "the problem (or use --goal). Repeat for a bullet list"},
		&proseSliceFlag{Name: "goal", Usage: "the goal (or use --problem). Repeat for a bullet list"},
		&proseSliceFlag{Name: "fix", Usage: "the fix (or use --approach). Repeat for a bullet list"},
		&proseSliceFlag{Name: "approach", Usage: "the approach (or use --fix). Repeat for a bullet list"},
		&proseSliceFlag{Name: "open-questions", Usage: "optional discovery question (repeatable)"},
		&proseSliceFlag{Name: "done-when", Usage: "acceptance checklist item (repeatable)"},
	}
}

// bodyFlags are the body paths shared by create and epic create: section
// flags compose the template; --body-file and --edit are the long-form
// escape hatches.
func bodyFlags() []ucli.Flag {
	return append(sectionFlags(),
		&ucli.StringFlag{Name: "body-file", Usage: "read the whole body from `FILE` (for long-form bodies)"},
		&ucli.BoolFlag{Name: "edit", Usage: "open $EDITOR seeded with the body template"},
	)
}

func sectionsFromFlags(cmd *ucli.Command) conventions.Sections {
	return conventions.Sections{
		Where:         conventions.SectionList(cmd.StringSlice("where")),
		Problem:       conventions.SectionList(cmd.StringSlice("problem")),
		Goal:          conventions.SectionList(cmd.StringSlice("goal")),
		Fix:           conventions.SectionList(cmd.StringSlice("fix")),
		Approach:      conventions.SectionList(cmd.StringSlice("approach")),
		OpenQuestions: cmd.StringSlice("open-questions"),
		DoneWhen:      cmd.StringSlice("done-when"),
	}
}

func createCmd() *ucli.Command {
	return &ucli.Command{
		Name:        "create",
		Usage:       "file a new issue within the conventions",
		Description: conventions.CodeSpanGuidance + "\n\n" + draftPointer,
		Flags: append([]ucli.Flag{
			&ucli.StringFlag{Name: "title", Usage: "issue title (required)"},
			&ucli.StringFlag{Name: "type", Usage: "bug|enhancement|task|idea (required)"},
			&ucli.StringFlag{Name: "priority", Usage: "P0..P4 (default P2)"},
			&ucli.StringSliceFlag{Name: "area", Usage: "area label (repeatable; commas separate areas)"},
			&ucli.IntSliceFlag{Name: "blocked-by", Usage: "blocking issue `N` (repeatable)"},
			&ucli.IntFlag{Name: "parent", Usage: "attach as sub-issue of epic `N`"},
			&ucli.IntFlag{Name: "discovered-from", Usage: "link back to existing issue `N` this was discovered under (closed is fine)"},
		}, bodyFlags()...),
		Before: fixedArgs(0, 0),
		Action: func(ctx context.Context, cmd *ucli.Command) error {
			app, err := buildApp(cmd)
			if err != nil {
				return err
			}
			return app.Create(ctx, appcli.CreateOpts{
				Title:          cmd.String("title"),
				Type:           cmd.String("type"),
				Priority:       cmd.String("priority"),
				Areas:          cmd.StringSlice("area"),
				BlockedBy:      cmd.IntSlice("blocked-by"),
				Parent:         cmd.Int("parent"),
				DiscoveredFrom: cmd.Int("discovered-from"),
				Sections:       sectionsFromFlags(cmd),
				BodyFile:       cmd.String("body-file"),
				Edit:           cmd.Bool("edit"),
			})
		},
	}
}

// draftPointer is the create help's route to the local preflight, so a body
// can be corrected before the issue exists rather than after.
const draftPointer = "To check a body before publishing, compose it locally with `hew draft --out FILE`,\n" +
	"revise FILE, validate it with `hew draft --check FILE`, then `hew create --body-file FILE`."

func draftCmd() *ucli.Command {
	return &ucli.Command{
		Name:  "draft",
		Usage: "compose or check an issue body locally, before publishing",
		Description: `Composes an issue body from the same section flags create takes and writes it
to --out FILE (stdout without --out), or revalidates an existing draft with
--check FILE. Neither needs GitHub credentials or network access, and neither
writes to GitHub. Findings are reported, never auto-fixed: edit FILE, check it
again, then publish the same bytes with ` + "`hew create --body-file FILE`" + `. --out
refuses a file that already exists, so a revised draft is never overwritten.
Epic bodies compose the same way: use ` + "`hew epic create --body-file FILE`" + `.

` + conventions.CodeSpanGuidance,
		Flags: append(sectionFlags(),
			&ucli.StringFlag{Name: "out", Usage: "write the composed body to `FILE` instead of stdout"},
			&ucli.StringFlag{Name: "check", Usage: "revalidate the existing draft `FILE` instead of composing"},
		),
		Before: fixedArgs(0, 0),
		Action: func(ctx context.Context, cmd *ucli.Command) error {
			// An explicitly empty value (an unset shell variable) must not
			// fall through to the other mode.
			for _, name := range []string{"out", "check"} {
				if cmd.IsSet(name) && cmd.String(name) == "" {
					return appcli.UsageError("--%s needs a file name", name)
				}
			}
			app := &appcli.App{Out: os.Stdout, ErrOut: os.Stderr, JSON: cmd.Bool("json"), Color: render.ColorEnabled(os.Stdout)}
			return app.Draft(ctx, appcli.DraftOpts{
				Sections: sectionsFromFlags(cmd),
				Out:      cmd.String("out"),
				Check:    cmd.String("check"),
			})
		},
	}
}

func startCmd() *ucli.Command {
	return &ucli.Command{
		Name:      "start",
		Usage:     "claim an issue: assign @me + in-progress (refuses claimed issues: exit 3, or 5 when already yours; open blockers: exit 6)",
		ArgsUsage: "<n>",
		Description: "Claim and read in one call: --show follows the claim with the issue's detail (body,\n" +
			"dependencies, recent comments, text-findings annotations); --json also includes the\n" +
			"body, without the annotations. Either replaces a separate `hew show <n>` after claiming.\n\n" +
			"An issue typed idea is refused unless --for-discovery is given: ideas are captured for\n" +
			"later investigation, not implementation, and the flag records the caller's intent.",
		Flags: []ucli.Flag{
			&ucli.StringFlag{Name: "priority", Usage: "P0..P4; required when the issue is untriaged"},
			&ucli.BoolFlag{Name: "force", Usage: "steal an already-claimed issue, or claim one with open blockers"},
			&ucli.BoolFlag{Name: "for-discovery", Usage: "claim an idea to investigate it; an idea is refused without this, forced or not"},
			&ucli.BoolFlag{Name: "show", Usage: "print the claimed issue's detail after the claim, as show would (--json includes the body but no annotations)"},
		},
		Before: fixedArgs(1, 1),
		Action: func(ctx context.Context, cmd *ucli.Command) error {
			n, err := numberArg(cmd, "hew start <n>")
			if err != nil {
				return err
			}
			app, err := buildApp(cmd)
			if err != nil {
				return err
			}
			return app.Start(ctx, n, appcli.StartOpts{
				Priority:     cmd.String("priority"),
				Force:        cmd.Bool("force"),
				ForDiscovery: cmd.Bool("for-discovery"),
				Show:         cmd.Bool("show"),
			})
		},
	}
}

func releaseCmd() *ucli.Command {
	return &ucli.Command{
		Name:      "release",
		Usage:     "give up your claim; --force releases any owner's claim (including a removed worktree's)",
		ArgsUsage: "<n>",
		Flags: []ucli.Flag{
			&ucli.BoolFlag{Name: "force", Usage: "release a claim held by another owner or with no identifiable owner"},
		},
		Before: fixedArgs(1, 1),
		Action: func(ctx context.Context, cmd *ucli.Command) error {
			n, err := numberArg(cmd, "hew release <n> [--force]")
			if err != nil {
				return err
			}
			app, err := buildApp(cmd)
			if err != nil {
				return err
			}
			return app.Release(ctx, n, cmd.Bool("force"))
		},
	}
}

func triageCmd() *ucli.Command {
	return &ucli.Command{
		Name:  "triage",
		Usage: "untriaged issues (missing priority/type); --search dedups over them",
		Flags: []ucli.Flag{
			&ucli.StringFlag{Name: "search", Usage: "match untriaged issues by `terms`, open and closed"},
		},
		Before: fixedArgs(0, 0),
		Action: func(ctx context.Context, cmd *ucli.Command) error {
			app, err := buildApp(cmd)
			if err != nil {
				return err
			}
			return app.Triage(ctx, appcli.TriageOpts{Search: cmd.String("search")})
		},
	}
}

func setCmd() *ucli.Command {
	return &ucli.Command{
		Name:      "set",
		Usage:     "retriage/edit within conventions (swaps labels, never stacks)",
		ArgsUsage: "<n>",
		Flags: []ucli.Flag{
			&ucli.StringFlag{Name: "priority", Usage: "P0..P4"},
			&ucli.StringFlag{Name: "type", Usage: "bug|enhancement|task|idea"},
			&ucli.StringSliceFlag{Name: "add-area", Usage: "add area label (repeatable; commas separate areas)"},
			&ucli.StringSliceFlag{Name: "remove-area", Usage: "remove area label (repeatable; commas separate areas)"},
			&ucli.IntFlag{Name: "parent", Usage: "move under epic `N`"},
			&ucli.BoolFlag{Name: "no-parent", Usage: "detach from its epic"},
			&ucli.StringFlag{Name: "title", Usage: "new title"},
			&ucli.StringFlag{Name: "body-file", Usage: "replace the body with the contents of `FILE`"},
			&ucli.StringFlag{Name: "outcome", Usage: "append a Markdown note to an idea's Outcome section"},
			closedOverrideFlag(),
		},
		Before: fixedArgs(1, 1),
		Action: func(ctx context.Context, cmd *ucli.Command) error {
			n, err := numberArg(cmd, "hew set <n>")
			if err != nil {
				return err
			}
			app, err := buildApp(cmd)
			if err != nil {
				return err
			}
			var outcome *string
			if cmd.IsSet("outcome") {
				note := cmd.String("outcome")
				outcome = &note
			}
			return app.Set(ctx, n, appcli.SetOpts{
				Outcome:     outcome,
				Priority:    cmd.String("priority"),
				Type:        cmd.String("type"),
				AddAreas:    cmd.StringSlice("add-area"),
				RemoveAreas: cmd.StringSlice("remove-area"),
				Parent:      cmd.Int("parent"),
				NoParent:    cmd.Bool("no-parent"),
				Title:       cmd.String("title"),
				TitleSet:    cmd.IsSet("title"),
				BodyFile:    cmd.String("body-file"),
				AllowClosed: cmd.Bool("closed"),
			})
		},
	}
}

func prCmd() *ucli.Command {
	return &ucli.Command{
		Name:  "pr",
		Usage: "open a draft PR for the claimed issue, or revise it with --amend",
		Description: `Composes the PR the workflow prescribes: the linked issue is inferred
from what you have claimed (a number in the branch name breaks ties, and
--for <n> settles it outright), exactly one "Fixes #n" so the merge closes
the issue, and the base is the repo's default branch. Push the branch first —
GitHub can only open a PR for a ref it can see.

Repeat --for to declare a small set of coupled issues one PR closes together:
the body then carries one "Fixes #n" per declared issue, and a --body-file
must close exactly that set. Several issues are only ever declared, never
inferred. One issue per branch stays the default; a set gets no What/Why
defaults, since one issue's Fix does not describe the others.

` + conventions.PRBodyGuidance + `

Use --amend to revise the open PR on this branch. Omitted sections and the
title keep their existing values; an explicitly empty section flag removes
that section. --body-file replaces the whole body and appends missing tracker
trailers, just as on creation. Section edits require a losslessly readable
What/Why/Testing/Risk body without fenced code; use --body-file for other Markdown.
Amendment requires exactly one matching open PR whose head repository is this
repository. --ready and --base are creation-only flags.

` + conventions.CodeSpanGuidance,
		Flags: []ucli.Flag{
			&ucli.BoolFlag{Name: "amend", Usage: "revise the open PR title/body; preserve omitted sections"},
			&ucli.IntSliceFlag{Name: "for", Usage: "link issue `N` instead of inferring it; repeat to declare a set one PR closes together"},
			&ucli.StringFlag{Name: "title", Usage: "PR title (default: derived from the issue type/title; preserved with --amend)"},
			&proseSliceFlag{Name: "what", Usage: "body section: what the change does (default: the issue's Fix/Approach); repeat for a bullet list"},
			&proseSliceFlag{Name: "why", Usage: "body section: why (default: the issue's Problem/Goal); repeat for a bullet list"},
			&proseSliceFlag{Name: "testing", Usage: "body section: evidence — a before and after, not \"tests pass\"; repeat for a bullet list"},
			&proseSliceFlag{Name: "risk", Usage: "body section: one-way/two-way door + blast radius; repeat for a bullet list"},
			&ucli.StringFlag{Name: "body-file", Usage: "read the whole body from `FILE` (Fixes #n is appended if absent)"},
			&ucli.StringFlag{Name: "base", Usage: "target `BRANCH` (default: the repo's default branch)"},
			&ucli.BoolFlag{Name: "ready", Usage: "open for review instead of as a draft"},
		},
		Before: fixedArgs(0, 0),
		Action: func(ctx context.Context, cmd *ucli.Command) error {
			app, err := buildApp(cmd)
			if err != nil {
				return err
			}
			return app.PR(ctx, appcli.PROpts{
				Amend:        cmd.Bool("amend"),
				SectionFlags: prSectionFlagsSet(cmd),
				For:          cmd.IntSlice("for"),
				Title:        cmd.String("title"),
				Sections:     prSectionsFromFlags(cmd),
				BodyFile:     cmd.String("body-file"),
				Base:         cmd.String("base"),
				Ready:        cmd.Bool("ready"),
			})
		},
	}
}

// prSectionsFromFlags reads the pr body sections. Every section flag is
// repeatable and compose a bullet list from several values; one value stays a
// plain paragraph.
func prSectionsFromFlags(cmd *ucli.Command) conventions.PRSections {
	return conventions.PRSections{
		What:    conventions.SectionList(cmd.StringSlice("what")),
		Why:     conventions.SectionList(cmd.StringSlice("why")),
		Testing: conventions.SectionList(cmd.StringSlice("testing")),
		Risk:    conventions.SectionList(cmd.StringSlice("risk")),
	}
}

// prSectionFlagsSet names the section flags given explicitly, empty values
// included, so --amend can tell "remove this section" from "leave it alone".
func prSectionFlagsSet(cmd *ucli.Command) []string {
	var set []string
	for _, name := range []string{"what", "why", "testing", "risk"} {
		if cmd.IsSet(name) {
			set = append(set, name)
		}
	}
	return set
}

func closeCmd() *ucli.Command {
	return &ucli.Command{
		Name:      "close",
		Usage:     "comment + close (not-planned unless --completed or --duplicate-of)",
		ArgsUsage: "<n>",
		Flags: []ucli.Flag{
			&ucli.StringFlag{Name: "reason", Usage: "closing comment (required unless --duplicate-of, which appends \"Duplicate of #N\" if the reason does not name it)"},
			&ucli.BoolFlag{Name: "completed", Usage: "close as completed"},
			&ucli.IntFlag{Name: "duplicate-of", Usage: "close as duplicate of existing issue `N` (not the issue itself)"},
			&ucli.BoolFlag{Name: "force", Usage: "close an epic that still has open sub-issues"},
		},
		Before: fixedArgs(1, 1),
		Action: func(ctx context.Context, cmd *ucli.Command) error {
			n, err := numberArg(cmd, "hew close <n> --reason \"...\"")
			if err != nil {
				return err
			}
			app, err := buildApp(cmd)
			if err != nil {
				return err
			}
			return app.Close(ctx, n, cmd.String("reason"), cmd.Bool("completed"), cmd.Int("duplicate-of"), cmd.Bool("force"))
		},
	}
}

func reopenCmd() *ucli.Command {
	return &ucli.Command{
		Name:      "reopen",
		Usage:     "comment + reopen (no-op on an already-open issue)",
		ArgsUsage: "<n>",
		Flags: []ucli.Flag{
			&ucli.StringFlag{Name: "reason", Usage: "reopening comment (required)"},
		},
		Before: fixedArgs(1, 1),
		Action: func(ctx context.Context, cmd *ucli.Command) error {
			n, err := numberArg(cmd, "hew reopen <n> --reason \"...\"")
			if err != nil {
				return err
			}
			app, err := buildApp(cmd)
			if err != nil {
				return err
			}
			return app.Reopen(ctx, n, cmd.String("reason"))
		},
	}
}

func blockCmd() *ucli.Command {
	return &ucli.Command{
		Name:      "block",
		Usage:     "add native dependencies (cycle-checked before any is written)",
		ArgsUsage: "<n> --on <m>",
		Flags: []ucli.Flag{
			&ucli.IntSliceFlag{Name: "on", Usage: "blocking issue `N` (required; repeatable)", Required: true},
			closedOverrideFlag(),
		},
		Before: fixedArgs(1, 1),
		Action: func(ctx context.Context, cmd *ucli.Command) error {
			n, err := numberArg(cmd, "hew block <n> --on <m>")
			if err != nil {
				return err
			}
			app, err := buildApp(cmd)
			if err != nil {
				return err
			}
			return app.Block(ctx, n, cmd.IntSlice("on"), cmd.Bool("closed"))
		},
	}
}

func unblockCmd() *ucli.Command {
	return &ucli.Command{
		Name:      "unblock",
		Usage:     "remove dependencies",
		ArgsUsage: "<n> --from <m>",
		Flags: []ucli.Flag{
			&ucli.IntSliceFlag{Name: "from", Usage: "blocking issue `N` (required; repeatable)", Required: true},
			closedOverrideFlag(),
		},
		Before: fixedArgs(1, 1),
		Action: func(ctx context.Context, cmd *ucli.Command) error {
			n, err := numberArg(cmd, "hew unblock <n> --from <m>")
			if err != nil {
				return err
			}
			app, err := buildApp(cmd)
			if err != nil {
				return err
			}
			return app.Unblock(ctx, n, cmd.IntSlice("from"), cmd.Bool("closed"))
		},
	}
}

func epicCmd() *ucli.Command {
	return &ucli.Command{
		Name:   "epic",
		Usage:  "manage epics (sub-issue trees)",
		Action: groupAction,
		Commands: []*ucli.Command{
			{
				Name:  "create",
				Usage: "create a parent issue and attach children",
				Flags: append([]ucli.Flag{
					&ucli.StringFlag{Name: "title", Usage: "epic title (required)"},
					&ucli.IntSliceFlag{Name: "children", Usage: "existing issues to attach"},
				}, bodyFlags()...),
				Before: fixedArgs(0, 0),
				Action: func(ctx context.Context, cmd *ucli.Command) error {
					app, err := buildApp(cmd)
					if err != nil {
						return err
					}
					return app.EpicCreate(ctx, appcli.EpicCreateOpts{
						Title:    cmd.String("title"),
						Children: cmd.IntSlice("children"),
						Sections: sectionsFromFlags(cmd),
						BodyFile: cmd.String("body-file"),
						Edit:     cmd.Bool("edit"),
					})
				},
			},
			{
				Name:    "status",
				Aliases: []string{"list"},
				Usage:   "progress rollup for all epics, or one epic's children",
				Description: `With a number: the epic's rollup, the next workable child (next:),
then every child. Without one: one rollup line per epic, open unless --state says otherwise.`,
				ArgsUsage: "[<n>]",
				Flags: []ucli.Flag{
					&ucli.StringFlag{Name: "state", Usage: "epics to roll up: `open`, closed, or all (not with <n>)"},
				},
				Before: fixedArgs(0, 1),
				Action: func(ctx context.Context, cmd *ucli.Command) error {
					n := 0
					if cmd.Args().First() != "" {
						var err error
						if n, err = numberArg(cmd, "hew epic status [<n>]"); err != nil {
							return err
						}
					}
					app, err := buildApp(cmd)
					if err != nil {
						return err
					}
					return app.EpicStatus(ctx, appcli.EpicStatusOpts{Number: n, State: cmd.String("state")})
				},
			},
		},
	}
}

// hooksApp builds an App for the hooks commands, which touch only the
// local filesystem: no GitHub client, no repo detection.
func hooksApp(cmd *ucli.Command) (*appcli.App, string, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return nil, "", err
	}
	root, err := appcli.FindProjectRoot(cwd)
	if err != nil {
		return nil, "", err
	}
	return &appcli.App{Out: os.Stdout, ErrOut: os.Stderr, JSON: cmd.Bool("json"), Color: render.ColorEnabled(os.Stdout)}, root, nil
}

func hooksCmd() *ucli.Command {
	return &ucli.Command{
		Name:   "hooks",
		Usage:  "manage agent hooks that run `hew prime` (claude, codex, cursor, or opencode)",
		Action: groupAction,
		Commands: []*ucli.Command{
			{
				Name:      "install",
				Usage:     "add the hook for `claude`, `codex`, `cursor`, or `opencode`",
				ArgsUsage: "<claude|codex|cursor|opencode>",
				Before:    fixedArgs(1, 1),
				Action: func(ctx context.Context, cmd *ucli.Command) error {
					agent, err := hookAgentArg(cmd)
					if err != nil {
						return err
					}
					app, root, err := hooksApp(cmd)
					if err != nil {
						return err
					}
					return app.HooksInstall(root, agent)
				},
			},
			{
				Name:      "remove",
				Usage:     "remove the hook for `claude`, `codex`, `cursor`, or `opencode`",
				ArgsUsage: "<claude|codex|cursor|opencode>",
				Before:    fixedArgs(1, 1),
				Action: func(ctx context.Context, cmd *ucli.Command) error {
					agent, err := hookAgentArg(cmd)
					if err != nil {
						return err
					}
					app, root, err := hooksApp(cmd)
					if err != nil {
						return err
					}
					return app.HooksRemove(root, agent)
				},
			},
		},
	}
}

func hookAgentArg(cmd *ucli.Command) (appcli.HookAgent, error) {
	return appcli.ParseHookAgent(cmd.Args().First())
}

func applyCmd() *ucli.Command {
	return &ucli.Command{
		Name:      "apply",
		Usage:     "batch-create issues from a JSONL plan file (dry-runnable, resumable)",
		ArgsUsage: "<plan.jsonl>",
		Description: `One JSON object per line, each an issue to create:

   {"id":"epic1","title":"Voltgo support","type":"epic","priority":"P1","goal":"..."}
   {"id":"scaffold","title":"Scaffold the driver","type":"task","parent":"epic1","done-when":["driver builds"]}
   {"title":"Collector","type":"task","parent":"epic1","blocked-by":["scaffold",42],"areas":["ble"]}

Fields and their shapes:
  title            string, required
  type             bug|enhancement|task|idea|epic, required (epic means a parent
                   issue — no type label, epic label, "Epic: " title prefix)
  priority         P0..P4, default P2
  areas            list of strings
  id               string, a local name other entries refer to
  parent           one local id (string) or one existing issue number
  blocked-by       list of local ids and/or existing issue numbers
  discovered-from  one existing issue number, not a list
  where, problem, goal, fix, approach
                   strings, composed into the body template (problem or goal,
                   fix or approach, not both)
  open-questions   optional list of strings, one discovery question each
  done-when        list of strings, one checklist item each
  body             string of raw long-form text, instead of the section fields

Creation is checkpointed after every write, so a failed run resumes without
duplicates; dependency cycles between entries are rejected before anything is
written. The checkpoint is local scratch bound to this repository and to a
digest of the plan: edit the plan, move repositories, or bring a checkpoint
from elsewhere and it is refused rather than trusted.

` + conventions.CodeSpanGuidance,
		Flags: []ucli.Flag{
			&ucli.StringFlag{Name: "file", Usage: "the plan `FILE`, instead of passing it as an argument"},
			checkpointFlag("plan", "<plan>.state.json"),
			deprecatedStringFlag("state", "--checkpoint"),
			&ucli.BoolFlag{Name: "dry-run", Usage: "print the plan without creating anything"},
			&ucli.DurationFlag{Name: "throttle", Usage: "pause between writes", Value: 500 * time.Millisecond},
		},
		Before: before(fixedArgs(0, 1), inputBefore(true), checkpointBefore),
		Action: func(ctx context.Context, cmd *ucli.Command) error {
			app, err := buildApp(cmd)
			if err != nil {
				return err
			}
			return app.Apply(ctx, appcli.ApplyOpts{
				File:      inputFile(cmd),
				StatePath: checkpointPath(cmd),
				DryRun:    cmd.Bool("dry-run"),
				Throttle:  cmd.Duration("throttle"),
			})
		},
	}
}

func migrateCmd() *ucli.Command {
	return &ucli.Command{
		Name:   "migrate",
		Usage:  "import issues from another tracker, or move the local tracker to GitHub",
		Action: groupAction,
		Commands: []*ucli.Command{
			{
				Name:      "beads",
				Usage:     "migrate a beads (bd) database: labels, deps, epics, in-progress state",
				ArgsUsage: "[<issues.jsonl>]",
				Flags: []ucli.Flag{
					&ucli.StringFlag{Name: "file", Usage: "beads snapshot `FILE`, instead of passing it as an argument (default: <project>/.beads/issues.jsonl)"},
					checkpointFlag("snapshot", "alongside the snapshot"),
					deprecatedStringFlag("state", "--checkpoint"),
					&ucli.BoolFlag{Name: "dry-run", Usage: "print the plan without creating anything"},
					&ucli.BoolFlag{Name: "include-closed", Usage: "also migrate closed beads (create, comment, close)"},
					&ucli.DurationFlag{Name: "throttle", Usage: "pause between writes", Value: 500 * time.Millisecond},
				},
				Before: before(fixedArgs(0, 1), inputBefore(false), checkpointBefore),
				Action: func(ctx context.Context, cmd *ucli.Command) error {
					file := inputFile(cmd)
					if file == "" {
						cwd, err := os.Getwd()
						if err != nil {
							return err
						}
						root, err := appcli.FindProjectRoot(cwd)
						if err != nil {
							return fmt.Errorf("%w (or pass the snapshot as an argument)", err)
						}
						file = filepath.Join(root, ".beads", "issues.jsonl")
					}
					app, err := buildApp(cmd)
					if err != nil {
						return err
					}
					return app.MigrateBeads(ctx, appcli.MigrateOpts{
						File:          file,
						StatePath:     checkpointPath(cmd),
						DryRun:        cmd.Bool("dry-run"),
						IncludeClosed: cmd.Bool("include-closed"),
						Throttle:      cmd.Duration("throttle"),
					})
				},
			},
			{
				Name:  "local",
				Usage: "move the local tracker's issues to GitHub and keep .hew/issues.jsonl as an archive",
				Description: `Creates every local issue on GitHub, closed ones included, with their close
reasons and comments, wires parents and blockers, and rewrites #n references in
bodies and comments to the new numbers (code spans and fenced blocks are left
alone). On success .hew/migrated.json records the local → GitHub number map and
.hew/config.json is switched to github, after which the local file takes no
writes and every command uses GitHub.

The target is --repo, or the git remote; --dry-run needs neither, and past
twenty issues prints a summary (use --json for every one). The local tracker
is locked for the whole run. If a step fails the tracker stays local and rerunning resumes where
it stopped; the checkpoint is bound to the repository and to the exact contents
of issues.jsonl, so changing local issues between runs is refused.`,
				Flags: []ucli.Flag{
					checkpointFlag("issues.jsonl", ".hew/migration-state.json"),
					deprecatedStringFlag("state", "--checkpoint"),
					&ucli.BoolFlag{Name: "dry-run", Usage: "print the plan without creating anything"},
					&ucli.DurationFlag{Name: "throttle", Usage: "pause between writes", Value: 500 * time.Millisecond},
				},
				Before: before(fixedArgs(0, 0), checkpointBefore),
				Action: func(ctx context.Context, cmd *ucli.Command) error {
					tracker, err := local.MainDir("")
					if err != nil {
						return err
					}
					app, err := buildMigrateLocalApp(cmd)
					if err != nil {
						return err
					}
					return app.MigrateLocal(ctx, appcli.MigrateLocalOpts{
						Dir:       tracker,
						StatePath: checkpointPath(cmd),
						DryRun:    cmd.Bool("dry-run"),
						Throttle:  cmd.Duration("throttle"),
					})
				},
			},
		},
	}
}

func configCmd() *ucli.Command {
	return &ucli.Command{
		Name:  "config",
		Usage: "print the active backend and its configuration (read-only)",
		Description: "Resolves the backend the other commands would use: --repo forces\n" +
			"GitHub, a local .hew tracker selects local, otherwise the git remote's\n" +
			"repository. It reads only: no store is opened, no client is built, and\n" +
			"nothing is bootstrapped.",
		Before: fixedArgs(0, 0),
		Action: func(ctx context.Context, cmd *ucli.Command) error {
			target, err := resolveTarget(cmd)
			if err != nil {
				return err
			}
			cfg := appcli.ConfigTarget{Backend: target.backend, Path: target.tracker, ID: target.id}
			if target.backend == local.BackendGitHub {
				cfg.Repo = target.repo.String()
			}
			return newApp(cmd).Config(cfg)
		},
	}
}

func initCmd() *ucli.Command {
	return &ucli.Command{
		Name:  "init",
		Usage: "bootstrap convention labels; print the CLAUDE.md snippet",
		Description: "--local needs a git checkout: hew finds the main checkout, where the tracker\n" +
			"lives in .hew, through git. In a directory that is not a repository yet, run `git init` first.",
		Flags: []ucli.Flag{
			&ucli.BoolFlag{Name: "local", Usage: "create a local-only tracker in .hew at the main checkout (needs a git checkout) instead of using GitHub Issues"},
		},
		Before: fixedArgs(0, 0),
		Action: func(ctx context.Context, cmd *ucli.Command) error {
			if cmd.Bool("local") {
				if cmd.String("repo") != "" {
					return appcli.UsageError("--local and --repo are alternatives: --repo always targets GitHub")
				}
				return newApp(cmd).InitLocal(ctx, "")
			}
			app, err := buildApp(cmd)
			if err != nil {
				return err
			}
			return app.Init(ctx)
		},
	}
}
