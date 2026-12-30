package daemon

import (
	"fmt"
	"strings"

	"github.com/Root-IO-Labs/open-agent-teams/internal/state"
	"github.com/Root-IO-Labs/open-agent-teams/pkg/harness"
)

// resolveAgentLaunch chooses the worker runtime. Persistent agents stay on
// oat-agent. Workers use a native coding CLI when one is installed, unless
// the operator forces a harness.
func (d *Daemon) resolveAgentLaunch(
	cfg agentStartConfig,
	resolvedModel string,
	promptContent string,
) (binaryPath string, args []string, harnessName string, err error) {
	if cfg.agentType != state.AgentTypeWorker {
		binaryPath, err = d.getAgentBinaryPath()
		if err != nil {
			return "", nil, "", err
		}
		args = []string{"--auto-approve"}
		if cfg.initialMessage != "" {
			args = append(args, "-m", cfg.initialMessage)
		}
		if resolvedModel != "" {
			args = append(args, "-M", resolvedModel)
		}
		args = append(args, "--model-params", d.modelParamsJSON(resolvedModel))
		return binaryPath, args, string(harness.KindOATAgent), nil
	}

	requested, err := harness.RequestedKind(cfg.harness)
	if err != nil {
		return "", nil, "", err
	}
	kind, detected, err := harness.Resolve(requested)
	if err != nil {
		return "", nil, "", err
	}
	if kind == harness.KindOATAgent {
		binaryPath, err = d.getAgentBinaryPath()
		if err != nil {
			return "", nil, "", err
		}
		args = []string{"--auto-approve"}
		if cfg.initialMessage != "" {
			args = append(args, "-m", cfg.initialMessage)
		}
		if resolvedModel != "" {
			args = append(args, "-M", resolvedModel)
		}
		args = append(args, "--model-params", d.modelParamsJSON(resolvedModel))
		return binaryPath, args, string(harness.KindOATAgent), nil
	}

	task := cfg.initialMessage
	if task == "" {
		task = promptContent
	}
	var prompt string
	if cfg.initialMessage != "" && !strings.HasPrefix(strings.TrimSpace(cfg.initialMessage), "Task:") {
		prompt = harness.ContinuePrompt(cfg.agentName, cfg.initialMessage)
	} else {
		prompt = harness.WorkerPrompt(cfg.agentName, task)
	}
	if strings.TrimSpace(promptContent) != "" {
		prompt += "\nWorker instructions:\n" + promptContent
	}
	launch, err := harness.BuildLaunch(kind, detected, prompt, resolvedModel)
	if err != nil {
		return "", nil, "", err
	}
	if launch.Binary == "" {
		return "", nil, "", fmt.Errorf("harness %s resolved with an empty binary path", kind)
	}
	d.logger.Info("Worker %s launching native harness %s (%s)", cfg.agentName, kind, launch.Binary)
	return launch.Binary, launch.Args, string(kind), nil
}
