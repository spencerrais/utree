package app

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/spencerrais/utree/internal/project"
	"github.com/spencerrais/utree/internal/workspace"
)

func TestRunNewParsesOneNameAndFlagsAfterPositionals(t *testing.T) {
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	gotOptions := workspace.NewOptions{}

	app := App{Stdout: &stdout, Stderr: &stderr, New: NewDependencies{
		WorkingDir: func() (string, error) { return "/repo/main", nil },
		Plan: func(startDir string, options workspace.NewOptions) (workspace.NewPlan, error) {
			if startDir != "/repo/main" {
				t.Fatalf("expected start dir /repo/main, got %q", startDir)
			}
			gotOptions = options
			return workspace.NewPlan{WorktreeName: options.WorktreeName, BranchName: options.BranchName}, nil
		},
		Execute: func(workspace.NewPlan, io.Reader, io.Writer) (bool, error) { return true, nil },
	}}

	exitCode := app.Run([]string{"new", "feature-a", "--default-branch", "develop", "--base", "main"})
	if exitCode != 0 {
		t.Fatalf("expected exit code 0, got %d; stderr %q", exitCode, stderr.String())
	}
	if gotOptions.WorktreeName != "feature-a" || gotOptions.BranchName != "feature-a" {
		t.Fatalf("expected one name to set worktree and branch, got %+v", gotOptions)
	}
	if gotOptions.DefaultBranchOverride == nil || *gotOptions.DefaultBranchOverride != "develop" {
		t.Fatalf("expected default branch override develop, got %+v", gotOptions.DefaultBranchOverride)
	}
	if gotOptions.BaseBranch != "main" {
		t.Fatalf("expected base main, got %q", gotOptions.BaseBranch)
	}
}

func TestRunNewParsesDetachFlags(t *testing.T) {
	for _, args := range [][]string{{"new", "feature-a", "-d"}, {"new", "feature-a", "--detach"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			var stdout bytes.Buffer
			var stderr bytes.Buffer
			gotOptions := workspace.NewOptions{}

			app := App{Stdout: &stdout, Stderr: &stderr, New: NewDependencies{
				WorkingDir: func() (string, error) { return "/repo/main", nil },
				Plan: func(_ string, options workspace.NewOptions) (workspace.NewPlan, error) {
					gotOptions = options
					return workspace.NewPlan{WorktreeName: options.WorktreeName, BranchName: options.BranchName, Detach: options.Detach}, nil
				},
				Execute: func(workspace.NewPlan, io.Reader, io.Writer) (bool, error) { return true, nil },
			}}

			exitCode := app.Run(args)
			if exitCode != 0 {
				t.Fatalf("expected exit code 0, got %d; stderr %q", exitCode, stderr.String())
			}
			if !gotOptions.Detach {
				t.Fatalf("expected detach option for args %v", args)
			}
		})
	}
}

func TestRunNewPassesWarningConfirmationReader(t *testing.T) {
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	stdin := strings.NewReader("yes\n")
	readConfirmation := ""
	plan := workspace.NewPlan{RequiresDefaultBranchWarning: true}

	app := App{Stdout: &stdout, Stderr: &stderr, Stdin: stdin, New: NewDependencies{
		WorkingDir: func() (string, error) { return "/repo/main", nil },
		Plan:       func(string, workspace.NewOptions) (workspace.NewPlan, error) { return plan, nil },
		Execute: func(_ workspace.NewPlan, confirmation io.Reader, _ io.Writer) (bool, error) {
			contents, err := io.ReadAll(confirmation)
			if err != nil {
				t.Fatalf("read confirmation: %v", err)
			}
			readConfirmation = string(contents)
			return true, nil
		},
	}}

	exitCode := app.Run([]string{"new", "feature-a"})
	if exitCode != 0 {
		t.Fatalf("expected exit code 0, got %d; stderr %q", exitCode, stderr.String())
	}
	if readConfirmation != "yes\n" {
		t.Fatalf("expected confirmation reader contents, got %q", readConfirmation)
	}
}
func TestRunNewRejectsInvalidArgs(t *testing.T) {
	var stdout bytes.Buffer
	var stderr bytes.Buffer

	exitCode := App{Stdout: &stdout, Stderr: &stderr}.Run([]string{"new", "feature-a", "branch", "extra"})

	if exitCode == 0 {
		t.Fatal("expected non-zero exit code")
	}
	if stdout.String() != "" {
		t.Fatalf("expected empty stdout, got %q", stdout.String())
	}
	assertContains(t, stderr.String(), "usage: ut new")
}
func TestRunNewReportsCreatedButTmuxFailedError(t *testing.T) {
	var stdout bytes.Buffer
	var stderr bytes.Buffer

	app := App{Stdout: &stdout, Stderr: &stderr, New: NewDependencies{
		WorkingDir: func() (string, error) { return "/repo/main", nil },
		Plan:       func(string, workspace.NewOptions) (workspace.NewPlan, error) { return workspace.NewPlan{}, nil },
		Execute: func(workspace.NewPlan, io.Reader, io.Writer) (bool, error) {
			return false, errors.New("worktree created at /repo/feature-a but tmux open failed")
		},
	}}

	exitCode := app.Run([]string{"new", "feature-a"})
	if exitCode == 0 {
		t.Fatal("expected non-zero exit code")
	}
	assertContains(t, stderr.String(), "worktree created")
	assertContains(t, stderr.String(), "tmux open failed")
}
func TestRunOpenWithNoArgsPlansAndExecutesCurrentWorktree(t *testing.T) {
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	gotOptions := workspace.OpenOptions{Target: "unset"}

	app := App{Stdout: &stdout, Stderr: &stderr, Open: OpenDependencies{
		WorkingDir: func() (string, error) { return "/repo/main", nil },
		Plan: func(startDir string, options workspace.OpenOptions) (workspace.OpenPlan, error) {
			if startDir != "/repo/main" {
				t.Fatalf("expected start dir /repo/main, got %q", startDir)
			}
			gotOptions = options
			return workspace.OpenPlan{}, nil
		},
		Execute: func(workspace.OpenPlan) error { return nil },
	}}

	exitCode := app.Run([]string{"open"})
	if exitCode != 0 {
		t.Fatalf("expected exit code 0, got %d; stderr %q", exitCode, stderr.String())
	}
	if gotOptions.Target != "" {
		t.Fatalf("expected empty open target, got %q", gotOptions.Target)
	}
}
func TestRunOpenWithDotPlansAndExecutesCurrentWorktree(t *testing.T) {
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	gotOptions := workspace.OpenOptions{}

	app := App{Stdout: &stdout, Stderr: &stderr, Open: OpenDependencies{
		WorkingDir: func() (string, error) { return "/repo/main", nil },
		Plan: func(_ string, options workspace.OpenOptions) (workspace.OpenPlan, error) {
			gotOptions = options
			return workspace.OpenPlan{}, nil
		},
		Execute: func(workspace.OpenPlan) error { return nil },
	}}

	exitCode := app.Run([]string{"open", "."})
	if exitCode != 0 {
		t.Fatalf("expected exit code 0, got %d; stderr %q", exitCode, stderr.String())
	}
	if gotOptions.Target != "." {
		t.Fatalf("expected dot open target, got %q", gotOptions.Target)
	}
}
func TestRunOpenWithNamePassesTargetName(t *testing.T) {
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	gotOptions := workspace.OpenOptions{}

	app := App{Stdout: &stdout, Stderr: &stderr, Open: OpenDependencies{
		WorkingDir: func() (string, error) { return "/repo/main", nil },
		Plan: func(_ string, options workspace.OpenOptions) (workspace.OpenPlan, error) {
			gotOptions = options
			return workspace.OpenPlan{}, nil
		},
		Execute: func(workspace.OpenPlan) error { return nil },
	}}

	exitCode := app.Run([]string{"open", "feature-a"})
	if exitCode != 0 {
		t.Fatalf("expected exit code 0, got %d; stderr %q", exitCode, stderr.String())
	}
	if gotOptions.Target != "feature-a" {
		t.Fatalf("expected target feature-a, got %q", gotOptions.Target)
	}
}
func TestRunOpenRejectsTooManyArgs(t *testing.T) {
	var stdout bytes.Buffer
	var stderr bytes.Buffer

	exitCode := App{Stdout: &stdout, Stderr: &stderr}.Run([]string{"open", "one", "two"})
	if exitCode == 0 {
		t.Fatal("expected non-zero exit code")
	}
	assertContains(t, stderr.String(), "usage: ut open")
}
func TestRunListPlansRendersAndWritesOutput(t *testing.T) {
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	plannedStartDir := ""

	app := App{Stdout: &stdout, Stderr: &stderr, List: ListDependencies{
		WorkingDir: func() (string, error) { return "/repo/main", nil },
		Plan: func(startDir string) (workspace.ListPlan, error) {
			plannedStartDir = startDir
			return workspace.ListPlan{UtreeWorktrees: []workspace.ListWorktree{{Name: "main", Branch: "main", Session: "project:main", SessionExists: true}}}, nil
		},
		Render: func(plan workspace.ListPlan) string { return workspace.RenderList(plan) },
	}}

	exitCode := app.Run([]string{"list"})

	if exitCode != 0 {
		t.Fatalf("expected exit code 0, got %d; stderr %q", exitCode, stderr.String())
	}
	if plannedStartDir != "/repo/main" {
		t.Fatalf("expected planned start dir /repo/main, got %q", plannedStartDir)
	}
	assertContains(t, stdout.String(), "utree worktrees:")
	assertContains(t, stdout.String(), "project:main")
	if stderr.String() != "" {
		t.Fatalf("expected empty stderr, got %q", stderr.String())
	}
}
func TestRunListRejectsArgsAndAllFlag(t *testing.T) {
	for _, args := range [][]string{{"list", "unexpected"}, {"list", "--all"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			var stdout bytes.Buffer
			var stderr bytes.Buffer

			exitCode := App{Stdout: &stdout, Stderr: &stderr}.Run(args)

			if exitCode == 0 {
				t.Fatal("expected non-zero exit code")
			}
			if stdout.String() != "" {
				t.Fatalf("expected empty stdout, got %q", stdout.String())
			}
			assertContains(t, stderr.String(), "usage: ut list")
		})
	}
}
func TestRunListPropagatesProjectDetectionFailure(t *testing.T) {
	var stdout bytes.Buffer
	var stderr bytes.Buffer

	app := App{Stdout: &stdout, Stderr: &stderr, List: ListDependencies{
		WorkingDir: func() (string, error) { return "/repo/main", nil },
		Plan:       func(string) (workspace.ListPlan, error) { return workspace.ListPlan{}, project.ErrNotUtreeProject },
		Render:     func(workspace.ListPlan) string { t.Fatal("did not expect render"); return "" },
	}}

	exitCode := app.Run([]string{"list"})

	if exitCode == 0 {
		t.Fatal("expected non-zero exit code")
	}
	if stdout.String() != "" {
		t.Fatalf("expected empty stdout, got %q", stdout.String())
	}
	assertContains(t, stderr.String(), "list:")
	assertContains(t, stderr.String(), project.ErrNotUtreeProject.Error())
}

func TestRunListMentionsUtreeProjectRootForGitRepositoryFailure(t *testing.T) {
	var stdout bytes.Buffer
	var stderr bytes.Buffer

	app := App{Stdout: &stdout, Stderr: &stderr, List: ListDependencies{
		WorkingDir: func() (string, error) { return "/repo", nil },
		Plan: func(string) (workspace.ListPlan, error) {
			return workspace.ListPlan{}, fmt.Errorf("%w: git rev-parse --show-toplevel failed", project.ErrNotGitRepository)
		},
		Render: func(workspace.ListPlan) string { t.Fatal("did not expect render"); return "" },
	}}

	exitCode := app.Run([]string{"list"})

	if exitCode == 0 {
		t.Fatal("expected non-zero exit code")
	}
	if stdout.String() != "" {
		t.Fatalf("expected empty stdout, got %q", stdout.String())
	}
	assertContains(t, stderr.String(), "list: not inside a git repository or utree project")
	assertContains(t, stderr.String(), "git rev-parse --show-toplevel failed")
}

func TestRunWorkspaceCommandsParseBackendOverride(t *testing.T) {
	t.Run("new", func(t *testing.T) {
		var got workspace.NewOptions
		app := App{Stdout: &bytes.Buffer{}, Stderr: &bytes.Buffer{}, New: NewDependencies{
			WorkingDir: func() (string, error) { return "/repo/main", nil },
			Plan: func(_ string, opts workspace.NewOptions) (workspace.NewPlan, error) {
				got = opts
				return workspace.NewPlan{}, nil
			},
			Execute: func(workspace.NewPlan, io.Reader, io.Writer) (bool, error) { return true, nil },
		}}
		if code := app.Run([]string{"new", "feature-a", "--backend", "herdr", "--task", "implement feature"}); code != 0 {
			t.Fatalf("expected exit 0, got %d", code)
		}
		if got.BackendOverride == nil || *got.BackendOverride != "herdr" {
			t.Fatalf("expected backend override herdr, got %+v", got.BackendOverride)
		}
		if got.Task != "implement feature" {
			t.Fatalf("expected task prompt, got %q", got.Task)
		}
	})

	t.Run("open", func(t *testing.T) {
		var got workspace.OpenOptions
		app := App{Stdout: &bytes.Buffer{}, Stderr: &bytes.Buffer{}, Open: OpenDependencies{
			WorkingDir: func() (string, error) { return "/repo/main", nil },
			Plan: func(_ string, opts workspace.OpenOptions) (workspace.OpenPlan, error) {
				got = opts
				return workspace.OpenPlan{}, nil
			},
			Execute: func(workspace.OpenPlan) error { return nil },
		}}
		if code := app.Run([]string{"open", "feature-a", "--backend", "tmux"}); code != 0 {
			t.Fatalf("expected exit 0, got %d", code)
		}
		if got.Target != "feature-a" || got.BackendOverride == nil || *got.BackendOverride != "tmux" {
			t.Fatalf("unexpected open options: %+v", got)
		}
	})

	t.Run("list", func(t *testing.T) {
		var gotBackend *string
		app := App{Stdout: &bytes.Buffer{}, Stderr: &bytes.Buffer{}, List: ListDependencies{
			WorkingDir: func() (string, error) { return "/repo/main", nil },
			PlanWithOptions: func(_ string, backendOverride *string) (workspace.ListPlan, error) {
				gotBackend = backendOverride
				return workspace.ListPlan{}, nil
			},
			Render: func(workspace.ListPlan) string { return "" },
		}}
		if code := app.Run([]string{"list", "--backend", "herdr"}); code != 0 {
			t.Fatalf("expected exit 0, got %d", code)
		}
		if gotBackend == nil || *gotBackend != "herdr" {
			t.Fatalf("expected list backend override herdr, got %+v", gotBackend)
		}
	})
}
