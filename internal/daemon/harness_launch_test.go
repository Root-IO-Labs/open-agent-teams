package daemon

import (
	"testing"

	"github.com/Root-IO-Labs/open-agent-teams/internal/state"
	"github.com/Root-IO-Labs/open-agent-teams/pkg/harness"
)

func TestResolveAgentLaunchHonorsForcedHarness(t *testing.T) {
	d, cleanup := setupTestDaemon(t)
	defer cleanup()

	t.Setenv("OAT_HARNESS", "oat-agent")
	binary, args, name, err := d.resolveAgentLaunch(agentStartConfig{
		agentName:      "clever-fox",
		agentType:      state.AgentTypeWorker,
		initialMessage: "Task: add a test",
		harness:        "oat-agent",
	}, "anthropic:claude-sonnet-4-6", "worker prompt")
	if err != nil {
		t.Fatalf("resolveAgentLaunch: %v", err)
	}
	if name != string(harness.KindOATAgent) {
		t.Fatalf("harness = %q, want oat-agent", name)
	}
	if binary == "" {
		t.Fatal("expected oat-agent binary path")
	}
	if len(args) == 0 || args[0] != "--auto-approve" {
		t.Fatalf("args = %v, want oat-agent --auto-approve", args)
	}
}

func TestResolveAgentLaunchSupervisorStaysOnOATAgent(t *testing.T) {
	d, cleanup := setupTestDaemon(t)
	defer cleanup()

	_, args, name, err := d.resolveAgentLaunch(agentStartConfig{
		agentName: "supervisor",
		agentType: state.AgentTypeSupervisor,
	}, "", "")
	if err != nil {
		t.Fatalf("resolveAgentLaunch: %v", err)
	}
	if name != string(harness.KindOATAgent) {
		t.Fatalf("supervisor harness = %q, want oat-agent", name)
	}
	if len(args) == 0 || args[0] != "--auto-approve" {
		t.Fatalf("supervisor args = %v", args)
	}
}
