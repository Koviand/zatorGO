// vps — установка и управление VPS-панелями для туннелирования.
// Референс: get_panel(), webui_submenu() в z2r.sh.
package vps

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Panel — тип VPS-панели.
type Panel string

const (
	Panel3xUI      Panel = "3xui"
	PanelMarzban   Panel = "marzban"
	PanelWireGuard Panel = "wg"
	Panel3proxy    Panel = "3proxy"
)

// AllPanels — все известные панели.
var AllPanels = []Panel{Panel3xUI, PanelMarzban, PanelWireGuard, Panel3proxy}

// String — строковое представление.
func (p Panel) String() string { return string(p) }

// Valid — проверяет что панель известна.
func (p Panel) Valid() bool {
	for _, ap := range AllPanels {
		if p == ap {
			return true
		}
	}
	return false
}

// ParsePanel парсит строку в Panel.
func ParsePanel(s string) (Panel, bool) {
	up := strings.ToUpper(strings.TrimSpace(s))
	up = strings.ReplaceAll(up, "-", "")
	switch up {
	case "3XUI":
		return Panel3xUI, true
	case "MARZBAN":
		return PanelMarzban, true
	case "WG", "WIREGUARD":
		return PanelWireGuard, true
	case "3PROXY":
		return Panel3proxy, true
	}
	return "", false
}

// PanelInfo — метаданные панели для отображения.
type PanelInfo struct {
	ID          Panel  `json:"id"`
	Name        string `json:"name"`
	URL         string `json:"url"`
	Installed   bool   `json:"installed"`
	InstalledAt string `json:"installed_at,omitempty"`
	Success     bool   `json:"success,omitempty"`
	Error       string `json:"error,omitempty"`
}

// PanelInfos — метаданные всех панелей.
var PanelInfos = []PanelInfo{
	{Panel3xUI, "3x-ui", "https://github.com/mhsanaei/3x-ui", false, "", false, ""},
	{PanelMarzban, "Marzban", "https://github.com/Gozargah/Marzban-scripts", false, "", false, ""},
	{PanelWireGuard, "WireGuard", "https://github.com/angristan/wireguard-install", false, "", false, ""},
	{Panel3proxy, "3proxy", "https://github.com/SnoyIatk/3proxy", false, "", false, ""},
}

// InstallResult — результат установки панели.
type InstallResult struct {
	Panel     Panel  `json:"panel"`
	Installed string `json:"installed_at"`
	Success   bool   `json:"success"`
	Output    string `json:"output,omitempty"`
	Err       string `json:"error,omitempty"`
}

// State — состояние установленных панелей.
type State struct {
	Installed  map[string]*InstallResult `json:"installed,omitempty"`
	SkipPrompt bool                      `json:"skip_prompt,omitempty"`
}

// Status — агрегированный статус для отображения.
type Status struct {
	Panels     []PanelInfo `json:"panels"`
	SkipPrompt bool        `json:"skip_prompt"`
	Platform   string      `json:"platform"`
}

// StatePath — путь к файлу состояния.
func StatePath(zatorRoot string) string {
	return filepath.Join(zatorRoot, "state", "vps.json")
}

// LoadState — загружает состояние из файла.
func LoadState(zatorRoot string) (*State, error) {
	data, err := os.ReadFile(StatePath(zatorRoot))
	if err != nil {
		if os.IsNotExist(err) {
			return &State{Installed: map[string]*InstallResult{}}, nil
		}
		return nil, err
	}
	var st State
	if err := json.Unmarshal(data, &st); err != nil {
		return nil, err
	}
	if st.Installed == nil {
		st.Installed = map[string]*InstallResult{}
	}
	return &st, nil
}

// SaveState — сохраняет состояние.
func SaveState(zatorRoot string, st *State) error {
	path := StatePath(zatorRoot)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func skipPromptPath(zatorRoot string) string {
	return filepath.Join(zatorRoot, ".skip-tunnel-install-prompt")
}

// SkipPromptExists — проверяет есть ли skip-файл.
func SkipPromptExists(zatorRoot string) bool {
	_, err := os.Stat(skipPromptPath(zatorRoot))
	return err == nil
}

// WriteSkipPrompt — создаёт skip-файл.
func WriteSkipPrompt(zatorRoot string) error {
	return os.WriteFile(skipPromptPath(zatorRoot), []byte("1\n"), 0o644)
}

// RemoveSkipPrompt — удаляет skip-файл.
func RemoveSkipPrompt(zatorRoot string) error {
	err := os.Remove(skipPromptPath(zatorRoot))
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

// GetStatus — возвращает статус всех панелей.
func GetStatus(zatorRoot, platform string) (*Status, error) {
	st, err := LoadState(zatorRoot)
	if err != nil {
		return nil, err
	}
	skip := SkipPromptExists(zatorRoot)

	panels := make([]PanelInfo, len(PanelInfos))
	copy(panels, PanelInfos)

	for i := range panels {
		if res, ok := st.Installed[panels[i].ID.String()]; ok {
			panels[i].Installed = true
			panels[i].InstalledAt = res.Installed
			panels[i].Success = res.Success
			panels[i].Error = res.Err
		}
	}

	return &Status{
		Panels:     panels,
		SkipPrompt: skip,
		Platform:   platform,
	}, nil
}

// Installer — устанавливает/удаляет VPS-панели.
type Installer struct {
	zatorRoot string
	log       func(format string, args ...any)
	Runner    func(ctx context.Context, name string, args ...string) *exec.Cmd
}

// NewInstaller — создаёт Installer.
func NewInstaller(zatorRoot string) *Installer {
	return &Installer{zatorRoot: zatorRoot}
}

// SetLog — устанавливает логгер.
func (in *Installer) SetLog(fn func(format string, args ...any)) {
	in.log = fn
}

func (in *Installer) logf(format string, args ...any) {
	if in.log != nil {
		in.log(format, args...)
	}
}

func (in *Installer) command(ctx context.Context, name string, args ...string) *exec.Cmd {
	if in.Runner != nil {
		return in.Runner(ctx, name, args...)
	}
	return exec.CommandContext(ctx, name, args...)
}

// Install — устанавливает панель.
func (in *Installer) Install(ctx context.Context, panel Panel) (*InstallResult, error) {
	script, err := panelScript(panel)
	if err != nil {
		return nil, err
	}

	in.logf("установка панели %s...", panel)
	cmd := in.command(ctx, "bash", "-c", script)
	var out strings.Builder
	cmd.Stdout = &out
	cmd.Stderr = &out

	err = cmd.Run()
	res := &InstallResult{
		Panel:     panel,
		Installed: time.Now().UTC().Format(time.RFC3339),
		Success:   err == nil,
		Output:    truncate(out.String(), 64*1024),
	}
	if err != nil {
		res.Err = err.Error()
	}

	st, err := LoadState(in.zatorRoot)
	if err != nil {
		st = &State{Installed: map[string]*InstallResult{}}
	}
	st.Installed[panel.String()] = res
	if err := SaveState(in.zatorRoot, st); err != nil {
		in.logf("сохранение state: %v", err)
	}

	return res, err
}

// Uninstall — удаляет панель.
func (in *Installer) Uninstall(ctx context.Context, panel Panel) error {
	script, err := uninstallScript(panel)
	if err != nil {
		return err
	}
	cmd := in.command(ctx, "bash", "-c", script)
	out, err := cmd.CombinedOutput()
	in.logf("uninstall %s: %s", panel, strings.TrimSpace(string(out)))
	return err
}

func panelScript(panel Panel) (string, error) {
	switch panel {
	case Panel3xUI:
		return `bash <(curl -Ls https://raw.githubusercontent.com/mhsanaei/3x-ui/master/install.sh)`, nil
	case PanelMarzban:
		return `bash -c "$(curl -sL https://github.com/Gozargah/Marzban-scripts/raw/master/marzban.sh)" @ install`, nil
	case PanelWireGuard:
		return `bash <(curl -Ls https://raw.githubusercontent.com/angristan/wireguard-install/refs/heads/master/wireguard-install.sh)`, nil
	case Panel3proxy:
		return `apt update && apt install -y build-essential 2>/dev/null || true
bash <(curl -Ls https://raw.githubusercontent.com/SnoyIatk/3proxy/master/3proxyinstall.sh)
mkdir -p /etc/3proxy
curl -Ls -o /etc/3proxy/.proxyauth "https://raw.githubusercontent.com/AloofLibra/zator/master/files/del.proxyauth" 2>/dev/null || true
curl -Ls -o /etc/3proxy/3proxy.cfg "https://raw.githubusercontent.com/AloofLibra/zator/master/files/3proxy.cfg" 2>/dev/null || true`, nil
	}
	return "", fmt.Errorf("vps: неизвестная панель %q", panel)
}

func uninstallScript(panel Panel) (string, error) {
	switch panel {
	case Panel3xUI:
		return `systemctl stop x-ui 2>/dev/null; systemctl disable x-ui 2>/dev/null; rm -f /etc/systemd/system/x-ui.service; systemctl daemon-reload; rm -rf /usr/local/x-ui /etc/x-ui 2>/dev/null; echo "3x-ui удалён"`, nil
	case PanelMarzban:
		return `cd /opt/marzban 2>/dev/null && docker compose down 2>/dev/null; cd / 2>/dev/null; rm -rf /opt/marzban 2>/dev/null; echo "Marzban удалён"`, nil
	case PanelWireGuard:
		return `wg-quick down wg0 2>/dev/null; rm -f /etc/wireguard/wg0.conf; systemctl disable wg-quick@wg0 2>/dev/null; echo "WireGuard удалён"`, nil
	case Panel3proxy:
		return `systemctl stop 3proxy 2>/dev/null; systemctl disable 3proxy 2>/dev/null; rm -rf /etc/3proxy /usr/local/bin/3proxy 2>/dev/null; echo "3proxy удалён"`, nil
	}
	return "", fmt.Errorf("vps: неизвестная панель %q", panel)
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "\n... (truncated)"
}
