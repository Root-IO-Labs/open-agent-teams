// Package harness detects and launches native coding CLIs.
//
// OAT workers can run Claude Code, Cursor Agent, or Codex as the coding
// loop. oat-agent remains the fallback when no native CLI is installed
// and ready, or when the operator forces OAT_HARNESS=oat-agent.
package harness

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

// Kind is a supported worker runtime.
type Kind string

const (
	KindAuto     Kind = "auto"
	KindOATAgent Kind = "oat-agent"
	KindClaude   Kind = "claude"
	KindCursor   Kind = "cursor"
	KindCodex    Kind = "codex"
)

// Detected is one CLI found on PATH, plus whether it can actually run.
type Detected struct {
	Kind    Kind   `json:"kind"`
	Binary  string `json:"binary"`
	Path    string `json:"path"`
	Present bool   `json:"present"`
	Ready   bool   `json:"ready"`
	Reason  string `json:"reason,omitempty"`
}

// Launch is the process OAT should start for a worker.
type Launch struct {
	Kind   Kind
	Binary string
	Args   []string
}

// lookPath and probeAuth are replaced in tests.
var lookPath = exec.LookPath
var probeAuth = defaultProbeAuth

const authProbeTimeout = 3 * time.Second

// Detect returns every known native CLI, present or not, in preference order.
func Detect() []Detected {
	candidates := []struct {
		kind   Kind
		binary string
	}{
		{KindClaude, "claude"},
		{KindCursor, "cursor-agent"},
		{KindCodex, "codex"},
	}
	out := make([]Detected, 0, len(candidates))
	for _, c := range candidates {
		path, err := lookPath(c.binary)
		item := Detected{
			Kind:    c.kind,
			Binary:  c.binary,
			Path:    path,
			Present: err == nil && path != "",
		}
		if item.Present {
			item.Ready, item.Reason = probeAuth(c.kind, path)
		} else {
			item.Reason = c.binary + " is not on PATH"
		}
		out = append(out, item)
	}
	return out
}

// FirstReady returns the highest-preference CLI that is installed and logged in.
func FirstReady() (Detected, bool) {
	for _, d := range Detect() {
		if d.Ready {
			return d, true
		}
	}
	return Detected{}, false
}

// ParseKind normalizes a user or env value.
func ParseKind(raw string) (Kind, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "auto":
		return KindAuto, nil
	case "oat-agent", "oat", "legacy":
		return KindOATAgent, nil
	case "claude", "claude-code":
		return KindClaude, nil
	case "cursor", "cursor-agent", "agent":
		return KindCursor, nil
	case "codex":
		return KindCodex, nil
	default:
		return "", fmt.Errorf("unknown harness %q (use auto, claude, cursor, codex, or oat-agent)", raw)
	}
}

// RequestedKind reads --harness, then OAT_HARNESS, then auto.
func RequestedKind(flagValue string) (Kind, error) {
	if strings.TrimSpace(flagValue) != "" {
		return ParseKind(flagValue)
	}
	return ParseKind(os.Getenv("OAT_HARNESS"))
}

// Resolve picks the worker runtime. Auto prefers a logged-in native CLI.
func Resolve(requested Kind) (Kind, Detected, error) {
	if requested == "" {
		requested = KindAuto
	}
	switch requested {
	case KindOATAgent:
		return KindOATAgent, Detected{Kind: KindOATAgent, Binary: "oat-agent", Present: true, Ready: true}, nil
	case KindAuto:
		if native, ok := FirstReady(); ok {
			return native.Kind, native, nil
		}
		return KindOATAgent, Detected{Kind: KindOATAgent, Binary: "oat-agent", Present: true, Ready: true}, nil
	default:
		for _, d := range Detect() {
			if d.Kind != requested {
				continue
			}
			if !d.Present {
				return "", Detected{}, fmt.Errorf("%s is not installed or not on PATH", requested)
			}
			if !d.Ready {
				return "", Detected{}, fmt.Errorf("%s is installed but not ready: %s", requested, d.Reason)
			}
			return d.Kind, d, nil
		}
		return "", Detected{}, fmt.Errorf("unknown harness %q", requested)
	}
}

// ModelForHarness returns a model flag the selected CLI will accept.
// A mismatched provider is dropped so the CLI can use its own default.
func ModelForHarness(kind Kind, model string) string {
	model = strings.TrimSpace(model)
	if model == "" {
		return ""
	}
	provider, name := splitModel(model)
	switch kind {
	case KindClaude:
		if provider == "" || provider == "anthropic" {
			return name
		}
		return ""
	case KindCodex:
		if provider == "" || provider == "openai" {
			return name
		}
		return ""
	case KindCursor:
		if name != "" {
			return name
		}
		return model
	default:
		return model
	}
}

func splitModel(model string) (provider, name string) {
	provider, name, ok := strings.Cut(model, ":")
	if !ok {
		return "", model
	}
	return strings.ToLower(provider), name
}

// BuildLaunch returns the binary and args for a resolved harness.
func BuildLaunch(kind Kind, detected Detected, prompt, model string) (Launch, error) {
	prompt = strings.TrimSpace(prompt)
	if prompt == "" {
		return Launch{}, fmt.Errorf("worker prompt is empty")
	}
	model = ModelForHarness(kind, model)
	switch kind {
	case KindClaude:
		args := []string{"-p", "--output-format", "stream-json", "--verbose", "--dangerously-skip-permissions"}
		if model != "" {
			args = append(args, "--model", model)
		}
		args = append(args, prompt)
		return Launch{Kind: kind, Binary: detected.Path, Args: args}, nil
	case KindCursor:
		args := []string{"-p", "--force", "--trust", "--output-format", "stream-json"}
		if model != "" {
			args = append(args, "--model", model)
		}
		args = append(args, prompt)
		return Launch{Kind: kind, Binary: detected.Path, Args: args}, nil
	case KindCodex:
		args := []string{"exec", "--sandbox", "workspace-write", "--json"}
		if model != "" {
			args = append(args, "--model", model)
		}
		args = append(args, prompt)
		return Launch{Kind: kind, Binary: detected.Path, Args: args}, nil
	default:
		return Launch{}, fmt.Errorf("native launch is not defined for harness %q", kind)
	}
}

// WorkerPrompt is the headless instruction passed to a native CLI.
func WorkerPrompt(agentName, task string) string {
	task = strings.TrimSpace(strings.TrimPrefix(task, "Task: "))
	var b strings.Builder
	b.WriteString("You are an OAT worker")
	if agentName != "" {
		b.WriteString(" named ")
		b.WriteString(agentName)
	}
	b.WriteString(".\n")
	b.WriteString("Read .oat/AGENTS.md and follow it.\n")
	b.WriteString("Work only in this git worktree. Do not edit the user's main checkout.\n")
	b.WriteString("When the task is done: commit, push the current branch, and run `oat pr create`.\n")
	b.WriteString("Do not ask for confirmation. Do not wait for a human.\n\n")
	b.WriteString("Task: ")
	b.WriteString(task)
	b.WriteString("\n")
	return b.String()
}

// ContinuePrompt is used when a dormant native worker is relaunched.
func ContinuePrompt(agentName, wakeReason string) string {
	var b strings.Builder
	b.WriteString("You are an OAT worker")
	if agentName != "" {
		b.WriteString(" named ")
		b.WriteString(agentName)
	}
	b.WriteString(" continuing work in this git worktree.\n")
	b.WriteString("Read .oat/AGENTS.md and inspect the current branch, commits, and PR before changing anything.\n")
	b.WriteString("The daemon woke you for this reason:\n")
	b.WriteString(strings.TrimSpace(wakeReason))
	b.WriteString("\nFix the issue, commit, push, and run `oat pr create` if needed, then stop.\n")
	return b.String()
}

// CommandLineMatches reports whether a ps args line belongs to an OAT worker process.
func CommandLineMatches(cmdLine string) bool {
	lower := strings.ToLower(cmdLine)
	markers := []string{"oat-agent", "oat_sdk", "claude", "cursor-agent", "codex"}
	for _, m := range markers {
		if strings.Contains(lower, m) {
			return true
		}
	}
	return false
}

func defaultProbeAuth(kind Kind, path string) (bool, string) {
	ctx, cancel := context.WithTimeout(context.Background(), authProbeTimeout)
	defer cancel()

	switch kind {
	case KindClaude:
		out, err := exec.CommandContext(ctx, path, "auth", "status").Output()
		if err != nil {
			return false, "claude auth status failed"
		}
		var payload struct {
			LoggedIn bool `json:"loggedIn"`
		}
		if json.Unmarshal(out, &payload) == nil {
			if payload.LoggedIn {
				return true, ""
			}
			return false, "claude is not logged in"
		}
		if strings.Contains(strings.ToLower(string(out)), `"loggedin": true`) {
			return true, ""
		}
		return false, "claude is not logged in"
	case KindCursor:
		out, err := exec.CommandContext(ctx, path, "status").CombinedOutput()
		text := strings.ToLower(string(out))
		if err != nil && len(out) == 0 {
			return false, "cursor-agent status failed"
		}
		if strings.Contains(text, "not logged in") || strings.Contains(text, "unauthenticated") {
			return false, "cursor-agent is not logged in"
		}
		if strings.Contains(text, "logged in") || strings.Contains(text, "authenticated") {
			return true, ""
		}
		return false, "cursor-agent login status is unknown"
	case KindCodex:
		out, err := exec.CommandContext(ctx, path, "login", "status").CombinedOutput()
		text := strings.ToLower(string(out))
		if err != nil && len(out) == 0 {
			return false, "codex login status failed"
		}
		if strings.Contains(text, "not logged in") || strings.Contains(text, "logged out") {
			return false, "codex is not logged in"
		}
		if err == nil {
			return true, ""
		}
		return false, "codex is not logged in"
	default:
		return false, "unknown harness"
	}
}
