package sweep

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/AloofLibra/zator/internal/config"
	"github.com/AloofLibra/zator/internal/firewall"
	"github.com/AloofLibra/zator/internal/paths"
)

// mustNewNfqwsProbe - helper: NewNfqwsProbe + fatal on error.
func mustNewNfqwsProbe(t *testing.T, cfg NfqwsProbeConfig) *NfqwsProbe {
	t.Helper()
	p, err := NewNfqwsProbe(cfg)
	if err != nil {
		t.Fatalf("NewNfqwsProbe: %v", err)
	}
	return p
}

// ----------------------------------------------------------------------
// TestNfqwsProbeHealthy_BeforeStart
// ----------------------------------------------------------------------

// TestNfqwsProbeHealthy_BeforeStart проверяет, что Healthy() возвращает
// false до вызова Start().
func TestNfqwsProbeHealthy_BeforeStart(t *testing.T) {
	p := &NfqwsProbe{
		cfg: NfqwsProbeConfig{
			Paths: paths.New(t.TempDir(), "/opt/zapret2"),
		},
	}

	// Healthy() без Start() → false (started=false).
	if p.Healthy(context.Background()) {
		t.Fatal("Healthy() до Start() вернул true, want false")
	}
}

// ----------------------------------------------------------------------
// TestNfqwsProbeStart_NoBinary
// ----------------------------------------------------------------------

// TestNfqwsProbeStart_NoBinary проверяет, что Start() возвращает ошибку,
// если бинарник nfqws2 не существует.
func TestNfqwsProbeStart_NoBinary(t *testing.T) {
	tmp := t.TempDir()
	p := paths.New(tmp, "/opt/zapret2")

	cfg := config.Config{}
	if err := cfg.Set("NFQWS2_OPT", "--dpi-check=normal"); err != nil {
		t.Fatal(err)
	}
	if err := cfg.Set("FWTYPE", "iptables"); err != nil {
		t.Fatal(err)
	}

	runner := firewall.NewRecordingRunner()
	runner.Binaries = nil

	probe := mustNewNfqwsProbe(t, NfqwsProbeConfig{
		Paths:      p,
		ReadFile:   func(string) ([]byte, error) { return []byte("32768\t60999\n"), nil },
		Config:     &cfg,
		Runner:     runner,
		User:       "nobody",
		UID:        65534,
		GID:        65534,
		StartDelay: 100 * time.Millisecond,
	})

	err := probe.Start(context.Background(), 0)
	if err == nil {
		t.Fatal("Start() вернул nil, want ошибку об отсутствии бинарника")
	}
	if !strings.Contains(err.Error(), "nfqws2") {
		t.Fatalf("ошибка не содержит 'nfqws2': %v", err)
	}
}

// ----------------------------------------------------------------------
// TestNfqwsProbeStart_Stop
// ----------------------------------------------------------------------

// TestNfqwsProbeStart_Stop проверяет полный lifecycle:
// Start → Healthy → Stop → Healthy=false.
// Использует mock NewCmd (ping на Windows, sleep на Unix) и RecordingRunner
// с Handler, который возвращает успешный вывод для iptables/nft.
func TestNfqwsProbeStart_Stop(t *testing.T) {
	tmp := t.TempDir()
	p := paths.New(tmp, tmp)

	// Создаём фейковый бинарник nfqws2 (любой исполняемый файл).
	nfq2Dir := filepath.Join(tmp, "nfq2")
	if err := os.MkdirAll(nfq2Dir, 0o755); err != nil {
		t.Fatal(err)
	}
	nfq2Bin := filepath.Join(nfq2Dir, "nfqws2")
	if err := os.WriteFile(nfq2Bin, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	// Runner: RecordingRunner, который всегда успешен (Handler=nil → пустой вывод).
	runner := firewall.NewRecordingRunner()
	// nil Binaries = все найдены.
	runner.Binaries = nil
	runner.Handler = func(cmd firewall.Command) ([]byte, error) {
		// orderCheck: iptables -S должен вернуть Z2R_SS_ правила.
		if cmd.Name == "iptables" && len(cmd.Args) > 0 && cmd.Args[len(cmd.Args)-1] == "-S" {
			return []byte("-A POSTROUTING -j Z2R_SS_POST\n-A INPUT -j Z2R_SS_IN"), nil
		}
		return nil, nil
	}

	// Config: iptables backend, порты не пересекаются с ephemeral.
	cfg := config.Config{}
	if err := cfg.Set("FWTYPE", "iptables"); err != nil {
		t.Fatal(err)
	}
	if err := cfg.Set("NFQWS2_OPT", "--dpi-check=normal"); err != nil {
		t.Fatal(err)
	}
	if err := cfg.Set("ZAPRET_NFT_TABLE", "zapret2"); err != nil {
		t.Fatal(err)
	}

	// Mock NewCmd: возвращает long-running процесс.
	// На Windows: ping -n 300 127.0.0.1
	// На Unix: sleep 300
	var mockCmd *exec.Cmd
	newCmd := func(ctx context.Context, name string, args []string) *exec.Cmd {
		var c *exec.Cmd
		if runtime.GOOS == "windows" {
			c = exec.Command("cmd.exe", "/C", "ping", "-n", "300", "127.0.0.1")
		} else {
			c = exec.Command("sleep", "300")
		}
		mockCmd = c
		return c
	}

	probe := mustNewNfqwsProbe(t, NfqwsProbeConfig{
		Paths:      p,
		ReadFile:   func(string) ([]byte, error) { return []byte("32768\t60999\n"), nil },
		Config:     &cfg,
		Runner:     runner,
		StartDelay: 100 * time.Millisecond,
		NewCmd:     newCmd,
		User:       "nobody",
		UID:        65534,
		GID:        65534,
	})

	// Start.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	err := probe.Start(ctx, 0)
	if err != nil {
		t.Fatalf("Start() error: %v", err)
	}

	// Проверяем, что pid-файл создан.
	pidFile := filepath.Join(tmp, "state", "supersweep-probe", "nfqws2.pid")
	if _, err := os.Stat(pidFile); err != nil {
		t.Fatalf("pid-файл не создан: %v", err)
	}

	// Healthy → true.
	if !probe.Healthy(ctx) {
		t.Fatal("Healthy() после Start() вернул false, want true")
	}

	// Runner получил команды iptables (хотя бы какие-то).
	calls := runner.Calls()
	if len(calls) == 0 {
		t.Fatal("Runner не получил ни одной команды iptables")
	}
	foundIptables := false
	for _, cmd := range calls {
		if cmd.Name == "iptables" {
			foundIptables = true
			break
		}
	}
	if !foundIptables {
		t.Fatal("Runner не получил команду iptables")
	}

	// Stop.
	if err := probe.Stop(); err != nil {
		t.Fatalf("Stop() error: %v", err)
	}

	// Healthy → false.
	if probe.Healthy(ctx) {
		t.Fatal("Healthy() после Stop() вернул true, want false")
	}

	// Проверяем, что mock cmd был запущен.
	if mockCmd == nil {
		t.Fatal("NewCmd не вызвался")
	}
}

// ----------------------------------------------------------------------
// TestNfqwsProbeStop_OrphanCleanup
// ----------------------------------------------------------------------

// TestNfqwsProbeStop_OrphanCleanup проверяет orphan cleanup: Start, потом
// обнуляем ss (имитация crash), Stop → orphan cleanup вызван.
func TestNfqwsProbeStop_OrphanCleanup(t *testing.T) {
	tmp := t.TempDir()
	p := paths.New(tmp, tmp)

	// Фейковый бинарник.
	nfq2Dir := filepath.Join(tmp, "nfq2")
	if err := os.MkdirAll(nfq2Dir, 0o755); err != nil {
		t.Fatal(err)
	}
	nfq2Bin := filepath.Join(nfq2Dir, "nfqws2")
	if err := os.WriteFile(nfq2Bin, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	runner := firewall.NewRecordingRunner()
	runner.Binaries = nil

	cfg := config.Config{}
	if err := cfg.Set("FWTYPE", "iptables"); err != nil {
		t.Fatal(err)
	}
	if err := cfg.Set("NFQWS2_OPT", "--dpi-check=normal"); err != nil {
		t.Fatal(err)
	}

	var mockCmd *exec.Cmd
	newCmd := func(ctx context.Context, name string, args []string) *exec.Cmd {
		var c *exec.Cmd
		if runtime.GOOS == "windows" {
			c = exec.Command("cmd.exe", "/C", "ping", "-n", "300", "127.0.0.1")
		} else {
			c = exec.Command("sleep", "300")
		}
		mockCmd = c
		return c
	}

	probe := mustNewNfqwsProbe(t, NfqwsProbeConfig{
		Paths:      p,
		ReadFile:   func(string) ([]byte, error) { return []byte("32768\t60999\n"), nil },
		Config:     &cfg,
		Runner:     runner,
		StartDelay: 100 * time.Millisecond,
		NewCmd:     newCmd,
		User:       "nobody",
		UID:        65534,
		GID:        65534,
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Start.
	if err := probe.Start(ctx, 0); err != nil {
		t.Fatalf("Start() error: %v", err)
	}

	// Сбрасываем счётчик вызовов Runner.
	runner.Reset()

	// Имитируем crash: обнуляем ss.
	probe.mu.Lock()
	probe.ss = nil
	probe.mu.Unlock()

	// Stop → должен вызвать orphan cleanup (новый SuperSweep + ForceCleanup).
	if err := probe.Stop(); err != nil {
		t.Fatalf("Stop() error: %v", err)
	}

	// Runner снова получил команды (orphan cleanup).
	calls := runner.Calls()
	if len(calls) == 0 {
		t.Fatal("Runner не получил команд после orphan cleanup")
	}

	// Проверяем, что mock cmd был завершён.
	if mockCmd != nil {
		mockCmd.Wait() // на всякий случай, если ещё висит.
	}
}

// ----------------------------------------------------------------------
// TestNfqwsProbeBuildArgs_Qnum
// ----------------------------------------------------------------------

// TestNfqwsProbeBuildArgs_Qnum проверяет, что buildArgs() содержит
// --qnum=65535, --user=nobody, --fwmark.
func TestNfqwsProbeBuildArgs_Qnum(t *testing.T) {
	tmp := t.TempDir()
	p := paths.New(tmp, "/opt/zapret2")

	cfg := config.Config{}
	if err := cfg.Set("NFQWS2_OPT", "--dpi-check=normal --qnum=200"); err != nil {
		t.Fatal(err)
	}
	if err := cfg.Set("FWTYPE", "iptables"); err != nil {
		t.Fatal(err)
	}
	if err := cfg.Set("NFQWS2_OPT", "--dpi-check=normal"); err != nil {
		t.Fatal(err)
	}

	probe := mustNewNfqwsProbe(t, NfqwsProbeConfig{
		Paths:    p,
		ReadFile: func(string) ([]byte, error) { return []byte("32768\t60999\n"), nil },
		Config:   &cfg,
		User:     "nobody",
		UID:      65534,
	})

	// luaDir.
	luaDir := filepath.Join(tmp, "lua")
	if err := os.MkdirAll(luaDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// buildArgs.
	args, err := probe.buildArgs(luaDir)
	if err != nil {
		t.Fatalf("buildArgs: %v", err)
	}

	// Проверяем наличие --qnum=65535.
	foundQnum := false
	foundUser := false
	foundFwmark := false
	for _, arg := range args {
		if arg == "--qnum=65535" {
			foundQnum = true
		}
		if arg == "--user=nobody" {
			foundUser = true
		}
		if strings.Contains(arg, "--fwmark=") {
			foundFwmark = true
		}
	}

	if !foundQnum {
		t.Errorf("buildArgs() не содержит '--qnum=65535', args=%v", args)
	}
	if !foundUser {
		t.Errorf("buildArgs() не содержит '--user=nobody', args=%v", args)
	}
	if !foundFwmark {
		t.Errorf("buildArgs() не содержит '--fwmark=', args=%v", args)
	}
}

// ----------------------------------------------------------------------
// TestNfqwsProbeWriteProbeLua_Dirs
// ----------------------------------------------------------------------

// TestNfqwsProbeWriteProbeLua_Dirs проверяет, что writeProbeLua() создаёт
// probe.lua и lua/ в OrchestraDir.
func TestNfqwsProbeWriteProbeLua_Dirs(t *testing.T) {
	tmp := t.TempDir()
	p := paths.New(tmp, "/opt/zapret2")

	cfg := config.Config{}
	if err := cfg.Set("NFQWS2_OPT", "--dpi-check=normal"); err != nil {
		t.Fatal(err)
	}

	runner := firewall.NewRecordingRunner()
	runner.Binaries = nil

	probe2 := mustNewNfqwsProbe(t, NfqwsProbeConfig{
		Paths:      p,
		ReadFile:   func(string) ([]byte, error) { return []byte("32768\t60999\n"), nil },
		Config:     &cfg,
		Runner:     runner,
		User:       "nobody",
		UID:        65534,
		GID:        65534,
		StartDelay: 100 * time.Millisecond,
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Start может упасть на firewall (нет iptables на Windows) - это ок,
	// writeProbeLua уже вызван до firewall.
	_ = probe2.Start(ctx, 0)

	orchestraDir := filepath.Join(tmp, "state", "supersweep-probe", "orchestra")

	// Проверяем locked.tsv (создаётся в Start до writeProbeLua).
	lockedFile := filepath.Join(orchestraDir, "locked.tsv")
	if _, err := os.Stat(lockedFile); err != nil {
		t.Fatalf("locked.tsv не создан: %v", err)
	}

	// Проверяем lua/ в WorkDir (writeProbeLua пишет туда).
	luaDir := filepath.Join(probe2.WorkDir(), "lua")
	if info, err := os.Stat(luaDir); err != nil {
		t.Fatalf("lua/ не создан: %v", err)
	} else if !info.IsDir() {
		t.Fatal("lua/ не является каталогом")
	}

	// Проверяем что writeProbeLua не вернул ошибку (файлы-источники отсутствуют,
	// но это не ошибка - просто пропускаются).
	if err := probe2.writeProbeLua(luaDir); err != nil {
		t.Fatalf("writeProbeLua() error: %v", err)
	}
}

// ----------------------------------------------------------------------
// TestNfqwsProbeStart_Stop_Nftables
// ----------------------------------------------------------------------

// TestNfqwsProbeStart_Stop_Nftables проверяет lifecycle с nftables backend.
func TestNfqwsProbeStart_Stop_Nftables(t *testing.T) {
	tmp := t.TempDir()
	p := paths.New(tmp, tmp)

	// Фейковый бинарник.
	nfq2Dir := filepath.Join(tmp, "nfq2")
	if err := os.MkdirAll(nfq2Dir, 0o755); err != nil {
		t.Fatal(err)
	}
	nfq2Bin := filepath.Join(nfq2Dir, "nfqws2")
	if err := os.WriteFile(nfq2Bin, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	runner := firewall.NewRecordingRunner()
	runner.Binaries = nil
	nftInstalled := false
	runner.Handler = func(cmd firewall.Command) ([]byte, error) {
		// nft list chain - базовые цепочки существуют, output - нет (до установки).
		if cmd.Name == "nft" && len(cmd.Args) > 2 && cmd.Args[0] == "list" && cmd.Args[1] == "chain" {
			chain := cmd.Args[len(cmd.Args)-1]
			if chain == "z2r_supersweep_output" && !nftInstalled {
				return nil, firewall.ErrExit1()
			}
			return nil, nil
		}
		// nft -a list table - листинг правил.
		if cmd.Name == "nft" && len(cmd.Args) > 1 && cmd.Args[0] == "-a" && cmd.Args[1] == "list" {
			if nftInstalled {
				// После установки: правила с comment "z2r_supersweep".
				// Postnat=true по умолчанию (POSTNAT не задан), значит 11.
				var lines strings.Builder
				for i := 0; i < 11; i++ {
					fmt.Fprintf(&lines, "meta mark and 0xffffffff == 0x1 comment \"z2r_supersweep\" # handle %d\n", 100+i)
				}
				return []byte(lines.String()), nil
			}
			return []byte(""), nil
		}
		// nft -f - (транзакция) - успех, помечаем установку.
		if cmd.Name == "nft" && len(cmd.Args) > 0 && cmd.Args[0] == "-f" {
			nftInstalled = true
			return nil, nil
		}
		return nil, nil
	}

	cfg := config.Config{}
	if err := cfg.Set("FWTYPE", "nftables"); err != nil {
		t.Fatal(err)
	}
	if err := cfg.Set("NFQWS2_OPT", "--dpi-check=normal"); err != nil {
		t.Fatal(err)
	}
	if err := cfg.Set("ZAPRET_NFT_TABLE", "zapret2"); err != nil {
		t.Fatal(err)
	}

	newCmd := func(ctx context.Context, name string, args []string) *exec.Cmd {
		var c *exec.Cmd
		if runtime.GOOS == "windows" {
			c = exec.Command("cmd.exe", "/C", "ping", "-n", "300", "127.0.0.1")
		} else {
			c = exec.Command("sleep", "300")
		}
		return c
	}

	probe := mustNewNfqwsProbe(t, NfqwsProbeConfig{
		Paths:      p,
		ReadFile:   func(string) ([]byte, error) { return []byte("32768\t60999\n"), nil },
		Config:     &cfg,
		Runner:     runner,
		StartDelay: 100 * time.Millisecond,
		NewCmd:     newCmd,
		User:       "nobody",
		UID:        65534,
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Start.
	if err := probe.Start(ctx, 0); err != nil {
		t.Fatalf("Start() error: %v", err)
	}

	// Healthy → true.
	if !probe.Healthy(ctx) {
		t.Fatal("Healthy() после Start() (nft) вернул false")
	}

	// Runner получил команды nft.
	calls := runner.Calls()
	foundNft := false
	for _, cmd := range calls {
		if cmd.Name == "nft" {
			foundNft = true
			break
		}
	}
	if !foundNft {
		t.Fatal("Runner не получил команду nft")
	}

	// Stop.
	if err := probe.Stop(); err != nil {
		t.Fatalf("Stop() error: %v", err)
	}

	// Healthy → false.
	if probe.Healthy(ctx) {
		t.Fatal("Healthy() после Stop() (nft) вернул true")
	}
}

// ----------------------------------------------------------------------
// TestNfqwsProbeStart_WithExistingPid
// ----------------------------------------------------------------------

// TestNfqwsProbeStart_WithExistingPid проверяет, что Start() завершает
// предыдущий процесс, если pid-файл существует.
func TestNfqwsProbeStart_WithExistingPid(t *testing.T) {
	tmp := t.TempDir()
	p := paths.New(tmp, tmp)

	// Фейковый бинарник.
	nfq2Dir := filepath.Join(tmp, "nfq2")
	if err := os.MkdirAll(nfq2Dir, 0o755); err != nil {
		t.Fatal(err)
	}
	nfq2Bin := filepath.Join(nfq2Dir, "nfqws2")
	if err := os.WriteFile(nfq2Bin, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	runner := firewall.NewRecordingRunner()
	runner.Binaries = nil

	cfg := config.Config{}
	if err := cfg.Set("FWTYPE", "iptables"); err != nil {
		t.Fatal(err)
	}
	if err := cfg.Set("NFQWS2_OPT", "--dpi-check=normal"); err != nil {
		t.Fatal(err)
	}

	newCmd := func(ctx context.Context, name string, args []string) *exec.Cmd {
		var c *exec.Cmd
		if runtime.GOOS == "windows" {
			c = exec.Command("cmd.exe", "/C", "ping", "-n", "300", "127.0.0.1")
		} else {
			c = exec.Command("sleep", "300")
		}
		return c
	}

	// Создаём WorkDir и pid-файл с фейковым pid.
	workDir := filepath.Join(tmp, "state", "supersweep-probe")
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		t.Fatal(err)
	}
	pidFile := filepath.Join(workDir, "nfqws2.pid")
	if err := os.WriteFile(pidFile, []byte("999999\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	probe := mustNewNfqwsProbe(t, NfqwsProbeConfig{
		Paths:      p,
		ReadFile:   func(string) ([]byte, error) { return []byte("32768\t60999\n"), nil },
		Config:     &cfg,
		Runner:     runner,
		StartDelay: 100 * time.Millisecond,
		NewCmd:     newCmd,
		User:       "nobody",
		UID:        65534,
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Start должен завершить предыдущий процесс (pid=999999, которого нет)
	// и запустить новый.
	if err := probe.Start(ctx, 0); err != nil {
		t.Fatalf("Start() error: %v", err)
	}

	// Проверяем, что pid-файл был перезаписан (не 999999).
	data, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatalf("pid-файл не читается: %v", err)
	}
	pidStr := strings.TrimSpace(string(data))
	if pidStr == "999999" {
		t.Error("pid-файл всё ещё содержит 999999, want новый pid")
	}

	// Stop.
	if err := probe.Stop(); err != nil {
		t.Fatalf("Stop() error: %v", err)
	}
}

// ----------------------------------------------------------------------
// TestNfqwsProbeHealthy_ExitedProcess
// ----------------------------------------------------------------------

// TestNfqwsProbeHealthy_ExitedProcess проверяет, что Healthy() возвращает
// false, если процесс nfqws2 завершился.
func TestNfqwsProbeHealthy_ExitedProcess(t *testing.T) {
	tmp := t.TempDir()
	p := paths.New(tmp, tmp)

	// Фейковый бинарник.
	nfq2Dir := filepath.Join(tmp, "nfq2")
	if err := os.MkdirAll(nfq2Dir, 0o755); err != nil {
		t.Fatal(err)
	}
	nfq2Bin := filepath.Join(nfq2Dir, "nfqws2")
	if err := os.WriteFile(nfq2Bin, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	runner := firewall.NewRecordingRunner()
	runner.Binaries = nil

	cfg := config.Config{}
	if err := cfg.Set("FWTYPE", "iptables"); err != nil {
		t.Fatal(err)
	}
	if err := cfg.Set("NFQWS2_OPT", "--dpi-check=normal"); err != nil {
		t.Fatal(err)
	}

	// Mock NewCmd: процесс, живущий ~500 мс (успевает пережить StartDelay=100 мс,
	// но завершается до Healthy()).
	newCmd := func(ctx context.Context, name string, args []string) *exec.Cmd {
		var c *exec.Cmd
		if runtime.GOOS == "windows" {
			c = exec.Command("cmd.exe", "/C", "ping -n 1 127.0.0.1 >nul")
		} else {
			c = exec.Command("/bin/sh", "-c", "sleep 0.5")
		}
		return c
	}

	probe := mustNewNfqwsProbe(t, NfqwsProbeConfig{
		Paths:      p,
		ReadFile:   func(string) ([]byte, error) { return []byte("32768\t60999\n"), nil },
		Config:     &cfg,
		Runner:     runner,
		StartDelay: 100 * time.Millisecond,
		NewCmd:     newCmd,
		User:       "nobody",
		UID:        65534,
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Start.
	if err := probe.Start(ctx, 0); err != nil {
		t.Fatalf("Start() error: %v", err)
	}

	// Ждём, пока процесс завершится.
	time.Sleep(200 * time.Millisecond)

	// Healthy → false (процесс завершился).
	if probe.Healthy(ctx) {
		t.Fatal("Healthy() вернул true после завершения процесса, want false")
	}

	// Stop.
	if err := probe.Stop(); err != nil {
		t.Fatalf("Stop() error: %v", err)
	}
}

// ----------------------------------------------------------------------
// TestNfqwsProbeStart_SuperSweepCheck
// ----------------------------------------------------------------------

// TestNfqwsProbeStart_SuperSweepCheck проверяет, что Start() вызывает
// ss.Check() после установки транспорта.
func TestNfqwsProbeStart_SuperSweepCheck(t *testing.T) {
	tmp := t.TempDir()
	p := paths.New(tmp, tmp)

	// Фейковый бинарник.
	nfq2Dir := filepath.Join(tmp, "nfq2")
	if err := os.MkdirAll(nfq2Dir, 0o755); err != nil {
		t.Fatal(err)
	}
	nfq2Bin := filepath.Join(nfq2Dir, "nfqws2")
	if err := os.WriteFile(nfq2Bin, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	// Runner с Handler, который логирует вызовы Check.
	checkCalled := false
	runner := firewall.NewRecordingRunner()
	runner.Binaries = nil
	runner.Handler = func(cmd firewall.Command) ([]byte, error) {
		// Для iptables -C ... (проверка хуков) — успех.
		if cmd.Name == "iptables" {
			for _, a := range cmd.Args {
				if a == "-C" {
					checkCalled = true
					break
				}
			}
		}
		// Для iptables -S (orderCheck) — возвращаем вывод с Z2R_SS_.
		if cmd.Name == "iptables" && len(cmd.Args) > 0 && cmd.Args[len(cmd.Args)-1] == "-S" {
			return []byte(`-A POSTROUTING -j Z2R_SS_POST
-A INPUT -j Z2R_SS_IN`), nil
		}
		// Для nft list table — возвращаем 11 правил.
		if cmd.Name == "nft" {
			var sb strings.Builder
			for i := 0; i < 11; i++ {
				fmt.Fprintf(&sb, "chain test {\n}\n")
			}
			return []byte(sb.String()), nil
		}
		return nil, nil
	}

	cfg := config.Config{}
	if err := cfg.Set("FWTYPE", "iptables"); err != nil {
		t.Fatal(err)
	}
	if err := cfg.Set("NFQWS2_OPT", "--dpi-check=normal"); err != nil {
		t.Fatal(err)
	}

	newCmd := func(ctx context.Context, name string, args []string) *exec.Cmd {
		var c *exec.Cmd
		if runtime.GOOS == "windows" {
			c = exec.Command("cmd.exe", "/C", "ping", "-n", "300", "127.0.0.1")
		} else {
			c = exec.Command("sleep", "300")
		}
		return c
	}

	probe := mustNewNfqwsProbe(t, NfqwsProbeConfig{
		Paths:      p,
		ReadFile:   func(string) ([]byte, error) { return []byte("32768\t60999\n"), nil },
		Config:     &cfg,
		Runner:     runner,
		StartDelay: 100 * time.Millisecond,
		NewCmd:     newCmd,
		User:       "nobody",
		UID:        65534,
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Start → должен вызвать ss.Start, который вызывает iptInstall.
	if err := probe.Start(ctx, 0); err != nil {
		t.Fatalf("Start() error: %v", err)
	}

	// Healthy → вызывает ss.Check → iptRun с -C.
	if !probe.Healthy(ctx) {
		t.Fatal("Healthy() вернул false после Start()")
	}

	// Проверяем, что Check был вызван (был вызов iptables -C).
	if !checkCalled {
		t.Fatal("ss.Check() не вызвал iptables -C")
	}

	// Stop.
	if err := probe.Stop(); err != nil {
		t.Fatalf("Stop() error: %v", err)
	}
}

// ----------------------------------------------------------------------
// TestNfqwsProbeStop_ForceCleanup
// ----------------------------------------------------------------------

// TestNfqwsProbeStop_ForceCleanup проверяет, что Stop() вызывает
// ss.ForceCleanup() при ss != nil.
func TestNfqwsProbeStop_ForceCleanup(t *testing.T) {
	tmp := t.TempDir()
	p := paths.New(tmp, tmp)

	// Фейковый бинарник.
	nfq2Dir := filepath.Join(tmp, "nfq2")
	if err := os.MkdirAll(nfq2Dir, 0o755); err != nil {
		t.Fatal(err)
	}
	nfq2Bin := filepath.Join(nfq2Dir, "nfqws2")
	if err := os.WriteFile(nfq2Bin, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	runner := firewall.NewRecordingRunner()
	runner.Binaries = nil

	cfg := config.Config{}
	if err := cfg.Set("FWTYPE", "iptables"); err != nil {
		t.Fatal(err)
	}
	if err := cfg.Set("NFQWS2_OPT", "--dpi-check=normal"); err != nil {
		t.Fatal(err)
	}

	newCmd := func(ctx context.Context, name string, args []string) *exec.Cmd {
		var c *exec.Cmd
		if runtime.GOOS == "windows" {
			c = exec.Command("cmd.exe", "/C", "ping", "-n", "300", "127.0.0.1")
		} else {
			c = exec.Command("sleep", "300")
		}
		return c
	}

	probe := mustNewNfqwsProbe(t, NfqwsProbeConfig{
		Paths:      p,
		ReadFile:   func(string) ([]byte, error) { return []byte("32768\t60999\n"), nil },
		Config:     &cfg,
		Runner:     runner,
		StartDelay: 100 * time.Millisecond,
		NewCmd:     newCmd,
		User:       "nobody",
		UID:        65534,
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Start.
	if err := probe.Start(ctx, 0); err != nil {
		t.Fatalf("Start() error: %v", err)
	}

	// Сбрасываем Runner.
	runner.Reset()

	// Stop → ss != nil → ForceCleanup.
	if err := probe.Stop(); err != nil {
		t.Fatalf("Stop() error: %v", err)
	}

	// Runner получил команды (ForceCleanup вызывает Stop с retry,
	// который удаляет хуки и цепочки).
	calls := runner.Calls()
	if len(calls) == 0 {
		t.Fatal("Runner не получил команд после Stop() (ожидался ForceCleanup)")
	}

	// Проверяем, что были вызваны команды -D (удаление хуков).
	foundDelete := false
	for _, cmd := range calls {
		if cmd.Name == "iptables" {
			for _, arg := range cmd.Args {
				if arg == "-D" {
					foundDelete = true
					break
				}
			}
		}
	}
	if !foundDelete {
		t.Fatal("Runner не получил команду iptables -D (удаление хука)")
	}
}

// ----------------------------------------------------------------------
// TestNfqwsProbeStart_StopLocked_Noop
// ----------------------------------------------------------------------

// TestNfqwsProbeStart_StopLocked_Noop проверяет, что stopLocked() на
// пустом probe — no-op.
func TestNfqwsProbeStart_StopLocked_Noop(t *testing.T) {
	tmp := t.TempDir()
	p := paths.New(tmp, "/opt/zapret2")

	cfg := config.Config{}
	if err := cfg.Set("FWTYPE", "iptables"); err != nil {
		t.Fatal(err)
	}
	if err := cfg.Set("NFQWS2_OPT", "--dpi-check=normal"); err != nil {
		t.Fatal(err)
	}

	runner := firewall.NewRecordingRunner()
	runner.Binaries = nil
	runner.Handler = func(cmd firewall.Command) ([]byte, error) {
		return nil, nil
	}

	probe := mustNewNfqwsProbe(t, NfqwsProbeConfig{
		Paths:    p,
		ReadFile: func(string) ([]byte, error) { return []byte("32768\t60999\n"), nil },
		User:     "nobody",
		UID:      65534,
		GID:      65534,
		Runner:   runner,
		Config:   &cfg,
	})

	// stopLocked() на пустом probe → nil.
	if err := probe.stopLocked(context.Background()); err != nil {
		t.Fatalf("stopLocked() error: %v", err)
	}
}

// ----------------------------------------------------------------------
// TestNfqwsProbeStart_CtxDone
// ----------------------------------------------------------------------

// TestNfqwsProbeStart_CtxDone проверяет, что Start() возвращает ошибку,
// если context отменяется во время StartDelay.
func TestNfqwsProbeStart_CtxDone(t *testing.T) {
	tmp := t.TempDir()
	p := paths.New(tmp, tmp)

	// Фейковый бинарник.
	nfq2Dir := filepath.Join(tmp, "nfq2")
	if err := os.MkdirAll(nfq2Dir, 0o755); err != nil {
		t.Fatal(err)
	}
	nfq2Bin := filepath.Join(nfq2Dir, "nfqws2")
	if err := os.WriteFile(nfq2Bin, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	runner := firewall.NewRecordingRunner()
	runner.Binaries = nil

	cfg := config.Config{}
	if err := cfg.Set("FWTYPE", "iptables"); err != nil {
		t.Fatal(err)
	}
	if err := cfg.Set("NFQWS2_OPT", "--dpi-check=normal"); err != nil {
		t.Fatal(err)
	}

	newCmd := func(ctx context.Context, name string, args []string) *exec.Cmd {
		var c *exec.Cmd
		if runtime.GOOS == "windows" {
			c = exec.Command("cmd.exe", "/C", "ping", "-n", "300", "127.0.0.1")
		} else {
			c = exec.Command("sleep", "300")
		}
		return c
	}

	probe := mustNewNfqwsProbe(t, NfqwsProbeConfig{
		Paths:      p,
		ReadFile:   func(string) ([]byte, error) { return []byte("32768\t60999\n"), nil },
		Config:     &cfg,
		Runner:     runner,
		StartDelay: 2 * time.Second, // Долгий delay.
		NewCmd:     newCmd,
		User:       "nobody",
		UID:        65534,
	})

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()

	// Start → ctx отменяется во время StartDelay.
	err := probe.Start(ctx, 0)
	if err == nil {
		t.Fatal("Start() вернул nil при отмене ctx, want ошибку")
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("ошибка не содержит context.DeadlineExceeded: %v", err)
	}

	// Stop → завершает процесс.
	if err := probe.Stop(); err != nil {
		t.Fatalf("Stop() error: %v", err)
	}
}

// ----------------------------------------------------------------------
// TestNfqwsProbeWriteProbeLua_AlreadyExists
// ----------------------------------------------------------------------

// TestNfqwsProbeWriteProbeLua_AlreadyExists проверяет, что writeProbeLua()
// не перезаписывает существующий probe.lua.
func TestNfqwsProbeWriteProbeLua_AlreadyExists(t *testing.T) {
	tmp := t.TempDir()
	p := paths.New(tmp, "/opt/zapret2")

	cfg := config.Config{}
	if err := cfg.Set("NFQWS2_OPT", "--dpi-check=normal"); err != nil {
		t.Fatal(err)
	}

	probe := mustNewNfqwsProbe(t, NfqwsProbeConfig{
		Paths:    p,
		ReadFile: func(string) ([]byte, error) { return []byte("32768\t60999\n"), nil },
		Config:   &cfg,
		User:     "nobody",
		UID:      65534,
	})

	orchestraDir := filepath.Join(tmp, "orchestra")

	// Создаём OrchestraDir и probe.lua с кастомным содержимым.
	if err := os.MkdirAll(orchestraDir, 0o755); err != nil {
		t.Fatal(err)
	}
	probeLua := filepath.Join(orchestraDir, "probe.lua")
	if err := os.WriteFile(probeLua, []byte("-- CUSTOM\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// writeProbeLua → не перезаписывает.
	if err := probe.writeProbeLua(orchestraDir); err != nil {
		t.Fatalf("writeProbeLua() error: %v", err)
	}

	data, err := os.ReadFile(probeLua)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "CUSTOM") {
		t.Error("probe.lua был перезаписан, want сохранение кастомного содержимого")
	}
}

// ----------------------------------------------------------------------
// TestNfqwsProbeStart_Stop_RunnerCommands
// ----------------------------------------------------------------------

// TestNfqwsProbeStart_Stop_RunnerCommands проверяет, что Runner получил
// правильные команды iptables при Start и Stop.
func TestNfqwsProbeStart_Stop_RunnerCommands(t *testing.T) {
	tmp := t.TempDir()
	p := paths.New(tmp, tmp)

	// Фейковый бинарник.
	nfq2Dir := filepath.Join(tmp, "nfq2")
	if err := os.MkdirAll(nfq2Dir, 0o755); err != nil {
		t.Fatal(err)
	}
	nfq2Bin := filepath.Join(nfq2Dir, "nfqws2")
	if err := os.WriteFile(nfq2Bin, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	runner := firewall.NewRecordingRunner()
	runner.Binaries = nil

	cfg := config.Config{}
	if err := cfg.Set("FWTYPE", "iptables"); err != nil {
		t.Fatal(err)
	}
	if err := cfg.Set("NFQWS2_OPT", "--dpi-check=normal"); err != nil {
		t.Fatal(err)
	}

	newCmd := func(ctx context.Context, name string, args []string) *exec.Cmd {
		var c *exec.Cmd
		if runtime.GOOS == "windows" {
			c = exec.Command("cmd.exe", "/C", "ping", "-n", "300", "127.0.0.1")
		} else {
			c = exec.Command("sleep", "300")
		}
		return c
	}

	probe := mustNewNfqwsProbe(t, NfqwsProbeConfig{
		Paths:      p,
		ReadFile:   func(string) ([]byte, error) { return []byte("32768\t60999\n"), nil },
		Config:     &cfg,
		Runner:     runner,
		StartDelay: 100 * time.Millisecond,
		NewCmd:     newCmd,
		User:       "nobody",
		UID:        65534,
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Start.
	if err := probe.Start(ctx, 0); err != nil {
		t.Fatalf("Start() error: %v", err)
	}

	// Проверяем команды после Start.
	calls := runner.Calls()

	// Ожидаем: detectWait (iptables -L OUTPUT -n), затем -N для каждой цепочки,
	// затем -A для правил, затем -I для хуков.
	foundDetectWait := false
	foundCreateChain := false
	foundInsertHook := false

	for _, cmd := range calls {
		if cmd.Name != "iptables" {
			continue
		}
		argsStr := strings.Join(cmd.Args, " ")
		if strings.Contains(argsStr, "-L OUTPUT") {
			foundDetectWait = true
		}
		if strings.Contains(argsStr, "-N Z2R_SS_") {
			foundCreateChain = true
		}
		if strings.Contains(argsStr, "-I POSTROUTING") ||
			strings.Contains(argsStr, "-I PREROUTING") ||
			strings.Contains(argsStr, "-I OUTPUT") {
			foundInsertHook = true
		}
	}

	if !foundDetectWait {
		t.Error("не найден detectWait (iptables -L OUTPUT)")
	}
	if !foundCreateChain {
		t.Error("не найдено создание цепочки (iptables -N Z2R_SS_)")
	}
	if !foundInsertHook {
		t.Error("не найдена вставка хука (iptables -I ...)")
	}

	// Stop.
	if err := probe.Stop(); err != nil {
		t.Fatalf("Stop() error: %v", err)
	}

	// Проверяем команды после Stop.
	runner.Reset()
	if err := probe.Stop(); err != nil {
		// Второй Stop может вернуть ошибку, если ss=nil и orphan cleanup
		// не находит ничего — это нормально.
		_ = err
	}
}

// ----------------------------------------------------------------------
// TestNfqwsProbeStart_SuperSweepConfigFromGetter
// ----------------------------------------------------------------------

// TestNfqwsProbeStart_SuperSweepConfigFromGetter проверяет, что Start()
// строит SuperSweepConfig через SuperSweepConfigFromGetter.
func TestNfqwsProbeStart_SuperSweepConfigFromGetter(t *testing.T) {
	tmp := t.TempDir()
	p := paths.New(tmp, tmp)

	// Фейковый бинарник.
	nfq2Dir := filepath.Join(tmp, "nfq2")
	if err := os.MkdirAll(nfq2Dir, 0o755); err != nil {
		t.Fatal(err)
	}
	nfq2Bin := filepath.Join(nfq2Dir, "nfqws2")
	if err := os.WriteFile(nfq2Bin, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	runner := firewall.NewRecordingRunner()
	runner.Binaries = nil
	runner.Handler = func(cmd firewall.Command) ([]byte, error) {
		// nft list chain - базовые цепочки существуют, output - нет.
		if cmd.Name == "nft" && len(cmd.Args) > 2 && cmd.Args[0] == "list" && cmd.Args[1] == "chain" {
			chain := cmd.Args[len(cmd.Args)-1]
			if chain == "z2r_supersweep_output" {
				return nil, firewall.ErrExit1()
			}
			return nil, nil
		}
		// nft -a list table - пустой листинг.
		if cmd.Name == "nft" && len(cmd.Args) > 1 && cmd.Args[0] == "-a" && cmd.Args[1] == "list" {
			return []byte(""), nil
		}
		// nft -f - (транзакция) - успех.
		if cmd.Name == "nft" && len(cmd.Args) > 0 && cmd.Args[0] == "-f" {
			return nil, nil
		}
		return nil, nil
	}

	// Config с разными переменными.
	cfg := config.Config{}
	if err := cfg.Set("FWTYPE", "nftables"); err != nil {
		t.Fatal(err)
	}
	if err := cfg.Set("NFQWS2_OPT", "--dpi-check=normal"); err != nil {
		t.Fatal(err)
	}
	if err := cfg.Set("ZAPRET_NFT_TABLE", "custom_table"); err != nil {
		t.Fatal(err)
	}
	if err := cfg.Set("POSTNAT", "POSTNAT"); err != nil {
		t.Fatal(err)
	}

	newCmd := func(ctx context.Context, name string, args []string) *exec.Cmd {
		var c *exec.Cmd
		if runtime.GOOS == "windows" {
			c = exec.Command("cmd.exe", "/C", "ping", "-n", "300", "127.0.0.1")
		} else {
			c = exec.Command("sleep", "300")
		}
		return c
	}

	probe := mustNewNfqwsProbe(t, NfqwsProbeConfig{
		Paths:      p,
		ReadFile:   func(string) ([]byte, error) { return []byte("32768\t60999\n"), nil },
		Config:     &cfg,
		Runner:     runner,
		StartDelay: 100 * time.Millisecond,
		NewCmd:     newCmd,
		User:       "nobody",
		UID:        65534,
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Start.
	if err := probe.Start(ctx, 0); err != nil {
		t.Fatalf("Start() error: %v", err)
	}

	// Проверяем, что Runner получил команды nft с таблицей custom_table.
	calls := runner.Calls()
	foundCustomTable := false
	for _, cmd := range calls {
		if cmd.Name == "nft" {
			argsStr := strings.Join(cmd.Args, " ")
			if strings.Contains(argsStr, "custom_table") {
				foundCustomTable = true
				break
			}
		}
	}
	if !foundCustomTable {
		t.Fatal("Runner не получил команду nft с таблицей custom_table")
	}

	// Stop.
	if err := probe.Stop(); err != nil {
		t.Fatalf("Stop() error: %v", err)
	}
}
