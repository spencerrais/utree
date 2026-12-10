package herdr

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const BinaryName = "herdr-app"

type CommandRunner func(name string, args ...string) ([]byte, error)

type Adapter struct {
	Run CommandRunner
}

type Terminal struct {
	Terminal string `json:"terminal"`
	Pane     string `json:"pane"`
}

type Tab struct {
	ID        string     `json:"id"`
	Name      string     `json:"name"`
	Active    bool       `json:"active"`
	Terminals []Terminal `json:"terminals"`
}

type Space struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Folder  string `json:"folder"`
	Machine string `json:"machine"`
	Active  bool   `json:"active"`
	Tabs    []Tab  `json:"tabs"`
}

type ListResult struct {
	Spaces []Space `json:"spaces"`
}

type StatusResult struct {
	Space       string `json:"space"`
	Tab         string `json:"tab"`
	FocusedPane string `json:"focused_pane"`
	Layout      string `json:"layout"`
}

type NewSpaceOptions struct {
	Name             string
	Folder           string
	Argv             []string
	Task             string
	Focus            bool
	OpenChangesPanel bool
}

func (s Space) ContainsTerminal(terminalID string) bool {
	terminalID = strings.TrimSpace(terminalID)
	if terminalID == "" {
		return false
	}
	for _, tab := range s.Tabs {
		for _, term := range tab.Terminals {
			if term.Terminal == terminalID {
				return true
			}
		}
	}
	return false
}

func IsInsideHerdr(hcTerminalID string, hcTerminalSocket string) bool {
	return strings.TrimSpace(hcTerminalID) != "" || strings.TrimSpace(hcTerminalSocket) != ""
}

func SocketPath() string {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		homeDir = ""
	}
	return SocketPathForEnv(os.Getenv("HERDR_APP_HOME"), homeDir)
}

func SocketPathForEnv(herdrAppHome string, homeDir string) string {
	base := strings.TrimSpace(herdrAppHome)
	if base == "" {
		if strings.TrimSpace(homeDir) == "" {
			return ""
		}
		base = filepath.Join(homeDir, ".config", "herdr-app")
	}
	return filepath.Join(base, "herdr-app.sock")
}

func MatchSpace(spaces []Space, name string, folder string) (Space, bool) {
	cleanFolder := cleanComparablePath(folder)
	if cleanFolder != "" {
		for _, space := range spaces {
			if strings.TrimSpace(space.Machine) != "" {
				continue
			}
			if cleanComparablePath(space.Folder) == cleanFolder {
				return space, true
			}
		}
	}

	trimmedName := strings.TrimSpace(name)
	if trimmedName != "" {
		for _, space := range spaces {
			if strings.TrimSpace(space.Machine) != "" {
				continue
			}
			if space.Name != trimmedName {
				continue
			}
			spaceFolder := cleanComparablePath(space.Folder)
			if cleanFolder != "" && spaceFolder != "" && spaceFolder != cleanFolder {
				continue
			}
			return space, true
		}
	}

	return Space{}, false
}

func (a Adapter) ListSpaces() ([]Space, error) {
	output, err := a.run(BinaryName, "ls")
	if err != nil {
		return nil, fmt.Errorf("herdr-app ls: %w", err)
	}
	var result ListResult
	if err := json.Unmarshal(output, &result); err != nil {
		return nil, fmt.Errorf("parse herdr-app ls output: %w", err)
	}
	return result.Spaces, nil
}

func (a Adapter) FindSpace(name string, folder string) (Space, bool, error) {
	spaces, err := a.ListSpaces()
	if err != nil {
		return Space{}, false, err
	}
	space, found := MatchSpace(spaces, name, folder)
	return space, found, nil
}

func (a Adapter) HasSpace(name string, folder string) (bool, error) {
	_, found, err := a.FindSpace(name, folder)
	return found, err
}

func (a Adapter) ActiveSpace() (Space, bool, error) {
	spaces, err := a.ListSpaces()
	if err != nil {
		return Space{}, false, err
	}
	for _, space := range spaces {
		if space.Active {
			return space, true, nil
		}
	}
	return Space{}, false, nil
}

func (a Adapter) NewSpace(opts NewSpaceOptions) error {
	args := []string{"do", "space.new"}
	if strings.TrimSpace(opts.Name) != "" {
		args = append(args, "--name", opts.Name)
	}
	if strings.TrimSpace(opts.Folder) != "" {
		args = append(args, "--folder", opts.Folder)
	}
	if len(opts.Argv) > 0 {
		encodedArgv, err := json.Marshal(opts.Argv)
		if err != nil {
			return fmt.Errorf("encode herdr argv: %w", err)
		}
		args = append(args, "--argv", string(encodedArgv))
	}
	if strings.TrimSpace(opts.Task) != "" {
		args = append(args, "--task", opts.Task)
	}
	if !opts.Focus {
		args = append(args, "--focus", "false")
	}

	if _, err := a.run(BinaryName, args...); err != nil {
		return fmt.Errorf("herdr-app do space.new: %w", err)
	}
	if opts.OpenChangesPanel {
		if err := a.OpenChangesPanel(); err != nil {
			return err
		}
	}
	return nil
}

func (a Adapter) OpenChangesPanel() error {
	if _, err := a.run(BinaryName, "do", "layout.select", "--stack", "panel-body", "--child", "changes"); err != nil {
		return fmt.Errorf("herdr-app do layout.select: %w", err)
	}
	if _, err := a.run(BinaryName, "do", "layout.show", "--id", "panel"); err != nil {
		return fmt.Errorf("herdr-app do layout.show: %w", err)
	}
	return nil
}

func (a Adapter) SelectSpace(id string) error {
	if strings.TrimSpace(id) == "" {
		return fmt.Errorf("herdr space id is required")
	}
	if _, err := a.run(BinaryName, "do", "space.select", "--id", id); err != nil {
		return fmt.Errorf("herdr-app do space.select %s: %w", id, err)
	}
	return nil
}

func (a Adapter) CloseSpace(id string) error {
	if strings.TrimSpace(id) == "" {
		return fmt.Errorf("herdr space id is required")
	}
	if _, err := a.run(BinaryName, "do", "space.close", "--id", id, "--confirmed", "true"); err != nil {
		return fmt.Errorf("herdr-app do space.close %s: %w", id, err)
	}
	return nil
}

func (a Adapter) Status() (StatusResult, error) {
	output, err := a.run(BinaryName, "status")
	if err != nil {
		return StatusResult{}, fmt.Errorf("herdr-app status: %w", err)
	}
	var result StatusResult
	if err := json.Unmarshal(output, &result); err != nil {
		return StatusResult{}, fmt.Errorf("parse herdr-app status output: %w", err)
	}
	return result, nil
}

func (a Adapter) IsRunning() bool {
	_, err := a.Status()
	return err == nil
}

func (a Adapter) run(name string, args ...string) ([]byte, error) {
	if a.Run != nil {
		output, err := a.Run(name, args...)
		return output, commandError(err, output)
	}

	cmd := exec.Command(name, args...)
	output, err := cmd.CombinedOutput()
	return output, commandError(err, output)
}

func cleanComparablePath(path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return ""
	}
	if abs, err := filepath.Abs(path); err == nil {
		return filepath.Clean(abs)
	}
	return filepath.Clean(path)
}

func commandError(err error, output []byte) error {
	if err == nil {
		return nil
	}
	message := strings.TrimSpace(string(output))
	if message == "" {
		return err
	}
	return fmt.Errorf("%w: %s", err, message)
}
