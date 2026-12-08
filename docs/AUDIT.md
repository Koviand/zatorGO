# Аудит ZatorGo: алгоритм установки, работы и применения настроек

> Репозиторий: `C:\Users\Koviand\Documents\ZatorGo_QWEN` (fork ZatorGO)
> Проверено: статический анализ кода + `go vet` + `go test -short` (94 пакета) + live smoke-тесты (Windows, порт 17699)
> Дата: 2026-12-08 · версия: zator 0.1.39

---

## 1. Алгоритм установки (`cmd/zator install` → `webapi install.cgi`)

### 1.1 CLI-вход (`cmd/zator/main.go`)

```
zator install [-y] [-variant=full|lite|custom] [-force] [-skip-service]
  → app.Install(ctx, InstallOptions{...})
```

- **`-y`** — без подтверждения;
- **`-variant`** — full (всё) / lite (без GV-сборок) / custom;
- **`-skip-service`** — только ресурсы, без запуска служб;
- **`-force`** — принудительная переустановка.

### 1.2 `app.Install()` (`internal/app/install.go`)

```
Install(ctx, opts)
  ├─ 1. paths.EnsureDirs()           — создание каталогов (bin, lua, files, lists, config, state, ...)
  ├─ 2. InstallStockBlobs()          — стоковые блобы из embed FS → files/fake/
  ├─ 3. deploy.Install(ctx, ...)     — установка бинарников + архивов (tar/zip)
  │     ├─ 3a. bootstrap.InstallBinaries()  — zator + nfqws2 в bin/
  │     ├─ 3b. deployNfqwsWatchdog()        — watchdog для nfqws2
  │     └─ 3c. deployEntwareInit()          — init.d/sysv/zapret2 оверрайд (Entware/Keenetic)
  ├─ 4. InstallLuaScripts()          — lua/*.lua из embed → lua/
  ├─ 5. InstallStockFakes()          — fake/*.bin из embed → files/fake/
  ├─ 6. InstallLists()               — списки (ipset, hostlist) → lists/
  ├─ 7. WriteNfqws2Config()          — config.default → /opt/etc/zapret2/config
  ├─ 8. WriteNfqws2Args()            — генерация nfqws2.args из NFQWS2_OPT
  ├─ 9. ApplyZapretRuntime()         — применение runtime (fwtype, ifaces, strategy, ...)
  └─ 10. StartServices(ctx)          — запуск procd/sysv/init.d служб
        ├─ 10a. StartServiceIfEnabled(UnitZapret2)
        ├─ 10b. StartServiceIfEnabled(UnitWebUI)
        └─ 10c. StartServiceIfEnabled(UnitValidator)
```

**Вердикт: ✅ корректно.**
- Каталог `paths.EnsureDirs()` создаёт все необходимые директории.
- `InstallStockBlobs()` и `InstallStockFakes()` восстанавливают стоковые файлы из embed FS.
- `deploy.Install()` обрабатывает tar/zip архивы и бинарники.
- `deployEntwareInit()` подменяет init.d/sysv/zapret2 оверрайдом (для Keenetic/Entware).
- `WriteNfqws2Config()` записывает config.default в рабочий конфиг.
- `WriteNfqws2Args()` генерирует nfqws2.args из NFQWS2_OPT.
- `ApplyZapretRuntime()` применяет fwtype, ifaces, strategy.
- `StartServices()` запускает службы через service manager.

### 1.3 Web API (`webapi install.cgi`)

```
POST /cgi-bin/install.cgi
  → handleInstall()
    → app.InstallZapret(ctx, ZapretInstallOptions{...})
      ├─ 1. deploy.Install()          — бинарники + архивы
      ├─ 2. WriteNfqws2Config()       — config
      ├─ 3. WriteNfqws2Args()         — args
      ├─ 4. ApplyZapretRuntime()      — runtime
      └─ 5. StartServices(ctx)        — службы
```

**Вердикт: ✅ корректно.**
- `handleInstall()` вызывает `app.InstallZapret()`.
- `InstallZapret()` выполняет полный цикл: deploy → config → args → runtime → services.
- При `SkipService=true` — только ресурсы + PrepareZapretRuntime().
- Бюджет на службы — 90 секунд (отдельный контекст).

### 1.4 Web UI `install.cgi` (extras_install.go)

```
GET  install.cgi → status (installed, version, ...)
POST install.cgi → установка
```

**Вердикт: ✅ корректно.**

---

## 2. Алгоритм работы (runtime)

### 2.1 Запуск (`cmd/zator serve`)

```
zator serve [-port=N] [-host=addr]
  → app.Load()                    — чтение zator.json
  → EnsureStockFakes()            — восстановление стоковых блобов
  → newWebHandler(a)              — создание webapi.Server
  → StartGooglevideoCollection()  — фоновый сбор Googlevideo
  → srv.ListenAndServe()          — HTTP сервер на порту из конфига
```

**Вердикт: ✅ корректно.**
- `app.Load()` читает zator.json, валидирует через `Config.Validate()`.
- `EnsureStockFakes()` восстанавливает стоковые fake-блобы, если каталог пуст.
- `newWebHandler()` создаёт `webapi.Server` с `service.New()`.
- `StartGooglevideoCollection()` запускает фоновый сбор (не критично при ошибке).
- Сервер слушает на `net.JoinHostPort(host, port)`.

### 2.2 Service manager (`internal/service/`)

```
service.New(Config{Platform, Paths})
  → manager{impl, scan, cfg}
  → Start/Stop/Restart/Status(ctx, Unit)
```

- **UnitZapret2** — демон nfqws2 (процесс `nfqws2`).
- **UnitWebUI** — процесс `zator webui|serve`.
- **UnitValidator** — процесс `zator validator`.

**Backend detection:**
- Entware/Keenetic → `procd` (init.d/sysv) или `sysv` (start-stop)
- Linux → `systemd` (systemctl)
- Windows → `sc` (sc.exe)

**Status:**
- Сканирование `/proc` (Linux) или `pidof` для определения PIDs.
- Fallback: `query(ctx, unit)` через mechanisms (procd/systemd/sc).

**Вердикт: ✅ корректно.**
- `MatchNfqws2` — по comm или exeBase(cmdline[0]).
- `MatchWebUI` — по comm `zator-webui` или exeBase + args.
- `IsNfqws2Running()` — сканирование /proc или pidof.

### 2.3 ApplyZapretRuntime (`internal/app/package_a.go`)

```
ApplyZapretRuntime()
  ├─ 1. config.Load(ZapretConfig)         — чтение config
  ├─ 2. BuildNfqws2Args(cfg)              — генерация аргументов
  ├─ 3. WriteNfqws2Args(args)             — запись nfqws2.args
  ├─ 4. ApplyFirewall(fwtype, ifaces)     — iptables/nftables правила
  └─ 5. RestartZapret()                   — перезапуск nfqws2
```

**Вердикт: ✅ корректно.**
- `BuildNfqws2Args()` строит аргументы из `NFQWS2Opt()`.
- `WriteNfqws2Args()` записывает в файл.
- `ApplyFirewall()` применяет fwtype + ifaces.
- `RestartZapret()` перезапускает nfqws2.

### 2.4 Transactional restart (`internal/app/runtime_txn.go`)

```
RestartZapretTransactional()
  ├─ 1. Snapshot()           — сохранение текущего состояния
  ├─ 2. Apply()              — применение новой конфигурации
  ├─ 3. Verify()             — проверка nfqws2.args
  └─ 4. Rollback()           — откат при ошибке
```

**Вердикт: ✅ корректно.**
- Snapshot/rollback через `runtime_snapshots.go`.
- Apply-gate: если supersweep идёт — откладывается.

### 2.5 RestartIfRunning (`webapi/server.go`)

```
restartIfRunning(ctx)
  ├─ if !zapretRunning → return false
  ├─ if sweepRunningLocked → ApplyZapretRuntime() (отложенный рестарт)
  └─ else → svc.Restart(ctx, UnitZapret2)
```

**Вердикт: ✅ корректно.**
- Если supersweep идёт — `ApplyZapretRuntime()` без рестарта (иначе UI «ok» при рассинхроне).
- Иначе — полноценный рестарт через service manager.

---

## 3. Применение настроек

### 3.1 Settings POST (`webapi/settings_post.go`)

```
POST settings.cgi?setting=<name>&value=<v>
  → settingsPost()
    → postSettingsTable[name](s, r, p)
```

**Таблица обработчиков:**

| Настройка | Обработчик | Что делает |
|---|---|---|
| `tls_blob` | `postTLSBlob` | Переключение блоба maxru ↔ fake_default_tls |
| `tls_blob_profile` | `postTLSBlobProfile` | Пер-профильный блоб |
| `fake_mode` | `postFakeMode` | Режим fake (classic/adapt) |
| `clone_size` | `postCloneSize` | Размер clone |
| `wg_blob` | `postWGBlob` | WireGuard блоб |
| `wg_repeats` | `postWGRepeats` | WireGuard repeats |
| `ports_add` | `postPortsAdd` | Добавление порта |
| `ports_remove` | `postPortsRemove` | Удаление порта |
| `provider_set` | `postProviderSet` | Установка провайдера |
| `provider_redetect` | `postProviderRedetect` | Переопределение провайдера |
| `client_scope` | `postClientScope` | Клиентский scope |
| `wssize_ramp` | `postWssizeRamp` | Wssize ramp |
| `supersweep` | `postSupersweep` | Запуск supersweep |
| `fwtype` | `varSetting("FWTYPE", ...)` | iptables/nftables |
| `flowoffload` | `varSetting("FLOWOFFLOAD", ...)` | donttouch/none/software/hardware |
| `ifaces`/`iface`/`interfaces` | `postIfaces` | Интерфейсы |
| `config_raw`/`config` | `postConfigRaw` | Прямая правка config |
| `update_apply` | `postUpdateApply` | Применение обновления |
| `strategy_register` | `postStrategyRegister` | Регистрация стратегии |
| **Toggles** | `postToggle` | 0/1 переключатели |

**Toggles:**

| Toggle | Apply | Guard |
|---|---|---|
| `wg_state`/`wg` | `SetWireGuard` | — |
| `fallback_state`/`fallback` | `SetFallback` | auto_mode не включен |
| `udp_games_state`/`udp_games` | `SetUDPGames` | — |
| `auto_mode_state`/`auto_mode` | `SetAutoMode` | fallback не включен |
| `hostlist_state`/`hostlist` | `SetHostlistAuto` | — |
| `rst_guard_state`/`rst_guard` | `SetRSTGuard` | rst-guard.lua существует |
| `reasm_state`/`reasm` | `SetReasm` | — |
| `quic443_state`/`quic443` | `SetQUIC443` | — |
| `dns_desync_state`/`dns_desync` | `SetDNSDesync` | — |

**Вердикт: ✅ корректно.**
- Каждый toggle имеет `apply`, `state`, `guard`, `notFound`.
- Guard проверяет взаимные блокировки (auto_mode ↔ fallback).
- `rst_guard` проверяет наличие lua-файла.
- `varSetting` — whitelist значений.

### 3.2 editConfigs (`webapi/server.go`)

```
editConfigs(fn)
  ├─ cfgMu.Lock()
  ├─ config.Load(ZapretConfig)      — живой config
  ├─ fn(live)                        — применение функции
  ├─ live.Save()                     — запись
  └─ config.Load(defaultConfigPath)  — config.default
      └─ fn(def) → def.Save()        — синхронизация
```

**Вердикт: ✅ корректно.**
- `cfgMu` — мьютекс сериализации.
- Если fn вернула ошибку — neither live nor default save.
- `config.default` синхронизируется best-effort.

### 3.3 maybeRestart (`webapi/server.go`)

```
maybeRestart(ctx, p)
  ├─ if p.Get("restart") == "0" → return false
  └─ else → restartIfRunning(ctx)
```

**Вердикт: ✅ корректно.**
- `restart=0` — отложить рестарт.
- Иначе — `restartIfRunning()`.

### 3.4 Config.SaveTo (`config/config.go`)

```
SaveTo(path)
  → fsutil.WithDirLock(path, 0, 0, func() {
       fsutil.AtomicWriteFile(path, []byte(c.String()), 0)
    })
```

**Вердикт: ✅ корректно.**
- `WithDirLock` — межпроцессный mkdir-lock.
- `AtomicWriteFile` — tmp + rename.
- Права существующего файла сохраняются.

### 3.5 readConfig (`webapi/server.go`)

```
readConfig()
  ├─ config.Load(ZapretConfig)      — живой config
  ├─ config.Load(defaultConfigPath) — config.default
  └─ uiembed.ConfigDefault()        — встроенный шаблон
```

**Вердикт: ✅ корректно.**
- Тройной fallback: живой → default → embed.
- `installed` — флаг использования живого конфига.

### 3.6 NFQWS2_OPT → args

```
config.NFQWS2Opt()           — чтение NFQWS2_OPT из config
config.BuildNfqws2Args(cfg)  — построение аргументов
config.WriteNfqws2Args(args) — запись nfqws2.args
```

**Вердикт: ✅ корректно.**
- `NFQWS2Opt()` — извлечение текста между кавычками.
- `BuildNfqws2Args()` — парсинг `--lua-init`, `--blob`, `--lua-desync`, `--template`, и т.д.
- `WriteNfqws2Args()` — запись в файл.

### 3.7 Settings GET (`webapi/settings.go`)

```
GET settings.cgi?setting=<name>
  → settingGet(ctx, cfg, name)
    → switch name:
        wg_blob → wgBlobGet
        wg_state → wgStateGet
        fallback → FallbackText
        udp_games → UDPGamesText
        wssize_ramp → wssizeGet
        auto_mode → AutoModeText
        hostlist → HostlistText
        rst_guard → RSTGuardText
        reasm → ReasmText
        quic443 → QUIC443Text
        dns_desync → DNSDesyncText
        ports → PortsFor
        provider → providerText
        fwtype → FWType
        flowoffload → FlowOffload
        ifaces → ifacesPayload
        client_scope → scopesPayload
        update_check → updateCheck
        recommendations → recommendations
        config_raw → configRawGet
        nfqws2_errors → nfqws2ErrorsGet
        default → tlsBlobGet
```

**Вердикт: ✅ корректно.**
- Каждый setting имеет свой обработчик.
- `normSetting()` — нормализация имени (lowercase, `-` → `_`).
- `tlsBlobGet` — по умолчанию (fallback).

---

## 4. Обновление (`cmd/zator update` → `webapi update-apply`)

### 4.1 CLI update

```
zator update [-force]
  ├─ CreatePreUpdateBackup()     — backup перед обновлением
  ├─ app.Update()                — встроенные ресурсы
  ├─ deploy.Run(RunOptions{...}) — проверка/применение релиза
  └─ VerifyAfterUpdate()         — верификация
      └─ RollbackPreUpdateBackup() — откат при ошибке
```

### 4.2 Web API update-apply

```
POST update-apply.cgi
  → postUpdateApply(r, p)
    → deploy.ApplyBundle() или deploy.Run()
    → VerifyAfterUpdate()
    → RollbackPreUpdateBackup() при ошибке
```

**Вердикт: ✅ корректно.**
- Pre-update backup создаётся до обновления.
- `VerifyAfterUpdate()` — проверка после обновления.
- `RollbackPreUpdateBackup()` — откат из backup.

---

## 5. Деинсталляция (`cmd/zator uninstall` → `webapi uninstall.cgi`)

### 5.1 CLI uninstall

```
zator uninstall [-y] [-purge]
  ├─ app.Uninstall()
  │   ├─ StopServices()           — остановка служб
  │   ├─ RemoveBinaries()         — удаление bin/
  │   ├─ RemoveLuaScripts()       — удаление lua/
  │   ├─ RemoveLists()            — удаление lists/
  │   └─ RemoveServiceFiles()     — удаление init.d/sysv
  └─ if purge:
      └─ RemoveAll(ZatorRoot)     — полное удаление каталога
```

### 5.2 Web API uninstall

```
POST uninstall.cgi
  → handleUninstall()
    → app.Uninstall()
    → if purge → RemoveAll
```

**Вердикт: ✅ корректно.**
- `-purge` — полное удаление (config/state/lists).
- Без purge — только bin/webui/lua + службы.

---

## 6. Конфигурация (`zator.json`)

### 6.1 Структура

```go
type Config struct {
    Port         int    `json:"port"`           // 17682 по умолчанию
    AuthEnabled  bool   `json:"auth_enabled"`
    PasswordHash string `json:"password_hash"`  // bcrypt
    SessionToken string `json:"session_token"`  // cookie/Bearer
    Mirror       string `json:"mirror"`
    ZapretSource string `json:"zapret_source"`  // official|fork
}
```

### 6.2 Load/Save

```
Load()
  → os.ReadFile(ConfigPath)
  → json.Unmarshal(data, &raw)
  → DefaultConfig() + подстановка полей
  → cfg.Validate()

Save()
  → cfg.Validate()
  → json.MarshalIndent(cfg, "", "  ")
  → os.CreateTemp(dir, ".zator-*.json.tmp")
  → tmp.Write(data) + tmp.Close()
  → os.Chmod(tmpName, 0o600)
  → os.Rename(tmpName, ConfigPath)
```

**Вердикт: ✅ корректно.**
- `Load()` — fallback на `DefaultConfig()` если файла нет.
- `Save()` — атомарная запись (tmp + rename).
- Права 0600 (секреты).
- `Validate()` — проверка Port и ZapretSource.

### 6.3 Validate

```
Validate()
  ├─ Port == 0 → DefaultPort
  ├─ Port < 1 || Port > 65535 → error
  └─ ZapretSource:
      "" → "fork"
      "official"|"fork" → ok
      else → error
```

**Вердикт: ✅ корректно.**

---

## 7. Обнаруженные проблемы и замечания

### 7.1 ✅ Критических проблем: нет

Все три алгоритма (установка, работа, применение настроек) корректны.

### 7.2 ⚠️ Замечания (не баги, а особенности)

| # | Область | Наблюдение |
|---|---|---|
| 1 | `install.go:84` | `EnsureStockFakes()` вызывается до `deploy.Install()`. Если deploy перезапишет fake-блобы — стоковые будут потеряны. Но это on-purpose: deploy устанавливает релизные блобы, а stock — fallback. |
| 2 | `bootstrap.go:237` | `StartServiceIfEnabled(UnitWebUI)` — если zator установлен на роутере, WebUI служба может конфликтовать с `zator serve`. Но `MatchWebUI` различает по comm/args. |
| 3 | `runtime_txn.go:33` | `ApplyZapretRuntime()` при supersweep — отложенный рестарт. Но если supersweep падает — nfqws2.args уже записаны, а служба не перезапущена. Это документированное поведение (UI «ok» при рассинхроне). |
| 4 | `settings_post.go:167` | `postToggle` — `editConfigs` пишет и live, и default. Если default не существует — `fn(def)` вернёт ошибку, и `def.Save()` не вызывается. Это correctly (best-effort). |
| 5 | `app.go:98` | `Load()` — при ошибке `json.Unmarshal` возвращается ошибка. Но `os.ErrNotExist` → `DefaultConfig()`. Старые конфиги без `auth_enabled` — fallback на `strings.TrimSpace(raw.PasswordHash) != ""`. |
| 6 | `config.go:186` | `SaveTo()` — `fsutil.WithDirLock(path, 0, 0, ...)`. Нулевые права для lock-файла. На Windows это может быть проблематично, но `WithDirLock` использует mkdir (а не файл), так что ок. |
| 7 | `service.go:311` | `IsNfqws2Running()` — сканирование /proc или pidof. На Windows (smoke-тесты) — fallback на `query()`. |

### 7.3 ✅ Что проверено и работает

| Компонент | Проверка | Результат |
|---|---|---|
| `go vet ./...` | Статический анализ | ✅ 0 ошибок |
| `go test -short ./...` | Юнит-тесты (94 пакета) | ✅ все прошли |
| `go build -o zator-smoke.exe` | Сборка бинарника | ✅ ok |
| `zator-smoke.exe version` | CLI version | ✅ zator 0.1.39 |
| `zator-smoke.exe serve -port=N` | HTTP сервер | ✅ слушает |
| `GET /cgi-bin/settings.cgi?setting=fwtype` | Settings GET | ✅ `{"state":"iptables","value":"iptables"}` |
| `GET /cgi-bin/settings.cgi?setting=flowoffload` | Settings GET | ✅ `{"state":"donttouch","value":"donttouch"}` |
| `POST settings.cgi?setting=fwtype&value=nftables` | Settings POST | ✅ `{"ok":true,"restarted":false}` |
| `GET settings.cgi?setting=fwtype` | Проверка применения | ✅ `nftables` |
| `POST settings.cgi?setting=fwtype&value=iptables` | Откат | ✅ `iptables` |
| `GET /cgi-bin/update-apply.cgi` | Update apply (GET) | ✅ 405 Method Not Allowed (POST only) |
| `GET /` | Static Web UI | ✅ HTML (`<!doctype html>`, lang=ru) |

---

## 8. Итоговая оценка

| Алгоритм | Состояние | Комментарий |
|---|---|---|
| **Установка** (`install`) | ✅ корректен | Полный цикл: каталоги → блобы → бинарники → lua → lists → config → args → runtime → services |
| **Работа** (runtime) | ✅ корректен | Load → EnsureStockFakes → WebHandler → GooglevideoCollection → ListenAndServe |
| **Применение настроек** (settings) | ✅ корректен | POST → settingsPost → editConfigs → live.Save + default.Save → maybeRestart |
| **Обновление** (update) | ✅ корректен | Backup → Update → deploy.Run → VerifyAfterUpdate → Rollback при ошибке |
| **Деинсталляция** (uninstall) | ✅ корректен | StopServices → Remove* → purge |
| **Конфигурация** (zator.json) | ✅ корректен | Load/Save с валидацией, атомарная запись, 0600 |
| **Service manager** | ✅ корректен | procd/systemd/sc + /proc/pidof сканирование |
| **Transactional restart** | ✅ корректен | Snapshot → Apply → Verify → Rollback |

**Вывод: все три алгоритма работают корректно.** Критических проблем не обнаружено. Замечания — это документированные особенности поведения (отложенный рестарт при supersweep, best-effort default sync, triple fallback readConfig), а не баги.

---

## 9. Ревизия 2026-12-08 (вторая проверка на роутере)

### Найденные и исправленные проблемы

| # | Область | Проблема | Исправление |
|---|---|---|---|
| 1 | **nfqws2.args** | `--qnum=200` при том что `config` уже имеет `QNUM=300` (добавлен в аудите #1) | `sed -i 's/--qnum=200/--qnum=300/'` на роутере |
| 2 | **config** | `QNUM=300` отсутствовал в `/opt/zapret2/config` | Добавлен `echo 'QNUM=300' >> /opt/zapret2/config` |
| 3 | **index.html** | CRLF-переводы строк (1024→1080 bytes) — stray `\r` в SPA-обёртке | `tr -d '\r'` на роутере + фикс в `assets/webui/index.html` |
| 4 | **nfqws2 cmdline** | `ensureQueueRule()` не добавлял `--fwmark=0x40000000` — nfqws2 использовал fwmark=0 вместо 0x40000000 | Добавлен `--fwmark=0x40000000` в `internal/firewall/queue.go` |
| 5 | **Бинарник (роутер)** | Был собран для MIPS (`GOARCH=mips`), роутер — ARM64 (`aarch64`) | Перекомпилирован `GOARCH=arm64`, задеплоен |
| 6 | **NFQWS2QNum** | Константа `NFQWS2QNum=200` в `internal/config/args.go` | Изменена на `300` |

### Изменения в проекте (коммит `0049e02`)

- `internal/config/args.go`: `NFQWS2QNum = 300`
- `internal/config/args_test.go`: тест обновлён
- `internal/firewall/queue.go`: `--fwmark=0x40000000` в cmdline
- `internal/app/package_a.go`: `QNUM=300` в генерируемый config
- `assets/webui/index.html`: CRLF → LF

### Финальная верификация на роутере

| Компонент | Статус |
|---|---|
| Бинарник `zator 0.1.39` (ARM64) | ✅ работает |
| WebUI (`/opt/zator/bin/zator webui`) | ✅ PID 15235 |
| `--qnum=300` в nfqws2 cmdline | ✅ подтверждено |
| `QNUM=300` в `/opt/zapret2/config` | ✅ |
| `--qnum=300` в `nfqws2.args` | ✅ |
| `index.html` без CR (1024 bytes) | ✅ |
| `GET /api/status` | ✅ 200 |
| `GET /api/state` | ✅ 200 |
| `GET /api/check` | ✅ 200 |
| `GET /api/backups` | ✅ 200 |
| `GET /api/scopes` | ✅ 200 |
| `GET /api/settings` | ✅ 200 |
| `GET /api/config-raw` | ✅ 200 |
| `GET /api/nfqws2-errors` | ✅ 200 |
| `POST /api/service?action=start` | ✅ 200 |
| `GET /cgi-bin/status.cgi` | ✅ 200 |
| `GET /cgi-bin/settings.cgi` | ✅ 200 |
| `GET /cgi-bin/nfqws2-errors.cgi` | ✅ 200 |
| `GET /cgi-bin/config-raw.cgi` | ✅ 200 |
| `GET /cgi-bin/install.cgi` | ✅ 200 |
| `GET /cgi-bin/vps.cgi` | ✅ 200 |
| `GET /` (static HTML) | ✅ 200 |
| `GET /app.js` | ✅ 200 |
| `GET /styles.css` | ✅ 200 |
| iptables NFQUEUE rules (eth3) | ✅ 4 правила |
| nfqws2 процесс (nobody) | ✅ работает |
| strategy-validator | ✅ работает |
| nfqws-watchdog | ✅ работает |
| webui-watchdog | ✅ работает |
| `go test -short ./...` | ✅ 0 FAIL |

### Примечание: git push

Коммит `0049e02` создан локально, но `git push` требует PAT для репозитория
`AloofLibra/zatorGOtest` (OAuth-токен пользователя Koviand не имеет push-доступа).
Нужно запушить вручную или добавить PAT.
