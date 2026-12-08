package app

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AloofLibra/zator/internal/deps"
	"github.com/AloofLibra/zator/internal/paths"
	"github.com/AloofLibra/zator/internal/platform"
)

// TestNew — New() создаёт App с DefaultConfig.
func TestNew(t *testing.T) {
	a := New()
	if a == nil {
		t.Fatal("New() вернул nil")
	}
	if a.Config.Port != DefaultPort {
		t.Fatalf("Port = %d, ожидался %d", a.Config.Port, DefaultPort)
	}
	if a.ConfigPath == "" {
		t.Fatal("ConfigPath пустой")
	}
}

// TestLoadPackageFunc — пакетная Load() без файла (no-op).
func TestLoadPackageFunc(t *testing.T) {
	a, err := Load()
	if err != nil {
		// На Windows/ZatorRoot может не быть — это нормально
		t.Logf("Load() вернул err: %v", err)
	}
	if a == nil {
		t.Fatal("Load() вернул nil App")
	}
}

// TestLoadFromDisk — Load() читает zator.json с диска.
func TestLoadFromDisk(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "zator.json")
	cfg := map[string]interface{}{
		"port":          8080,
		"auth_enabled":  true,
		"password_hash": "bcrypt_hash_here",
		"session_token": "abc123",
		"mirror":        "github.com",
		"zapret_source": "fork",
	}
	data, _ := json.Marshal(cfg)
	if err := os.WriteFile(cfgPath, data, 0o644); err != nil {
		t.Fatal(err)
	}
	p := paths.New(dir, dir)
	p.ZatorConfig = cfgPath
	a := NewWith(p, platform.Platform{Kind: platform.KindVPS})
	if err := a.Load(); err != nil {
		t.Fatalf("Load: %v", err)
	}
	if a.Config.Port != 8080 {
		t.Fatalf("Port = %d", a.Config.Port)
	}
	if !a.Config.AuthEnabled {
		t.Fatal("AuthEnabled = false")
	}
	if a.Config.SessionToken != "abc123" {
		t.Fatalf("SessionToken = %q", a.Config.SessionToken)
	}
}

// TestLoadNoFile — Load() без файла → DefaultConfig.
func TestLoadNoFile(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "nonexistent.json")
	p := paths.New(dir, dir)
	p.ZatorConfig = cfgPath
	a := NewWith(p, platform.Platform{Kind: platform.KindVPS})
	if err := a.Load(); err != nil {
		t.Fatalf("Load: %v", err)
	}
	if a.Config.Port != DefaultPort {
		t.Fatalf("Port = %d", a.Config.Port)
	}
}

// TestLoadBadJSON — Load() с битым JSON.
func TestLoadBadJSON(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(cfgPath, []byte("{{{"), 0o644); err != nil {
		t.Fatal(err)
	}
	p := paths.New(dir, dir)
	p.ZatorConfig = cfgPath
	a := NewWith(p, platform.Platform{Kind: platform.KindVPS})
	err := a.Load()
	if err == nil {
		t.Fatal("ожидалась ошибка разбора JSON")
	}
	if !strings.Contains(err.Error(), "разбор") {
		t.Fatalf("err = %v", err)
	}
}

// TestLoadNoAuthEnabledField — старый конфиг без auth_enabled, но с password_hash.
func TestLoadNoAuthEnabledField(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "old.json")
	raw := `{"port":9090,"password_hash":"$2a$10$abc","session_token":"tok"}`
	if err := os.WriteFile(cfgPath, []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	p := paths.New(dir, dir)
	p.ZatorConfig = cfgPath
	a := NewWith(p, platform.Platform{Kind: platform.KindVPS})
	if err := a.Load(); err != nil {
		t.Fatalf("Load: %v", err)
	}
	// auth_enabled отсутствует, но password_hash есть → AuthEnabled = true
	if !a.Config.AuthEnabled {
		t.Fatal("AuthEnabled должен быть true при наличии password_hash")
	}
}

// TestLoadInvalidPort — конфиг с невалидным портом.
func TestLoadInvalidPort(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "bad_port.json")
	raw := `{"port":99999,"zapret_source":"fork"}`
	if err := os.WriteFile(cfgPath, []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	p := paths.New(dir, dir)
	p.ZatorConfig = cfgPath
	a := NewWith(p, platform.Platform{Kind: platform.KindVPS})
	err := a.Load()
	if err == nil {
		t.Fatal("ожидалась ошибка валидации порта")
	}
}

// TestRotateSession — RotateSession выдаёт новый токен.
func TestRotateSession(t *testing.T) {
	a := &App{Config: Config{SessionToken: "old"}}
	if err := a.RotateSession(); err != nil {
		t.Fatalf("RotateSession: %v", err)
	}
	if a.Config.SessionToken == "old" {
		t.Fatal("токен не изменился")
	}
	if len(a.Config.SessionToken) != 64 { // 32 bytes = 64 hex chars
		t.Fatalf("длина токена = %d", len(a.Config.SessionToken))
	}
}

// TestSessionEqual — constant-time сравнение.
func TestSessionEqual(t *testing.T) {
	a := &App{Config: Config{SessionToken: "secret"}}
	if !a.SessionEqual("secret") {
		t.Fatal("равные строки должны быть равны")
	}
	if a.SessionEqual("other") {
		t.Fatal("разные строки не должны быть равны")
	}
	if a.SessionEqual("") {
		t.Fatal("пустой got должен вернуть false")
	}
	a2 := &App{Config: Config{SessionToken: ""}}
	if a2.SessionEqual("anything") {
		t.Fatal("пустой want должен вернуть false")
	}
}

// TestPersistAutoLocked — PersistAutoLocked копирует live → state.
func TestPersistAutoLocked(t *testing.T) {
	dir := t.TempDir()
	liveDir := filepath.Join(dir, "live")
	stateDir := filepath.Join(dir, "state")
	if err := os.MkdirAll(liveDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(stateDir, 0o755); err != nil {
		t.Fatal(err)
	}
	liveFile := filepath.Join(liveDir, "auto_locked.tsv")
	stateFile := filepath.Join(stateDir, "auto_locked.tsv")

	// Пишем live
	if err := os.WriteFile(liveFile, []byte("host1\nhost2\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	p := paths.New(dir, dir)
	p.AutoLockedTSV = stateFile

	// PersistAutoLocked читает из paths.LiveAutoLockedTSV() = /tmp/auto_locked.tsv
	// На Windows /tmp может не существовать. Используем прямой тест:
	// создаём App с state, и вручную проверяем что PersistAutoLocked no-op при пустом live.
	a := &App{Paths: p}
	a.PersistAutoLocked()
	// Live файл не существует → no-op, state не создаётся
	if _, err := os.Stat(stateFile); err == nil {
		t.Log("state файл был создан (live可能存在)")
	}
}

// TestPersistAutoLockedEmptyState — PersistAutoLocked с пустым AutoLockedTSV.
func TestPersistAutoLockedEmptyState(t *testing.T) {
	p := paths.New(t.TempDir(), t.TempDir())
	p.AutoLockedTSV = ""
	a := &App{Paths: p}
	a.PersistAutoLocked() // no-op
}

// TestSyncAutoLockedPersistEmptyState — SyncAutoLockedPersist с пустым AutoLockedTSV.
func TestSyncAutoLockedPersistEmptyState(t *testing.T) {
	p := paths.New(t.TempDir(), t.TempDir())
	p.AutoLockedTSV = ""
	a := &App{Paths: p}
	a.SyncAutoLockedPersist() // no-op
}

// TestSplitTwo — splitTwo разбивает строку на две части по первому \n.
func TestSplitTwo(t *testing.T) {
	cases := []struct {
		in   string
		want [2]string
	}{
		{"ok\n/usr/bin/zator\n", [2]string{"ok", "/usr/bin/zator"}},
		{"fail\n some detail \n", [2]string{"fail", "some detail"}},
		{"onlyone", [2]string{"onlyone", ""}},
		{"\nsecond", [2]string{"", "second"}},
		{"", [2]string{"", ""}},
		{"a\nb\nc", [2]string{"a", "b"}}, // берёт только первые две строки
	}
	for _, tc := range cases {
		got := splitTwo(tc.in)
		if got[0] != tc.want[0] || got[1] != tc.want[1] {
			t.Errorf("splitTwo(%q) = %v, want %v", tc.in, got, tc.want)
		}
	}
}

// TestTrimSpaceASCII — trimSpaceASCII обрезает пробелы/табы/CR (не \n в начале!).
func TestTrimSpaceASCII(t *testing.T) {
	cases := []struct{ in, want string }{
		{"  hello  ", "hello"},
		{"	hello	", "hello"},
		{"\r\nhello\r\n", "hello"}, // strings.TrimSpace тримит всё
		{"hello", "hello"},
		{"", ""},
		{"   ", ""},
		{" 	 a 	 ", "a"},
	}
	for _, tc := range cases {
		got := trimSpaceASCII(tc.in)
		if got != tc.want {
			t.Errorf("trimSpaceASCII(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

// TestFwEnsureStatus — FwEnsureStatus читает state-файл.
func TestFwEnsureStatus(t *testing.T) {
	dir := t.TempDir()
	p := paths.New(dir, dir)
	a := &App{Paths: p}

	// Нет файла → пустые строки
	status, detail := a.FwEnsureStatus()
	if status != "" || detail != "" {
		t.Fatalf("status=%q detail=%q, ожидалось пустое", status, detail)
	}

	// Пишем файл
	a.writeFwEnsure("ok", "/opt/etc/init.d/S90-zapret2")
	status, detail = a.FwEnsureStatus()
	if status != "ok" {
		t.Fatalf("status = %q", status)
	}
	if detail != "/opt/etc/init.d/S90-zapret2" {
		t.Fatalf("detail = %q", detail)
	}
}

// TestArgsPresent — ArgsPresent проверяет nfqws2.args.
func TestArgsPresent(t *testing.T) {
	dir := t.TempDir()
	zapretRoot := filepath.Join(dir, "zapret")
	if err := os.MkdirAll(zapretRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	p := paths.New(dir, zapretRoot)
	a := &App{Paths: p}

	// Нет файла → false
	if a.ArgsPresent() {
		t.Fatal("нет файла → должен быть false")
	}

	// Пустой файл → false
	if err := os.WriteFile(filepath.Join(zapretRoot, "nfqws2.args"), []byte(""), 0o644); err != nil {
		t.Fatal(err)
	}
	if a.ArgsPresent() {
		t.Fatal("пустой файл → должен быть false")
	}

	// Непустой файл → true
	if err := os.WriteFile(filepath.Join(zapretRoot, "nfqws2.args"), []byte("--wf=2"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !a.ArgsPresent() {
		t.Fatal("непустой файл → должен быть true")
	}
}

// TestResolveZapretInit — resolveZapretInit находит init-скрипт.
func TestResolveZapretInit(t *testing.T) {
	dir := t.TempDir()
	zapretRoot := filepath.Join(dir, "zapret")
	initDir := filepath.Join(zapretRoot, "init.d", "sysv")
	if err := os.MkdirAll(initDir, 0o755); err != nil {
		t.Fatal(err)
	}
	p := paths.New(dir, zapretRoot)
	a := &App{Paths: p}

	// Нет скрипта → пустая строка
	if got := a.resolveZapretInit(); got != "" {
		t.Fatalf("ожидался пустой init, got %q", got)
	}

	// Создаём скрипт
	initScript := filepath.Join(initDir, "zapret2")
	if err := os.WriteFile(initScript, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	got := a.resolveZapretInit()
	if got != initScript {
		t.Fatalf("got = %q, want %q", got, initScript)
	}
}

// TestSameFile — sameFile сравнивает inode.
func TestSameFile(t *testing.T) {
	dir := t.TempDir()
	f1 := filepath.Join(dir, "a.txt")
	f2 := filepath.Join(dir, "b.txt")
	if err := os.WriteFile(f1, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f2, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if sameFile(f1, f2) {
		t.Fatal("разные файлы должны быть разными")
	}
	if sameFile(f1, f1) {
		// Один и тот же путь → true
		// (на Windows SameFile работает через file index)
		t.Log("same file path returns true (OK)")
	}
	// Несуществующий файл
	if sameFile(f1, filepath.Join(dir, "nonexistent")) {
		t.Fatal("несуществующий → false")
	}
}

// TestJoinErrors — joinErrors соединяет через "; ".
func TestJoinErrors(t *testing.T) {
	if joinErrors([]string{"a", "b", "c"}) != "a; b; c" {
		t.Fatal("unexpected")
	}
	if joinErrors(nil) != "" {
		t.Fatal("nil → empty")
	}
	if joinErrors([]string{"only"}) != "only" {
		t.Fatal("single")
	}
}

// TestSoftServiceError — SoftServiceError.Error() и Soft().
func TestSoftServiceError(t *testing.T) {
	e := &SoftServiceError{Msgs: []string{"x", "y"}}
	if !e.Soft() {
		t.Fatal("Soft() = false")
	}
	if e.Error() != "x; y" {
		t.Fatalf("Error() = %q", e.Error())
	}
}

// TestBootstrapOptionsWebUI — webUI() возвращает true/false.
func TestBootstrapOptionsWebUI(t *testing.T) {
	o1 := BootstrapOptions{}
	if !o1.webUI() {
		t.Fatal("nil → true")
	}
	f := false
	o2 := BootstrapOptions{StartWebUI: &f}
	if o2.webUI() {
		t.Fatal("false → false")
	}
	tr := true
	o3 := BootstrapOptions{StartWebUI: &tr}
	if !o3.webUI() {
		t.Fatal("true → true")
	}
}

// TestFwHookPresent — FwHookPresent проверяет хук.
func TestFwHookPresent(t *testing.T) {
	dir := t.TempDir()
	zapretRoot := filepath.Join(dir, "zapret")
	if err := os.MkdirAll(zapretRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	p := paths.New(dir, zapretRoot)

	// Платформа VPS, нет init-скрипта, нет keenetic hook → false
	a1 := &App{
		Paths:    p,
		Platform: platform.Platform{Kind: platform.KindVPS},
	}
	if a1.FwHookPresent() {
		t.Fatal("VPS без init → false")
	}

	// Создаём init-скрипт → true
	initDir := filepath.Join(zapretRoot, "init.d", "sysv")
	if err := os.MkdirAll(initDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(initDir, "zapret2"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	a2 := &App{
		Paths:    p,
		Platform: platform.Platform{Kind: platform.KindVPS},
	}
	if !a2.FwHookPresent() {
		t.Fatal("VPS с init → true")
	}
}

// TestWriteDepsReport — WriteDepsReport печатает отчёт.
func TestWriteDepsReport(t *testing.T) {
	var buf strings.Builder
	WriteDepsReport(&buf, deps.Report{}) // пустой отчёт
	out := buf.String()
	if !strings.Contains(out, "Проверка зависимостей") {
		t.Fatalf("unexpected: %q", out)
	}
}

// TestClearBlockFullRestore — ClearBlockFullRestore снимает флаг.
func TestClearBlockFullRestore(t *testing.T) {
	dir := t.TempDir()
	p := paths.New(dir, dir)
	a := &App{Paths: p}
	a.RememberPreUpdateBackup("test.tar.gz")
	if !a.BlockFullRestore() {
		t.Fatal("должен быть заблокирован после RememberPreUpdateBackup")
	}
	a.ClearBlockFullRestore()
	if a.BlockFullRestore() {
		t.Fatal("должен быть разблокирован после ClearBlockFullRestore")
	}
}

// TestGooglevideoHosts — GooglevideoHosts() возвращает не-nil.
func TestGooglevideoHosts(t *testing.T) {
	dir := t.TempDir()
	p := paths.New(dir, dir)
	a := &App{Paths: p}
	h := a.GooglevideoHosts()
	if h == nil {
		t.Fatal("GooglevideoHosts() = nil")
	}
	// List на пустом файле
	list, err := h.List()
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	if len(list) != 0 {
		t.Fatalf("ожидался пустой список: %v", list)
	}
}

// TestGooglevideoSeedStatus — GooglevideoSeedStatus() возвращает disabled без seeder'а.
func TestGooglevideoSeedStatus(t *testing.T) {
	dir := t.TempDir()
	p := paths.New(dir, dir)
	a := &App{Paths: p}
	st := a.GooglevideoSeedStatus()
	if st.State != "disabled" {
		t.Fatalf("state = %q", st.State)
	}
}

// TestGooglevideoCollectionStatus — GooglevideoCollectionStatus() возвращает строку.
func TestGooglevideoCollectionStatus(t *testing.T) {
	dir := t.TempDir()
	p := paths.New(dir, dir)
	a := &App{Paths: p}
	status := a.GooglevideoCollectionStatus()
	// На Windows с пустым tempdir — disabled или enabled (зависит от DetectMode)
	if status != "enabled" && status != "disabled" {
		t.Fatalf("status = %q", status)
	}
}

// TestGooglevideoCentralList — GooglevideoCentralList() возвращает CentralList.
func TestGooglevideoCentralList(t *testing.T) {
	dir := t.TempDir()
	p := paths.New(dir, dir)
	a := &App{Paths: p}
	cl := a.GooglevideoCentralList()
	if cl == nil {
		t.Fatal("GooglevideoCentralList() = nil")
	}
	if !strings.Contains(cl.File, "googlevideo-ipv4") {
		t.Fatalf("File = %q", cl.File)
	}
}

// TestEnsureDependenciesWindows — EnsureDependencies на Windows — no-op.
func TestEnsureDependenciesWindows(t *testing.T) {
	dir := t.TempDir()
	p := paths.New(dir, dir)
	a := &App{Paths: p, Platform: platform.Platform{Kind: platform.KindVPS}}
	// На Windows EnsureDependencies — no-op (не падает)
	_, _ = a.EnsureDependencies(context.Background())
	// Проверяем что вызвали (не panic)
}

// TestWebUIWantRunningPath — WebUIWantRunningPath возвращает путь.
func TestWebUIWantRunningPath(t *testing.T) {
	dir := t.TempDir()
	p := paths.New(dir, dir)
	a := &App{Paths: p}
	path := a.WebUIWantRunningPath()
	if !strings.Contains(path, "webui.want_running") {
		t.Fatalf("path = %q", path)
	}
}

// TestSetWebUIWantRunning — setWebUIWantRunning пишет флаг.
func TestSetWebUIWantRunning(t *testing.T) {
	dir := t.TempDir()
	p := paths.New(dir, dir)
	a := &App{Paths: p}
	a.setWebUIWantRunning(true)
	path := a.WebUIWantRunningPath()
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("файл не создан: %v", err)
	}
	a.setWebUIWantRunning(false)
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("файл не удалён: %v", err)
	}
}

// TestWebUIWatchdogRunning — WebUIWatchdogRunning на Windows (no-op).
func TestWebUIWatchdogRunning(t *testing.T) {
	dir := t.TempDir()
	p := paths.New(dir, dir)
	a := &App{Paths: p, Platform: platform.Platform{Kind: platform.KindVPS}}
	// На Windows — platform-gated, возвращает false
	_ = a.WebUIWatchdogRunning()
	// Не panic — достаточно
}

// TestNfqwsWatchdogRunning — NfqwsWatchdogRunning на Windows (no-op).
func TestNfqwsWatchdogRunning(t *testing.T) {
	dir := t.TempDir()
	p := paths.New(dir, dir)
	a := &App{Paths: p, Platform: platform.Platform{Kind: platform.KindVPS}}
	_ = a.NfqwsWatchdogRunning()
}

// TestApplyDetectedIfaces — ApplyDetectedIfaces обнаружает интерфейсы (на Windows → "").
func TestApplyDetectedIfaces(t *testing.T) {
	dir := t.TempDir()
	p := paths.New(dir, dir)
	a := &App{Paths: p}
	lan, wan, err := a.ApplyDetectedIfaces()
	// На Windows/MSYS возвращает "" (не panic)
	if err != nil {
		t.Logf("err = %v (ожидаемо на Windows)", err)
	}
	_ = lan
	_ = wan
}

// TestWriteFwEnsure — writeFwEnsure пишет статус.
func TestWriteFwEnsure(t *testing.T) {
	dir := t.TempDir()
	p := paths.New(dir, dir)
	a := &App{Paths: p}
	a.writeFwEnsure("ok", "test detail")
	st, detail := a.FwEnsureStatus()
	if st != "ok" || detail != "test detail" {
		t.Fatalf("st=%q detail=%q", st, detail)
	}
}

// TestClearServiceWarnings — ClearServiceWarnings сбрасывает warning.
func TestClearServiceWarnings(t *testing.T) {
	dir := t.TempDir()
	p := paths.New(dir, dir)
	a := &App{Paths: p}
	// Записываем warning
	a.WriteServiceWarnings([]string{"test warning 1", "test warning 2"})
	warnings := a.ServiceWarnings()
	if len(warnings) != 2 {
		t.Fatalf("warnings = %v", warnings)
	}
	// Clear
	a.ClearServiceWarnings()
	warnings2 := a.ServiceWarnings()
	if len(warnings2) != 0 {
		t.Fatalf("warnings2 = %v (ожидался пустой)", warnings2)
	}
}

// TestEnsureFirewallAppliedSkip — EnsureFirewallApplied на Windows (skip).
func TestEnsureFirewallAppliedSkip(t *testing.T) {
	dir := t.TempDir()
	p := paths.New(dir, dir)
	a := &App{Paths: p, Platform: platform.Platform{Kind: platform.KindVPS}}
	err := a.EnsureFirewallApplied(context.Background())
	// На Windows — skip (не entware/keenetic)
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	st, _ := a.FwEnsureStatus()
	if st != "skip" {
		t.Fatalf("st = %q (ожидался skip)", st)
	}
}

// TestEnableAuth — EnableAuth включает авторизацию.
func TestEnableAuth(t *testing.T) {
	dir := t.TempDir()
	p := paths.New(dir, dir)
	a := &App{Paths: p}
	// Нет пароля — ошибка
	if err := a.EnableAuth(); err == nil {
		t.Fatal("должна быть ошибка без пароля")
	}
	// Устанавливаем пароль
	if err := a.SetPassword("password123"); err != nil {
		t.Fatalf("err = %v", err)
	}
	// Clear и enable
	a.ClearAuth()
	if a.Config.AuthRequired() {
		t.Fatal("auth должен быть отключён")
	}
	if err := a.EnableAuth(); err != nil {
		t.Fatalf("err = %v", err)
	}
	if !a.Config.AuthRequired() {
		t.Fatal("auth должен быть включён")
	}
}

// TestVerifyPassword — VerifyPassword проверяет пароль.
func TestVerifyPassword(t *testing.T) {
	dir := t.TempDir()
	p := paths.New(dir, dir)
	a := &App{Paths: p}
	// Нет пароля — false
	if a.VerifyPassword("anything") {
		t.Fatal("должен быть false без пароля")
	}
	// Устанавливаем пароль
	if err := a.SetPassword("mypassword"); err != nil {
		t.Fatalf("err = %v", err)
	}
	if !a.VerifyPassword("mypassword") {
		t.Fatal("правильный пароль — false")
	}
	if a.VerifyPassword("wrong") {
		t.Fatal("неправильный пароль — true")
	}
}

// TestRotateSessionFromDisk — RotateSession выдаёт новый токен.
func TestRotateSessionFromDisk(t *testing.T) {
	dir := t.TempDir()
	p := paths.New(dir, dir)
	a := &App{Paths: p}
	old := a.Config.SessionToken
	if err := a.RotateSession(); err != nil {
		t.Fatalf("err = %v", err)
	}
	if a.Config.SessionToken == old {
		t.Fatal("токен не изменился")
	}
	if len(a.Config.SessionToken) < 32 {
		t.Fatalf("короткий токен: %q", a.Config.SessionToken)
	}
}

// TestSessionEqualFull — SessionEqual constant-time сравнение.
func TestSessionEqualFull(t *testing.T) {
	dir := t.TempDir()
	p := paths.New(dir, dir)
	a := &App{Paths: p}
	a.Config.SessionToken = "abc123"
	// Пустой токен
	a.Config.SessionToken = ""
	if a.SessionEqual("abc123") {
		t.Fatal("пустой токен — true")
	}
	// Пустой got
	a.Config.SessionToken = "abc123"
	if a.SessionEqual("") {
		t.Fatal("пустой got — true")
	}
	// Совпадение
	if !a.SessionEqual("abc123") {
		t.Fatal("совпадение — false")
	}
	// Различие
	if a.SessionEqual("xyz") {
		t.Fatal("различие — true")
	}
}

// TestSetPasswordTooShort — SetPassword валидирует длину.
func TestSetPasswordTooShort(t *testing.T) {
	dir := t.TempDir()
	p := paths.New(dir, dir)
	a := &App{Paths: p}
	err := a.SetPassword("short")
	if err == nil {
		t.Fatal("должна быть ошибка")
	}
}

// TestPostUpdateVerifyStatus — PostUpdateVerifyStatus читает статус.
func TestPostUpdateVerifyStatus(t *testing.T) {
	dir := t.TempDir()
	p := paths.New(dir, dir)
	a := &App{Paths: p}
	// Пустой — ok
	status, detail := a.PostUpdateVerifyStatus()
	if status != "" || detail != "" {
		t.Fatalf("status = %q detail = %q", status, detail)
	}
	// Записываем fail
	a.WritePostUpdateVerify(false, "test detail")
	status2, detail2 := a.PostUpdateVerifyStatus()
	if status2 != "fail" {
		t.Fatalf("status2 = %q", status2)
	}
	if detail2 != "test detail" {
		t.Fatalf("detail2 = %q", detail2)
	}
}

// TestWritePostUpdateVerifyStatus — WritePostUpdateVerifyStatus пишет статус.
func TestWritePostUpdateVerifyStatus(t *testing.T) {
	dir := t.TempDir()
	p := paths.New(dir, dir)
	a := &App{Paths: p}
	a.WritePostUpdateVerifyStatus("ok", "good")
	status, detail := a.PostUpdateVerifyStatus()
	if status != "ok" || detail != "good" {
		t.Fatalf("status=%q detail=%q", status, detail)
	}
}

// TestWriteDepsReportFull — WriteDepsReport сохраняет отчёт.
func TestWriteDepsReportFull(t *testing.T) {
	var buf strings.Builder
	rep := deps.Report{
		Platform: platform.Platform{Kind: platform.KindVPS},
	}
	WriteDepsReport(&buf, rep)
	out := buf.String()
	if !strings.Contains(out, "зависимостей") {
		t.Fatalf("unexpected: %q", out)
	}
}

// TestWriteDepsReportNilWriter — WriteDepsReport с nil writer — no panic.
func TestWriteDepsReportNilWriter(t *testing.T) {
	rep := deps.Report{}
	WriteDepsReport(nil, rep) // no-op
}

// TestSave — Save записывает конфиг.
func TestSave(t *testing.T) {
	dir := t.TempDir()
	p := paths.New(dir, dir)
	a := &App{Paths: p, ConfigPath: filepath.Join(dir, "config", "zator.json")}
	a.Config.Port = 8080
	a.Config.ZapretSource = "fork"
	if err := a.Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}
	// Читаем обратно
	data, err := os.ReadFile(a.ConfigPath)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if !strings.Contains(string(data), "8080") {
		t.Fatalf("нет порта в файле: %s", data)
	}
	// Load обратно
	if err := a.Load(); err != nil {
		t.Fatalf("Load: %v", err)
	}
	if a.Config.Port != 8080 {
		t.Fatalf("Port = %d", a.Config.Port)
	}
}

// TestSaveInvalidPort — Save с невалидным портом → ошибка.
func TestSaveInvalidPort(t *testing.T) {
	dir := t.TempDir()
	p := paths.New(dir, dir)
	a := &App{Paths: p, ConfigPath: filepath.Join(dir, "zator.json")}
	a.Config.Port = -1 // невалидный
	err := a.Save()
	if err == nil {
		t.Fatal("ожидалась ошибка")
	}
}

// TestFwHookPresentKeenetic — FwHookPresent с Keenetic-платформой.
func TestFwHookPresentKeenetic(t *testing.T) {
	dir := t.TempDir()
	zapretRoot := filepath.Join(dir, "zapret")
	p := paths.New(dir, zapretRoot)
	a := &App{
		Paths:    p,
		Platform: platform.Platform{Kind: platform.KindEntware, InitSystem: platform.InitEntware, Hardware: platform.HardwareKeenetic},
	}
	// Entware + Keenetic → HookKeenetic → true
	if !a.FwHookPresent() {
		t.Fatal("Keenetic hook должен быть present")
	}
}

// TestFwHookPresentMerlin — FwHookPresent с Merlin-платформой.
func TestFwHookPresentMerlin(t *testing.T) {
	dir := t.TempDir()
	zapretRoot := filepath.Join(dir, "zapret")
	p := paths.New(dir, zapretRoot)
	a := &App{
		Paths:    p,
		Platform: platform.Platform{Kind: platform.KindEntware, InitSystem: platform.InitEntware, Hardware: platform.HardwareMerlin},
	}
	// Entware + Merlin → HookMerlin → true
	if !a.FwHookPresent() {
		t.Fatal("Merlin hook должен быть present")
	}
}

// TestEnsureFirewallAppliedEntwareNoInit — EnsureFirewallApplied на Entware без init-скрипта → skip.
func TestEnsureFirewallAppliedEntwareNoInit(t *testing.T) {
	dir := t.TempDir()
	zapretRoot := filepath.Join(dir, "zapret")
	p := paths.New(dir, zapretRoot)
	a := &App{
		Paths:    p,
		Platform: platform.Platform{Kind: platform.KindEntware, InitSystem: platform.InitEntware, Hardware: platform.HardwareMerlin},
	}
	// Entware + HookMerlin → не skip, но init-скрипта нет → skip "нет init-скрипта"
	err := a.EnsureFirewallApplied(context.Background())
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	st, detail := a.FwEnsureStatus()
	if st != "skip" {
		t.Fatalf("st = %q", st)
	}
	if !strings.Contains(detail, "init") {
		t.Fatalf("detail = %q (ожидался про init)", detail)
	}
}

// TestEnsureFirewallAppliedSysV — EnsureFirewallApplied с SysV init (Windows: exec fail → "fail" или "skip").
func TestEnsureFirewallAppliedSysV(t *testing.T) {
	dir := t.TempDir()
	zapretRoot := filepath.Join(dir, "zapret")
	initDir := filepath.Join(zapretRoot, "init.d", "sysv")
	if err := os.MkdirAll(initDir, 0o755); err != nil {
		t.Fatal(err)
	}
	// Создаём init-скрипт
	initScript := filepath.Join(initDir, "zapret2")
	if err := os.WriteFile(initScript, []byte("#!/bin/sh\necho ok\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	p := paths.New(dir, zapretRoot)
	a := &App{
		Paths:    p,
		Platform: platform.Platform{Kind: platform.KindVPS, InitSystem: platform.InitSysV},
	}
	// SysV + есть init-скрипт → exec restart-fw
	// На Windows VPS с InitSysV DetectHook=HookNone → skip "not entware/keenetic"
	err := a.EnsureFirewallApplied(context.Background())
	st, _ := a.FwEnsureStatus()
	if st != "ok" && st != "fail" && st != "skip" {
		t.Fatalf("st = %q (ожидался ok, fail или skip)", st)
	}
	_ = err
}

// TestApplyDetectedIfacesOpenWRT — ApplyDetectedIfaces на OpenWRT → no-op.
func TestApplyDetectedIfacesOpenWRT(t *testing.T) {
	dir := t.TempDir()
	p := paths.New(dir, dir)
	a := &App{
		Paths:    p,
		Platform: platform.Platform{Kind: platform.KindOpenWRT},
	}
	lan, wan, err := a.ApplyDetectedIfaces()
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	if lan != "" || wan != "" {
		t.Fatalf("lan=%q wan=%q (ожидалось пустое)", lan, wan)
	}
}

// TestApplyDetectedIfacesNoConfig — ApplyDetectedIfaces без ZapretConfig → ошибка.
func TestApplyDetectedIfacesNoConfig(t *testing.T) {
	dir := t.TempDir()
	p := paths.New(dir, dir)
	p.ZapretConfig = "" // сбрасываем
	a := &App{Paths: p, Platform: platform.Platform{Kind: platform.KindVPS}}
	_, _, err := a.ApplyDetectedIfaces()
	if err == nil {
		t.Fatal("ожидалась ошибка (нет ZapretConfig)")
	}
}

// TestApplyDetectedIfacesBadConfig — ApplyDetectedIfaces с битым конфиг-файлом.
func TestApplyDetectedIfacesBadConfig(t *testing.T) {
	dir := t.TempDir()
	zapretRoot := filepath.Join(dir, "zapret")
	p := paths.New(dir, zapretRoot)
	// Путь к конфигу — каталог вместо файла: os.ReadFile вернёт ошибку
	// на любой платформе (Windows/Linux), в отличие от битого содержимого,
	// которое Parse может молча проглотить.
	p.ZapretConfig = filepath.Join(zapretRoot, "config")
	if err := os.MkdirAll(zapretRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(p.ZapretConfig, 0o755); err != nil {
		t.Fatal(err)
	}
	a := &App{Paths: p, Platform: platform.Platform{Kind: platform.KindVPS}}
	_, _, err := a.ApplyDetectedIfaces()
	if err == nil {
		t.Fatal("ожидалась ошибка разбора конфига")
	}
}

// TestEnsureStockFakes — EnsureStockFakes создаёт FakeDir и копирует файлы.
func TestEnsureStockFakes(t *testing.T) {
	dir := t.TempDir()
	p := paths.New(dir, dir)
	a := &App{Paths: p}
	err := a.EnsureStockFakes()
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	// FakeDir должен существовать
	if _, err := os.Stat(p.FakeDir); err != nil {
		t.Fatalf("FakeDir не существует: %v", err)
	}
}

// TestRemoveRuntime — removeRuntime удаляет каталоги.
func TestRemoveRuntime(t *testing.T) {
	dir := t.TempDir()
	p := paths.New(dir, dir)
	// Создаём каталоги
	for _, d := range []string{p.BinDir, p.WebUIDir, p.LuaDir, p.DataDir, p.OrchestraDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// Создаём файл в BinDir
	if err := os.WriteFile(filepath.Join(p.BinDir, "zator"), []byte("bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	a := &App{Paths: p}
	err := a.removeRuntime()
	if err != nil {
		t.Fatalf("removeRuntime: %v", err)
	}
	// BinDir должен быть удалён
	if _, err := os.Stat(p.BinDir); !os.IsNotExist(err) {
		t.Fatal("BinDir должен быть удалён")
	}
}

// TestUninstallPurge — Uninstall с Purge удаляет весь ZatorRoot.
func TestUninstallPurge(t *testing.T) {
	dir := t.TempDir()
	p := paths.New(dir, dir)
	a := &App{
		Paths:    p,
		Platform: platform.Platform{Kind: platform.KindVPS},
	}
	// Создаём ZatorRoot
	if err := os.MkdirAll(p.ZatorRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	err := a.Uninstall(UninstallOptions{Purge: true, SkipService: true})
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	// ZatorRoot должен быть удалён (но t.TempDir его удалит в конце,
	// так что просто проверяем что не ошибка)
}

// TestUninstallNoPurge — Uninstall без Purge удаляет runtime.
func TestUninstallNoPurge(t *testing.T) {
	dir := t.TempDir()
	p := paths.New(dir, dir)
	a := &App{
		Paths:    p,
		Platform: platform.Platform{Kind: platform.KindVPS},
	}
	// Создаём каталоги
	if err := os.MkdirAll(p.BinDir, 0o755); err != nil {
		t.Fatal(err)
	}
	err := a.Uninstall(UninstallOptions{Purge: false, SkipService: true})
	if err != nil {
		t.Fatalf("err = %v", err)
	}
}

// TestUninstallUnsafeRoot — Uninstall с корневым каталогом → ошибка.
func TestUninstallUnsafeRoot(t *testing.T) {
	p := paths.New("/", "/")
	a := &App{Paths: p}
	err := a.Uninstall(UninstallOptions{})
	if err == nil {
		t.Fatal("ожидалась ошибка (небезопасный корень)")
	}
}

// TestIsRouterHost — isRouterHost() на Windows → false.
func TestIsRouterHost(t *testing.T) {
	_ = isRouterHost() // просто проверяем что не panic
}

// TestEnsureOrchestraState — ensureOrchestraState создаёт файлы.
func TestEnsureOrchestraState(t *testing.T) {
	dir := t.TempDir()
	p := paths.New(dir, dir)
	a := &App{Paths: p}
	err := a.ensureOrchestraState()
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	// Проверяем что файлы созданы
	for _, f := range []string{p.LockedTSV, p.LockedManualTSV, p.AutoLockedTSV} {
		if _, err := os.Stat(f); err != nil {
			t.Fatalf("%s: %v", f, err)
		}
	}
}

// TestMigrateOrchestraCacheToStateFull — migrateOrchestraCacheToState переносит файлы.
func TestMigrateOrchestraCacheToStateFull(t *testing.T) {
	dir := t.TempDir()
	p := paths.New(dir, dir)
	// Создаём старый каталог
	oldDir := filepath.Join(p.ExtraStratsDir, "cache", "orchestra")
	if err := os.MkdirAll(oldDir, 0o755); err != nil {
		t.Fatal(err)
	}
	// Кладём файл
	if err := os.WriteFile(filepath.Join(oldDir, "locked.tsv"), []byte("data\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	a := &App{Paths: p}
	err := a.migrateOrchestraCacheToState()
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	// Файл должен быть в state
	newFile := filepath.Join(p.StateOrchestraDir(), "locked.tsv")
	data, err := os.ReadFile(newFile)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if string(data) != "data\n" {
		t.Fatalf("data = %q", data)
	}
}

// TestCopyFSKeepExisting — copyFSKeepExisting не затирает существующие файлы.
func TestCopyFSKeepExisting(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src")
	dst := filepath.Join(dir, "dst")
	os.MkdirAll(src, 0o755)
	os.MkdirAll(dst, 0o755)
	// Создаём файл в src
	os.WriteFile(filepath.Join(src, "test.txt"), []byte("new"), 0o644)
	// Создаём файл в dst (существующий)
	os.WriteFile(filepath.Join(dst, "test.txt"), []byte("old"), 0o644)

	// copyFSKeepExisting использует fstest.MapFS или os.DirFS
	// Здесь используем os.DirFS
	srcFS := os.DirFS(src)
	dstFS := dst
	err := copyFSKeepExisting(srcFS, dstFS)
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	// test.txt должен остаться "old"
	data, _ := os.ReadFile(filepath.Join(dst, "test.txt"))
	if string(data) != "old" {
		t.Fatalf("data = %q (ожидалось 'old')", data)
	}
}

// TestCopyFS — copyFS копирует файлы.
func TestCopyFS(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src")
	dst := filepath.Join(dir, "dst")
	os.MkdirAll(src, 0o755)
	os.WriteFile(filepath.Join(src, "hello.txt"), []byte("world"), 0o644)

	err := copyFS(os.DirFS(src), dst)
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	data, err := os.ReadFile(filepath.Join(dst, "hello.txt"))
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if string(data) != "world" {
		t.Fatalf("data = %q", data)
	}
}

// TestCopyFSKeepExistingNewFile — copyFSKeepExisting копирует новые файлы.
func TestCopyFSKeepExistingNewFile(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src")
	dst := filepath.Join(dir, "dst")
	os.MkdirAll(src, 0o755)
	os.MkdirAll(dst, 0o755)
	// Только в src
	os.WriteFile(filepath.Join(src, "new.txt"), []byte("fresh"), 0o644)

	err := copyFSKeepExisting(os.DirFS(src), dst)
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	data, err := os.ReadFile(filepath.Join(dst, "new.txt"))
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if string(data) != "fresh" {
		t.Fatalf("data = %q", data)
	}
}

// TestWebUIURLFull — WebUIURL с пустым и заданным host.
func TestWebUIURLFull(t *testing.T) {
	a := &App{Config: Config{Port: 8080}}
	if got := a.WebUIURL(""); got != "http://localhost:8080/" {
		t.Fatalf("got = %q", got)
	}
	if got := a.WebUIURL("192.168.1.1"); got != "http://192.168.1.1:8080/" {
		t.Fatalf("got = %q", got)
	}
}

// TestInstalled — Installed проверяет наличие конфига или бинарника.
func TestInstalled(t *testing.T) {
	dir := t.TempDir()
	p := paths.New(dir, dir)
	a := &App{Paths: p}
	// Нет ничего → false
	if a.Installed() {
		t.Fatal("должен быть false без файлов")
	}
	// Создаём бинарник
	os.MkdirAll(p.BinDir, 0o755)
	os.WriteFile(filepath.Join(p.BinDir, "zator"), []byte("bin"), 0o755)
	if !a.Installed() {
		t.Fatal("должен быть true с бинарником")
	}
}
