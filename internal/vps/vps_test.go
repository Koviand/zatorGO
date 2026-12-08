package vps

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestParsePanel(t *testing.T) {
	tests := []struct {
		in   string
		want Panel
		ok   bool
	}{
		{"3xui", Panel3xUI, true},
		{"3X-UI", Panel3xUI, true},
		{"MARZBAN", PanelMarzban, true},
		{"wg", PanelWireGuard, true},
		{"WIREGUARD", PanelWireGuard, true},
		{"3PROXY", Panel3proxy, true},
		{"", "", false},
		{"unknown", "", false},
	}
	for _, tt := range tests {
		got, ok := ParsePanel(tt.in)
		if got != tt.want || ok != tt.ok {
			t.Errorf("ParsePanel(%q) = %q,%v; want %q,%v", tt.in, got, ok, tt.want, tt.ok)
		}
	}
}

func TestPanelValid(t *testing.T) {
	for _, p := range AllPanels {
		if !p.Valid() {
			t.Errorf("Panel(%q).Valid() = false", p)
		}
	}
	if Panel("bogus").Valid() {
		t.Error("Panel(bogus).Valid() = true")
	}
}

func TestLoadSaveState(t *testing.T) {
	root := t.TempDir()
	_ = os.MkdirAll(filepath.Join(root, "state"), 0o755)

	// Empty state
	st, err := LoadState(root)
	if err != nil {
		t.Fatal(err)
	}
	if st.Installed == nil {
		t.Fatal("Installed map nil")
	}
	if len(st.Installed) != 0 {
		t.Fatalf("expected 0, got %d", len(st.Installed))
	}

	// Write and read back
	st.Installed["3xui"] = &InstallResult{
		Panel:     Panel3xUI,
		Installed: "2026-01-01T00:00:00Z",
		Success:   true,
	}
	if err := SaveState(root, st); err != nil {
		t.Fatal(err)
	}

	st2, err := LoadState(root)
	if err != nil {
		t.Fatal(err)
	}
	res, ok := st2.Installed["3xui"]
	if !ok {
		t.Fatal("3xui not in state")
	}
	if res.Panel != Panel3xUI || !res.Success {
		t.Errorf("res = %+v", res)
	}
}

func TestSkipPrompt(t *testing.T) {
	root := t.TempDir()

	if SkipPromptExists(root) {
		t.Error("skip should not exist")
	}
	if err := WriteSkipPrompt(root); err != nil {
		t.Fatal(err)
	}
	if !SkipPromptExists(root) {
		t.Error("skip should exist")
	}
	if err := RemoveSkipPrompt(root); err != nil {
		t.Fatal(err)
	}
	if SkipPromptExists(root) {
		t.Error("skip should be gone")
	}
	// Double remove
	if err := RemoveSkipPrompt(root); err != nil {
		t.Fatal(err)
	}
}

func TestGetStatus(t *testing.T) {
	root := t.TempDir()
	_ = os.MkdirAll(filepath.Join(root, "state"), 0o755)

	st, _ := LoadState(root)
	st.Installed["3xui"] = &InstallResult{
		Panel:     Panel3xUI,
		Installed: "2026-01-01T00:00:00Z",
		Success:   true,
	}
	_ = SaveState(root, st)

	status, err := GetStatus(root, "VPS")
	if err != nil {
		t.Fatal(err)
	}
	if len(status.Panels) != len(PanelInfos) {
		t.Fatalf("expected %d panels, got %d", len(PanelInfos), len(status.Panels))
	}
	var found3xui bool
	for _, ps := range status.Panels {
		if ps.ID == Panel3xUI {
			found3xui = true
			if !ps.Installed || !ps.Success {
				t.Error("3xui should be installed+success")
			}
		}
	}
	if !found3xui {
		t.Error("3xui not found in status")
	}
	if status.Platform != "VPS" {
		t.Errorf("platform = %q", status.Platform)
	}
}

func TestPanelScript(t *testing.T) {
	for _, p := range AllPanels {
		s, err := panelScript(p)
		if err != nil {
			t.Errorf("panelScript(%q): %v", p, err)
			continue
		}
		if len(s) == 0 {
			t.Errorf("panelScript(%q) empty", p)
		}
	}
	if _, err := panelScript("bogus"); err == nil {
		t.Error("panelScript(bogus) should error")
	}
}

func TestTruncate(t *testing.T) {
	if truncate("hello", 10) != "hello" {
		t.Error("short string")
	}
	long := string(make([]byte, 100))
	got := truncate(long, 50)
	if len(got) > 70 {
		t.Errorf("truncated too long: %d", len(got))
	}
}

func TestStatePath(t *testing.T) {
	p := StatePath("/opt/zator")
	if filepath.Base(p) != "vps.json" {
		t.Errorf("StatePath = %q", p)
	}
	if filepath.Base(filepath.Dir(p)) != "state" {
		t.Errorf("dir = %q", filepath.Dir(p))
	}
}

func TestJSONRoundTrip(t *testing.T) {
	st := State{
		Installed: map[string]*InstallResult{
			"3xui": {Panel: Panel3xUI, Installed: "2026-01-01T00:00:00Z", Success: true},
		},
		SkipPrompt: true,
	}
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	var st2 State
	if err := json.Unmarshal(data, &st2); err != nil {
		t.Fatal(err)
	}
	if !st2.SkipPrompt {
		t.Error("SkipPrompt lost")
	}
	if len(st2.Installed) != 1 {
		t.Error("Installed lost")
	}
}

func TestInstallMock(t *testing.T) {
	root := t.TempDir()
	_ = os.MkdirAll(filepath.Join(root, "state"), 0o755)

	in := NewInstaller(root)
	in.Runner = func(ctx context.Context, name string, args ...string) *exec.Cmd {
		return exec.CommandContext(ctx, "bash", []string{"-c", `echo "mock install"`}...)
	}

	res, err := in.Install(context.Background(), Panel3xUI)
	if err != nil {
		t.Fatalf("Install: %v", err)
	}
	if !res.Success {
		t.Errorf("Success = false, err = %s", res.Err)
	}

	st, _ := LoadState(root)
	if _, ok := st.Installed["3xui"]; !ok {
		t.Error("3xui not saved in state")
	}
}

func TestUninstallMock(t *testing.T) {
	root := t.TempDir()
	_ = os.MkdirAll(filepath.Join(root, "state"), 0o755)

	in := NewInstaller(root)
	in.Runner = func(ctx context.Context, name string, args ...string) *exec.Cmd {
		return exec.CommandContext(ctx, "bash", []string{"-c", `echo "mock uninstall"`}...)
	}

	err := in.Uninstall(context.Background(), Panel3xUI)
	if err != nil {
		t.Fatalf("Uninstall: %v", err)
	}
}
