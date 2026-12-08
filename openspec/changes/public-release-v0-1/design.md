# Design

## Context

См. `proposal.md` — Why. Текущее состояние, важное для решений:

- `internal/storage/storage.go` применяет миграции по `PRAGMA user_version`, каждая в транзакции, но не отказывает базе новее бинарника и не делает резервную копию.
- `internal/media` парсит EXIF и имя как настенное время, `mtime` и QuickTime — как момент; `internal/storage/files.go` приводит всё к UTC, а `internal/template` форматирует без пересчёта зоны.
- `internal/cli/root.go` вызывает `rootCmd.Execute()` без контекста; `main.go` не ставит `signal.NotifyContext`.
- `internal/scan` не имеет `recover` на границе файла.
- `internal/cleanup` уже строит read-only отчёт и перепроверяет файлы перед удалением, но не имеет режима «только отчёт» и повторно хэширует один канон для каждого кандидата.
- В README остался `TODO: Remove plans`; команд управления планами нет.
- Релизная матрица включает Windows, хотя атомарный rename без перезаписи там не реализован.

## Goals / Non-Goals

**Goals:**

- Зафиксировать одну семантику даты и убрать сдвиг mtime/видео.
- Закрыть дыры в управлении состоянием: межпроцессная блокировка, совместимость схемы, миграции.
- Сделать destructive-команды предсказуемыми при прерывании и на битых файлах.
- Подготовить репозиторий и релиз к публичному Apache-2.0.

**Non-Goals:**

- GUI, JSON-протокол, undo.
- Поддержка Windows и кодовый fallback для exFAT.
- Бенчмарки с порогами и оптимизация scan/apply beyond cleanup cache.
- Перевод `openspec/` и регистрация товарного знака.
- Сохранение xattrs/владельца/birthtime при copy (только mode).

## Decisions

### 1. Дата: naive wall-clock

Вводим helper `wallClock(t time.Time) time.Time`, который берёт компоненты `t` в нужной зоне и собирает `time.Date(..., time.UTC)`. Семантика: «показание часов», `Z` в БД — только контейнер для сортировки.

- EXIF и имя файла уже naive — не меняем.
- `mtime`: `wallClock(mtime.In(time.Local))`.
- Видео: если `parseExiftoolDate` вернул offset, используем его компоненты; иначе `wallClock(t.In(time.Local))`. `mvhd` — то же.
- `IsPlausible` сравнивает с `wallClock(time.Now())`.
- `storage/files.go` продолжает писать `.UTC()` уже после нормализации; схема не меняется.
- Существующую БД нужно пересканировать — в release notes.

Альтернативы: хранить UTC-инстант + offset (нужна миграция, у большинства файлов offset нет), просто убрать `.UTC()` (смешает naive и инстанты в сравнениях и группировке). Отклонены.

### 2. Управление планами

`plan list` — таблица `id / created / mode / target / status / ops`. `plan rm <id>` — подтверждение (huh) или `--yes`, удаление плана и операций каскадом. `journal.plan_id` уже `ON DELETE SET NULL`, поэтому история выполненных операций сохраняется. Lock из п. 3 не даёт удалить план во время `apply`. README TODO удаляется.

### 3. Блокировка БД

`github.com/gofrs/flock`, файл `<db>.lock` рядом с базой. В v0.1 **все** команды берут эксклюзивную блокировку: `storage.New` может мигрировать, а разделять shared/exclusive и read-only открытие ради `plan show` — лишняя сложность. Таймаут 2 секунды, затем ошибка «another fotorefile is using this database». Блокировка берётся до открытия SQLite и снимается после `Close()`. `flock` освобождается ядром при смерти процесса.

На NFS/SMB flock может не работать — в README: база только на локальном диске. Альтернатива — полагаться на `busy_timeout` SQLite — отклонена: она не защищает от двух одновременных `apply` одного плана.

### 4. Совместимость схемы и миграции

В `migrate`:

1. прочитать `user_version`;
2. найти максимальную версию встроенных миграций;
3. если `current > latest` — ошибка с обеими версиями, база не меняется;
4. если есть pending — сделать резервную копию `<db>.bak-v<current>-<timestamp>` (копия файла + `Sync`, без WAL), затем применить миграции;
5. ошибка копии или миграции — база остаётся в исходной версии.

Выпущенные миграции не редактируются. Бэкапы не ротируются автоматически в v0.1 (одна копия на запуск миграции); в README — как восстановить.

### 5. Ctrl+C

`main.go`:

```go
ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
defer stop()
err := cli.ExecuteContext(ctx)
```

`scan` проверяет `ctx` между батчами, `apply` — между операциями и возвращает план в `pending` (уже реализовано). Прерывание не откатывает уже выполненные операции; resume — существующий.

### 6. Паника на файле

В обработке одного файла (worker/process) — `defer recover()`: паника превращается в ошибку файла, стек пишется в debug-лог, скан продолжается. `recover` не заменяет fuzz-тесты парсеров, а страхует от падений сторонних библиотек.

### 7. `cleanup --dry-run` и кэш канона

- `--dry-run` вызывает `BuildReport`, печатает отчёт и выходит до подтверждения/`Delete`; exit 0 независимо от кандидатов, TTY не требуется.
- В `Builder` — map `path -> {size, mtime, inode, hash, err}`. Перед использованием `os.Stat`; если атрибуты совпали, берём хэш, иначе перечитываем. Кэш живёт один запуск; между отчётом и удалением канон перепроверяется, поэтому кэш не ослабляет безопасность. Кандидаты по-прежнему хэшируются по одному.

### 8. Диагностика и права

- Глобальный `--verbose` переключает `slog` на `LevelDebug`; stack при recover — только в debug.
- После открытия БД — `os.Chmod(path, 0o600)` на POSIX; на Windows no-op. Каталог `~/.fotorefile` — 0700, если создаём.
- `sanitizeOrig` режет по бюджету байт (например, 200) с сохранением валидного UTF-8; `MaxOrigLen` переименовать в `MaxOrigBytes`.

### 9. Релиз и репозиторий

- Apache-2.0: `LICENSE`, `NOTICE`, `THIRD_PARTY_LICENSES.md` (генерируется `go-licenses report ./cmd/fotorefile`; тестовые зависимости не попадают).
- DCO: `CONTRIBUTING.md` + CI-проверка; CLA не вводим.
- Windows убрать из `release.yml`; README — «not supported/tested».
- `release.yml`: событие `published`, `LICENSE`/`NOTICE`/`THIRD_PARTY_LICENSES.md` в `extra_files`, checksums, `goversion` из `go.mod`.
- `--version` через `-ldflags` (`version`, `commit`, `date`).
- README: установка, demo-GIF (`vhs`), License, платформы, известные ограничения; `openspec/` остаётся на русском с пометкой.
- `docs/`: `limitations.md`, `recovery.md`, `manual-testing.md`; `testdata/README.md`.

### 10. Тесты

- e2e godog: `apply` copy/move, `cleanup` с отказом/подтверждением/`--dry-run`.
- `apply` на переполненном `@small-disk`; lock двумя процессами; миграция старой БД и отказ новой.
- mode после copy; Unicode NFD/NFC; panic на битом файле; Ctrl+C.
- Ручной чеклист: exFAT-флешка (HFS+ уже проверен, exFAT — нет), сетевой диск, видео >4 GB, HEIC без exiftool, macOS quarantine.

## Risks / Trade-offs

- [Смена семантики дат меняет существующие планы] → schema не меняется, но нужен rescan; release notes и проверка в `plan show`.
- [Блокировка на сетевой FS] → документируем «только локальная база»; ошибка вместо тихой порчи.
- [Бэкап большой БД замедляет миграцию] → бэкап только при pending-миграциях; ошибка бэкапа останавливает миграцию.
- [recover скрывает баги] → stack в debug-лог, fuzz-тесты парсеров.
- [UTF-8 truncation меняет длинные имена] → только для имён > бюджета; тест на кириллицу/эмодзи.
- [Кэш канона может отдать устаревший хэш] → stat-проверка size/mtime/inode перед каждым использованием; повторная верификация перед удалением остаётся.
- [macOS-бинарники без подписи] → README с обходом quarantine; notarization — позже.
- [Windows-код компилируется, но не поддерживается] → нет релиза и тестов; README явно предупреждает.

## Migration Plan

1. Выпустить `v0.1.0` с Apache-2.0 и без Windows.
2. Пользователям с существующей БД — `scan` повторно; схема не меняется, lock-файл создаётся автоматически.
3. Откат: вернуть предыдущий бинарник; схема совместима; `.lock` безвреден; при наличии `.bak` — восстановить при необходимости.
