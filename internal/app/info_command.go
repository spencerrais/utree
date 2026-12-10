package app

import (
	"errors"
	"fmt"
	"github.com/spencerrais/utree/internal/config"
	"github.com/spencerrais/utree/internal/git"
	"github.com/spencerrais/utree/internal/herdr"
	"github.com/spencerrais/utree/internal/project"
	"github.com/spencerrais/utree/internal/tmux"
	"github.com/spencerrais/utree/internal/workspace"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func (a App) runInfo(args []string) error {
	backendOverride, err := parseInfoOptions(args)
	if err != nil {
		return err
	}
	if backendOverride != nil {
		if err := config.ValidateBackend(*backendOverride); err != nil {
			return err
		}
	}

	deps := withDefaultInfoDependencies(a.Info)

	gitAvailable := deps.CheckCommand("git")
	tmuxAvailable := deps.CheckCommand("tmux")
	herdrAvailable := deps.CheckCommand(herdr.BinaryName)
	fprintf := func(format string, args ...any) error {
		_, err := fmt.Fprintf(a.Stdout, format, args...)
		return err
	}

	if err := fprintf("git: %s\n", availability(gitAvailable)); err != nil {
		return err
	}
	if err := fprintf("tmux: %s\n", availability(tmuxAvailable)); err != nil {
		return err
	}
	if err := fprintf("herdr-app: %s\n", availability(herdrAvailable)); err != nil {
		return err
	}

	projectRoot := ""
	proj, err := deps.DetectProject()
	if err != nil {
		if !errors.Is(err, project.ErrNotGitRepository) && !errors.Is(err, project.ErrNotUtreeProject) {
			return err
		}
		if err := fprintf("utree project: no\n"); err != nil {
			return err
		}
	} else {
		projectRoot = proj.Root
		if err := writeProjectInfo(fprintf, deps, proj); err != nil {
			return err
		}
	}
	configuredBackend, err := writeInfoConfig(fprintf, deps, projectRoot, backendOverride)
	if err != nil {
		return err
	}
	resolvedBackend := deps.ResolveBackend(configuredBackend)
	if err := fprintf("workspace backend: %s (configured: %s)\n", resolvedBackend, configuredBackend); err != nil {
		return err
	}

	insideTmux := tmux.IsInsideTmux(deps.TMUX())
	if err := fprintf("inside tmux: %s\n", yesNo(insideTmux)); err != nil {
		return err
	}
	if insideTmux {
		session, err := deps.CurrentSession()
		if err != nil || strings.TrimSpace(session) == "" {
			session = "unavailable"
		}
		if err := fprintf("tmux session: %s\n", strings.TrimSpace(session)); err != nil {
			return err
		}
	}

	insideHerdr := herdr.IsInsideHerdr(deps.HCTerminalID(), deps.HCTerminalSocket())
	if err := fprintf("inside herdr: %s\n", yesNo(insideHerdr)); err != nil {
		return err
	}
	if insideHerdr || (resolvedBackend == config.BackendHerdr && herdrAvailable) {
		spaceName, err := deps.ActiveHerdrSpace()
		if err == nil && strings.TrimSpace(spaceName) != "" {
			if err := fprintf("herdr space: %s\n", strings.TrimSpace(spaceName)); err != nil {
				return err
			}
		} else if insideHerdr {
			if err := fprintf("herdr space: unavailable\n"); err != nil {
				return err
			}
		}
	}

	return nil
}
func parseInfoOptions(args []string) (*string, error) {
	usage := "usage: ut info [--backend <auto|tmux|herdr>]"
	var backendOverride *string
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--backend":
			value, ok := nextFlagValue(args, &i)
			if !ok {
				return nil, errors.New(usage)
			}
			backendOverride = &value
		default:
			return nil, errors.New(usage)
		}
	}
	return backendOverride, nil
}
func writeProjectInfo(fprintf func(string, ...any) error, deps InfoDependencies, proj project.Project) error {
	if err := fprintf("utree project: yes\n"); err != nil {
		return err
	}
	if err := fprintf("project root: %s\n", proj.Root); err != nil {
		return err
	}
	loaded, err := deps.LoadConfig(proj.Root)
	if err != nil {
		loaded = LoadedConfig{ProjectName: "unavailable", GitDefaultBranch: "auto"}
	}
	projectName := loaded.ProjectName
	if projectName == "" || projectName == "auto" {
		projectName = filepath.Base(proj.Root)
	}
	if err := fprintf("project name: %s\n", projectName); err != nil {
		return err
	}

	defaultBranch, err := deps.DefaultBranch(proj, loaded.GitDefaultBranch)
	if err != nil || strings.TrimSpace(defaultBranch) == "" {
		defaultBranch = "unavailable"
	}
	if err := fprintf("default branch: %s\n", defaultBranch); err != nil {
		return err
	}
	if err := fprintf("current worktree: %s\n", proj.WorktreeName); err != nil {
		return err
	}
	currentBranch, err := deps.CurrentBranch(proj.GitRoot)
	if err != nil || strings.TrimSpace(currentBranch) == "" {
		currentBranch = "unavailable"
	}
	if err := fprintf("current branch: %s\n", strings.TrimSpace(currentBranch)); err != nil {
		return err
	}
	return nil
}
func writeInfoConfig(fprintf func(string, ...any) error, deps InfoDependencies, projectRoot string, backendOverride *string) (string, error) {
	loaded, err := deps.LoadConfig(projectRoot)
	if err != nil {
		configured := config.BackendAuto
		if backendOverride != nil {
			configured = *backendOverride
		}
		return configured, fprintf("active config: unavailable\n")
	}
	activeConfig := strings.TrimSpace(loaded.ActiveConfig)
	if activeConfig == "" {
		activeConfig = "built-in defaults"
	}
	configured := strings.TrimSpace(loaded.WorkspaceBackend)
	if configured == "" {
		configured = config.BackendAuto
	}
	if backendOverride != nil {
		configured = *backendOverride
	}
	return configured, fprintf("active config: %s\n", activeConfig)
}
func withDefaultInfoDependencies(deps InfoDependencies) InfoDependencies {
	if deps.CheckCommand == nil {
		deps.CheckCommand = defaultCheckCommand
	}
	if deps.DetectProject == nil {
		deps.DetectProject = defaultDetectProject
	}
	if deps.TMUX == nil {
		deps.TMUX = func() string { return os.Getenv("TMUX") }
	}
	if deps.HCTerminalID == nil {
		deps.HCTerminalID = func() string { return os.Getenv("HC_TERMINAL_ID") }
	}
	if deps.HCTerminalSocket == nil {
		deps.HCTerminalSocket = func() string { return os.Getenv("HC_TERMINAL_SOCKET") }
	}
	if deps.HerdrRunning == nil {
		deps.HerdrRunning = func() bool { return herdr.Adapter{}.IsRunning() }
	}
	if deps.ActiveHerdrSpace == nil {
		deps.ActiveHerdrSpace = defaultActiveHerdrSpace
	}
	if deps.ResolveBackend == nil {
		deps.ResolveBackend = func(configured string) string {
			return workspace.ResolveBackend(configured, workspace.BackendProbe{
				CheckCommand:     deps.CheckCommand,
				TMUX:             deps.TMUX,
				HCTerminalID:     deps.HCTerminalID,
				HCTerminalSocket: deps.HCTerminalSocket,
				HerdrRunning:     deps.HerdrRunning,
			})
		}
	}
	if deps.CurrentSession == nil {
		deps.CurrentSession = defaultCurrentTmuxSession
	}
	if deps.CurrentBranch == nil {
		deps.CurrentBranch = defaultCurrentBranch
	}
	if deps.DefaultBranch == nil {
		deps.DefaultBranch = defaultInfoDefaultBranch
	}
	if deps.LoadConfig == nil {
		deps.LoadConfig = defaultLoadInfoConfig
	}
	return deps
}
func defaultCheckCommand(name string) bool {
	_, err := exec.LookPath(name)
	return err == nil
}
func defaultDetectProject() (project.Project, error) {
	wd, err := os.Getwd()
	if err != nil {
		return project.Project{}, err
	}
	return project.Detect(wd, project.GitRevParseRoot)
}
func defaultLoadInfoConfig(projectRoot string) (LoadedConfig, error) {
	cfg, err := config.Load(projectRoot, config.Overrides{})
	if err != nil {
		return LoadedConfig{}, err
	}
	activeConfig := "built-in defaults"
	userConfigPath, err := config.UserConfigPath()
	if err != nil {
		return LoadedConfig{}, err
	}
	userConfigExists, err := config.FileExists(userConfigPath)
	if err != nil {
		return LoadedConfig{}, err
	}
	if userConfigExists {
		activeConfig = userConfigPath
	}
	if strings.TrimSpace(projectRoot) != "" {
		projectConfigPath := config.ProjectConfigPath(projectRoot)
		projectConfigExists, err := config.FileExists(projectConfigPath)
		if err != nil {
			return LoadedConfig{}, err
		}
		if projectConfigExists {
			activeConfig = projectConfigPath
		}
	}
	return LoadedConfig{
		ProjectName:         cfg.Project.Name,
		GitDefaultBranch:    cfg.Git.DefaultBranch,
		WorkspaceBackend:    cfg.Workspace.Backend,
		SessionNameTemplate: cfg.Session.NameTemplate,
		ActiveConfig:        activeConfig,
	}, nil
}
func defaultInfoDefaultBranch(proj project.Project, configDefaultBranch string) (string, error) {
	return git.ResolveDefaultBranch(git.FallbackMode, git.DefaultBranchOptions{ConfigDefaultBranch: configDefaultBranch}, git.CommandBranchSource{Dir: proj.GitRoot})
}
func defaultCurrentBranch(dir string) (string, error) {
	cmd := git.Command(dir, "branch", "--show-current")
	output, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(output)), nil
}
func defaultCurrentTmuxSession() (string, error) {
	cmd := exec.Command("tmux", "display-message", "-p", "#S")
	output, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(output)), nil
}
func defaultActiveHerdrSpace() (string, error) {
	space, found, err := herdr.Adapter{}.ActiveSpace()
	if err != nil || !found {
		return "", err
	}
	return strings.TrimSpace(space.Name), nil
}
func availability(available bool) string {
	if available {
		return "available"
	}
	return "unavailable"
}
