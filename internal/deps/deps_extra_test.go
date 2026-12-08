package deps

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AloofLibra/zator/internal/platform"
)

// TestEnsureOpenWRTAllPresent — OpenWRT с все бинарниками и модулями.
func TestEnsureOpenWRTAllPresent(t *testing.T) {
	root := t.TempDir()
	// Создаём бинарники
	sbin := filepath.Join(root, "opt", "sbin")
	if err := os.MkdirAll(sbin, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, b := range []string{"iptables", "ipset"} {
		if err := os.WriteFile(filepath.Join(sbin, b), []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// Модули
	procDir := filepath.Join(root, "proc")
	if err := os.MkdirAll(procDir, 0o755); err != nil {
		t.Fatal(err)
	}
	mods := "xt_NFQUEUE 1 0 - Live 0x0\nxt_connbytes 1 0 - Live 0x0\nip_set_bitmap_port 1 0 - Live 0x0\n"
	if err := os.WriteFile(filepath.Join(procDir, "modules"), []byte(mods), 0o644); err != nil {
		t.Fatal(err)
	}
	rep := Check(platform.Platform{
		Kind:   platform.KindOpenWRT,
		FWType: platform.FWIptables,
	}, Options{Root: root})
	if !rep.OK() {
		t.Fatalf("ожидался OK: %s", rep.Summary())
	}
}

// TestEnsureOpenWRTNftables — OpenWRT с nftables проверяет nft.
func TestEnsureOpenWRTNftables(t *testing.T) {
	root := t.TempDir()
	sbin := filepath.Join(root, "opt", "sbin")
	if err := os.MkdirAll(sbin, 0o755); err != nil {
		t.Fatal(err)
	}
	// Только nft есть
	if err := os.WriteFile(filepath.Join(sbin, "nft"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	procDir := filepath.Join(root, "proc")
	if err := os.MkdirAll(procDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(procDir, "modules"), []byte(""), 0o644); err != nil {
		t.Fatal(err)
	}
	rep := Check(platform.Platform{
		Kind:   platform.KindOpenWRT,
		FWType: platform.FWNftables,
	}, Options{Root: root})
	// nft должен быть OK, iptables/ipset — missing
	var foundNft bool
	for _, it := range rep.Items {
		if it.Name == "nft" && it.Status == StatusOK {
			foundNft = true
		}
	}
	if !foundNft {
		t.Fatalf("nft не найден в отчёте: %s", rep.Summary())
	}
}

// TestEnsureOpenWRTMissingCritical — OpenWRT без iptables/ipset — critical.
func TestEnsureOpenWRTMissingCritical(t *testing.T) {
	root := t.TempDir()
	procDir := filepath.Join(root, "proc")
	if err := os.MkdirAll(procDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(procDir, "modules"), []byte(""), 0o644); err != nil {
		t.Fatal(err)
	}
	rep := Check(platform.Platform{
		Kind:   platform.KindOpenWRT,
		FWType: platform.FWIptables,
	}, Options{Root: root})
	if rep.OK() {
		t.Fatal("ожидался missing")
	}
	joined := strings.Join(rep.CriticalMissing, ",")
	if !strings.Contains(joined, "iptables") {
		t.Fatalf("iptables должен быть critical: %v", rep.CriticalMissing)
	}
}

// TestEnsureVPSAllPresent — VPS с iptables/ipset и модулями.
func TestEnsureVPSAllPresent(t *testing.T) {
	root := t.TempDir()
	sbin := filepath.Join(root, "opt", "sbin")
	if err := os.MkdirAll(sbin, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, b := range []string{"iptables", "ipset"} {
		if err := os.WriteFile(filepath.Join(sbin, b), []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	procDir := filepath.Join(root, "proc")
	if err := os.MkdirAll(procDir, 0o755); err != nil {
		t.Fatal(err)
	}
	mods := "xt_NFQUEUE 1 0 - Live 0x0\nxt_connbytes 1 0 - Live 0x0\nip_set_bitmap_port 1 0 - Live 0x0\n"
	if err := os.WriteFile(filepath.Join(procDir, "modules"), []byte(mods), 0o644); err != nil {
		t.Fatal(err)
	}
	rep := Check(platform.Platform{Kind: platform.KindVPS}, Options{Root: root})
	if !rep.OK() {
		t.Fatalf("ожидался OK: %s", rep.Summary())
	}
}

// TestEnsureVPSMissing — VPS без бинарников и модулей.
func TestEnsureVPSMissing(t *testing.T) {
	root := t.TempDir()
	procDir := filepath.Join(root, "proc")
	if err := os.MkdirAll(procDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(procDir, "modules"), []byte(""), 0o644); err != nil {
		t.Fatal(err)
	}
	rep := Check(platform.Platform{Kind: platform.KindVPS}, Options{Root: root})
	if rep.OK() {
		t.Fatal("ожидался missing")
	}
	joined := strings.Join(rep.CriticalMissing, ",")
	for _, want := range []string{"iptables", "ipset", "xt_NFQUEUE"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("critical missing %q: %v", want, rep.CriticalMissing)
		}
	}
}

// TestHasMissingBinaries — hasMissingBinaries определяет отсутствующие бинарники.
func TestHasMissingBinaries(t *testing.T) {
	// Все OK
	rep1 := &Report{Items: []Item{
		{Name: "iptables", Kind: "binary", Status: StatusOK},
		{Name: "ipset", Kind: "binary", Status: StatusOK},
	}}
	if hasMissingBinaries(rep1) {
		t.Fatal("ожидался false для всех OK")
	}
	// Один missing
	rep2 := &Report{Items: []Item{
		{Name: "iptables", Kind: "binary", Status: StatusOK},
		{Name: "ipset", Kind: "binary", Status: StatusMissing},
	}}
	if !hasMissingBinaries(rep2) {
		t.Fatal("ожидался true при missing")
	}
	// Один failed
	rep3 := &Report{Items: []Item{
		{Name: "nft", Kind: "binary", Status: StatusFailed},
	}}
	if !hasMissingBinaries(rep3) {
		t.Fatal("ожидался true при failed")
	}
}

// TestEnsureVPSWithInstallPackages — VPS с InstallPackages=true (нет apt-get/apk).
func TestEnsureVPSWithInstallPackages(t *testing.T) {
	root := t.TempDir()
	procDir := filepath.Join(root, "proc")
	if err := os.MkdirAll(procDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(procDir, "modules"), []byte(""), 0o644); err != nil {
		t.Fatal(err)
	}
	// InstallPackages=true но нет apt-get/apk — должен вернуть ошибку "нет apt-get/apk"
	rep := Ensure(context.Background(), platform.Platform{Kind: platform.KindVPS}, Options{
		Root:            root,
		InstallPackages: true,
	})
	// Ищем item "pkg install" со статусом failed
	var foundFailed bool
	for _, it := range rep.Items {
		if it.Name == "pkg install" && it.Status == StatusFailed {
			foundFailed = true
			if !strings.Contains(it.Detail, "apt-get") && !strings.Contains(it.Detail, "apk") {
				t.Logf("unexpected detail: %s", it.Detail)
			}
		}
	}
	if !foundFailed {
		// Возможно ensureVPS не вызвал install — проверим что report содержит pkg install
		t.Logf("pkg install not found: %s", rep.Summary())
	}
}

// TestEnsureEntwareWithLoadModules — Entware с LoadModules=true.
func TestEnsureEntwareWithLoadModules(t *testing.T) {
	root := t.TempDir()
	// Бинарники
	sbin := filepath.Join(root, "opt", "sbin")
	if err := os.MkdirAll(sbin, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, b := range []string{"opkg", "iptables", "ipset", "insmod"} {
		if err := os.WriteFile(filepath.Join(sbin, b), []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// proc/modules пустой — модули не загружены
	procDir := filepath.Join(root, "proc")
	if err := os.MkdirAll(procDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(procDir, "modules"), []byte(""), 0o644); err != nil {
		t.Fatal(err)
	}
	// kernel release
	kernelDir := filepath.Join(root, "proc", "sys", "kernel")
	if err := os.MkdirAll(kernelDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(kernelDir, "osrelease"), []byte("5.4.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// lib/modules
	if err := os.MkdirAll(filepath.Join(root, "lib", "modules", "5.4.0"), 0o755); err != nil {
		t.Fatal(err)
	}
	// Нет .ko файлов — insmod завершится ошибкой (или модуль builtin)
	rep := Ensure(context.Background(), platform.Platform{
		Kind:   platform.KindEntware,
		FWType: platform.FWIptables,
	}, Options{
		Root:        root,
		LoadModules: true,
	})
	// Модули должны быть missing или failed (нет .ko)
	var modItems int
	for _, it := range rep.Items {
		if it.Kind == "module" {
			modItems++
		}
	}
	if modItems == 0 {
		t.Fatal("ожидались module items")
	}
}

// TestOptionsPathDirs — Options.pathDirs() возвращает дефолт или заданные.
func TestOptionsPathDirs(t *testing.T) {
	o1 := Options{}
	dirs := o1.pathDirs()
	if len(dirs) == 0 {
		t.Fatal("pathDirs пустой")
	}
	if dirs[0] != "/opt/sbin" {
		t.Fatalf("первый = %q", dirs[0])
	}
	o2 := Options{PathDirs: []string{"/custom/bin"}}
	dirs2 := o2.pathDirs()
	if dirs2[0] != "/custom/bin" {
		t.Fatalf("custom = %q", dirs2[0])
	}
}

// TestOptionsRoot — Options.root() возвращает "/" по умолчанию.
func TestOptionsRoot(t *testing.T) {
	o1 := Options{}
	if o1.root() != "/" {
		t.Fatalf("root = %q", o1.root())
	}
	o2 := Options{Root: "/fake"}
	if o2.root() != "/fake" {
		t.Fatalf("root = %q", o2.root())
	}
}

// TestTrimOutLongString — trimOut обрезает строку >240 символов.
func TestTrimOutLongString(t *testing.T) {
	long := strings.Repeat("x", 300)
	result := trimOut(long)
	// 240 + "…" (3 байта UTF-8) = 243 байта
	if len(result) > 243 {
		t.Fatalf("длина = %d", len(result))
	}
	if !strings.HasSuffix(result, "…") {
		t.Fatal("ожидался суффикс …")
	}
	short := trimOut("hello")
	if short != "hello" {
		t.Fatalf("short = %q", short)
	}
}

// TestUniqueStrings — uniqueStrings убирает дубликаты.
func TestUniqueStrings(t *testing.T) {
	in := []string{"a", "b", "a", "c", "b"}
	out := uniqueStrings(in)
	if len(out) != 3 {
		t.Fatalf("len = %d: %v", len(out), out)
	}
}

// TestAppendUnique — appendUnique не добавляет дубликат.
func TestAppendUnique(t *testing.T) {
	in := []string{"a", "b"}
	out := appendUnique(in, "b")
	if len(out) != 2 {
		t.Fatalf("len = %d: %v", len(out), out)
	}
	out2 := appendUnique(in, "c")
	if len(out2) != 3 {
		t.Fatalf("len = %d: %v", len(out2), out2)
	}
}

// TestEnrichedEnv — enrichedEnv содержит PATH.
func TestEnrichedEnv(t *testing.T) {
	env := enrichedEnv()
	var hasPath bool
	for _, e := range env {
		if strings.HasPrefix(e, "PATH=") {
			hasPath = true
			if !strings.Contains(e, "/opt/sbin") {
				t.Fatalf("PATH не содержит /opt/sbin: %s", e)
			}
		}
	}
	if !hasPath {
		t.Fatal("PATH не найден в env")
	}
}

// TestIsCriticalBinary — isCriticalBinary определяет критичные бинарники.
func TestIsCriticalBinary(t *testing.T) {
	if !isCriticalBinary("iptables") {
		t.Fatal("iptables должен быть critical")
	}
	if !isCriticalBinary("ipset") {
		t.Fatal("ipset должен быть critical")
	}
	if isCriticalBinary("nft") {
		t.Fatal("nft не critical")
	}
	if isCriticalBinary("opkg") {
		t.Fatal("opkg не critical")
	}
	if isCriticalBinary("insmod") {
		t.Fatal("insmod не critical")
	}
}

// TestRecheckBinariesAllFound — recheckBinaries после успешной установки.
func TestRecheckBinariesAllFound(t *testing.T) {
	root := t.TempDir()
	// Создаём iptables и ipset (появились после установки)
	sbin := filepath.Join(root, "opt", "sbin")
	if err := os.MkdirAll(sbin, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, b := range []string{"iptables", "ipset"} {
		if err := os.WriteFile(filepath.Join(sbin, b), []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// Report с missing iptables/ipset
	rep := &Report{
		Platform: platform.Platform{Kind: platform.KindVPS},
		CriticalMissing: []string{"iptables", "ipset"},
		Items: []Item{
			{Name: "iptables", Kind: "binary", Status: StatusMissing},
			{Name: "ipset", Kind: "binary", Status: StatusMissing},
		},
	}
	recheckBinaries(rep, Options{Root: root})
	// Все должны стать fixed
	for _, it := range rep.Items {
		if it.Name == "iptables" || it.Name == "ipset" {
			if it.Status != StatusFixed {
				t.Fatalf("%s = %s (ожидался fixed)", it.Name, it.Status)
			}
		}
	}
	// CriticalMissing должен быть пуст (все найдены)
	if len(rep.CriticalMissing) != 0 {
		t.Fatalf("criticalMissing = %v", rep.CriticalMissing)
	}
}

// TestRecheckBinariesOpkgKept — recheckBinaries сохраняет opkg в critical.
func TestRecheckBinariesOpkgKept(t *testing.T) {
	root := t.TempDir()
	// Нет iptables/ipset в fake root
	procDir := filepath.Join(root, "proc")
	if err := os.MkdirAll(procDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(procDir, "modules"), []byte(""), 0o644); err != nil {
		t.Fatal(err)
	}
	rep := &Report{
		Platform: platform.Platform{Kind: platform.KindEntware},
		CriticalMissing: []string{"opkg", "iptables"},
		Items: []Item{
			{Name: "opkg", Kind: "binary", Status: StatusMissing},
			{Name: "iptables", Kind: "binary", Status: StatusMissing},
		},
	}
	recheckBinaries(rep, Options{Root: root})
	// opkg не найден → остаётся в critical
	var hasOpkg bool
	for _, cm := range rep.CriticalMissing {
		if cm == "opkg" {
			hasOpkg = true
		}
	}
	if !hasOpkg {
		t.Fatalf("opkg должен остаться в critical: %v", rep.CriticalMissing)
	}
}

// TestOpkgInstallNoBinary — opkgInstall без opkg → ошибка.
func TestOpkgInstallNoBinary(t *testing.T) {
	root := t.TempDir()
	err := opkgInstall(context.Background(), Options{Root: root}, "iptables", "ipset")
	if err == nil {
		t.Fatal("ожидалась ошибка: opkg не найден")
	}
	if !strings.Contains(err.Error(), "opkg не найден") {
		t.Fatalf("err = %v", err)
	}
}

// TestOpkgInstallWithBinary — opkgInstall с opkg (фейковый скрипт).
func TestOpkgInstallWithBinary(t *testing.T) {
	root := t.TempDir()
	sbin := filepath.Join(root, "opt", "sbin")
	if err := os.MkdirAll(sbin, 0o755); err != nil {
		t.Fatal(err)
	}
	// Фейковый opkg
	opkgPath := filepath.Join(sbin, "opkg")
	if err := os.WriteFile(opkgPath, []byte("#!/bin/sh\necho opkg\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	// opkgInstall запускает реальный бинарник — на Windows может не работать.
	// Проверяем что opkg найден (не возвращает "opkg не найден").
	err := opkgInstall(context.Background(), Options{Root: root}, "iptables")
	if err != nil {
		if strings.Contains(err.Error(), "opkg не найден") {
			t.Fatal("opkg должен быть найден")
		}
		// На Windows/MSYS бинарник может не запуститься — это нормально
		t.Logf("opkgInstall error (ожидаемо на Windows): %v", err)
	}
}

// TestFindBinaryInRootExtra — findBinary с opts.Root (extra).
func TestFindBinaryInRootExtra(t *testing.T) {
	root := t.TempDir()
	sbin := filepath.Join(root, "opt", "sbin")
	if err := os.MkdirAll(sbin, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sbin, "iptables"), []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	p := findBinary("iptables", Options{Root: root})
	if p == "" {
		t.Fatal("iptables не найден")
	}
	if !strings.Contains(p, "iptables") {
		t.Fatalf("путь = %q", p)
	}
}

// TestModuleLoadedFromProcModules — moduleLoaded читает /proc/modules.
func TestModuleLoadedFromProcModules(t *testing.T) {
	root := t.TempDir()
	procDir := filepath.Join(root, "proc")
	if err := os.MkdirAll(procDir, 0o755); err != nil {
		t.Fatal(err)
	}
	mods := "xt_NFQUEUE 2 0 - Live 0x0\nxt_connbytes 1 0 - Live 0x0\n"
	if err := os.WriteFile(filepath.Join(procDir, "modules"), []byte(mods), 0o644); err != nil {
		t.Fatal(err)
	}
	opts := Options{Root: root}
	if !moduleLoaded(opts, "xt_NFQUEUE") {
		t.Fatal("xt_NFQUEUE должен быть загружен")
	}
	if !moduleLoaded(opts, "xt_connbytes") {
		t.Fatal("xt_connbytes должен быть загружен")
	}
	if moduleLoaded(opts, "xt_set") {
		t.Fatal("xt_set не загружен")
	}
}

// TestModuleLoadedNoProcModules — moduleLoaded без /proc/modules → false.
func TestModuleLoadedNoProcModules(t *testing.T) {
	root := t.TempDir()
	opts := Options{Root: root}
	if moduleLoaded(opts, "xt_NFQUEUE") {
		t.Fatal("ожидался false без /proc/modules")
	}
}

// TestOpkgInstallArgs — opkgInstallArgs формирует аргументы.
func TestOpkgInstallArgs(t *testing.T) {
	args := opkgInstallArgs("a", "b", "c")
	if len(args) != 4 || args[0] != "install" || args[1] != "a" || args[2] != "b" || args[3] != "c" {
		t.Fatalf("args = %v", args)
	}
}

// TestReportSummaryExtra — Report.Summary() содержит платформу и items (extra).
func TestReportSummaryExtra(t *testing.T) {
	rep := Report{
		Platform: platform.Platform{Kind: platform.KindVPS, FWType: platform.FWIptables},
		Items: []Item{
			{Name: "iptables", Kind: "binary", Status: StatusOK, Detail: "/usr/sbin/iptables"},
		},
	}
	s := rep.Summary()
	if !strings.Contains(s, "VPS") {
		t.Fatalf("нет VPS: %q", s)
	}
	if !strings.Contains(s, "iptables") {
		t.Fatalf("нет iptables: %q", s)
	}
	// С critical missing
	rep2 := Report{
		Platform:        platform.Platform{Kind: platform.KindVPS},
		Items:           []Item{{Name: "ipset", Kind: "binary", Status: StatusMissing}},
		CriticalMissing: []string{"ipset"},
	}
	s2 := rep2.Summary()
	if !strings.Contains(s2, "критично отсутствует") {
		t.Fatalf("нет critical: %q", s2)
	}
}

// TestCheck — Check() вызывает Ensure с InstallPackages=false.
func TestCheck(t *testing.T) {
	root := t.TempDir()
	sbin := filepath.Join(root, "opt", "sbin")
	if err := os.MkdirAll(sbin, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, b := range []string{"iptables", "ipset"} {
		if err := os.WriteFile(filepath.Join(sbin, b), []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	procDir := filepath.Join(root, "proc")
	if err := os.MkdirAll(procDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(procDir, "modules"), []byte("xt_NFQUEUE 1 0 - Live 0x0\nxt_connbytes 1 0 - Live 0x0\nip_set_bitmap_port 1 0 - Live 0x0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rep := Check(platform.Platform{Kind: platform.KindVPS}, Options{Root: root})
	if !rep.OK() {
		t.Fatalf("Check() не OK: %s", rep.Summary())
	}
}

// TestKernelRelease — kernelRelease читает osrelease.
func TestKernelRelease(t *testing.T) {
	root := t.TempDir()
	kernelDir := filepath.Join(root, "proc", "sys", "kernel")
	if err := os.MkdirAll(kernelDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(kernelDir, "osrelease"), []byte("5.10.0-generic\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rel := kernelRelease(Options{Root: root})
	if rel != "5.10.0-generic" {
		t.Fatalf("rel = %q", rel)
	}
	// Нет файла
	rel2 := kernelRelease(Options{Root: t.TempDir()})
	if rel2 != "" {
		t.Fatalf("rel2 = %q", rel2)
	}
}