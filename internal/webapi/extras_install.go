// extras_install.go — CGI-эндпоинты установки zapret2 и VPS-панелей
// через Web UI. Референс: webui_install() и get_panel() в z2r.sh.
package webapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/AloofLibra/zator/internal/app"
	"github.com/AloofLibra/zator/internal/deploy"
	"github.com/AloofLibra/zator/internal/vps"
)

func (s *Server) handleInstall(w http.ResponseWriter, r *http.Request, _ params) {
	switch r.Method {
	case http.MethodGet:
		s.installGet(w, r)
	case http.MethodPost:
		s.installPost(w, r)
	default:
		w.Header().Set("Allow", "GET, POST")
		writeError(w, http.StatusMethodNotAllowed, "Метод не поддерживается")
	}
}

func (s *Server) installGet(w http.ResponseWriter, _ *http.Request) {
	installed := s.app.Installed()
	zatorVer := ""
	if ver, err := deploy.ReadVersion(s.paths); err == nil && !ver.IsZero() {
		zatorVer = ver.ZatorVersion
	}
	updateAvailable := false
	if installed {
		updateAvailable = s.checkUpdateAvailable()
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"installed":        installed,
		"version":          zatorVer,
		"update_available": updateAvailable,
		"platform":         s.app.Platform.String(),
		"zator_root":       s.paths.ZatorRoot,
		"zapret_root":      s.paths.ZapretRoot,
	})
}

func (s *Server) installPost(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxFormBytes)
	if err := r.ParseForm(); err != nil {
		writeError(w, http.StatusBadRequest, "Некорректное тело запроса")
		return
	}
	var opts app.InstallZapretOptions
	if v := strings.TrimSpace(r.FormValue("version")); v != "" {
		opts.Version = v
	}
	if v := r.FormValue("force"); v == "1" || v == "true" {
		opts.Force = true
	}
	if v := r.FormValue("skip_service"); v == "1" || v == "true" {
		opts.SkipService = true
	}
	opts.Timeout = 5 * time.Minute
	ctx, cancel := context.WithTimeout(r.Context(), opts.Timeout)
	defer cancel()
	result, err := s.app.InstallZapret(ctx, opts)
	out := map[string]any{"ok": err == nil, "action": "install"}
	if result != nil {
		out["version"] = result.Version
		out["root"] = result.Root
		out["arch_dir"] = result.ArchDir
		out["source"] = result.Source
	}
	if err != nil {
		out["error"] = err.Error()
		writeJSON(w, http.StatusBadGateway, out)
		return
	}
	out["restart_required"] = true
	s.schedulePostUpdateRestarts()
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) checkUpdateAvailable() bool {
	ver, err := deploy.ReadVersion(s.paths)
	if err != nil || ver.IsZero() {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	latestVer, err := s.fetchLatestZapretVersion(ctx)
	if err != nil {
		return false
	}
	return latestVer != "" && latestVer != ver.ZatorVersion
}

func (s *Server) fetchLatestZapretVersion(ctx context.Context) (string, error) {
	cmd := exec.CommandContext(ctx, "curl", "-sL", "-o", "-",
		"https://api.github.com/repos/bol-van/zapret/releases/latest")
	cmd.Env = append(os.Environ(), "GITHUB_TOKEN="+os.Getenv("GITHUB_TOKEN"))
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	var release struct {
		TagName string `json:"tag_name"`
	}
	if err := json.Unmarshal(out, &release); err != nil {
		return "", err
	}
	return strings.TrimPrefix(release.TagName, "v"), nil
}

// --- VPS ---

func (s *Server) handleVPS(w http.ResponseWriter, r *http.Request, _ params) {
	switch r.Method {
	case http.MethodGet:
		s.vpsGet(w, r)
	case http.MethodPost:
		s.vpsPost(w, r)
	default:
		w.Header().Set("Allow", "GET, POST")
		writeError(w, http.StatusMethodNotAllowed, "Метод не поддерживается")
	}
}

func (s *Server) vpsGet(w http.ResponseWriter, _ *http.Request) {
	status, err := vps.GetStatus(s.paths.ZatorRoot, s.app.Platform.String())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, status)
}

func (s *Server) vpsPost(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxFormBytes)
	if err := r.ParseForm(); err != nil {
		writeError(w, http.StatusBadRequest, "Некорректное тело запроса")
		return
	}
	action := strings.ToLower(strings.TrimSpace(r.FormValue("action")))
	if action == "" {
		action = "install"
	}
	switch action {
	case "install":
		s.vpsInstall(w, r)
	case "uninstall":
		s.vpsUninstall(w, r)
	case "skip_prompt", "skip":
		err := vps.WriteSkipPrompt(s.paths.ZatorRoot)
		out := map[string]any{"ok": err == nil}
		if err != nil {
			out["error"] = err.Error()
		}
		writeJSON(w, http.StatusOK, out)
	case "clear_skip_prompt", "unskip":
		err := vps.RemoveSkipPrompt(s.paths.ZatorRoot)
		out := map[string]any{"ok": err == nil}
		if err != nil {
			out["error"] = err.Error()
		}
		writeJSON(w, http.StatusOK, out)
	default:
		writeError(w, http.StatusBadRequest, "Неизвестное действие: "+action)
	}
}

func (s *Server) vpsInstall(w http.ResponseWriter, r *http.Request) {
	panelStr := strings.TrimSpace(r.FormValue("panel"))
	if panelStr == "" {
		writeError(w, http.StatusBadRequest, "Не указана панель")
		return
	}
	panel, ok := vps.ParsePanel(panelStr)
	if !ok {
		writeError(w, http.StatusBadRequest, "Неизвестная панель: "+panelStr)
		return
	}
	installer := vps.NewInstaller(s.paths.ZatorRoot)
	installer.SetLog(func(format string, args ...any) {
		fmt.Printf("vps: "+format+"\n", args...)
	})
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Minute)
	defer cancel()
	res, err := installer.Install(ctx, panel)
	out := map[string]any{"ok": err == nil, "panel": string(panel), "result": res}
	if err != nil {
		out["error"] = err.Error()
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) vpsUninstall(w http.ResponseWriter, r *http.Request) {
	panelStr := strings.TrimSpace(r.FormValue("panel"))
	if panelStr == "" {
		writeError(w, http.StatusBadRequest, "Не указана панель")
		return
	}
	panel, ok := vps.ParsePanel(panelStr)
	if !ok {
		writeError(w, http.StatusBadRequest, "Неизвестная панель: "+panelStr)
		return
	}
	installer := vps.NewInstaller(s.paths.ZatorRoot)
	installer.SetLog(func(format string, args ...any) {
		fmt.Printf("vps: "+format+"\n", args...)
	})
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Minute)
	defer cancel()
	err := installer.Uninstall(ctx, panel)
	out := map[string]any{"ok": err == nil, "panel": string(panel)}
	if err != nil {
		out["error"] = err.Error()
	}
	writeJSON(w, http.StatusOK, out)
}

// --- config-raw ---

func (s *Server) handleConfigRaw(w http.ResponseWriter, r *http.Request, p params) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, s.configRawGet())
	case http.MethodPost:
		out, err := s.postConfigRaw(r, p)
		if err != nil {
			writeErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, out)
	default:
		w.Header().Set("Allow", "GET, POST")
		writeError(w, http.StatusMethodNotAllowed, "Метод не поддерживается")
	}
}

// --- nfqws2-errors ---

func (s *Server) handleNFQWS2Errors(w http.ResponseWriter, r *http.Request, _ params) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		writeError(w, http.StatusMethodNotAllowed, "Метод не поддерживается")
		return
	}
	writeJSON(w, http.StatusOK, s.nfqws2ErrorsGet())
}

// --- update-apply ---

func (s *Server) handleUpdateApply(w http.ResponseWriter, r *http.Request, p params) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		writeError(w, http.StatusMethodNotAllowed, "Метод не поддерживается")
		return
	}
	out, err := s.postUpdateApply(r, p)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}
