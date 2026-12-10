package workspace

import (
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/spencerrais/utree/internal/config"
	"github.com/spencerrais/utree/internal/herdr"
	"github.com/spencerrais/utree/internal/tmux"
)

type BackendProbe struct {
	CheckCommand     func(name string) bool
	TMUX             func() string
	HCTerminalID     func() string
	HCTerminalSocket func() string
	HerdrSocketPath  func() string
	PathExists       func(path string) bool
	HerdrRunning     func() bool
}

type HerdrClient interface {
	ListSpaces() ([]herdr.Space, error)
	FindSpace(name string, folder string) (herdr.Space, bool, error)
	NewSpace(opts herdr.NewSpaceOptions) error
	SelectSpace(id string) error
	CloseSpace(id string) error
}

type herdrExecutionProvider interface {
	HerdrClient() HerdrClient
}

type herdrTerminalProvider interface {
	HCTerminalID() string
}

func ResolveBackend(configured string, probe BackendProbe) string {
	switch strings.TrimSpace(configured) {
	case config.BackendTmux:
		return config.BackendTmux
	case config.BackendHerdr:
		return config.BackendHerdr
	}

	probe = withDefaultBackendProbe(probe)
	insideTmux := tmux.IsInsideTmux(probe.TMUX())
	insideHerdr := herdr.IsInsideHerdr(probe.HCTerminalID(), probe.HCTerminalSocket())
	if insideTmux && !insideHerdr {
		return config.BackendTmux
	}
	if !probe.CheckCommand(herdr.BinaryName) {
		return config.BackendTmux
	}
	socketPath := strings.TrimSpace(probe.HerdrSocketPath())
	if socketPath == "" || !probe.PathExists(socketPath) {
		return config.BackendTmux
	}
	if probe.HerdrRunning() {
		return config.BackendHerdr
	}
	return config.BackendTmux
}

func DefaultResolveBackend(configured string) string {
	return ResolveBackend(configured, BackendProbe{})
}

func withDefaultBackendProbe(probe BackendProbe) BackendProbe {
	if probe.CheckCommand == nil {
		probe.CheckCommand = func(name string) bool {
			_, err := exec.LookPath(name)
			return err == nil
		}
	}
	if probe.TMUX == nil {
		probe.TMUX = func() string { return os.Getenv("TMUX") }
	}
	if probe.HCTerminalID == nil {
		probe.HCTerminalID = func() string { return os.Getenv("HC_TERMINAL_ID") }
	}
	if probe.HCTerminalSocket == nil {
		probe.HCTerminalSocket = func() string { return os.Getenv("HC_TERMINAL_SOCKET") }
	}
	if probe.HerdrSocketPath == nil {
		probe.HerdrSocketPath = herdr.SocketPath
	}
	if probe.PathExists == nil {
		probe.PathExists = func(path string) bool {
			_, err := os.Stat(path)
			return err == nil
		}
	}
	if probe.HerdrRunning == nil {
		probe.HerdrRunning = func() bool { return herdr.Adapter{}.IsRunning() }
	}
	return probe
}

func resolvedPlanBackend(backend string) string {
	if strings.TrimSpace(backend) == config.BackendHerdr {
		return config.BackendHerdr
	}
	return config.BackendTmux
}

func getHerdrClient(deps any) (HerdrClient, error) {
	provider, ok := deps.(herdrExecutionProvider)
	if !ok {
		return nil, fmt.Errorf("herdr backend is not supported by execution dependencies")
	}
	client := provider.HerdrClient()
	if client == nil {
		return herdr.Adapter{}, nil
	}
	return client, nil
}

func getHCTerminalID(deps any) string {
	if provider, ok := deps.(herdrTerminalProvider); ok {
		return provider.HCTerminalID()
	}
	return os.Getenv("HC_TERMINAL_ID")
}

func renderHerdrSpaceName(projectRoot string, configuredProjectName string, worktreeName string, branchName string, defaultBranch string, cfg config.Config) (string, error) {
	template := strings.TrimSpace(cfg.Herdr.NameTemplate)
	if template == "" || template == config.DefaultHerdrNameTemplate {
		if isDefaultWorktree(worktreeName, branchName, defaultBranch) {
			template = cfg.Session.NameTemplate
		} else {
			template = "{worktree}"
		}
	}
	return tmux.RenderSessionName(projectRoot, configuredProjectName, worktreeName, branchName, template)
}

func isDefaultWorktree(worktreeName string, branchName string, defaultBranch string) bool {
	worktreeName = strings.TrimSpace(worktreeName)
	branchName = strings.TrimSpace(branchName)
	defaultBranch = strings.TrimSpace(defaultBranch)
	if defaultBranch != "" {
		return worktreeName == defaultBranch || branchName == defaultBranch
	}
	return worktreeName == "main" || worktreeName == "master" || branchName == "main" || branchName == "master"
}
