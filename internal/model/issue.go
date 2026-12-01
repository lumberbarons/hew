// Package model holds the domain types and the pure read-path logic:
// label normalization, ready-work detection, and dependency-cycle detection.
package model

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"
)

// Priority is the P0 (critical) to P4 (backlog) scale, plus Unknown for
// issues with no priority label. Lower values are more urgent.
type Priority int

const (
	P0 Priority = iota
	P1
	P2
	P3
	P4
	// PriorityUnknown sorts after P4; rendered as "P?".
	PriorityUnknown
)

// DefaultPriority is applied by the write path when none is given.
const DefaultPriority = P2

var priorityNames = [...]string{"P0", "P1", "P2", "P3", "P4"}

func (p Priority) String() string {
	if p >= P0 && p <= P4 {
		return priorityNames[p]
	}
	return "P?"
}

// ParsePriority parses a flag value, "P0".."P4", exactly. It is not the label
// matcher: label names are case-insensitive, so labels go through LabelPriority.
func ParsePriority(s string) (Priority, bool) {
	for i, name := range priorityNames {
		if s == name {
			return Priority(i), true
		}
	}
	return PriorityUnknown, false
}

// LabelPriority recognizes a priority label by name. Label names are
// case-insensitive on GitHub, so "p0" is the P0 label; ParsePriority stays
// exact because flag values are not label names.
func LabelPriority(label string) (Priority, bool) {
	for i, name := range priorityNames {
		if strings.EqualFold(label, name) {
			return Priority(i), true
		}
	}
	return PriorityUnknown, false
}

// IdeaType is the discovery type. It comes after the implementation types so
// an existing issue that already used `idea` as a label beside one of them
// keeps its old reading (and the multiple-type warning), while an issue whose
// only type label is idea reads as an idea.
const IdeaType = "idea"

// Types lists the type labels in normalization precedence order: when an
// issue carries more than one, the first of these wins.
var Types = []string{"bug", "enhancement", "task", IdeaType}

// IsType reports whether a flag value is exactly one of the type names. Label
// names go through LabelType, which ignores case.
func IsType(label string) bool {
	return slices.Contains(Types, label)
}

// LabelType recognizes a type label by name, case-insensitively, and returns
// its canonical spelling.
func LabelType(label string) (string, bool) {
	for _, t := range Types {
		if strings.EqualFold(label, t) {
			return t, true
		}
	}
	return "", false
}

// IsInProgressLabel reports whether the label name is the in-progress label,
// case-insensitively.
func IsInProgressLabel(label string) bool {
	return strings.EqualFold(label, InProgressLabel)
}

// IsEpicLabel reports whether the label name is the epic marker,
// case-insensitively.
func IsEpicLabel(label string) bool {
	return strings.EqualFold(label, EpicLabel)
}

// IsConventionLabel reports whether the label name is a priority, type,
// in-progress or epic label in any case — the names an area must not take.
func IsConventionLabel(label string) bool {
	_, isPriority := LabelPriority(label)
	_, isType := LabelType(label)
	return isPriority || isType || IsInProgressLabel(label) || IsEpicLabel(label)
}

// EpicLabel marks an issue the tool created as an epic. Sub-issues are what
// make an epic in practice, but a freshly created one has none yet, and
// without a marker it would read as an untriaged plain issue and vanish from
// every list-shaped read. A label rather than the title prefix because it is
// permission-verified like the priority and type labels: GitHub drops labels
// from non-collaborators, whereas anyone can type "Epic: " into a title.
const EpicLabel = "epic"

// InProgressLabel marks claimed issues; the assignee is the claim, the label
// is the visibility.
const InProgressLabel = "in-progress"

// LabelVocabulary returns every label name the tool assigns meaning to, in a
// stable order: priorities, then types, then the in-progress and epic labels. It is the
// single source of truth for label names — conventions attaches the cosmetics
// (color, description) keyed by these names.
func LabelVocabulary() []string {
	out := make([]string, 0, len(priorityNames)+len(Types)+2)
	out = append(out, priorityNames[:]...)
	out = append(out, Types...)
	out = append(out, InProgressLabel, EpicLabel)
	return out
}

// stateOpen is GitHub's issue state enum for an open issue, as it appears
// on the wire.
const stateOpen = "OPEN"

// stateIsOpen is the single definition of issue openness; every State
// comparison goes through it so casing/polarity live in one place.
func stateIsOpen(state string) bool {
	return state == stateOpen
}

// Ref is a lightweight reference to another issue, as returned inside
// nested connections (blockers, sub-issues).
type Ref struct {
	Number int
	State  string // "OPEN" or "CLOSED"
}

// IsOpen reports whether the referenced issue is open.
func (r Ref) IsOpen() bool {
	return stateIsOpen(r.State)
}

// Comment is a recent issue comment (populated by show only).
type Comment struct {
	Author    string
	CreatedAt time.Time
	Body      string
}

// Issue is the normalized domain shape of a GitHub issue. Raw labels are
// kept as-is; priority/type/areas are derived by the methods below.
type Issue struct {
	ID          string // GraphQL node ID, needed for mutations
	Number      int
	Title       string
	Body        string
	State       string // "OPEN" or "CLOSED"
	StateReason string
	CreatedAt   time.Time
	Labels      []string
	Assignees   []string
	Parent      *Ref
	ParentTitle string
	SubIssues   []Ref
	// SubIssuesTotal is the server-side total; may exceed len(SubIssues)
	// when the nested connection was capped.
	SubIssuesTotal     int
	SubIssuesCompleted int
	BlockedBy          []Ref
	// BlockedByTotal is the server-side total; may exceed len(BlockedBy)
	// when the nested connection was capped.
	BlockedByTotal int
	Comments       []Comment
	// CommentsTotal is the server-side total; may exceed len(Comments) when
	// only the most recent were fetched.
	CommentsTotal int
}

// Priority returns the effective priority. When an issue carries multiple
// priority labels the highest urgency wins and multi is true (a
// contradiction the warnings pass reports).
func (i Issue) Priority() (p Priority, multi bool) {
	p = PriorityUnknown
	n := 0
	for _, l := range i.Labels {
		if v, ok := LabelPriority(l); ok {
			n++
			if v < p {
				p = v
			}
		}
	}
	return p, n > 1
}

// Type returns the effective type ("" when untyped). When an issue carries
// multiple type labels the first of bug|enhancement|task|idea wins and multi
// is true.
func (i Issue) Type() (typ string, multi bool) {
	n := 0
	for _, l := range i.Labels {
		if t, ok := LabelType(l); ok {
			n++
			if typ == "" || slices.Index(Types, t) < slices.Index(Types, typ) {
				typ = t
			}
		}
	}
	return typ, n > 1
}

// IsIdea reports whether the issue's effective type is the discovery type.
// Type precedence decides, so a legacy issue carrying idea beside task is a
// task, not an idea.
func (i Issue) IsIdea() bool {
	t, _ := i.Type()
	return t == IdeaType
}

// Areas returns all labels that are not priority, type, or in-progress, in
// any case.
func (i Issue) Areas() []string {
	var areas []string
	for _, l := range i.Labels {
		if IsConventionLabel(l) {
			continue
		}
		areas = append(areas, l)
	}
	return areas
}

// HasLabel reports whether the issue carries the label. Label names are
// case-insensitive on GitHub, so the match is too.
func (i Issue) HasLabel(name string) bool {
	return slices.ContainsFunc(i.Labels, func(l string) bool { return strings.EqualFold(l, name) })
}

// IsEpic reports whether the issue has sub-issues or carries the epic label
// the tool puts on every epic it creates, so a new epic is an epic before its
// first child is attached. The "Epic: " title prefix is cosmetic.
//
// The hierarchy outranks the type: an issue also typed idea reads and claims
// as an epic until a maintainer repairs the overlap.
func (i Issue) IsEpic() bool {
	return i.HasChildren() || i.HasEpicMarker()
}

// HasChildren reports whether the issue has sub-issues. SubIssuesTotal is the
// backend's count, so a capped connection does not hide them.
func (i Issue) HasChildren() bool {
	return i.SubIssuesTotal > 0 || len(i.SubIssues) > 0
}

// HasEpicMarker reports whether the issue carries the epic label the tool puts
// on every epic it creates. A childless epic is an epic by the marker alone.
func (i Issue) HasEpicMarker() bool {
	return slices.ContainsFunc(i.Labels, IsEpicLabel)
}

// IdeaEpicConflict reports why the issue cannot be typed as an idea while
// keeping its current hierarchy, or "" when nothing holds it: an idea takes no
// epic position, so a parent, sub-issues or the epic label each conflict with
// it. It is the write-side counterpart of IsEpic's read precedence — an
// existing overlap stays visible on reads, and a type change must remove the
// relationship rather than coexist with it.
func (i Issue) IdeaEpicConflict() string {
	switch {
	case i.Parent != nil:
		return fmt.Sprintf("it is a child of #%d", i.Parent.Number)
	case i.HasChildren():
		return "it has sub-issues"
	case i.HasEpicMarker():
		return "it carries the epic label"
	}
	return ""
}

// InProgress reports whether the issue carries the in-progress label.
func (i Issue) InProgress() bool {
	return slices.ContainsFunc(i.Labels, IsInProgressLabel)
}

// IsOpen reports whether the issue is open.
func (i Issue) IsOpen() bool {
	return stateIsOpen(i.State)
}

// Claimed reports whether someone has taken the issue: the assignee is the
// claim, the in-progress label is the visibility. Either half counts.
func (i Issue) Claimed() bool {
	return i.InProgress() || len(i.Assignees) > 0
}

// OpenBlockers returns the numbers of open blocking issues; closed blockers
// are non-blocking.
func (i Issue) OpenBlockers() []int {
	var out []int
	for _, b := range i.BlockedBy {
		if b.IsOpen() {
			out = append(out, b.Number)
		}
	}
	return out
}

// Untriaged reports whether a non-epic issue is missing its priority or
// type label — a normal state for issues filed outside the tool, never a
// defect. Epics are containers and exempt.
func (i Issue) Untriaged() bool {
	if i.IsEpic() {
		return false
	}
	p, _ := i.Priority()
	t, _ := i.Type()
	return p == PriorityUnknown || t == ""
}

// SortByPriority orders issues P0→P4 then P?, oldest (lowest number) first
// within a priority. Stable and deterministic.
func SortByPriority(issues []Issue) {
	sort.SliceStable(issues, func(a, b int) bool {
		pa, _ := issues[a].Priority()
		pb, _ := issues[b].Priority()
		if pa != pb {
			return pa < pb
		}
		return issues[a].Number < issues[b].Number
	})
}

// listBucket groups issues for list output: actionable work first, then
// claimed, then blocked, then epics, then closed. The bucket answers "why
// isn't this ready?" by position alone.
func listBucket(i Issue) int {
	switch {
	case !i.IsOpen():
		return 4
	case i.IsEpic():
		return 3
	case i.Claimed():
		return 1
	case len(i.OpenBlockers()) > 0:
		return 2
	default:
		return 0
	}
}

// SortForList orders hew ready-first (each bucket P0→P4 then P?, oldest
// first), so one `hew list` answers both "what's actionable" and "what
// exists but is stuck".
func SortForList(issues []Issue) {
	sort.SliceStable(issues, func(a, b int) bool {
		ba, bb := listBucket(issues[a]), listBucket(issues[b])
		if ba != bb {
			return ba < bb
		}
		pa, _ := issues[a].Priority()
		pb, _ := issues[b].Priority()
		if pa != pb {
			return pa < pb
		}
		return issues[a].Number < issues[b].Number
	})
}

// ListFilter narrows a list-shaped read. The zero value keeps every issue.
type ListFilter struct {
	// Label keeps issues carrying the label, compared case-insensitively.
	Label string
	// Epic keeps issues whose parent is this epic; zero applies no filter.
	Epic int
	// NoEpic keeps issues that belong to no epic: no parent, and not an epic
	// themselves.
	NoEpic bool
}

// List returns the issues that survive the filter, preserving their order.
// Untriaged issues are omitted in every state and under every filter: list is
// a list-shaped read, and triage is the deliberate path that returns the
// unvetted text. Callers that want list order sort first with SortForList.
func List(issues []Issue, filter ListFilter) []Issue {
	out := make([]Issue, 0, len(issues))
	for _, issue := range issues {
		if issue.Untriaged() {
			continue
		}
		if filter.Label != "" && !issue.HasLabel(filter.Label) {
			continue
		}
		if filter.Epic > 0 && (issue.Parent == nil || issue.Parent.Number != filter.Epic) {
			continue
		}
		if filter.NoEpic && (issue.Parent != nil || issue.IsEpic()) {
			continue
		}
		out = append(out, issue)
	}
	return out
}

// Ready returns open, non-epic, unclaimed, triaged, non-idea issues with zero
// open blockers, sorted by priority.
//
// Untriaged issues are excluded because ready feeds the automatic paths —
// `hew ready` and the primer — where issue text reaches an agent with no
// human in between. Anyone can open an issue on a public repo, but GitHub
// drops labels from non-collaborators, so a priority and type label is
// evidence that a maintainer saw the issue. That makes triage state a
// forgery-resistant gate, and it costs hew-created issues nothing: the write
// path labels them by construction. The work is not hidden — `hew triage`
// and `hew list` still show it, and the primer carries the count.
//
// Ideas are excluded because ready is the implementation queue: an idea is a
// question a maintainer has not yet decided to investigate, and every ready
// consumer may act on what it is offered. Investigation is a deliberate
// claim (`hew start --for-discovery`), so an idea stays visible in `list`,
// `show` and its epic's detail without being offered as work.
func Ready(issues []Issue) []Issue {
	var out []Issue
	for _, i := range issues {
		if !i.IsOpen() || i.IsEpic() || i.Claimed() || i.Untriaged() || i.IsIdea() {
			continue
		}
		if len(i.OpenBlockers()) > 0 {
			continue
		}
		out = append(out, i)
	}
	SortByPriority(out)
	return out
}

// InProgressIssues returns open, triaged issues carrying the in-progress
// label, sorted by priority. Untriaged non-epics are excluded because this
// list feeds the automatic primer path; epics remain exempt from triage and
// are surfaced here so the in-progress-epic contradiction stays visible.
func InProgressIssues(issues []Issue) []Issue {
	var out []Issue
	for _, i := range issues {
		if i.IsOpen() && i.InProgress() && !i.Untriaged() {
			out = append(out, i)
		}
	}
	SortByPriority(out)
	return out
}

// Epics returns open issues that have sub-issues, sorted by priority.
func Epics(issues []Issue) []Issue {
	return epics(issues, true)
}

// EpicsOf is Epics over whatever states the caller fetched: a closed epic is
// listed when the issues include it.
func EpicsOf(issues []Issue) []Issue {
	return epics(issues, false)
}

func epics(issues []Issue, openOnly bool) []Issue {
	var out []Issue
	for _, i := range issues {
		if i.IsEpic() && (i.IsOpen() || !openOnly) {
			out = append(out, i)
		}
	}
	SortByPriority(out)
	return out
}

// UntriagedIssues returns open untriaged issues, oldest first.
func UntriagedIssues(issues []Issue) []Issue {
	var out []Issue
	for _, i := range issues {
		if i.IsOpen() && i.Untriaged() {
			out = append(out, i)
		}
	}
	sort.SliceStable(out, func(a, b int) bool { return out[a].Number < out[b].Number })
	return out
}

// EpicNext returns the epic's next workable child: the first child, in
// Children's creation order, that is open, has no open blockers, is triaged,
// and is not an idea. For epics whose children are sequenced by blocked-by,
// that order is the sequence itself. A claimed child is still next — the
// claim is an annotation to resolve (resume yours, skip someone else's), and
// `start`'s exit codes say which. Untriaged children, nested epics and ideas
// are skipped exactly as ready skips them: next feeds the same automatic
// paths, an epic is never worked directly, and an idea child — which only
// arrives through a relationship made outside hew — is investigation work
// rather than the epic's implementation sequence.
func EpicNext(children []Issue) (r Issue, ok bool) {
	for _, c := range children {
		if !c.IsOpen() || c.IsEpic() || c.Untriaged() || c.IsIdea() || len(c.OpenBlockers()) > 0 {
			continue
		}
		return c, true
	}
	return Issue{}, false
}

// Children returns the issues whose parent is the given epic, oldest first.
// It is derived from parent backlinks over the full fetched set, so it stays
// complete even when the epic's sub-issue connection was capped — unlike the
// epic's own SubIssues refs.
func Children(issues []Issue, epic int) []Issue {
	var out []Issue
	for _, i := range issues {
		if i.Parent != nil && i.Parent.Number == epic {
			out = append(out, i)
		}
	}
	sort.SliceStable(out, func(a, b int) bool { return out[a].Number < out[b].Number })
	return out
}

// ByNumber indexes issues by number.
func ByNumber(issues []Issue) map[int]Issue {
	m := make(map[int]Issue, len(issues))
	for _, i := range issues {
		m[i.Number] = i
	}
	return m
}

// RelatedGroups partitions issues into groups that are connected by a shared
// parent, a shared area label, or a dependency between two of them. A single
// group means the set plausibly belongs in one PR; several means some of it
// has nothing visible in common with the rest. Groups and their members keep
// the order the issues were given in.
func RelatedGroups(issues []Issue) [][]Issue {
	group := make([]int, len(issues))
	for i := range group {
		group[i] = i
	}
	find := func(i int) int {
		for group[i] != i {
			group[i] = group[group[i]]
			i = group[i]
		}
		return i
	}
	for i := range issues {
		for j := i + 1; j < len(issues); j++ {
			if related(issues[i], issues[j]) {
				group[find(j)] = find(i)
			}
		}
	}
	var groups [][]Issue
	index := map[int]int{}
	for i, issue := range issues {
		root := find(i)
		at, ok := index[root]
		if !ok {
			at = len(groups)
			index[root] = at
			groups = append(groups, nil)
		}
		groups[at] = append(groups[at], issue)
	}
	return groups
}

func related(a, b Issue) bool {
	if a.Parent != nil && b.Parent != nil && a.Parent.Number == b.Parent.Number {
		return true
	}
	for _, area := range a.Areas() {
		if slices.Contains(b.Areas(), area) {
			return true
		}
	}
	return slices.ContainsFunc(a.BlockedBy, func(r Ref) bool { return r.Number == b.Number }) ||
		slices.ContainsFunc(b.BlockedBy, func(r Ref) bool { return r.Number == a.Number })
}
