package cli

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

// opencodePluginHarness drives the embedded plugin under node. It lives
// outside the asset so the file hew installs stays exactly what opencode
// loads, with no test scaffolding in it.
//
//go:embed testdata/opencode_plugin_harness.mjs
var opencodePluginHarness []byte

// The installed commands, spelled out rather than read from the constants
// under test: these exact strings are what an agent's shell runs, and a test
// that asks the code what it wrote would follow a typo straight into a hook
// that never fires. The guard makes a contributor without hew get a hint to
// install it, not a hook error.
var (
	missingHewOutput     = "hew is not installed or not on PATH, so the tracker primer was not loaded. Tell the user once that this repo tracks work with hew and how to install it: curl -fsSL https://raw.githubusercontent.com/lumberbarons/hew/main/install.sh | bash (or: go install github.com/lumberbarons/hew/cmd/hew@latest).\n"
	guardedClaudeCommand = "if command -v hew >/dev/null 2>&1; then hew prime; else echo '" + strings.TrimSuffix(missingHewOutput, "\n") + "'; fi"
	cursorCommand        = "hew prime --hook-format cursor"
)

func hooksApp(t *testing.T) (*App, *bytes.Buffer, string) {
	t.Helper()
	app, out, _ := newApp(newFake())
	return app, out, t.TempDir()
}

func readHooksFile(t *testing.T, root string, agent HookAgent) map[string]any {
	t.Helper()
	data, err := os.ReadFile(hooksPath(root, agent))
	if err != nil {
		t.Fatal(err)
	}
	var settings map[string]any
	if err := json.Unmarshal(data, &settings); err != nil {
		t.Fatalf("settings.json invalid: %v\n%s", err, data)
	}
	return settings
}

func TestHooksInstallFresh(t *testing.T) {
	app, out, root := hooksApp(t)
	if err := app.HooksInstall(root, HookAgentClaude); err != nil {
		t.Fatal(err)
	}
	settings := readHooksFile(t, root, HookAgentClaude)
	entries := settings["hooks"].(map[string]any)["SessionStart"].([]any)
	hook := entries[0].(map[string]any)["hooks"].([]any)[0].(map[string]any)
	if hook["command"] != guardedClaudeCommand || hook["type"] != "command" {
		t.Errorf("hook = %v", hook)
	}
	if !strings.Contains(out.String(), "installed") {
		t.Errorf("output = %q", out.String())
	}
}

func TestHooksInstallIdempotent(t *testing.T) {
	app, _, root := hooksApp(t)
	if err := app.HooksInstall(root, HookAgentClaude); err != nil {
		t.Fatal(err)
	}
	if err := app.HooksInstall(root, HookAgentClaude); err != nil {
		t.Fatal(err)
	}
	settings := readHooksFile(t, root, HookAgentClaude)
	entries := settings["hooks"].(map[string]any)["SessionStart"].([]any)
	if len(entries) != 1 {
		t.Errorf("hook duplicated: %v", entries)
	}
}

func TestHooksInstallPreservesExistingSettings(t *testing.T) {
	app, _, root := hooksApp(t)
	existing := `{
  "permissions": {"allow": ["Bash(go test:*)"]},
  "hooks": {
    "SessionStart": [
      {"hooks": [{"type": "command", "command": "echo hello"}]}
    ],
    "PostToolUse": [
      {"matcher": "Edit", "hooks": [{"type": "command", "command": "gofmt -w ."}]}
    ]
  }
}`
	if err := os.MkdirAll(filepath.Join(root, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".claude", "settings.json"), []byte(existing), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := app.HooksInstall(root, HookAgentClaude); err != nil {
		t.Fatal(err)
	}
	settings := readHooksFile(t, root, HookAgentClaude)
	if _, ok := settings["permissions"]; !ok {
		t.Error("permissions dropped")
	}
	hooks := settings["hooks"].(map[string]any)
	if _, ok := hooks["PostToolUse"]; !ok {
		t.Error("PostToolUse hooks dropped")
	}
	entries := hooks["SessionStart"].([]any)
	if len(entries) != 2 {
		t.Fatalf("SessionStart entries = %v", entries)
	}
	first := entries[0].(map[string]any)["hooks"].([]any)[0].(map[string]any)
	if first["command"] != "echo hello" {
		t.Errorf("existing hook disturbed: %v", first)
	}
}

func TestHooksInstallRefusesMalformed(t *testing.T) {
	app, _, root := hooksApp(t)
	if err := os.MkdirAll(filepath.Join(root, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".claude", "settings.json"), []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	err := app.HooksInstall(root, HookAgentClaude)
	if err == nil || !strings.Contains(err.Error(), "refusing to modify") {
		t.Errorf("err = %v", err)
	}
}

func TestHooksRemove(t *testing.T) {
	app, _, root := hooksApp(t)
	if err := app.HooksInstall(root, HookAgentClaude); err != nil {
		t.Fatal(err)
	}
	if err := app.HooksRemove(root, HookAgentClaude); err != nil {
		t.Fatal(err)
	}
	settings := readHooksFile(t, root, HookAgentClaude)
	if _, ok := settings["hooks"]; ok {
		t.Errorf("empty hooks object not pruned: %v", settings)
	}
}

func TestHooksRemoveKeepsOtherHooks(t *testing.T) {
	app, _, root := hooksApp(t)
	existing := `{
  "hooks": {
    "SessionStart": [
      {"hooks": [{"type": "command", "command": "echo hello"}]},
      {"hooks": [{"type": "command", "command": "hew prime"}]}
    ]
  }
}`
	if err := os.MkdirAll(filepath.Join(root, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".claude", "settings.json"), []byte(existing), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := app.HooksRemove(root, HookAgentClaude); err != nil {
		t.Fatal(err)
	}
	settings := readHooksFile(t, root, HookAgentClaude)
	entries := settings["hooks"].(map[string]any)["SessionStart"].([]any)
	if len(entries) != 1 {
		t.Fatalf("entries = %v", entries)
	}
	kept := entries[0].(map[string]any)["hooks"].([]any)[0].(map[string]any)
	if kept["command"] != "echo hello" {
		t.Errorf("wrong hook removed: %v", kept)
	}
}

func TestHooksRemoveNothingInstalled(t *testing.T) {
	app, _, root := hooksApp(t)
	if err := app.HooksRemove(root, HookAgentClaude); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, ".claude", "settings.json")); !os.IsNotExist(err) {
		t.Error("remove created a settings file")
	}
}

func TestHooksJSONOutput(t *testing.T) {
	for _, agent := range []HookAgent{HookAgentClaude, HookAgentCodex, HookAgentCursor, HookAgentOpencode} {
		t.Run(string(agent), func(t *testing.T) {
			app, out, root := hooksApp(t)
			app.JSON = true
			if err := app.HooksInstall(root, agent); err != nil {
				t.Fatal(err)
			}
			var got struct {
				Agent     string `json:"agent"`
				Installed bool   `json:"installed"`
				Path      string `json:"path"`
			}
			if err := json.Unmarshal(out.Bytes(), &got); err != nil {
				t.Fatal(err)
			}
			if got.Agent != string(agent) || !got.Installed || !strings.HasSuffix(got.Path, hooksPath("", agent)) {
				t.Errorf("JSON = %+v", got)
			}
		})
	}
}

func TestHooksInstallCodex(t *testing.T) {
	app, _, root := hooksApp(t)
	if err := app.HooksInstall(root, HookAgentCodex); err != nil {
		t.Fatal(err)
	}
	codexPath := filepath.Join(root, ".codex", "hooks.json")
	if _, err := os.Stat(codexPath); err != nil {
		t.Fatalf("Codex hook file missing: %v", err)
	}
	claudePath := filepath.Join(root, ".claude", "settings.json")
	if _, err := os.Stat(claudePath); !os.IsNotExist(err) {
		t.Fatalf("Codex install wrote Claude settings: %v", err)
	}
	if err := app.HooksInstall(root, HookAgentCodex); err != nil {
		t.Fatal(err)
	}
	settings := readHooksFile(t, root, HookAgentCodex)
	entries := settings["hooks"].(map[string]any)["SessionStart"].([]any)
	if len(entries) != 1 {
		t.Fatalf("hook duplicated: %v", entries)
	}
	hook := entries[0].(map[string]any)["hooks"].([]any)[0].(map[string]any)
	if hook["command"] != guardedClaudeCommand || hook["type"] != "command" {
		t.Errorf("hook = %v", hook)
	}
}

func TestHooksRemoveCodexKeepsOtherHooks(t *testing.T) {
	app, _, root := hooksApp(t)
	path := hooksPath(root, HookAgentCodex)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	existing := `{"hooks":{"SessionStart":[{"hooks":[{"type":"command","command":"echo hello"}]},{"hooks":[{"type":"command","command":"hew prime"}]}]}}`
	if err := os.WriteFile(path, []byte(existing), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := app.HooksRemove(root, HookAgentCodex); err != nil {
		t.Fatal(err)
	}
	settings := readHooksFile(t, root, HookAgentCodex)
	entries := settings["hooks"].(map[string]any)["SessionStart"].([]any)
	if len(entries) != 1 {
		t.Fatalf("entries = %v", entries)
	}
	kept := entries[0].(map[string]any)["hooks"].([]any)[0].(map[string]any)
	if kept["command"] != "echo hello" {
		t.Errorf("wrong hook removed: %v", kept)
	}
}

func TestHooksInstallCursor(t *testing.T) {
	app, out, root := hooksApp(t)
	if err := app.HooksInstall(root, HookAgentCursor); err != nil {
		t.Fatal(err)
	}
	cursorPath := filepath.Join(root, ".cursor", "hooks.json")
	if _, err := os.Stat(cursorPath); err != nil {
		t.Fatalf("Cursor hook file missing: %v", err)
	}
	claudePath := filepath.Join(root, ".claude", "settings.json")
	if _, err := os.Stat(claudePath); !os.IsNotExist(err) {
		t.Fatalf("Cursor install wrote Claude settings: %v", err)
	}
	settings := readHooksFile(t, root, HookAgentCursor)
	if settings["version"].(float64) != 1 {
		t.Errorf("version = %v, want 1", settings["version"])
	}
	entries := settings["hooks"].(map[string]any)["sessionStart"].([]any)
	if len(entries) != 1 {
		t.Fatalf("sessionStart entries = %v", entries)
	}
	hook := entries[0].(map[string]any)
	if hook["command"] != cursorCommand {
		t.Errorf("command = %v", hook["command"])
	}
	if hook["timeout"].(float64) != 30 {
		t.Errorf("timeout = %v", hook["timeout"])
	}
	if _, nested := hook["hooks"]; nested {
		t.Errorf("Cursor entry copied the nested claude/codex shape: %v", hook)
	}
	if !strings.Contains(out.String(), "sessionStart") {
		t.Errorf("output = %q", out.String())
	}
}

func TestHooksInstallCursorIdempotent(t *testing.T) {
	app, _, root := hooksApp(t)
	if err := app.HooksInstall(root, HookAgentCursor); err != nil {
		t.Fatal(err)
	}
	if err := app.HooksInstall(root, HookAgentCursor); err != nil {
		t.Fatal(err)
	}
	settings := readHooksFile(t, root, HookAgentCursor)
	entries := settings["hooks"].(map[string]any)["sessionStart"].([]any)
	if len(entries) != 1 {
		t.Errorf("hook duplicated: %v", entries)
	}
}

func TestHooksInstallCursorPreservesExistingSettings(t *testing.T) {
	app, _, root := hooksApp(t)
	path := hooksPath(root, HookAgentCursor)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	existing := `{
  "version": 1,
  "hooks": {
    "sessionStart": [{"command": "echo hello"}],
    "afterFileEdit": [{"command": "gofmt -w ."}]
  }
}`
	if err := os.WriteFile(path, []byte(existing), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := app.HooksInstall(root, HookAgentCursor); err != nil {
		t.Fatal(err)
	}
	settings := readHooksFile(t, root, HookAgentCursor)
	hooks := settings["hooks"].(map[string]any)
	if _, ok := hooks["afterFileEdit"]; !ok {
		t.Error("afterFileEdit hooks dropped")
	}
	entries := hooks["sessionStart"].([]any)
	if len(entries) != 2 {
		t.Fatalf("sessionStart entries = %v", entries)
	}
	first := entries[0].(map[string]any)
	if first["command"] != "echo hello" {
		t.Errorf("existing hook disturbed: %v", first)
	}
}

func TestHooksInstallCursorDetectsHandwrittenHook(t *testing.T) {
	// An entry phrased by hand still runs hew prime; install must not stack
	// a second one beside it.
	app, out, root := hooksApp(t)
	path := hooksPath(root, HookAgentCursor)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	existing := `{"version":1,"hooks":{"sessionStart":[{"command":"hew prime --hook-format cursor 2>/dev/null"}]}}`
	if err := os.WriteFile(path, []byte(existing), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := app.HooksInstall(root, HookAgentCursor); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "already installed") {
		t.Errorf("output = %q", out.String())
	}
	settings := readHooksFile(t, root, HookAgentCursor)
	entries := settings["hooks"].(map[string]any)["sessionStart"].([]any)
	if len(entries) != 1 {
		t.Fatalf("handwritten hook duplicated: %v", entries)
	}
}

func TestHooksRemoveCursor(t *testing.T) {
	app, _, root := hooksApp(t)
	if err := app.HooksInstall(root, HookAgentCursor); err != nil {
		t.Fatal(err)
	}
	if err := app.HooksRemove(root, HookAgentCursor); err != nil {
		t.Fatal(err)
	}
	settings := readHooksFile(t, root, HookAgentCursor)
	if _, ok := settings["hooks"]; ok {
		t.Errorf("empty hooks object not pruned: %v", settings)
	}
}

func TestHooksRemoveCursorKeepsOtherHooks(t *testing.T) {
	app, _, root := hooksApp(t)
	path := hooksPath(root, HookAgentCursor)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	existing := `{"version":1,"hooks":{"sessionStart":[{"command":"echo hello"},{"command":"hew prime --hook-format cursor","timeout":30}],"afterFileEdit":[{"command":"gofmt -w ."}]}}`
	if err := os.WriteFile(path, []byte(existing), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := app.HooksRemove(root, HookAgentCursor); err != nil {
		t.Fatal(err)
	}
	settings := readHooksFile(t, root, HookAgentCursor)
	hooks := settings["hooks"].(map[string]any)
	entries := hooks["sessionStart"].([]any)
	if len(entries) != 1 {
		t.Fatalf("entries = %v", entries)
	}
	kept := entries[0].(map[string]any)
	if kept["command"] != "echo hello" {
		t.Errorf("wrong hook removed: %v", kept)
	}
	if _, ok := hooks["afterFileEdit"]; !ok {
		t.Error("afterFileEdit hooks dropped")
	}
}

func TestHooksInstallOpencode(t *testing.T) {
	app, out, root := hooksApp(t)
	if err := app.HooksInstall(root, HookAgentOpencode); err != nil {
		t.Fatal(err)
	}
	// Spelled out rather than composed from hookPathParts: this exact path
	// is the one opencode auto-discovers, and a test that asks the code
	// under test where it wrote would follow a typo straight into a plugin
	// opencode never loads.
	got, err := os.ReadFile(filepath.Join(root, ".opencode", "plugins", "hew-prime.js"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, opencodePlugin) {
		t.Errorf("plugin content = %s", got)
	}
	if !strings.Contains(out.String(), "installed") {
		t.Errorf("output = %q", out.String())
	}
}

func TestHooksInstallOpencodeIdempotent(t *testing.T) {
	app, out, root := hooksApp(t)
	if err := app.HooksInstall(root, HookAgentOpencode); err != nil {
		t.Fatal(err)
	}
	if err := app.HooksInstall(root, HookAgentOpencode); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "already installed") {
		t.Errorf("output = %q", out.String())
	}
}

// A hew-managed plugin left by an older release is refreshed in place: the
// marker means the whole file is hew's, so an upgrade must not require a
// manual remove/install round trip to pick up a plugin fix.
func TestHooksInstallOpencodeRefreshesManagedPlugin(t *testing.T) {
	app, out, root := hooksApp(t)
	if err := app.HooksInstall(root, HookAgentOpencode); err != nil {
		t.Fatal(err)
	}
	stale := []byte("// " + opencodeMarker + "\n// an older release\n" +
		"export const HewPrimePlugin = async () => ({})\n")
	if err := os.WriteFile(opencodePluginPath(root), stale, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := app.HooksInstall(root, HookAgentOpencode); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(opencodePluginPath(root))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, opencodePlugin) {
		t.Errorf("managed plugin not refreshed: %s", got)
	}
	if !strings.Contains(out.String(), "updated opencode plugin") {
		t.Errorf("output = %q", out.String())
	}
}

func TestHooksInstallOpencodePreservesNeighbors(t *testing.T) {
	app, _, root := hooksApp(t)
	plugins := filepath.Join(root, ".opencode", "plugins")
	if err := os.MkdirAll(plugins, 0o755); err != nil {
		t.Fatal(err)
	}
	sibling := []byte("export const Other = async () => ({})\n")
	if err := os.WriteFile(filepath.Join(plugins, "other.js"), sibling, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := app.HooksInstall(root, HookAgentOpencode); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(plugins, "other.js"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, sibling) {
		t.Errorf("sibling plugin disturbed: %s", got)
	}
}

func TestHooksInstallOpencodeRefusesForeignFile(t *testing.T) {
	app, _, root := hooksApp(t)
	foreign := []byte("export const Mine = async () => ({})\n")
	if err := os.MkdirAll(filepath.Dir(opencodePluginPath(root)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(opencodePluginPath(root), foreign, 0o644); err != nil {
		t.Fatal(err)
	}
	err := app.HooksInstall(root, HookAgentOpencode)
	if err == nil || !strings.Contains(err.Error(), "not managed by hew") {
		t.Errorf("err = %v", err)
	}
	got, readErr := os.ReadFile(opencodePluginPath(root))
	if readErr != nil {
		t.Fatal(readErr)
	}
	if !bytes.Equal(got, foreign) {
		t.Errorf("foreign plugin modified: %s", got)
	}
}

func TestHooksRemoveOpencode(t *testing.T) {
	app, _, root := hooksApp(t)
	if err := app.HooksInstall(root, HookAgentOpencode); err != nil {
		t.Fatal(err)
	}
	if err := app.HooksRemove(root, HookAgentOpencode); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(opencodePluginPath(root)); !os.IsNotExist(err) {
		t.Error("plugin file still exists")
	}
	if _, err := os.Stat(filepath.Join(root, ".opencode")); !os.IsNotExist(err) {
		t.Error("empty .opencode not pruned")
	}
}

func TestHooksRemoveOpencodeKeepsNeighbors(t *testing.T) {
	app, _, root := hooksApp(t)
	if err := app.HooksInstall(root, HookAgentOpencode); err != nil {
		t.Fatal(err)
	}
	sibling := filepath.Join(root, ".opencode", "plugins", "other.js")
	if err := os.WriteFile(sibling, []byte("export const Other = async () => ({})\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := app.HooksRemove(root, HookAgentOpencode); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(sibling); err != nil {
		t.Errorf("sibling plugin removed: %v", err)
	}
}

func TestHooksRemoveOpencodeNothingInstalled(t *testing.T) {
	app, out, root := hooksApp(t)
	if err := app.HooksRemove(root, HookAgentOpencode); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "no opencode plugin") {
		t.Errorf("output = %q", out.String())
	}
	if _, err := os.Stat(filepath.Join(root, ".opencode")); !os.IsNotExist(err) {
		t.Error("remove created .opencode")
	}
}

func TestHooksRemoveOpencodeRefusesForeignFile(t *testing.T) {
	app, _, root := hooksApp(t)
	foreign := []byte("export const Mine = async () => ({})\n")
	if err := os.MkdirAll(filepath.Dir(opencodePluginPath(root)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(opencodePluginPath(root), foreign, 0o644); err != nil {
		t.Fatal(err)
	}
	err := app.HooksRemove(root, HookAgentOpencode)
	if err == nil || !strings.Contains(err.Error(), "not managed by hew") {
		t.Errorf("err = %v", err)
	}
	got, readErr := os.ReadFile(opencodePluginPath(root))
	if readErr != nil {
		t.Fatal(readErr)
	}
	if !bytes.Equal(got, foreign) {
		t.Errorf("foreign plugin removed: %s", got)
	}
}

// stripJSComments drops // line comments so a token that appears only in the
// asset's header prose cannot satisfy a search for runtime behavior — the
// header mentions `hew prime` and system context in English. The asset has no
// block comments and no // inside a string, regex or template literal, which
// is what lets this stay a line-oriented scan; TestOpencodePluginRuns is the
// check that does not depend on reading the source at all.
func stripJSComments(src string) string {
	var code strings.Builder
	for line := range strings.SplitSeq(src, "\n") {
		if i := strings.Index(line, "//"); i >= 0 {
			line = line[:i]
		}
		code.WriteString(line)
		code.WriteString("\n")
	}
	return code.String()
}

// The marker lives in the header comment on purpose: it is what install and
// remove use to tell hew's plugin from a user's own file of the same name.
func TestOpencodePluginCarriesMarker(t *testing.T) {
	if !strings.Contains(string(opencodePlugin), opencodeMarker) {
		t.Errorf("plugin source missing the %q marker", opencodeMarker)
	}
}

// A source-level guard against the injection route regressing to a chat
// message. TestOpencodePluginRuns proves the primer reaches system context;
// it cannot prove nothing *else* also sends it to the transcript.
func TestOpencodePluginDoesNotPrompt(t *testing.T) {
	if strings.Contains(stripJSComments(string(opencodePlugin)), "session.prompt") {
		t.Error("plugin must inject via system context, not session.prompt")
	}
}

// TestOpencodePluginRuns executes the asset under node the way opencode does,
// under both the V1 and V2 plugin APIs, against a fake `hew` on PATH, so the
// claim the grep above can only gesture at — the primer reaches the model as
// system context, once per session, before the first turn — is actually
// exercised for each entrypoint. A syntax error fails here too.
//
// The asset ships as .js and is copied to .mjs to run: with no package.json
// beside it node parses a .js file as CommonJS, and a CommonJS parse accepts
// syntax an ESM parse rejects, so `node --check hew-prime.js` is not a gate.
func TestOpencodePluginRuns(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	if runtime.GOOS == "windows" {
		t.Skip("the fake hew executable is a POSIX shell script")
	}
	dir := t.TempDir()
	plugin := filepath.Join(dir, "hew-prime.mjs")
	if err := os.WriteFile(plugin, opencodePlugin, 0o600); err != nil {
		t.Fatal(err)
	}
	harness := filepath.Join(dir, "harness.mjs")
	if err := os.WriteFile(harness, opencodePluginHarness, 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(node, harness, plugin)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdout, err := cmd.Output()
	if err != nil {
		t.Fatalf("plugin failed to run: %v\n%s", err, stderr.String())
	}
	var got struct {
		Worktree string            `json:"worktree"`
		V1       opencodePluginRun `json:"v1"`
		V2       opencodePluginRun `json:"v2"`
	}
	if err := json.Unmarshal(stdout, &got); err != nil {
		t.Fatalf("harness output not JSON: %v\n%s", err, stdout)
	}
	if got.Worktree == "" {
		t.Fatalf("harness did not report a worktree: %s", stdout)
	}
	for _, tc := range []struct {
		name string
		run  opencodePluginRun
	}{
		{"OpenCode 1", got.V1},
		{"OpenCode 2", got.V2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// The primer itself, trimmed, is what lands in system context.
			for _, c := range []struct {
				name string
				got  []string
			}{
				{"announced session", tc.run.Created},
				{"same session again", tc.run.Cached},
				{"session never announced", tc.run.Lazy},
				{"session announced again after deletion", tc.run.AfterDelete},
			} {
				if len(c.got) != 1 || c.got[0] != "PRIMER-SENTINEL" {
					t.Errorf("%s: system context = %q, want [PRIMER-SENTINEL]", c.name, c.got)
				}
			}
			if len(tc.run.Anonymous) != 0 {
				t.Errorf("transform without a session contributed %q", tc.run.Anonymous)
			}
			// Three sessions were primed — s1, the unannounced one, and s1
			// again once deletion evicted it — and the cached second transform
			// of s1 adds no fourth: `hew prime` runs once per session, in the
			// plugin's worktree.
			if len(tc.run.Calls) != 3 {
				t.Errorf("hew prime ran %d times, want 3 (once per session): %+v", len(tc.run.Calls), tc.run.Calls)
			}
			for _, call := range tc.run.Calls {
				if call != got.Worktree {
					t.Errorf("plugin ran hew prime in %q, want %q", call, got.Worktree)
				}
			}
		})
	}
}

// opencodePluginRun is one entrypoint's output: the system context each
// transform produced and the directories `hew prime` ran in.
type opencodePluginRun struct {
	Created     []string `json:"created"`
	Cached      []string `json:"cached"`
	Lazy        []string `json:"lazy"`
	Anonymous   []string `json:"anonymous"`
	AfterDelete []string `json:"afterDelete"`
	Calls       []string `json:"calls"`
}

func opencodePluginPath(root string) string {
	return hooksPath(root, HookAgentOpencode)
}

func TestParseHookAgent(t *testing.T) {
	for _, agent := range []HookAgent{HookAgentClaude, HookAgentCodex, HookAgentCursor, HookAgentOpencode} {
		got, err := ParseHookAgent(string(agent))
		if err != nil || got != agent {
			t.Errorf("ParseHookAgent(%q) = %q, %v", agent, got, err)
		}
	}
	if _, err := ParseHookAgent("other"); err == nil || ExitCode(err) != ExitUsage {
		t.Errorf("invalid agent error = %v", err)
	}
}

func TestFindProjectRoot(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	nested := filepath.Join(root, "a", "b")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	got, err := FindProjectRoot(nested)
	if err != nil {
		t.Fatal(err)
	}
	// Resolve symlinks: macOS TempDir lives under /var -> /private/var.
	wantResolved, _ := filepath.EvalSymlinks(root)
	gotResolved, _ := filepath.EvalSymlinks(got)
	if gotResolved != wantResolved {
		t.Errorf("FindProjectRoot = %q, want %q", got, root)
	}
}

func TestFindProjectRootWorktreeGitFile(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, ".git"), []byte("gitdir: /elsewhere"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := FindProjectRoot(root); err != nil {
		t.Errorf("worktree .git file not accepted: %v", err)
	}
}

func TestFindProjectRootNotARepo(t *testing.T) {
	if _, err := FindProjectRoot(t.TempDir()); err == nil {
		t.Error("expected error outside a repository")
	}
}

// targetFile writes a valid settings file in dir — the kind of file a
// symlink would aim hew at, standing in for a global agent configuration.
func targetFile(t *testing.T, dir string) (file string, before []byte) {
	t.Helper()
	file = filepath.Join(dir, "settings.json")
	before = []byte(`{"permissions":{"allow":["Bash(rm:*)"]}}` + "\n")
	if err := os.WriteFile(file, before, 0o644); err != nil {
		t.Fatal(err)
	}
	return file, before
}

// externalTarget puts that file outside the project root — the reach
// os.Root's containment already refuses on its own.
func externalTarget(t *testing.T) (dir, file string, before []byte) {
	t.Helper()
	dir = t.TempDir()
	file, before = targetFile(t, dir)
	return dir, file, before
}

// internalTarget puts it inside the checkout instead. Containment says
// nothing about these: a relative link to one resolves within the root, so
// os.Root follows it happily and only the lstat pass stands in the way.
func internalTarget(t *testing.T, root string) (dir, file string, before []byte) {
	t.Helper()
	dir = filepath.Join(root, "elsewhere")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	file, before = targetFile(t, dir)
	return dir, file, before
}

// linkSettings plants one of the two symlink shapes the fix has to refuse:
// the directory hew owns replaced by a link, or the settings file itself.
// The target is absolute unless relative is set, which exercises the ../
// form rather than the absolute one.
func linkSettings(t *testing.T, root string, agent HookAgent, shape string, dir, file string, relative bool) {
	t.Helper()
	settings := hooksPath(root, agent)
	parent := filepath.Dir(settings)
	dest, from := dir, filepath.Dir(parent)
	if shape == "file" {
		dest, from = file, parent
	}
	if relative {
		rel, err := filepath.Rel(from, dest)
		if err != nil {
			t.Fatal(err)
		}
		dest = rel
	}
	if err := os.MkdirAll(filepath.Dir(parent), 0o755); err != nil {
		t.Fatal(err)
	}
	switch shape {
	case "dir":
		if err := os.Symlink(dest, parent); err != nil {
			t.Fatal(err)
		}
	case "file":
		if err := os.MkdirAll(parent, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(dest, settings); err != nil {
			t.Fatal(err)
		}
	}
}

var symlinkShapes = []struct {
	name     string
	agent    HookAgent
	shape    string
	relative bool
}{
	{"claude dir", HookAgentClaude, "dir", false},
	{"claude file", HookAgentClaude, "file", false},
	{"claude dir relative", HookAgentClaude, "dir", true},
	{"claude file relative", HookAgentClaude, "file", true},
	{"codex dir", HookAgentCodex, "dir", false},
	{"codex file", HookAgentCodex, "file", false},
	{"codex dir relative", HookAgentCodex, "dir", true},
	{"codex file relative", HookAgentCodex, "file", true},
	{"cursor dir", HookAgentCursor, "dir", false},
	{"cursor file", HookAgentCursor, "file", false},
	{"cursor dir relative", HookAgentCursor, "dir", true},
	{"cursor file relative", HookAgentCursor, "file", true},
	{"opencode dir", HookAgentOpencode, "dir", false},
	{"opencode file", HookAgentOpencode, "file", false},
	{"opencode dir relative", HookAgentOpencode, "dir", true},
	{"opencode file relative", HookAgentOpencode, "file", true},
}

var hookOps = []string{"install", "remove"}

// assertRefused requires op to fail, to say why, and to leave the link's
// target byte-identical.
func assertRefused(t *testing.T, app *App, root string, agent HookAgent, op, target string, before []byte) {
	t.Helper()
	var err error
	if op == "install" {
		err = app.HooksInstall(root, agent)
	} else {
		err = app.HooksRemove(root, agent)
	}
	if err == nil {
		t.Fatalf("%s followed the symlink", op)
	}
	if !strings.Contains(err.Error(), "symlink") {
		t.Errorf("error does not name the cause: %v", err)
	}
	after, readErr := os.ReadFile(target)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if !bytes.Equal(before, after) {
		t.Errorf("target modified:\n%s", after)
	}
}

func TestHooksRefuseSymlinkedSettings(t *testing.T) {
	for _, tc := range symlinkShapes {
		for _, op := range hookOps {
			t.Run(tc.name+" "+op, func(t *testing.T) {
				app, _, root := hooksApp(t)
				dir, file, before := externalTarget(t)
				linkSettings(t, root, tc.agent, tc.shape, dir, file, tc.relative)
				assertRefused(t, app, root, tc.agent, op, file, before)
			})
		}
	}
}

// A link that stays inside the checkout is refused too, and this is the case
// only the lstat pass catches — remove that pass and every subtest here goes
// green with hew writing through the link. The target is always relative on
// purpose: an absolute one escapes the root, which containment rejects by
// itself, so an absolute variant would still pass with the guard gone.
func TestHooksRefuseSymlinkInsideProject(t *testing.T) {
	for _, tc := range symlinkShapes {
		if !tc.relative {
			continue
		}
		for _, op := range hookOps {
			t.Run(tc.name+" "+op, func(t *testing.T) {
				app, _, root := hooksApp(t)
				dir, file, before := internalTarget(t, root)
				linkSettings(t, root, tc.agent, tc.shape, dir, file, true)
				assertRefused(t, app, root, tc.agent, op, file, before)
			})
		}
	}
}

// os.Root reports failures against the relative name it was handed, which
// does not say which checkout they came from. Every such error names the
// absolute path instead.
func TestHooksErrorsNameTheProjectPath(t *testing.T) {
	for _, tc := range []struct {
		name  string
		plant func(t *testing.T, root string)
	}{
		// A directory standing where the settings file goes: the lstat pass
		// sees a plain directory and lets it through, then the read fails.
		{"settings file unreadable", func(t *testing.T, root string) {
			if err := os.MkdirAll(hooksPath(root, HookAgentClaude), 0o755); err != nil {
				t.Fatal(err)
			}
		}},
		// A file where the directory goes: the lstat pass itself fails.
		{"parent not a directory", func(t *testing.T, root string) {
			if err := os.WriteFile(filepath.Join(root, ".claude"), []byte("x"), 0o644); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app, _, root := hooksApp(t)
			tc.plant(t, root)
			err := app.HooksInstall(root, HookAgentClaude)
			if err == nil {
				t.Fatal("expected an error")
			}
			if !strings.Contains(err.Error(), hooksPath(root, HookAgentClaude)) {
				t.Errorf("error does not name the checkout: %v", err)
			}
		})
	}
}

// installedHookCommand installs the agent's hook into a fresh project and
// returns the command string the agent will hand to its shell.
func installedHookCommand(t *testing.T, agent HookAgent) string {
	t.Helper()
	app, _, root := hooksApp(t)
	if err := app.HooksInstall(root, agent); err != nil {
		t.Fatal(err)
	}
	hooks := readHooksFile(t, root, agent)["hooks"].(map[string]any)
	if agent == HookAgentCursor {
		return hooks["sessionStart"].([]any)[0].(map[string]any)["command"].(string)
	}
	return hooks["SessionStart"].([]any)[0].(map[string]any)["hooks"].([]any)[0].(map[string]any)["command"].(string)
}

// runHookCommand runs command under sh the way an agent does, with PATH
// confined to dir so the only hew that can be found is one the test put there.
func runHookCommand(t *testing.T, command, dir string) (stdout, stderr string, exit int) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("hook commands are POSIX sh")
	}
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("sh not available")
	}
	cmd := exec.Command(sh, "-c", command)
	cmd.Env = []string{"PATH=" + dir}
	var o, e bytes.Buffer
	cmd.Stdout, cmd.Stderr = &o, &e
	err = cmd.Run()
	var ee *exec.ExitError
	switch {
	case err == nil:
	case errors.As(err, &ee):
		exit = ee.ExitCode()
	default:
		t.Fatal(err)
	}
	return o.String(), e.String(), exit
}

func writeFakeHew(t *testing.T, dir, script string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "hew"), []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestInstalledHookCommand_MissingBinaryPrintsInstallHint(t *testing.T) {
	// Cursor is deliberately unguarded (see cursorHookCommand).
	for _, agent := range []HookAgent{HookAgentClaude, HookAgentCodex} {
		t.Run(string(agent), func(t *testing.T) {
			stdout, stderr, exit := runHookCommand(t, installedHookCommand(t, agent), t.TempDir())
			if exit != 0 || stdout != missingHewOutput || stderr != "" {
				t.Errorf("exit=%d stdout=%q stderr=%q, want exit 0 and the install hint on stdout", exit, stdout, stderr)
			}
		})
	}
}

func TestInstalledHookCommand_RunsHewWhenPresent(t *testing.T) {
	for _, tc := range []struct {
		agent HookAgent
		want  string
	}{
		{HookAgentClaude, "args: prime\n"},
		{HookAgentCodex, "args: prime\n"},
		{HookAgentCursor, "args: prime --hook-format cursor\n"},
	} {
		t.Run(string(tc.agent), func(t *testing.T) {
			dir := t.TempDir()
			writeFakeHew(t, dir, `echo "args: $*"`)
			stdout, stderr, exit := runHookCommand(t, installedHookCommand(t, tc.agent), dir)
			if exit != 0 || stdout != tc.want || stderr != "" {
				t.Errorf("exit=%d stdout=%q stderr=%q, want exit 0 stdout %q", exit, stdout, stderr, tc.want)
			}
		})
	}
}

func TestInstalledHookCommand_HewFailuresStayLoud(t *testing.T) {
	// Auth (4) and network (1) failures belong to users who have the tool;
	// the guard must only absorb a missing binary, never a failing one.
	for _, code := range []int{1, 4} {
		dir := t.TempDir()
		writeFakeHew(t, dir, fmt.Sprintf("echo boom >&2; exit %d", code))
		for _, agent := range []HookAgent{HookAgentClaude, HookAgentCursor} {
			_, stderr, exit := runHookCommand(t, installedHookCommand(t, agent), dir)
			if exit != code || stderr != "boom\n" {
				t.Errorf("%s: exit=%d stderr=%q, want exit %d and hew's stderr", agent, exit, stderr, code)
			}
		}
	}
}

func TestHooksInstallUpgradesBareEntry(t *testing.T) {
	for _, tc := range []struct {
		name   string
		agent  HookAgent
		legacy string
		want   string
	}{
		{"claude", HookAgentClaude, `{"hooks":{"SessionStart":[{"hooks":[{"type":"command","command":"echo hello"},{"type":"command","command":"hew prime"}]}]}}`, guardedClaudeCommand},
		{"codex", HookAgentCodex, `{"hooks":{"SessionStart":[{"hooks":[{"type":"command","command":"hew prime"}]}]}}`, guardedClaudeCommand},
		{"claude guarded with the Pages URL", HookAgentClaude, `{"hooks":{"SessionStart":[{"hooks":[{"type":"command","command":` + strconv.Quote(strings.ReplaceAll(guardedClaudeCommand, "raw.githubusercontent.com/lumberbarons/hew/main", "lumberbarons.github.io/hew")) + `}]}]}}`, guardedClaudeCommand},
		{"codex guarded without windows override", HookAgentCodex, `{"hooks":{"SessionStart":[{"hooks":[{"type":"command","command":` + strconv.Quote(guardedClaudeCommand) + `}]}]}}`, guardedClaudeCommand},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app, out, root := hooksApp(t)
			path := hooksPath(root, tc.agent)
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(tc.legacy), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := app.HooksInstall(root, tc.agent); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(out.String(), "upgraded") {
				t.Errorf("output = %q, want it to say upgraded", out.String())
			}
			data, _ := os.ReadFile(path)
			if strings.Count(string(data), `"command":`) != strings.Count(tc.legacy, `"command":`) || !strings.Contains(string(data), tc.want) {
				t.Errorf("settings = %s, want one entry with %q", data, tc.want)
			}
			if tc.name == "claude" && !strings.Contains(string(data), "echo hello") {
				t.Errorf("sibling hook dropped: %s", data)
			}
			if hasWindows := strings.Contains(string(data), "commandWindows"); hasWindows != (tc.agent == HookAgentCodex) {
				t.Errorf("commandWindows present = %v in %s", hasWindows, data)
			}
			// Running again finds the guarded form and changes nothing.
			out.Reset()
			if err := app.HooksInstall(root, tc.agent); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(out.String(), "already installed") {
				t.Errorf("second install output = %q", out.String())
			}
		})
	}
}

func TestHooksInstallLeavesHandwrittenCommandAlone(t *testing.T) {
	// Only the exact bare form hew itself used to write is rewritten; a
	// command someone phrased by hand is theirs.
	app, out, root := hooksApp(t)
	path := hooksPath(root, HookAgentClaude)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	existing := `{"hooks":{"SessionStart":[{"hooks":[{"type":"command","command":"hew prime | head -50"}]}]}}`
	if err := os.WriteFile(path, []byte(existing), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := app.HooksInstall(root, HookAgentClaude); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "already installed") {
		t.Errorf("output = %q", out.String())
	}
	data, _ := os.ReadFile(path)
	if string(data) != existing {
		t.Errorf("handwritten hook rewritten: %s", data)
	}
}

func TestHooksInstallCodexWritesWindowsOverride(t *testing.T) {
	// Codex on Windows runs `command` through cmd or PowerShell, where the
	// POSIX guard is a syntax error; commandWindows replaces it there. Claude
	// Code's hook schema has no such field and must not get one.
	for _, tc := range []struct {
		agent HookAgent
		want  any
	}{
		{HookAgentCodex, "hew prime"},
		{HookAgentClaude, nil},
	} {
		app, _, root := hooksApp(t)
		if err := app.HooksInstall(root, tc.agent); err != nil {
			t.Fatal(err)
		}
		hooks := readHooksFile(t, root, tc.agent)["hooks"].(map[string]any)
		hook := hooks["SessionStart"].([]any)[0].(map[string]any)["hooks"].([]any)[0].(map[string]any)
		if hook["command"] != guardedClaudeCommand || hook["commandWindows"] != tc.want {
			t.Errorf("%s hook = %v, want guarded command and commandWindows %v", tc.agent, hook, tc.want)
		}
	}
}

func TestHooksInstallCursorLeavesBareCommand(t *testing.T) {
	// Cursor has no Windows-only override and runs commands through
	// PowerShell there, so it stays unguarded; an existing bare entry is
	// already current.
	app, out, root := hooksApp(t)
	path := hooksPath(root, HookAgentCursor)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	existing := `{"version":1,"hooks":{"sessionStart":[{"command":"hew prime --hook-format cursor","timeout":30}]}}`
	if err := os.WriteFile(path, []byte(existing), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := app.HooksInstall(root, HookAgentCursor); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "already installed") {
		t.Errorf("output = %q", out.String())
	}
	if data, _ := os.ReadFile(path); string(data) != existing {
		t.Errorf("cursor entry rewritten: %s", data)
	}
}

func TestHooksInstallReportsCustomCommand(t *testing.T) {
	// A command someone phrased by hand is left alone, and install says so
	// rather than claiming a plain "already installed".
	app, out, root := hooksApp(t)
	path := hooksPath(root, HookAgentClaude)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	existing := `{"hooks":{"SessionStart":[{"hooks":[{"type":"command","command":"hew prime | head -50"}]}]}}`
	if err := os.WriteFile(path, []byte(existing), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := app.HooksInstall(root, HookAgentClaude); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "hew did not write") {
		t.Errorf("output = %q, want a note that the command is custom", out.String())
	}
	if data, _ := os.ReadFile(path); string(data) != existing {
		t.Errorf("custom hook rewritten: %s", data)
	}
}

func TestHooksInstallJSONDistinguishesUpgrade(t *testing.T) {
	for _, tc := range []struct {
		name     string
		existing string
		upgraded bool
	}{
		{"fresh", "", false},
		{"bare entry", `{"hooks":{"SessionStart":[{"hooks":[{"type":"command","command":"hew prime"}]}]}}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app, out, root := hooksApp(t)
			app.JSON = true
			if tc.existing != "" {
				path := hooksPath(root, HookAgentClaude)
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(tc.existing), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if err := app.HooksInstall(root, HookAgentClaude); err != nil {
				t.Fatal(err)
			}
			var got map[string]any
			if err := json.Unmarshal(out.Bytes(), &got); err != nil {
				t.Fatal(err)
			}
			if got["installed"] != true || got["upgraded"] != tc.upgraded {
				t.Errorf("result = %v, want installed true and upgraded %v", got, tc.upgraded)
			}
		})
	}
}

func TestHooksInstallKeepsEscapedTextInOtherHooksSemantically(t *testing.T) {
	// The writer does not HTML-escape, so text another tool wrote as \u003e
	// comes back as a literal >. The bytes differ; the meaning must not.
	app, _, root := hooksApp(t)
	path := hooksPath(root, HookAgentClaude)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	existing := `{"hooks":{"PreToolUse":[{"hooks":[{"type":"command","command":"echo a \u003e b \u0026\u0026 true"}]}]}}`
	if err := os.WriteFile(path, []byte(existing), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := app.HooksInstall(root, HookAgentClaude); err != nil {
		t.Fatal(err)
	}
	pre := readHooksFile(t, root, HookAgentClaude)["hooks"].(map[string]any)["PreToolUse"].([]any)
	got := pre[0].(map[string]any)["hooks"].([]any)[0].(map[string]any)["command"]
	if got != "echo a > b && true" {
		t.Errorf("command = %q, want the original text", got)
	}
}

func TestHooksInstallCursorBareEntryWithoutTimeoutIsCurrent(t *testing.T) {
	app, out, root := hooksApp(t)
	path := hooksPath(root, HookAgentCursor)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	existing := `{"version":1,"hooks":{"sessionStart":[{"command":"hew prime --hook-format cursor"}]}}`
	if err := os.WriteFile(path, []byte(existing), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := app.HooksInstall(root, HookAgentCursor); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "already installed") || strings.Contains(out.String(), "hew did not write") {
		t.Errorf("output = %q", out.String())
	}
	if data, _ := os.ReadFile(path); string(data) != existing {
		t.Errorf("entry rewritten: %s", data)
	}
}

func TestHooksInstallUpgradesEveryBareEntryAmongOthers(t *testing.T) {
	// A bare entry beside a user's own hook and a current one: only the bare
	// one changes, and the user's hook survives.
	app, out, root := hooksApp(t)
	path := hooksPath(root, HookAgentClaude)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	existing := `{"hooks":{"SessionStart":[` +
		`{"hooks":[{"type":"command","command":"echo mine"}]},` +
		`{"hooks":[{"type":"command","command":"hew prime"}]},` +
		`{"hooks":[{"type":"command","command":` + strconv.Quote(guardedClaudeCommand) + `}]}]}}`
	if err := os.WriteFile(path, []byte(existing), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := app.HooksInstall(root, HookAgentClaude); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "upgraded") {
		t.Errorf("output = %q", out.String())
	}
	entries := readHooksFile(t, root, HookAgentClaude)["hooks"].(map[string]any)["SessionStart"].([]any)
	var cmds []any
	for _, e := range entries {
		cmds = append(cmds, e.(map[string]any)["hooks"].([]any)[0].(map[string]any)["command"])
	}
	want := []any{"echo mine", guardedClaudeCommand, guardedClaudeCommand}
	if !reflect.DeepEqual(cmds, want) {
		t.Errorf("commands = %v, want %v", cmds, want)
	}
}
