package app

import (
	"errors"
	"fmt"
	"github.com/spencerrais/utree/internal/config"
	"github.com/spencerrais/utree/internal/herdr"
	"github.com/spencerrais/utree/internal/project"
	"github.com/spencerrais/utree/internal/workspace"
	"os"
)

func (a App) runConfig(args []string) error {
	backendOverride, err := parseConfigInfoOptions(args)
	if err != nil {
		return err
	}
	if backendOverride != nil {
		if err := config.ValidateBackend(*backendOverride); err != nil {
			return err
		}
	}

	deps := withDefaultConfigDependencies(a.Config)
	userConfigPath, err := deps.UserConfigPath()
	if err != nil {
		return err
	}
	userConfigExists, err := deps.FileExists(userConfigPath)
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintf(a.Stdout, "User config: %s\n", userConfigPath); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(a.Stdout, "User config exists: %s\n\n", yesNo(userConfigExists)); err != nil {
		return err
	}

	projectRoot := ""
	startDir, err := deps.WorkingDir()
	if err != nil {
		return err
	}
	proj, err := deps.DetectProject(startDir)
	insideProject := err == nil
	if err != nil && !errors.Is(err, project.ErrNotGitRepository) && !errors.Is(err, project.ErrNotUtreeProject) {
		return err
	}
	if insideProject {
		projectRoot = proj.Root
		projectConfigPath := config.ProjectConfigPath(proj.Root)
		projectConfigExists, err := deps.FileExists(projectConfigPath)
		if err != nil {
			return err
		}
		if _, err := fmt.Fprintf(a.Stdout, "Project config: %s\n", projectConfigPath); err != nil {
			return err
		}
		if _, err := fmt.Fprintf(a.Stdout, "Project config exists: %s\n\n", yesNo(projectConfigExists)); err != nil {
			return err
		}
	} else if _, err := fmt.Fprint(a.Stdout, "Project config: unavailable outside a utree project\n\n"); err != nil {
		return err
	}

	cfg, err := deps.LoadConfig(projectRoot)
	if err != nil {
		return err
	}
	if backendOverride != nil {
		cfg.Workspace.Backend = *backendOverride
	}
	contents, err := deps.RenderConfig(cfg)
	if err != nil {
		return err
	}

	resolvedBackend := deps.ResolveBackend(cfg.Workspace.Backend)
	herdrAvailable := deps.CheckCommand(herdr.BinaryName)
	if _, err := fmt.Fprintf(a.Stdout, "Resolved backend: %s (configured: %s)\n", resolvedBackend, cfg.Workspace.Backend); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(a.Stdout, "herdr-app: %s\n\n", availability(herdrAvailable)); err != nil {
		return err
	}

	if _, err := fmt.Fprintln(a.Stdout, "Config precedence:"); err != nil {
		return err
	}
	for _, source := range []string{"built-in defaults", "user config"} {
		if _, err := fmt.Fprintf(a.Stdout, "  %s\n", source); err != nil {
			return err
		}
	}
	if insideProject {
		if _, err := fmt.Fprintln(a.Stdout, "  project config"); err != nil {
			return err
		}
	}
	if _, err := fmt.Fprintln(a.Stdout, "  CLI overrides"); err != nil {
		return err
	}
	_, err = fmt.Fprintf(a.Stdout, "\nEffective config:\n\n%s", contents)
	return err
}
func withDefaultConfigDependencies(deps ConfigDependencies) ConfigDependencies {
	if deps.WorkingDir == nil {
		deps.WorkingDir = os.Getwd
	}
	if deps.DetectProject == nil {
		deps.DetectProject = func(startDir string) (project.Project, error) {
			return project.Detect(startDir, project.GitRevParseRoot)
		}
	}
	if deps.LoadConfig == nil {
		deps.LoadConfig = func(projectRoot string) (config.Config, error) {
			return config.Load(projectRoot, config.Overrides{})
		}
	}
	if deps.RenderConfig == nil {
		deps.RenderConfig = config.Render
	}
	if deps.UserConfigPath == nil {
		deps.UserConfigPath = config.UserConfigPath
	}
	if deps.FileExists == nil {
		deps.FileExists = config.FileExists
	}
	if deps.CheckCommand == nil {
		deps.CheckCommand = defaultCheckCommand
	}
	if deps.ResolveBackend == nil {
		deps.ResolveBackend = func(configured string) string {
			return workspace.ResolveBackend(configured, workspace.BackendProbe{
				CheckCommand: deps.CheckCommand,
			})
		}
	}
	return deps
}
func parseConfigInfoOptions(args []string) (*string, error) {
	usage := "usage: ut config info [--backend <auto|tmux|herdr>]"
	if len(args) == 0 || args[0] != "info" {
		return nil, errors.New(usage)
	}
	var backendOverride *string
	for i := 1; i < len(args); i++ {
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
