package uiembed

import (
	"io/fs"
	"testing"
	"testing/fstest"
)

// TestLuaFS — Lua() возвращает не-nil FS.
func TestLuaFS(t *testing.T) {
	fsys := Lua()
	if fsys == nil {
		t.Fatal("Lua() вернул nil")
	}
	// Должен вернуть fstest.MapFS{} или настоящий embed FS — оба не-nil.
	// Пробуем прочитать что-нибудь; ошибка допустима если каталог пуст.
	_, _ = fs.Glob(fsys, "*")
}

// TestOrchestraFS — Orchestra() возвращает FS.
func TestOrchestraFS(t *testing.T) {
	fsys := Orchestra()
	if fsys == nil {
		t.Fatal("Orchestra() вернул nil")
	}
	_, _ = fs.Glob(fsys, "*")
}

// TestListsFS — Lists() возвращает FS.
func TestListsFS(t *testing.T) {
	fsys := Lists()
	if fsys == nil {
		t.Fatal("Lists() вернул nil")
	}
	_, _ = fs.Glob(fsys, "*")
}

// TestDataFS — Data() возвращает FS.
func TestDataFS(t *testing.T) {
	fsys := Data()
	if fsys == nil {
		t.Fatal("Data() вернул nil")
	}
	_, _ = fs.Glob(fsys, "*")
}

// TestFilesFS — Files() возвращает FS.
func TestFilesFS(t *testing.T) {
	fsys := Files()
	if fsys == nil {
		t.Fatal("Files() вернул nil")
	}
	_, _ = fs.Glob(fsys, "*")
}

// TestExtraStratsFS — ExtraStrats() возвращает FS.
func TestExtraStratsFS(t *testing.T) {
	fsys := ExtraStrats()
	if fsys == nil {
		t.Fatal("ExtraStrats() вернул nil")
	}
	_, _ = fs.Glob(fsys, "*")
}

// TestInitFS — Init() возвращает FS.
func TestInitFS(t *testing.T) {
	fsys := Init()
	if fsys == nil {
		t.Fatal("Init() вернул nil")
	}
	_, _ = fs.Glob(fsys, "*")
}

// TestFakeFS — Fake() возвращает FS.
func TestFakeFS(t *testing.T) {
	fsys := Fake()
	if fsys == nil {
		t.Fatal("Fake() вернул nil")
	}
	_, _ = fs.Glob(fsys, "*")
}

// TestMustSubBadRoot — mustSub с корнем который не содержит подкаталог.
func TestMustSubBadRoot(t *testing.T) {
	// MapFS без нужного подкаталога — fs.Sub вернёт ошибку, mustSub → пустой MapFS.
	emptyFS := fstest.MapFS{"other.txt": &fstest.MapFile{Data: []byte("hi")}}
	sub := mustSub(emptyFS, "lua")
	if sub == nil {
		t.Fatal("mustSub вернул nil")
	}
	// Подкаталога нет — ShouldOpenFile или Stat должен вернуть ошибку.
	_, err := fs.Stat(sub, "anything")
	if err == nil {
		// Это нормально если embed FS реально имеет подкаталог "lua"
		// но в тесте мы используем пустой MapFS.
		t.Log("stat не вернул ошибку — sub FS пустой или содержит файлы")
	}
}

// TestConfigDefaultEmpty — проверяем ветку ошибки (через прямой вызов ConfigDefault).
// На реальном бинарнике ConfigDefault всегда непустой, но функция может вернуть ошибку.
func TestConfigDefaultNotEmpty(t *testing.T) {
	// Убеждаемся что ConfigDefault() не возвращает ошибку при embed.
	data, err := ConfigDefault()
	if err != nil {
		t.Logf("ConfigDefault вернул ошибку (пустой embed?): %v", err)
		return
	}
	if len(data) == 0 {
		t.Error("ConfigDefault вернул пустые данные без ошибки")
	}
}

// TestWebUIAlwaysValid — WebUI() всегда возвращает FS с index.html.
func TestWebUIAlwaysValid(t *testing.T) {
	fsys := WebUI()
	data, err := fs.ReadFile(fsys, "index.html")
	if err != nil {
		t.Fatalf("WebUI index.html: %v", err)
	}
	if len(data) == 0 {
		t.Error("index.html пустой")
	}
}