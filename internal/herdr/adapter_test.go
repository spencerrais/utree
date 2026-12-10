package herdr

import (
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestAdapterListSpacesParsesJSON(t *testing.T) {
	runner := &recordingRunner{output: []byte(`{
  "spaces": [
    {
      "id": "sp1",
      "name": "utree--main",
      "folder": "/home/me/Work/utree/main",
      "machine": null,
      "active": false,
      "tabs": []
    },
    {
      "id": "sp2",
      "name": "utree--feature-a",
      "folder": "/home/me/Work/utree/feature-a",
      "machine": null,
      "active": true,
      "tabs": [
        {
          "id": "tb1",
          "name": "1",
          "active": true,
          "terminals": [{"terminal": "t9", "pane": "p1"}]
        }
      ]
    }
  ]
}`)}
	adapter := Adapter{Run: runner.run}

	spaces, err := adapter.ListSpaces()
	if err != nil {
		t.Fatalf("ListSpaces returned error: %v", err)
	}
	if len(spaces) != 2 {
		t.Fatalf("expected 2 spaces, got %d", len(spaces))
	}
	if spaces[1].ID != "sp2" || spaces[1].Name != "utree--feature-a" || !spaces[1].Active {
		t.Fatalf("unexpected second space: %+v", spaces[1])
	}
	if !spaces[1].ContainsTerminal("t9") || spaces[1].ContainsTerminal("t1") {
		t.Fatalf("unexpected ContainsTerminal behavior for %+v", spaces[1])
	}
	assertCommands(t, runner.commands, []recordedCommand{
		{name: BinaryName, args: []string{"ls"}},
	})
}

func TestMatchSpacePrefersNameThenFolderAndSkipsRemoteSpaces(t *testing.T) {
	spaces := []Space{
		{ID: "sp-remote", Name: "utree--feature-a", Folder: "/repo/feature-a", Machine: "vps"},
		{ID: "sp-folder", Name: "custom-name", Folder: "/repo/feature-b/"},
		{ID: "sp-name", Name: "utree--feature-a", Folder: "/other/path"},
	}

	byName, ok := MatchSpace(spaces, "utree--feature-a", "/repo/feature-b")
	if !ok || byName.ID != "sp-name" {
		t.Fatalf("expected local name match sp-name, got %+v (%v)", byName, ok)
	}

	byFolder, ok := MatchSpace(spaces, "utree--feature-b", "/repo/feature-b")
	if !ok || byFolder.ID != "sp-folder" {
		t.Fatalf("expected local folder match sp-folder, got %+v (%v)", byFolder, ok)
	}

	if _, ok := MatchSpace([]Space{{ID: "sp-remote", Name: "utree--only-remote", Folder: "/repo/only-remote", Machine: "vps"}}, "utree--only-remote", "/repo/only-remote"); ok {
		t.Fatal("expected remote space to be skipped")
	}
}

func TestAdapterNewSpaceConstructsCommands(t *testing.T) {
	t.Run("focused with argv and changes panel", func(t *testing.T) {
		runner := &recordingRunner{output: []byte(`{"space":"sp1"}`)}
		adapter := Adapter{Run: runner.run}

		err := adapter.NewSpace(NewSpaceOptions{
			Name:             "utree--feature-a",
			Folder:           "/repo/feature-a",
			Argv:             []string{"agy"},
			Focus:            true,
			OpenChangesPanel: true,
		})
		if err != nil {
			t.Fatalf("NewSpace returned error: %v", err)
		}

		assertCommands(t, runner.commands, []recordedCommand{
			{name: BinaryName, args: []string{"do", "space.new", "--name", "utree--feature-a", "--folder", "/repo/feature-a", "--argv", `["agy"]`}},
			{name: BinaryName, args: []string{"do", "layout.select", "--stack", "panel-body", "--child", "changes"}},
			{name: BinaryName, args: []string{"do", "layout.show", "--id", "panel"}},
		})
	})

	t.Run("detached without argv and without panel", func(t *testing.T) {
		runner := &recordingRunner{output: []byte(`{"space":"sp2"}`)}
		adapter := Adapter{Run: runner.run}

		err := adapter.NewSpace(NewSpaceOptions{
			Name:             "utree--feature-b",
			Folder:           "/repo/feature-b",
			Focus:            false,
			OpenChangesPanel: false,
		})
		if err != nil {
			t.Fatalf("NewSpace returned error: %v", err)
		}

		assertCommands(t, runner.commands, []recordedCommand{
			{name: BinaryName, args: []string{"do", "space.new", "--name", "utree--feature-b", "--folder", "/repo/feature-b", "--focus", "false"}},
		})
	})
}

func TestAdapterSelectAndCloseSpace(t *testing.T) {
	runner := &recordingRunner{output: []byte(`{}`)}
	adapter := Adapter{Run: runner.run}

	if err := adapter.SelectSpace("sp123"); err != nil {
		t.Fatalf("SelectSpace returned error: %v", err)
	}
	if err := adapter.CloseSpace("sp123"); err != nil {
		t.Fatalf("CloseSpace returned error: %v", err)
	}

	assertCommands(t, runner.commands, []recordedCommand{
		{name: BinaryName, args: []string{"do", "space.select", "--id", "sp123"}},
		{name: BinaryName, args: []string{"do", "space.close", "--id", "sp123", "--confirmed", "true"}},
	})
}

func TestAdapterStatusAndIsRunning(t *testing.T) {
	okRunner := &recordingRunner{output: []byte(`{"space":"sp1","tab":"tb1","focused_pane":"p1","layout":"main"}`)}
	okAdapter := Adapter{Run: okRunner.run}

	status, err := okAdapter.Status()
	if err != nil {
		t.Fatalf("Status returned error: %v", err)
	}
	if status.Space != "sp1" || status.Layout != "main" {
		t.Fatalf("unexpected status: %+v", status)
	}
	if !okAdapter.IsRunning() {
		t.Fatal("expected IsRunning to be true")
	}

	failRunner := &recordingRunner{output: []byte(`{"error":"no window"}`), err: errors.New("exit status 1")}
	failAdapter := Adapter{Run: failRunner.run}
	if failAdapter.IsRunning() {
		t.Fatal("expected IsRunning to be false on error")
	}
	if _, err := failAdapter.Status(); err == nil || !strings.Contains(err.Error(), "no window") {
		t.Fatalf("expected error output in status failure, got %v", err)
	}
}

func TestSocketPathAndInsideHerdrHelpers(t *testing.T) {
	if got := SocketPathForEnv("/custom/herdr", "/home/me"); got != filepath.Join("/custom/herdr", "herdr-app.sock") {
		t.Fatalf("unexpected custom socket path: %q", got)
	}
	if got := SocketPathForEnv("", "/home/me"); got != filepath.Join("/home/me", ".config", "herdr-app", "herdr-app.sock") {
		t.Fatalf("unexpected default socket path: %q", got)
	}
	if IsInsideHerdr("", "") {
		t.Fatal("expected outside herdr when env vars empty")
	}
	if !IsInsideHerdr("t9", "") || !IsInsideHerdr("", "/run/user/1000/herdr-core/default.sock") {
		t.Fatal("expected inside herdr when either HC env var is set")
	}
}

type recordedCommand struct {
	name string
	args []string
}

type recordingRunner struct {
	commands []recordedCommand
	output   []byte
	err      error
}

func (r *recordingRunner) run(name string, args ...string) ([]byte, error) {
	r.commands = append(r.commands, recordedCommand{name: name, args: append([]string(nil), args...)})
	return r.output, r.err
}

func assertCommands(t *testing.T, got []recordedCommand, want []recordedCommand) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("expected commands %#v, got %#v", want, got)
	}
}
