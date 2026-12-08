// extras_install_test.go — тесты handler'ов установки zapret2 и VPS-панелей
// через Web UI. Покрывает: handleInstall, handleVPS, handleConfigRaw,
// handleNFQWS2Errors, handleUpdateApply и CGI-алиасы.
package webapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AloofLibra/zator/internal/deploy"
	"github.com/AloofLibra/zator/internal/paths"
	"github.com/AloofLibra/zator/internal/vps"
)

// --- Вспомогательные типы ---

// envInstall — окружение тестирования handler'ов установки.
type envInstall struct {
	e    *env        // базовое окружение из helpers_test.go
	pth  paths.Paths // пути приложения
	root string      // корень zator (t.TempDir/zator)
}

// newInstallEnv — создаёт окружение для тестов установки.
func newInstallEnv(t *testing.T) *envInstall {
	t.Helper()
	e := newEnv(t, envOpts{})
	pth := e.app.Paths
	root := pth.ZatorRoot

	// Создаём каталоги, чтобы paths.Installed() работал.
	_ = os.MkdirAll(pth.BinDir, 0o755)
	_ = os.MkdirAll(filepath.Join(pth.StateDir, deploy.DirName), 0o755)


	return &envInstall{
		e:    e,
		pth:  pth,
		root: root,
	}
}

// writeVersionEnv — записывает version.env из Version struct.
func (ei *envInstall) writeVersionEnv(v deploy.Version) {
	_ = os.MkdirAll(deploy.Dir(ei.pth), 0o755)
	_ = os.WriteFile(deploy.VersionPath(ei.pth), []byte(v.String()), 0o644)
}

// markInstalled — помечает zapret как установленный (создаёт zator.json).
func (ei *envInstall) markInstalled() {
	_ = os.MkdirAll(ei.pth.BinDir, 0o755)
	_ = os.WriteFile(ei.pth.ZatorConfig, []byte(`{"test":true}`), 0o644)
}

// markNotInstalled — убирает markInstalled.
func (ei *envInstall) markNotInstalled() {
	_ = os.Remove(ei.pth.ZatorConfig)
}

// dummyBinary создаёт фиктивный бинарник для CreatePreUpdateBackup.
func (ei *envInstall) dummyBinary() {
	_ = os.WriteFile(filepath.Join(ei.pth.BinDir, "zator"), []byte("dummy"), 0o755)
}

// postForm — POST с url.Values (обёртка над e.do для удобства).
func (ei *envInstall) postForm(path string, form url.Values) (*http.Response, map[string]any) {
	ei.e.t.Helper()
	resp, data := ei.e.do(http.MethodPost, path, form, nil)
	out := map[string]any{}
	if err := json.Unmarshal(data, &out); err != nil {
		ei.e.t.Fatalf("%s %s: не JSON: %v\n%s", http.MethodPost, path, err, data)
	}
	return resp, out
}

// --- Тесты handleInstall ---

func TestHandleInstall_GET_NotInstalled(t *testing.T) {
	ei := newInstallEnv(t)
	ei.markNotInstalled()

	resp, out := ei.e.get("/api/install")
	wantStatus(t, resp, http.StatusOK)

	installed, _ := out["installed"].(bool)
	if installed {
		t.Fatalf("ожидали installed=false, получили %v", out)
	}
	if out["zator_root"] == nil || out["zapret_root"] == nil {
		t.Fatalf("ожидали zator_root и zapret_root в ответе: %v", out)
	}
	if out["platform"] == nil {
		t.Fatalf("ожидали platform в ответе: %v", out)
	}
}

func TestHandleInstall_GET_Installed(t *testing.T) {
	ei := newInstallEnv(t)
	ei.markInstalled()
	ei.writeVersionEnv(deploy.Version{
		ZatorVersion: "1.2.3",
		ZatorDate:    "2025-01-01",
	})

	resp, out := ei.e.get("/api/install")
	wantStatus(t, resp, http.StatusOK)

	installed, _ := out["installed"].(bool)
	if !installed {
		t.Fatalf("ожидали installed=true: %v", out)
	}
	// version должен содержать ZatorVersion из version.env
	if v, ok := out["version"].(string); ok && v != "" {
		if v != "1.2.3" {
			t.Fatalf("ожидали version=1.2.3, получили %q", v)
		}
	}
}

func TestHandleInstall_GET_PlatformInResponse(t *testing.T) {
	ei := newInstallEnv(t)
	ei.markInstalled()
	ei.writeVersionEnv(deploy.Version{ZatorVersion: "2.0.0"})

	resp, out := ei.e.get("/api/install")
	wantStatus(t, resp, http.StatusOK)

	if out["platform"] == nil {
		t.Fatalf("ожидали platform: %v", out)
	}
	platform, _ := out["platform"].(string)
	if platform == "" {
		t.Fatalf("platform пустой: %v", out)
	}
}

func TestHandleInstall_CGI_Alias(t *testing.T) {
	ei := newInstallEnv(t)
	ei.markInstalled()

	// CGI-алиас: /cgi-bin/install.cgi
	resp, out := ei.e.get("/cgi-bin/install.cgi")
	wantStatus(t, resp, http.StatusOK)

	installed, _ := out["installed"].(bool)
	if !installed {
		t.Fatalf("CGI-алиас: ожидали installed=true: %v", out)
	}
}

func TestHandleInstall_POST_DefaultForm(t *testing.T) {
	ei := newInstallEnv(t)
	ei.markInstalled()
	ei.writeVersionEnv(deploy.Version{ZatorVersion: "1.0.0"})

	// POST /api/install с пустой формой → installPost
	// Установщик попытается скачать zapret2 и, скорее всего, упадёт
	// (нет сети / нет архива), но handler вернёт 502 или 200 с ошибкой.
	resp, out := ei.postForm("/api/install", url.Values{})

	// Проверяем что handler отработал (200 или 502)
	code := resp.StatusCode
	if code != http.StatusOK && code != http.StatusBadGateway {
		t.Fatalf("ожидали 200 или 502, получили %d: %v", code, out)
	}

	action, _ := out["action"].(string)
	if action != "install" {
		t.Fatalf("ожидали action=install: %v", out)
	}
	// При успехе должен быть restart_required
	if code == http.StatusOK {
		rr, _ := out["restart_required"].(bool)
		if !rr {
			t.Fatalf("ожидали restart_required=true при успехе: %v", out)
		}
	}
	// При ошибке должно быть поле error
	if code == http.StatusBadGateway {
		if out["error"] == nil {
			t.Fatalf("ожидали error при 502: %v", out)
		}
	}
}

func TestHandleInstall_POST_WithVersion(t *testing.T) {
	ei := newInstallEnv(t)
	ei.markInstalled()

	resp, out := ei.postForm("/api/install", url.Values{
		"version": {"v9.9.9"},
	})

	action, _ := out["action"].(string)
	if action != "install" {
		t.Fatalf("ожидали action=install: %v", out)
	}
	code := resp.StatusCode
	if code != http.StatusOK && code != http.StatusBadGateway {
		t.Fatalf("ожидали 200 или 502, получили %d: %v", code, out)
	}
}

func TestHandleInstall_POST_ForceFlag(t *testing.T) {
	ei := newInstallEnv(t)
	ei.markInstalled()

	// force=1 и skip_service=true
	resp, out := ei.postForm("/api/install", url.Values{
		"force":        {"1"},
		"skip_service": {"true"},
	})

	action, _ := out["action"].(string)
	if action != "install" {
		t.Fatalf("ожидали action=install: %v", out)
	}
	code := resp.StatusCode
	if code != http.StatusOK && code != http.StatusBadGateway {
		t.Fatalf("ожидали 200 или 502, получили %d: %v", code, out)
	}
}

func TestHandleInstall_POST_CGI_Alias(t *testing.T) {
	ei := newInstallEnv(t)
	ei.markInstalled()

	// CGI-алиас POST
	_, out := ei.postForm("/cgi-bin/install.cgi", url.Values{})

	action, _ := out["action"].(string)
	if action != "install" {
		t.Fatalf("CGI POST: ожидали action=install: %v", out)
	}
}

func TestHandleInstall_PUT_MethodNotAllowed(t *testing.T) {
	ei := newInstallEnv(t)

	// PUT → 405
	req := httptest.NewRequest(http.MethodPut, "/api/install", nil)
	w := httptest.NewRecorder()
	ei.e.srv.Handler().ServeHTTP(w, req)

	wantStatus(t, w.Result(), http.StatusMethodNotAllowed)
	out := decodeJSON(t, w.Body.Bytes())
	if out["error"] == nil {
		t.Fatalf("ожидали error: %v", out)
	}
}

func TestHandleInstall_DELETE_MethodNotAllowed(t *testing.T) {
	ei := newInstallEnv(t)

	req := httptest.NewRequest(http.MethodDelete, "/api/install", nil)
	w := httptest.NewRecorder()
	ei.e.srv.Handler().ServeHTTP(w, req)

	wantStatus(t, w.Result(), http.StatusMethodNotAllowed)
}

// --- Тесты handleVPS ---

func TestHandleVPS_GET(t *testing.T) {
	ei := newInstallEnv(t)

	resp, out := ei.e.get("/api/vps")
	wantStatus(t, resp, http.StatusOK)

	// Ответ — это vps.Status с panels, skip_prompt, platform
	if out["panels"] == nil {
		t.Fatalf("ожидали panels: %v", out)
	}
	panels, ok := out["panels"].([]any)
	if !ok {
		t.Fatalf("panels не []any: %T", out["panels"])
	}
	// Должно быть 4 панели
	if len(panels) != 4 {
		t.Fatalf("ожидали 4 панели, получили %d", len(panels))
	}
	if out["platform"] == nil {
		t.Fatalf("ожидали platform: %v", out)
	}
	if _, ok := out["skip_prompt"].(bool); !ok {
		t.Fatalf("ожидали skip_prompt bool: %v", out)
	}
}

func TestHandleVPS_GET_CGI_Alias(t *testing.T) {
	ei := newInstallEnv(t)

	resp, out := ei.e.get("/cgi-bin/vps.cgi")
	wantStatus(t, resp, http.StatusOK)

	if out["panels"] == nil {
		t.Fatalf("ожидали panels: %v", out)
	}
}

func TestHandleVPS_GET_WithInstalledPanel(t *testing.T) {
	ei := newInstallEnv(t)

	// Сохраняем состояние с установленной панелью
	st := &vps.State{
		Installed: map[string]*vps.InstallResult{
			"3xui": {
				Panel:     "3xui",
				Installed: "2025-06-01T12:00:00Z",
				Success:   true,
			},
		},
		SkipPrompt: false,
	}
	if err := vps.SaveState(ei.root, st); err != nil {
		t.Fatal(err)
	}

	resp, out := ei.e.get("/api/vps")
	wantStatus(t, resp, http.StatusOK)

	panels, _ := out["panels"].([]any)
	found := false
	for _, p := range panels {
		pm, _ := p.(map[string]any)
		if pm["id"] == "3xui" {
			installed, _ := pm["installed"].(bool)
			if installed {
				found = true
				if pm["success"] != true {
					t.Fatalf("ожидали success=true для 3xui: %v", pm)
				}
			}
		}
	}
	if !found {
		t.Fatalf("панель 3xui не найдена или не installed: %v", panels)
	}
}

func TestHandleVPS_POST_Install_NoPanel(t *testing.T) {
	ei := newInstallEnv(t)

	// POST без panel → 400 "Не указана панель"
	resp, out := ei.postForm("/api/vps", url.Values{
		"action": {"install"},
	})
	wantStatus(t, resp, http.StatusBadRequest)
	errMsg, _ := out["error"].(string)
	if !strings.Contains(errMsg, "Не указана панель") {
		t.Fatalf("ожидали 'Не указана панель', получили %q", errMsg)
	}
}

func TestHandleVPS_POST_Install_UnknownPanel(t *testing.T) {
	ei := newInstallEnv(t)

	resp, out := ei.postForm("/api/vps", url.Values{
		"action": {"install"},
		"panel":  {"unknown-panel"},
	})
	wantStatus(t, resp, http.StatusBadRequest)
	errMsg, _ := out["error"].(string)
	if !strings.Contains(errMsg, "Неизвестная панель") {
		t.Fatalf("ожидали 'Неизвестная панель', получили %q", errMsg)
	}
}

func TestHandleVPS_POST_Install_ValidPanel(t *testing.T) {
	ei := newInstallEnv(t)

	// Устанавливаем панель — установщик выполнит curl-скрипт,
	// которого скорее всего нет в test-окружении → ошибка, но handler вернёт 200.
	resp, out := ei.postForm("/api/vps", url.Values{
		"action": {"install"},
		"panel":  {"3xui"},
	})
	wantStatus(t, resp, http.StatusOK)

	ok, _ := out["ok"].(bool)
	// ok может быть false если установщик упал — это нормально
	_ = ok
	panel, _ := out["panel"].(string)
	if panel != "3xui" {
		t.Fatalf("ожидали panel=3xui: %v", out)
	}
}

func TestHandleVPS_POST_Uninstall_NoPanel(t *testing.T) {
	ei := newInstallEnv(t)

	resp, out := ei.postForm("/api/vps", url.Values{
		"action": {"uninstall"},
	})
	wantStatus(t, resp, http.StatusBadRequest)
	errMsg, _ := out["error"].(string)
	if !strings.Contains(errMsg, "Не указана панель") {
		t.Fatalf("ожидали 'Не указана панель': %q", errMsg)
	}
}

func TestHandleVPS_POST_Uninstall_ValidPanel(t *testing.T) {
	ei := newInstallEnv(t)

	// Сначала "устанавливаем" (сохраняем state)
	st := &vps.State{
		Installed: map[string]*vps.InstallResult{
			"3xui": {Panel: "3xui", Installed: "2025-01-01", Success: true},
		},
	}
	_ = vps.SaveState(ei.root, st)

	resp, out := ei.postForm("/api/vps", url.Values{
		"action": {"uninstall"},
		"panel":  {"3xui"},
	})
	wantStatus(t, resp, http.StatusOK)
	panel, _ := out["panel"].(string)
	if panel != "3xui" {
		t.Fatalf("ожидали panel=3xui: %v", out)
	}
	// ok может быть true/false (зависит от uninstall-скрипта)
	_ = out["ok"]
}

func TestHandleVPS_POST_Uninstall_UnknownPanel(t *testing.T) {
	ei := newInstallEnv(t)

	resp, out := ei.postForm("/api/vps", url.Values{
		"action": {"uninstall"},
		"panel":  {"bogus"},
	})
	wantStatus(t, resp, http.StatusBadRequest)
	errMsg, _ := out["error"].(string)
	if !strings.Contains(errMsg, "Неизвестная панель") {
		t.Fatalf("ожидали 'Неизвестная панель': %q", errMsg)
	}
}

func TestHandleVPS_POST_SkipPrompt(t *testing.T) {
	ei := newInstallEnv(t)

	// skip_prompt
	resp, out := ei.postForm("/api/vps", url.Values{
		"action": {"skip_prompt"},
	})
	wantStatus(t, resp, http.StatusOK)
	ok, _ := out["ok"].(bool)
	if !ok {
		t.Fatalf("ожидали ok=true: %v", out)
	}

	// Проверяем что файл создан
	if !vps.SkipPromptExists(ei.root) {
		t.Fatal("skip-файл не создан")
	}
}

func TestHandleVPS_POST_ClearSkipPrompt(t *testing.T) {
	ei := newInstallEnv(t)

	// Создаём skip-файл
	if err := vps.WriteSkipPrompt(ei.root); err != nil {
		t.Fatal(err)
	}

	// clear_skip_prompt
	resp, out := ei.postForm("/api/vps", url.Values{
		"action": {"clear_skip_prompt"},
	})
	wantStatus(t, resp, http.StatusOK)
	ok, _ := out["ok"].(bool)
	if !ok {
		t.Fatalf("ожидали ok=true: %v", out)
	}
	if vps.SkipPromptExists(ei.root) {
		t.Fatal("skip-файл не удалён")
	}
}

func TestHandleVPS_POST_UnknownAction(t *testing.T) {
	ei := newInstallEnv(t)

	resp, out := ei.postForm("/api/vps", url.Values{
		"action": {"reboot"},
	})
	wantStatus(t, resp, http.StatusBadRequest)
	errMsg, _ := out["error"].(string)
	if !strings.Contains(errMsg, "Неизвестное действие") {
		t.Fatalf("ожидали 'Неизвестное действие': %q", errMsg)
	}
}

func TestHandleVPS_POST_DefaultAction(t *testing.T) {
	ei := newInstallEnv(t)

	// POST без action → дефолт "install" → "Не указана панель"
	resp, out := ei.postForm("/api/vps", url.Values{})
	wantStatus(t, resp, http.StatusBadRequest)
	errMsg, _ := out["error"].(string)
	if !strings.Contains(errMsg, "Не указана панель") {
		t.Fatalf("ожидали дефолтный action=install: %q", errMsg)
	}
}

func TestHandleVPS_CGI_POST(t *testing.T) {
	ei := newInstallEnv(t)

	// CGI-алиас POST
	resp, out := ei.postForm("/cgi-bin/vps.cgi", url.Values{
		"action": {"skip_prompt"},
	})
	wantStatus(t, resp, http.StatusOK)
	ok, _ := out["ok"].(bool)
	if !ok {
		t.Fatalf("ожидали ok=true: %v", out)
	}
}

func TestHandleVPS_PUT_MethodNotAllowed(t *testing.T) {
	ei := newInstallEnv(t)

	req := httptest.NewRequest(http.MethodPut, "/api/vps", nil)
	w := httptest.NewRecorder()
	ei.e.srv.Handler().ServeHTTP(w, req)

	wantStatus(t, w.Result(), http.StatusMethodNotAllowed)
}

// --- Тесты handleConfigRaw ---

func TestHandleConfigRaw_GET_NoFile(t *testing.T) {
	ei := newInstallEnv(t)

	// Убираем config, если есть
	_ = os.Remove(ei.pth.ZapretConfig)

	resp, out := ei.e.get("/api/config-raw")
	wantStatus(t, resp, http.StatusOK)

	exists, _ := out["exists"].(bool)
	if exists {
		t.Fatalf("ожидали exists=false: %v", out)
	}
	if out["path"] == nil {
		t.Fatalf("ожидали path: %v", out)
	}
}

func TestHandleConfigRaw_GET_WithFile(t *testing.T) {
	ei := newInstallEnv(t)

	content := "NFQWS2_OPT=\"--dpi-search\"\nFOO=bar\n"
	_ = os.MkdirAll(filepath.Dir(ei.pth.ZapretConfig), 0o755)
	_ = os.WriteFile(ei.pth.ZapretConfig, []byte(content), 0o644)

	resp, out := ei.e.get("/api/config-raw")
	wantStatus(t, resp, http.StatusOK)

	exists, _ := out["exists"].(bool)
	if !exists {
		t.Fatalf("ожидали exists=true: %v", out)
	}
	got, _ := out["content"].(string)
	if got != content {
		t.Fatalf("ожидали content=%q, получили %q", content, got)
	}
	size, _ := out["size"].(float64)
	if size != float64(len(content)) {
		t.Fatalf("ожидали size=%d, получили %v", len(content), size)
	}
}

func TestHandleConfigRaw_POST_Empty(t *testing.T) {
	ei := newInstallEnv(t)

	resp, out := ei.postForm("/api/config-raw", url.Values{
		"value": {""},
	})
	wantStatus(t, resp, http.StatusBadRequest)
	errMsg, _ := out["error"].(string)
	if !strings.Contains(errMsg, "Пустой конфиг") {
		t.Fatalf("ожидали 'Пустой конфиг': %q", errMsg)
	}
}

func TestHandleConfigRaw_POST_NoNFQWS2Opt(t *testing.T) {
	ei := newInstallEnv(t)

	resp, out := ei.postForm("/api/config-raw", url.Values{
		"value": {"FOO=bar\n"},
	})
	wantStatus(t, resp, http.StatusBadRequest)
	errMsg, _ := out["error"].(string)
	if !strings.Contains(errMsg, "NFQWS2_OPT") {
		t.Fatalf("ожидали 'NFQWS2_OPT': %q", errMsg)
	}
}

func TestHandleConfigRaw_POST_ShellInjection(t *testing.T) {
	ei := newInstallEnv(t)

	resp, out := ei.postForm("/api/config-raw", url.Values{
		"value": {"NFQWS2_OPT=\"--test\"\n$(whoami)\n"},
	})
	wantStatus(t, resp, http.StatusBadRequest)
	errMsg, _ := out["error"].(string)
	if !strings.Contains(errMsg, "подстановки") && !strings.Contains(errMsg, "метасимволы") {
		t.Fatalf("ожидали ошибку shell-инъекции: %q", errMsg)
	}
}

func TestHandleConfigRaw_POST_Valid(t *testing.T) {
	ei := newInstallEnv(t)

	content := "NFQWS2_OPT=\"--dpi-search --desync=45\"\n"
	_ = os.MkdirAll(filepath.Dir(ei.pth.ZapretConfig), 0o755)

	resp, out := ei.postForm("/api/config-raw", url.Values{
		"value": {content},
	})
	wantStatus(t, resp, http.StatusOK)

	ok, _ := out["ok"].(bool)
	if !ok {
		t.Fatalf("ожидали ok=true: %v", out)
	}
	size, _ := out["size"].(float64)
	if size != float64(len(content)) {
		t.Fatalf("ожидали size=%d, получили %v", len(content), size)
	}

	// Проверяем что файл записан
	data, err := os.ReadFile(ei.pth.ZapretConfig)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != content {
		t.Fatalf("ожидали %q на диске, получили %q", content, string(data))
	}
}

func TestHandleConfigRaw_CGI_Alias(t *testing.T) {
	ei := newInstallEnv(t)

	resp, out := ei.e.get("/cgi-bin/config-raw.cgi")
	wantStatus(t, resp, http.StatusOK)

	if out["path"] == nil {
		t.Fatalf("ожидали path: %v", out)
	}
}

func TestHandleConfigRaw_PUT_MethodNotAllowed(t *testing.T) {
	ei := newInstallEnv(t)

	req := httptest.NewRequest(http.MethodPut, "/api/config-raw", nil)
	w := httptest.NewRecorder()
	ei.e.srv.Handler().ServeHTTP(w, req)

	wantStatus(t, w.Result(), http.StatusMethodNotAllowed)
}

// --- Тесты handleNFQWS2Errors ---

func TestHandleNFQWS2Errors_GET_NoErrors(t *testing.T) {
	ei := newInstallEnv(t)

	resp, out := ei.e.get("/api/nfqws2-errors")
	wantStatus(t, resp, http.StatusOK)

	available, _ := out["available"].(bool)
	if available {
		// Может быть найден реальный файл в /tmp — это нормально.
		// Проверяем что структура корректна.
		if out["path"] == nil || out["content"] == nil {
			t.Fatalf("available=true но нет path/content: %v", out)
		}
	}
	// Проверяем базовые поля
	if out["lines"] == nil {
		t.Fatalf("ожидали lines: %v", out)
	}
}

func TestHandleNFQWS2Errors_GET_WithErrors(t *testing.T) {
	ei := newInstallEnv(t)

	// nfqws2ErrorsGet ищет в нескольких путях; один из них — os.TempDir().
	// Но файл называется nfqws2_1.err. Проверяем общий паттерн.
	resp, out := ei.e.get("/api/nfqws2-errors")
	wantStatus(t, resp, http.StatusOK)

	// Проверяем структуру ответа
	_ = out["available"]
	_ = out["path"]
	_ = out["content"]
	lines, _ := out["lines"].(float64)
	_ = lines
}

func TestHandleNFQWS2Errors_POST_MethodNotAllowed(t *testing.T) {
	ei := newInstallEnv(t)

	// POST → 405
	resp, out := ei.postForm("/api/nfqws2-errors", url.Values{})
	wantStatus(t, resp, http.StatusMethodNotAllowed)

	errMsg, _ := out["error"].(string)
	if !strings.Contains(errMsg, "Метод не поддерживается") {
		t.Fatalf("ожидали 405: %q", errMsg)
	}
}

func TestHandleNFQWS2Errors_CGI_Alias(t *testing.T) {
	ei := newInstallEnv(t)

	resp, out := ei.e.get("/cgi-bin/nfqws2-errors.cgi")
	wantStatus(t, resp, http.StatusOK)
	_ = out["available"]
}

// --- Тесты handleUpdateApply ---

func TestHandleUpdateApply_GET_MethodNotAllowed(t *testing.T) {
	ei := newInstallEnv(t)

	resp, out := ei.e.get("/api/update-apply")
	wantStatus(t, resp, http.StatusMethodNotAllowed)

	errMsg, _ := out["error"].(string)
	if !strings.Contains(errMsg, "Метод не поддерживается") {
		t.Fatalf("ожидали 'Метод не поддерживается': %q", errMsg)
	}
}

func TestHandleUpdateApply_POST(t *testing.T) {
	ei := newInstallEnv(t)
	ei.markInstalled()
	ei.dummyBinary()
	ei.writeVersionEnv(deploy.Version{ZatorVersion: "1.0.0"})

	// POST /api/update-apply — обновитель попытается работать,
	// но в test-окружении нет сети / архива. Ожидаем 502 или 200.
	resp, out := ei.postForm("/api/update-apply", url.Values{})

	code := resp.StatusCode
	if code != http.StatusOK && code != http.StatusBadGateway {
		t.Fatalf("ожидали 200 или 502, получили %d: %v", code, out)
	}

	if code == http.StatusOK {
		// Структура ответа
		_ = out["ok"]
		_ = out["up_to_date"]
		_ = out["installed"]
	} else {
		// 502 — ошибка обновления
		if out["error"] == nil {
			t.Fatalf("ожидали error при 502: %v", out)
		}
	}
}

func TestHandleUpdateApply_POST_CGI_Alias(t *testing.T) {
	ei := newInstallEnv(t)
	ei.markInstalled()
	ei.dummyBinary()

	resp, _ := ei.postForm("/cgi-bin/update-apply.cgi", url.Values{})

	code := resp.StatusCode
	if code != http.StatusOK && code != http.StatusBadGateway {
		t.Fatalf("ожидали 200 или 502, получили %d", code)
	}
}

func TestHandleUpdateApply_PUT_MethodNotAllowed(t *testing.T) {
	ei := newInstallEnv(t)

	req := httptest.NewRequest(http.MethodPut, "/api/update-apply", nil)
	w := httptest.NewRecorder()
	ei.e.srv.Handler().ServeHTTP(w, req)

	wantStatus(t, w.Result(), http.StatusMethodNotAllowed)
}

// --- Тесты CGI vs API эквивалентность ---

func TestHandleInstall_CGI_GET_vs_API_GET(t *testing.T) {
	ei := newInstallEnv(t)
	ei.markInstalled()
	ei.dummyBinary()

	// Оба пути должны вернуть одинаковый ответ
	resp1, out1 := ei.e.get("/api/install")
	resp2, out2 := ei.e.get("/cgi-bin/install.cgi")

	wantStatus(t, resp1, http.StatusOK)
	wantStatus(t, resp2, http.StatusOK)

	// Сравниваем installed
	i1, _ := out1["installed"].(bool)
	i2, _ := out2["installed"].(bool)
	if i1 != i2 {
		t.Fatalf("API и CGI вернули разный installed: %v vs %v", i1, i2)
	}
}

func TestHandleVPS_CGI_vs_API(t *testing.T) {
	ei := newInstallEnv(t)

	resp1, out1 := ei.e.get("/api/vps")
	resp2, out2 := ei.e.get("/cgi-bin/vps.cgi")

	wantStatus(t, resp1, http.StatusOK)
	wantStatus(t, resp2, http.StatusOK)

	p1, _ := out1["panels"].([]any)
	p2, _ := out2["panels"].([]any)
	if len(p1) != len(p2) {
		t.Fatalf("API %d panels, CGI %d panels", len(p1), len(p2))
	}
}

// --- Вспомогательная функция ---

func decodeJSON(t *testing.T, body []byte) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatalf("decode JSON: %v (body=%s)", err, string(body))
	}
	return out
}

// --- Интеграционные тесты через httptest.NewServer ---

func TestHandleInstall_IntegrationViaServer(t *testing.T) {
	ei := newInstallEnv(t)
	ei.markInstalled()
	ei.dummyBinary()
	ei.writeVersionEnv(deploy.Version{ZatorVersion: "3.0.0"})

	// Строим сервер через existing Handler()
	ts := httptest.NewServer(ei.e.srv.Handler())
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/api/install")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	wantStatus(t, resp, http.StatusOK)

	var out map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}

	installed, _ := out["installed"].(bool)
	if !installed {
		t.Fatalf("ожидали installed=true: %v", out)
	}
}

func TestHandleVPS_IntegrationViaServer(t *testing.T) {
	ei := newInstallEnv(t)

	// Устанавливаем панель через state
	st := &vps.State{
		Installed: map[string]*vps.InstallResult{
			"marzban": {Panel: "marzban", Installed: "2025-03-01", Success: true},
		},
	}
	_ = vps.SaveState(ei.root, st)

	ts := httptest.NewServer(ei.e.srv.Handler())
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/api/vps")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	wantStatus(t, resp, http.StatusOK)

	var out map[string]any
	json.NewDecoder(resp.Body).Decode(&out)

	panels, _ := out["panels"].([]any)
	foundMarzban := false
	for _, p := range panels {
		pm, _ := p.(map[string]any)
		if pm["id"] == "marzban" {
			installed, _ := pm["installed"].(bool)
			if installed {
				foundMarzban = true
			}
		}
	}
	if !foundMarzban {
		t.Fatal("marzban панель не найдена в ответе")
	}
}

func TestHandleConfigRaw_IntegrationViaServer(t *testing.T) {
	ei := newInstallEnv(t)

	content := "NFQWS2_OPT=\"--test\"\n"
	_ = os.MkdirAll(filepath.Dir(ei.pth.ZapretConfig), 0o755)
	_ = os.WriteFile(ei.pth.ZapretConfig, []byte(content), 0o644)

	ts := httptest.NewServer(ei.e.srv.Handler())
	defer ts.Close()

	// GET
	resp, err := http.Get(ts.URL + "/api/config-raw")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	wantStatus(t, resp, http.StatusOK)

	var out map[string]any
	json.NewDecoder(resp.Body).Decode(&out)

	got, _ := out["content"].(string)
	if got != content {
		t.Fatalf("ожидали %q, получили %q", content, got)
	}

	// POST
	form := url.Values{"value": {content}}
	resp2, err := http.Post(ts.URL+"/api/config-raw", "application/x-www-form-urlencoded", strings.NewReader(form.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	defer resp2.Body.Close()

	wantStatus(t, resp2, http.StatusOK)

	var out2 map[string]any
	json.NewDecoder(resp2.Body).Decode(&out2)

	ok, _ := out2["ok"].(bool)
	if !ok {
		t.Fatalf("POST: ожидали ok=true: %v", out2)
	}
}

func TestHandleUpdateApply_IntegrationViaServer(t *testing.T) {
	ei := newInstallEnv(t)
	ei.markInstalled()
	ei.dummyBinary()

	ts := httptest.NewServer(ei.e.srv.Handler())
	defer ts.Close()

	// GET → 405
	resp, err := http.Get(ts.URL + "/api/update-apply")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	wantStatus(t, resp, http.StatusMethodNotAllowed)

	// POST → 200 или 502
	resp2, err := http.Post(ts.URL+"/api/update-apply", "application/x-www-form-urlencoded", strings.NewReader(""))
	if err != nil {
		t.Fatal(err)
	}
	defer resp2.Body.Close()

	code := resp2.StatusCode
	if code != http.StatusOK && code != http.StatusBadGateway {
		t.Fatalf("ожидали 200 или 502, получили %d", code)
	}
}

// --- Тест checkUpdateAvailable (через installGet) ---

func TestCheckUpdateAvailable_NoVersionFile(t *testing.T) {
	ei := newInstallEnv(t)
	ei.markInstalled()
	ei.dummyBinary()
	// Нет version.env → ReadVersion вернёт ошибку → updateAvailable=false
	_ = os.Remove(deploy.VersionPath(ei.pth))

	resp, out := ei.e.get("/api/install")
	wantStatus(t, resp, http.StatusOK)

	ua, _ := out["update_available"].(bool)
	if ua {
		t.Fatalf("ожидали update_available=false без version.env: %v", out)
	}
}

func TestCheckUpdateAvailable_SameVersion(t *testing.T) {
	ei := newInstallEnv(t)
	ei.markInstalled()
	ei.dummyBinary()

	// Записываем версию — curl вернёт ошибку (нет сети),
	// значит updateAvailable=false
	ei.writeVersionEnv(deploy.Version{ZatorVersion: "99.99.99"})

	resp, out := ei.e.get("/api/install")
	wantStatus(t, resp, http.StatusOK)

	// update_available должен быть false (curl падает в тестовом окружении)
	ua, _ := out["update_available"].(bool)
	_ = ua // не строго проверяем — может быть true если curl реально сработает
}

// --- Тест fetchLatestZapretVersion (через installGet с установленным version) ---

func TestHandleInstall_GET_VersionZeroWhenNoFile(t *testing.T) {
	ei := newInstallEnv(t)
	ei.markInstalled()
	ei.dummyBinary()
	// Нет version.env → version должен быть ""
	_ = os.Remove(deploy.VersionPath(ei.pth))

	resp, out := ei.e.get("/api/install")
	wantStatus(t, resp, http.StatusOK)

	v, _ := out["version"].(string)
	if v != "" {
		t.Fatalf("ожидали version=\"\" без файла, получили %q", v)
	}
}

// --- Тест VPS skip/unskip через CGI ---

func TestHandleVPS_SkipPrompt_RoundTrip(t *testing.T) {
	ei := newInstallEnv(t)

	// skip_prompt через API
	ei.postForm("/api/vps", url.Values{"action": {"skip_prompt"}})
	if !vps.SkipPromptExists(ei.root) {
		t.Fatal("skip-файл не создан после API")
	}

	// clear_skip_prompt через CGI
	ei.postForm("/cgi-bin/vps.cgi", url.Values{"action": {"clear_skip_prompt"}})
	if vps.SkipPromptExists(ei.root) {
		t.Fatal("skip-файл не удалён после CGI")
	}
}

// --- Тест панели с разными алиасами ---

func TestHandleVPS_PanelAliases(t *testing.T) {
	aliases := []struct {
		input    string
		expected vps.Panel
	}{
		{"3xui", vps.Panel3xUI},
		{"3XUI", vps.Panel3xUI},
		{"marzban", vps.PanelMarzban},
		{"wg", vps.PanelWireGuard},
		{"wireguard", vps.PanelWireGuard},
		{"3proxy", vps.Panel3proxy},
	}

	for _, tc := range aliases {
		t.Run(tc.input, func(t *testing.T) {
			ei := newInstallEnv(t)

			// panel=wg должен распарситься (не 400 "Неизвестная панель")
			resp, out := ei.postForm("/api/vps", url.Values{
				"action": {"install"},
				"panel":  {tc.input},
			})
			// Может быть 200 (успех/неудача установки) или 400 (неизвестная панель)
			if resp.StatusCode == http.StatusBadRequest {
				errMsg, _ := out["error"].(string)
				if strings.Contains(errMsg, "Неизвестная панель") {
					t.Fatalf("панель %q не распознана: %q", tc.input, errMsg)
				}
			}
			if resp.StatusCode == http.StatusOK {
				panel, _ := out["panel"].(string)
				if panel != string(tc.expected) {
					t.Fatalf("ожидали panel=%s, получили %s", tc.expected, panel)
				}
			}
		})
	}
}
