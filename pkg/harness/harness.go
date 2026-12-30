// Package harness detects and launches native coding CLIs.
//
// OAT workers can run Claude Code, Cursor Agent, or Codex as the coding
// loop. oat-agent remains the fallback when no native CLI is installed
// or when the operator forces OAT_HARNESS=oat-agent.
package harness

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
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

// Detected is one CLI found on PATH.
type Detected struct {
	Kind    Kind   `json:"kind"`
	Binary  string `json:"binary"`
	Path    string `json:"path"`
	Present bool   `json:"present"`
}

// Launch is the process OAT should start for a worker.
type Launch struct {
	Kind   Kind
	Binary string
	Args   []string
}

// lookPath is replaced in tests.
var lookPath = exec.LookPath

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
		out = append(out, Detected{
			Kind:    c.kind,
			Binary:  c.binary,
			Path:    path,
			Present: err == nil && path != "",
		})
	}
	return out
}

// FirstNative returns the highest-preference installed native CLI.
func FirstNative() (Detected, bool) {
	for _, d := range Detect() {
		if d.Present {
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

// Resolve picks the worker runtime. Native CLIs win under auto.
func Resolve(requested Kind) (Kind, Detected, error) {
	if requested == "" {
		requested = KindAuto
	}
	switch requested {
	case KindOATAgent:
		return KindOATAgent, Detected{Kind: KindOATAgent, Binary: "oat-agent", Present: true}, nil
	case KindAuto:
		if native, ok := FirstNative(); ok {
			return native.Kind, native, nil
		}
		return KindOATAgent, Detected{Kind: KindOATAgent, Binary: "oat-agent", Present: true}, nil
	default:
		for _, d := range Detect() {
			if d.Kind == requested {
				if !d.Present {
					return "", Detected{}, fmt.Errorf("%s is not installed or not on PATH", requested)
				}
				return d.Kind, d, nil
			}
		}
		return "", Detected{}, fmt.Errorf("unknown harness %q", requested)
	}
}

// BuildLaunch returns the binary and args for a resolved harness.
func BuildLaunch(kind Kind, detected Detected, prompt, model string) (Launch, error) {
	prompt = strings.TrimSpace(prompt)
	if prompt == "" {
		return Launch{}, fmt.Errorf("worker prompt is empty")
	}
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
