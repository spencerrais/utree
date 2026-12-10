package workspace

import (
	"errors"
	"io"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/spencerrais/utree/internal/config"
	"github.com/spencerrais/utree/internal/git"
	"github.com/spencerrais/utree/internal/herdr"
	"github.com/spencerrais/utree/internal/project"
)

func TestResolveBackendHonorsExplicitValuesAndAutoDetection(t *testing.T) {
	herdrLive := BackendProbe{
		CheckCommand:     func(name string) bool { return name == herdr.BinaryName },
		TMUX:             func() string { return "" },
		HCTerminalID:     func() string { return "t9" },
		HCTerminalSocket: func() string { return "/run/user/1000/herdr-core/default.sock" },
		HerdrSocketPath:  func() string { return "/home/me/.config/herdr-app/herdr-app.sock" },
		PathExists:       func(string) bool { return true },
		HerdrRunning:     func() bool { return true },
	}

	if got := ResolveBackend(config.BackendTmux, herdrLive); got != config.BackendTmux {
		t.Fatalf("expected explicit tmux, got %q", got)
	}
	if got := ResolveBackend(config.BackendHerdr, BackendProbe{
		CheckCommand: func(string) bool { return false },
		TMUX:         func() string { return "/tmp/tmux" },
	}); got != config.BackendHerdr {
		t.Fatalf("expected explicit herdr, got %q", got)
	}
	if got := ResolveBackend(config.BackendAuto, herdrLive); got != config.BackendHerdr {
		t.Fatalf("expected auto to detect live herdr, got %q", got)
	}

	// Auto outside tmux with live Herdr socket picks herdr.
	externalWithHerdr := herdrLive
	externalWithHerdr.HCTerminalID = func() string { return "" }
	externalWithHerdr.HCTerminalSocket = func() string { return "" }
	if got := ResolveBackend(config.BackendAuto, externalWithHerdr); got != config.BackendHerdr {
		t.Fatalf("expected auto with live herdr socket to pick herdr, got %q", got)
	}

	// Auto inside tmux (not inside herdr) picks tmux even if herdr socket exists.
	insideTmux := externalWithHerdr
	insideTmux.TMUX = func() string { return "/tmp/tmux-1000/default,123,0" }
	if got := ResolveBackend(config.BackendAuto, insideTmux); got != config.BackendTmux {
		t.Fatalf("expected auto inside tmux to pick tmux, got %q", got)
	}

	// Auto falls back to tmux when herdr socket is missing (without calling HerdrRunning).
	noSocket := herdrLive
	noSocket.PathExists = func(string) bool { return false }
	noSocket.HerdrRunning = func() bool { t.Fatal("did not expect HerdrRunning check without socket"); return false }
	if got := ResolveBackend(config.BackendAuto, noSocket); got != config.BackendTmux {
		t.Fatalf("expected auto without socket to fall back to tmux, got %q", got)
	}

	// Auto falls back to tmux when socket is stale (HerdrRunning == false).
	staleSocket := herdrLive
	staleSocket.HerdrRunning = func() bool { return false }
	if got := ResolveBackend(config.BackendAuto, staleSocket); got != config.BackendTmux {
		t.Fatalf("expected auto with stale socket to fall back to tmux, got %q", got)
	}
}

func TestExecuteNewHerdrCreatesWorktreeCopiesEnvAndOpensSpace(t *testing.T) {
	cfg := config.Default()
	cfg.Workspace.Backend = config.BackendHerdr
	cfg.Herdr.Argv = []string{"agy"}
	cfg.Herdr.OpenChangesPanel = true

	plan := NewPlan{
		Project:             project.Project{Root: "/repo", GitRoot: "/repo/main"},
		WorktreeName:        "feature-a",
		BranchName:          "feature-a",
		TargetPath:          "/repo/feature-a",
		DefaultBranch:       "main",
		CurrentBranch:       "main",
		StartPoint:          "main",
		Task:                "build feature a",
		HasEnvFile:          true,
		EnvFilePath:         "/repo/main/.env",
		EnvFileWorktreeName: "main",
		Backend:             config.BackendHerdr,
		Config:              cfg,
	}
	client := &fakeHerdrClient{}
	deps := &fakeHerdrNewExecuteDeps{client: client}

	executed, err := ExecuteNew(plan, deps, strings.NewReader("yes\n"), io.Discard)
	if err != nil {
		t.Fatalf("ExecuteNew returned error: %v", err)
	}
	if !executed {
		t.Fatal("expected execution")
	}

	wantCalls := []string{
		"herdr-find:feature-a:/repo/feature-a",
		"git:/repo/main:/repo/feature-a:feature-a:main",
		"copy:/repo/main/.env:/repo/feature-a/.env",
		"herdr-new:feature-a:/repo/feature-a:focus=true:panel=true:argv=agy:task=build feature a",
	}
	if !reflect.DeepEqual(deps.calls, wantCalls) {
		t.Fatalf("expected calls %v, got %v", wantCalls, deps.calls)
	}
}

func TestHerdrAutoSpaceNameKeepsPrefixForDefaultBranchAndUsesWorktreeNameForFeature(t *testing.T) {
	cfg := config.Default()

	mainName, err := renderHerdrSpaceName("/home/me/Work/utree", "auto", "main", "main", "main", cfg)
	if err != nil {
		t.Fatalf("renderHerdrSpaceName returned error: %v", err)
	}
	if mainName != "utree--main" {
		t.Fatalf("expected default branch space name utree--main, got %q", mainName)
	}

	featureName, err := renderHerdrSpaceName("/home/me/Work/utree", "auto", "herdr-backend", "herdr-backend", "main", cfg)
	if err != nil {
		t.Fatalf("renderHerdrSpaceName returned error: %v", err)
	}
	if featureName != "herdr-backend" {
		t.Fatalf("expected feature worktree space name herdr-backend, got %q", featureName)
	}

	// Explicit herdr.name_template overrides auto rule.
	cfg.Herdr.NameTemplate = "{project}--{worktree}"
	explicitName, err := renderHerdrSpaceName("/home/me/Work/utree", "auto", "herdr-backend", "herdr-backend", "main", cfg)
	if err != nil {
		t.Fatalf("renderHerdrSpaceName returned error: %v", err)
	}
	if explicitName != "utree--herdr-backend" {
		t.Fatalf("expected explicit template utree--herdr-backend, got %q", explicitName)
	}
}

func TestPlanNewRejectsTaskFlagOnTmuxBackend(t *testing.T) {
	projectRoot, gitRoot := newWorkspaceProject(t, "main")
	deps := fakePlanDeps(projectRoot, gitRoot, "main", "main")
	deps.ResolveBackend = func(string) string { return config.BackendTmux }

	_, err := PlanNew(gitRoot, NewOptions{WorktreeName: "feature-a", Task: "do thing"}, deps)
	if err == nil || !strings.Contains(err.Error(), "--task") {
		t.Fatalf("expected --task error under tmux backend, got %v", err)
	}
}

func TestExecuteNewHerdrDetachPassesFocusFalse(t *testing.T) {
	cfg := config.Default()
	cfg.Herdr.OpenChangesPanel = true

	plan := NewPlan{
		Project:       project.Project{Root: "/repo", GitRoot: "/repo/main"},
		WorktreeName:  "feature-b",
		BranchName:    "feature-b",
		TargetPath:    "/repo/feature-b",
		DefaultBranch: "main",
		CurrentBranch: "main",
		StartPoint:    "main",
		Detach:        true,
		Backend:       config.BackendHerdr,
		Config:        cfg,
	}
	client := &fakeHerdrClient{}
	deps := &fakeHerdrNewExecuteDeps{client: client}

	executed, err := ExecuteNew(plan, deps, nil, io.Discard)
	if err != nil {
		t.Fatalf("ExecuteNew returned error: %v", err)
	}
	if !executed {
		t.Fatal("expected execution")
	}
	if client.lastNewOpts.Focus {
		t.Fatal("expected Focus=false when Detach is set")
	}
	if !client.lastNewOpts.OpenChangesPanel {
		t.Fatal("expected OpenChangesPanel=true when configured")
	}
}

func TestExecuteNewHerdrRejectsExistingSpaceBeforeCreatingWorktree(t *testing.T) {
	plan := NewPlan{
		Project:      project.Project{Root: "/repo", GitRoot: "/repo/main"},
		WorktreeName: "feature-a",
		BranchName:   "feature-a",
		TargetPath:   "/repo/feature-a",
		StartPoint:   "main",
		Backend:      config.BackendHerdr,
		Config:       config.Default(),
	}
	client := &fakeHerdrClient{
		foundSpace: herdr.Space{ID: "sp1", Name: "repo--feature-a", Folder: "/repo/feature-a"},
		found:      true,
	}
	deps := &fakeHerdrNewExecuteDeps{client: client}

	_, err := ExecuteNew(plan, deps, nil, io.Discard)
	if err == nil {
		t.Fatal("expected existing herdr space error")
	}
	assertContains(t, err.Error(), "herdr space already exists")
	if deps.gitCalls != 0 {
		t.Fatalf("expected no git worktree creation, got %d", deps.gitCalls)
	}
}

func TestExecuteNewHerdrReportsCreatedWorktreeOnOpenError(t *testing.T) {
	plan := NewPlan{
		Project:      project.Project{Root: "/repo", GitRoot: "/repo/main"},
		WorktreeName: "feature-a",
		BranchName:   "feature-a",
		TargetPath:   "/repo/feature-a",
		StartPoint:   "main",
		Backend:      config.BackendHerdr,
		Config:       config.Default(),
	}
	client := &fakeHerdrClient{newErr: errors.New("window closed")}
	deps := &fakeHerdrNewExecuteDeps{client: client}

	_, err := ExecuteNew(plan, deps, nil, io.Discard)
	if err == nil {
		t.Fatal("expected herdr open error")
	}
	assertContains(t, err.Error(), "worktree created at /repo/feature-a but herdr open failed")
}

func TestExecuteOpenHerdrSelectsExistingSpaceOrCreatesNewSpace(t *testing.T) {
	t.Run("selects existing space", func(t *testing.T) {
		plan := OpenPlan{
			SessionName:  "repo--feature-a",
			WorktreePath: "/repo/feature-a",
			Backend:      config.BackendHerdr,
			Config:       config.Default(),
		}
		client := &fakeHerdrClient{
			foundSpace: herdr.Space{ID: "sp99", Name: "repo--feature-a", Folder: "/repo/feature-a"},
			found:      true,
		}
		deps := DefaultOpenExecutionDependencies{Herdr: client}

		if err := ExecuteOpen(plan, deps); err != nil {
			t.Fatalf("ExecuteOpen returned error: %v", err)
		}
		want := []string{"herdr-find:repo--feature-a:/repo/feature-a", "herdr-select:sp99"}
		if !reflect.DeepEqual(client.calls, want) {
			t.Fatalf("expected calls %v, got %v", want, client.calls)
		}
	})

	t.Run("creates new space when missing", func(t *testing.T) {
		cfg := config.Default()
		cfg.Herdr.Argv = []string{"agy"}
		cfg.Herdr.OpenChangesPanel = true
		plan := OpenPlan{
			SessionName:  "repo--feature-a",
			WorktreePath: "/repo/feature-a",
			Backend:      config.BackendHerdr,
			Config:       cfg,
		}
		client := &fakeHerdrClient{}
		deps := DefaultOpenExecutionDependencies{Herdr: client}

		if err := ExecuteOpen(plan, deps); err != nil {
			t.Fatalf("ExecuteOpen returned error: %v", err)
		}
		want := []string{
			"herdr-find:repo--feature-a:/repo/feature-a",
			"herdr-new:repo--feature-a:/repo/feature-a:focus=true:panel=true:argv=agy:task=",
		}
		if !reflect.DeepEqual(client.calls, want) {
			t.Fatalf("expected calls %v, got %v", want, client.calls)
		}
	})
}

func TestExecuteRemoveHerdrClosesSpaceBeforeRemovingWorktreeAndBranch(t *testing.T) {
	plan := fakeRemovePlan(SafetyCleanMerged)
	plan.Backend = config.BackendHerdr
	client := &fakeHerdrClient{
		foundSpace: herdr.Space{ID: "sp7", Name: "project:feature-a", Folder: "/repo/feature-a"},
		found:      true,
	}
	deps := &fakeHerdrRemoveExecuteDeps{client: client, hcTermID: "t1"}

	removed, err := ExecuteRemove(plan, deps, strings.NewReader("yes\n"), io.Discard)
	if err != nil {
		t.Fatalf("ExecuteRemove returned error: %v", err)
	}
	if !removed {
		t.Fatal("expected removal")
	}

	want := []string{
		"herdr-find:project:feature-a:/repo/feature-a",
		"herdr-close:sp7",
		"worktree-remove:/repo/feature-a",
		"branch-delete:feature-a",
	}
	if !reflect.DeepEqual(deps.calls, want) {
		t.Fatalf("expected calls %v, got %v", want, deps.calls)
	}
}

func TestExecuteRemoveHerdrDefersSpaceCloseWhenRunningInsideTargetSpace(t *testing.T) {
	plan := fakeRemovePlan(SafetyCleanMerged)
	plan.Backend = config.BackendHerdr
	client := &fakeHerdrClient{
		foundSpace: herdr.Space{
			ID:     "sp7",
			Name:   "project:feature-a",
			Folder: "/repo/feature-a",
			Tabs:   []herdr.Tab{{ID: "tb1", Terminals: []herdr.Terminal{{Terminal: "t9"}}}},
		},
		found: true,
	}
	deps := &fakeHerdrRemoveExecuteDeps{client: client, hcTermID: "t9"}

	removed, err := ExecuteRemove(plan, deps, strings.NewReader("yes\n"), io.Discard)
	if err != nil {
		t.Fatalf("ExecuteRemove returned error: %v", err)
	}
	if !removed {
		t.Fatal("expected removal")
	}

	want := []string{
		"herdr-find:project:feature-a:/repo/feature-a",
		"worktree-remove:/repo/feature-a",
		"branch-delete:feature-a",
		"herdr-close:sp7",
	}
	if !reflect.DeepEqual(deps.calls, want) {
		t.Fatalf("expected calls %v, got %v", want, deps.calls)
	}
}

func TestExecuteRemoveHerdrSkipsMissingSpaceAndRemovesWorktree(t *testing.T) {
	plan := fakeRemovePlan(SafetyCleanMerged)
	plan.Backend = config.BackendHerdr
	client := &fakeHerdrClient{found: false}
	deps := &fakeHerdrRemoveExecuteDeps{client: client}

	removed, err := ExecuteRemove(plan, deps, strings.NewReader("yes\n"), io.Discard)
	if err != nil {
		t.Fatalf("ExecuteRemove returned error: %v", err)
	}
	if !removed {
		t.Fatal("expected removal")
	}

	want := []string{
		"herdr-find:project:feature-a:/repo/feature-a",
		"worktree-remove:/repo/feature-a",
		"branch-delete:feature-a",
	}
	if !reflect.DeepEqual(deps.calls, want) {
		t.Fatalf("expected calls %v, got %v", want, deps.calls)
	}
}

func TestPlanListWithHerdrMatchesSpacesByNameOrFolderAndRendersSpaceHeader(t *testing.T) {
	projectRoot, gitRoot := newWorkspaceProject(t, "main")
	featurePath := filepath.Join(projectRoot, "feature-a")
	mainPath := filepath.Join(projectRoot, "main")

	plan, err := PlanList(gitRoot, ListDependencies{
		DetectProject:  fakeListProjectDetector(projectRoot, gitRoot),
		LoadConfig:     func(string, config.Overrides) (config.Config, error) { return config.Default(), nil },
		ResolveBackend: func(string) string { return config.BackendHerdr },
		Worktrees: func(string) ([]git.Worktree, error) {
			return []git.Worktree{
				{Path: mainPath, Name: "main", Branch: "main"},
				{Path: featurePath, Name: "feature-a", Branch: "feature-a"},
			}, nil
		},
		ListSpaces: func() ([]herdr.Space, error) {
			return []herdr.Space{
				{ID: "sp1", Name: "custom-main", Folder: mainPath},
			}, nil
		},
		HasSession: func(string) (bool, error) {
			t.Fatal("did not expect tmux HasSession call under herdr backend")
			return false, nil
		},
	})
	if err != nil {
		t.Fatalf("PlanList returned error: %v", err)
	}

	if plan.Backend != config.BackendHerdr {
		t.Fatalf("expected herdr backend, got %q", plan.Backend)
	}
	if !plan.UtreeWorktrees[0].SessionExists || plan.UtreeWorktrees[0].Session != "custom-main" {
		t.Fatalf("unexpected main row: %+v", plan.UtreeWorktrees[0])
	}
	if plan.UtreeWorktrees[1].SessionExists {
		t.Fatalf("expected missing space for feature-a, got %+v", plan.UtreeWorktrees[1])
	}

	output := RenderList(plan)
	assertContains(t, output, "SPACE")
	assertContains(t, output, "custom-main")
}

type fakeHerdrClient struct {
	calls       []string
	sink        *[]string
	spaces      []herdr.Space
	foundSpace  herdr.Space
	found       bool
	findErr     error
	newErr      error
	selectErr   error
	closeErr    error
	lastNewOpts herdr.NewSpaceOptions
}

func (f *fakeHerdrClient) record(call string) {
	f.calls = append(f.calls, call)
	if f.sink != nil {
		*f.sink = append(*f.sink, call)
	}
}

func (f *fakeHerdrClient) ListSpaces() ([]herdr.Space, error) {
	f.record("herdr-ls")
	return f.spaces, f.findErr
}

func (f *fakeHerdrClient) FindSpace(name string, folder string) (herdr.Space, bool, error) {
	f.record("herdr-find:" + name + ":" + folder)
	return f.foundSpace, f.found, f.findErr
}

func (f *fakeHerdrClient) NewSpace(opts herdr.NewSpaceOptions) error {
	f.lastNewOpts = opts
	f.record("herdr-new:" + opts.Name + ":" + opts.Folder + ":focus=" + boolString(opts.Focus) + ":panel=" + boolString(opts.OpenChangesPanel) + ":argv=" + strings.Join(opts.Argv, ",") + ":task=" + opts.Task)
	return f.newErr
}

func (f *fakeHerdrClient) SelectSpace(id string) error {
	f.record("herdr-select:" + id)
	return f.selectErr
}

func (f *fakeHerdrClient) CloseSpace(id string) error {
	f.record("herdr-close:" + id)
	return f.closeErr
}

type fakeHerdrNewExecuteDeps struct {
	fakeExecuteDeps
	client *fakeHerdrClient
}

func (f *fakeHerdrNewExecuteDeps) HerdrClient() HerdrClient {
	f.client.sink = &f.calls
	return f.client
}

type fakeHerdrRemoveExecuteDeps struct {
	fakeRemoveExecuteDeps
	client   *fakeHerdrClient
	hcTermID string
}

func (f *fakeHerdrRemoveExecuteDeps) HerdrClient() HerdrClient {
	f.client.sink = &f.calls
	return f.client
}

func (f *fakeHerdrRemoveExecuteDeps) HCTerminalID() string {
	return f.hcTermID
}
