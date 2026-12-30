package harness

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func stubLookPath(t *testing.T, present map[string]string) {
	t.Helper()
	orig := lookPath
	lookPath = func(file string) (string, error) {
		if path, ok := present[file]; ok {
			return path, nil
		}
		return "", os.ErrNotExist
	}
	t.Cleanup(func() { lookPath = orig })
}

func TestParseKind(t *testing.T) {
	cases := []struct {
		in      string
		want    Kind
		wantErr bool
	}{
		{"", KindAuto, false},
		{"auto", KindAuto, false},
		{"claude-code", KindClaude, false},
		{"cursor-agent", KindCursor, false},
		{"codex", KindCodex, false},
		{"legacy", KindOATAgent, false},
		{"nope", "", true},
	}
	for _, tc := range cases {
		t.Run(tc.in, func(t *testing.T) {
			got, err := ParseKind(tc.in)
			if tc.wantErr {
				if err == nil {
					t.Fatal("expected error")
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseKind: %v", err)
			}
			if got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestResolvePrefersClaude(t *testing.T) {
	stubLookPath(t, map[string]string{
		"claude":       "/usr/bin/claude",
		"cursor-agent": "/usr/bin/cursor-agent",
	})
	kind, detected, err := Resolve(KindAuto)
	if err != nil {
		t.Fatal(err)
	}
	if kind != KindClaude {
		t.Fatalf("kind = %q, want claude", kind)
	}
	if detected.Path != "/usr/bin/claude" {
		t.Fatalf("path = %q", detected.Path)
	}
}

func TestResolveFallsBackToOATAgent(t *testing.T) {
	stubLookPath(t, map[string]string{})
	kind, _, err := Resolve(KindAuto)
	if err != nil {
		t.Fatal(err)
	}
	if kind != KindOATAgent {
		t.Fatalf("kind = %q, want oat-agent", kind)
	}
}

func TestResolveForcedMissing(t *testing.T) {
	stubLookPath(t, map[string]string{})
	_, _, err := Resolve(KindClaude)
	if err == nil {
		t.Fatal("expected missing claude error")
	}
}

func TestBuildLaunchClaude(t *testing.T) {
	launch, err := BuildLaunch(KindClaude, Detected{Path: "/bin/claude"}, "fix the test", "sonnet")
	if err != nil {
		t.Fatal(err)
	}
	if launch.Binary != "/bin/claude" {
		t.Fatalf("binary = %q", launch.Binary)
	}
	joined := strings.Join(launch.Args, " ")
	for _, want := range []string{"-p", "--dangerously-skip-permissions", "--model sonnet", "fix the test"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("args %q missing %q", joined, want)
		}
	}
}

func TestWorkerPromptIncludesTaskAndPR(t *testing.T) {
	got := WorkerPrompt("clever-fox", "Task: add auth")
	if !strings.Contains(got, "clever-fox") {
		t.Fatalf("missing agent name: %s", got)
	}
	if !strings.Contains(got, "Task: add auth") {
		t.Fatalf("missing task: %s", got)
	}
	if !strings.Contains(got, "oat pr create") {
		t.Fatalf("missing PR instruction: %s", got)
	}
}

func TestCommandLineMatches(t *testing.T) {
	if !CommandLineMatches("bash -lc cd /tmp && /usr/bin/claude -p task") {
		t.Fatal("expected claude match")
	}
	if CommandLineMatches("sleep 3600") {
		t.Fatal("sleep should not match")
	}
}

func TestRequestedKindFlagWins(t *testing.T) {
	t.Setenv("OAT_HARNESS", "codex")
	got, err := RequestedKind("claude")
	if err != nil {
		t.Fatal(err)
	}
	if got != KindClaude {
		t.Fatalf("got %q", got)
	}
}

func TestDetectReportsMissing(t *testing.T) {
	stubLookPath(t, map[string]string{"claude": filepath.Join("bin", "claude")})
	found := Detect()
	if len(found) != 3 {
		t.Fatalf("len = %d", len(found))
	}
	if !found[0].Present || found[1].Present || found[2].Present {
		t.Fatalf("unexpected presence: %+v", found)
	}
}
