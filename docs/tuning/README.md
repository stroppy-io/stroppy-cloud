# Тюнинг баз данных

Как платформа настраивает развёрнутые движки. Тюнинг — часть пакетов на
Starlark (`docs/packs.md`): профиль каждого движка считает его пакет
`packs/stroppy/<engine>@v0`, общий механизм клиента — `stroppy/std@v0`.
Отчёты по движкам с источниками и обоснованиями — рядом: `postgres.md`,
`orioledb.md`, `mysql.md`, `mariadb.md`, `cockroach.md`, `ydb.md`,
`picodata.md`, `mpp.md`.

Эталонная машина, для которой в отчётах даны числа, если не сказано иное:
8 vCPU / 32 ГБ / 200 ГБ `network-ssd`.

---

## 1. Механизм

### 1.1 `tuning: auto | stock`

У каждого развёртываемого движка есть вход `tuning`:

- `auto` (по умолчанию): пакет считает настройки из машины роли (`m.hardware`:
  vCPU и RAM; `m.disk("data")`: размер диска), топологии, нагрузки
  (`workload.vus` — виртуальные пользователи самой нагруженной серии
  запусков, `workload.load_workers`, `workload.analytics`) и провайдера.
- `stock`: дефолты движка, без профиля и без настройки хоста.

Правила:

1. Вход формы побеждает расчёт. В `init_sql` проходит всё, что должно
  лечь в конфиг после профиля; `wal_archive`, `extensions` — отдельные
  входы пакета. Заданная входом память базы (`buffer_pool_mb` MySQL и
  MariaDB при `buffer_pool: fixed`, `main_buffers_mb` OrioleDB,
  `memtx_memory_mb` Picodata при `stock`, умноженная на инстансы машины)
  обязана оставить машине десятую часть RAM, но не меньше 1 ГБ; иначе
  запуск отказан до создания машин (`buffer_too_large`,
  `machines.check_buffer` в `std@v0/machines.star`, по RAM машины, которую
  дал запуск; RAM неизвестна (принесённая машина без фактов) — не проверяется).
2. Итог тюнинга — файл прогона `tuning` и секция «Тюнинг» на обзоре
   прогона: `std` в начале `run()` сохраняет конфигурационные файлы
   (`.conf .cnf .cfg .ini .toml .yml .yaml .properties .sql`) каждого
   сервиса и задания стенда так, как их получила первая машина, — каждый
   под `# имя: путь`, одинаковый текст один раз, файлы экспортёров не
   входят; движок дописывает то, чего нет в файлах, через
   `engine.tuning(i, st)` (CockroachDB — флаги `cockroach start`).
   Хостовые настройки (sysctl, THP) в секцию не входят: они на машинах.
3. Аналитическая нагрузка (`tpch/tx`, `tpcds`; `benchmark(..., analytics =
   True)` в `std@v0/workload.star`) меняет профиль только у PostgreSQL и
   OrioleDB (параллельные планы, JIT, `work_mem` по профилю хранилища
   данных); у остальных профиль один, семейство Greenplum настроено под
   аналитику всегда.

### 1.2 Лимиты дисков

Модель провайдера — `_disk_limits` в `packs/stroppy/mysql@v0/mysql.star`
(`write_limits`; из неё же считают I/O-параметры InnoDB). Только Yandex
Cloud; у другого провайдера остаются дефолты движка. Эффективный лимит
записи = min(диск, ВМ) по числу блоков вверх. Yandex Cloud
([док yandex.cloud/en/docs/compute/concepts/limits]):

| Тип | Блок | На блок записи | Потолок диска (запись) | На vCPU (ВМ) |
|---|---|---|---|---|
| `network-ssd` | 32 ГБ | 1000 IOPS, 15 МБ/с | 40000 IOPS, 450 МБ/с | 3500 IOPS, 45 МБ/с |
| `network-ssd-nonreplicated` | 93 ГБ | 5600 IOPS, 82 МБ/с | 75000 IOPS, 1 ГБ/с | 10000 IOPS, 100 МБ/с |
| `network-ssd-io-m3` | 93 ГБ | 5600 IOPS, 82 МБ/с | 40000 IOPS, 1 ГБ/с | 10000 IOPS, 100 МБ/с |
| `network-hdd` | 256 ГБ | 300 IOPS, 30 МБ/с | 11000 IOPS, 240 МБ/с | 3500 IOPS, 45 МБ/с |

Чтение и запись делят одну ёмкость. Диск — общее узкое место стенда:
200 ГБ `network-ssd` — около 6000 IOPS и 90 МБ/с на всё сразу (данные,
WAL/redo, binlog, компакции).

### 1.3 Клиент (драйвер stroppy)

`std@v0/runs.star`: `driver_args`, `pool_size`, `url_with`. Форма драйвера
(`driver`): способ вставки, `bulk_size`, пулы `pool` / `postgres` / `sql`,
прогресс загрузки, транзакции; протокольные опции — `connection`.

- **Пул** (`auto`): соединение на каждого виртуального пользователя и поток
  загрузки, до восьми на vCPU машин базы (`pool_size`). Транзакция TPC-C —
  около восемнадцати запросов с сетевым обменом на каждый, соединение
  простаивает между ними: PostgreSQL 17 на 8 vCPU дал 1049 tps при 32
  соединениях и 1280 при 64. Виртуальные пользователи сверх пула ждут
  соединение на клиенте, как приложение за пулом. Без машин базы (внешняя
  или управляемая БД) пул равен числу пользователей.
- PostgreSQL, OrioleDB, CockroachDB, семейство Greenplum и Picodata (pgx;
  драйвер Picodata строит пул парсером пула PostgreSQL):
  `postgres.maxConns = minConns`; MySQL, MariaDB, YDB (`database/sql`):
  `sql.maxOpenConns = maxIdleConns`.
- **Способ вставки**: CockroachDB под `auto` грузит `plain_bulk`: native
  COPY стримит раздел воркера одной транзакцией и падает с
  `RETRY_COMMIT_DEADLINE_EXCEEDED` (stroppy#303).
- Ключ пула или способ вставки, заданный в форме, побеждает; `stock`
  оставляет дефолты драйвера.

Серверные лимиты соединений (`max_connections`, `max_client_conn` у
PgBouncer) пакеты считают от той же нагрузки.

### 1.4 Хост и контейнер

- Контейнеры пакетов идут в сети хоста (`NetworkMode: host`).
- Контейнеры серверов PostgreSQL, OrioleDB, MySQL, MariaDB, CockroachDB,
  Picodata, YDB и семейства Greenplum под `auto` получают `nofile =
  1048576` (`NOFILE` в `stroppy/std` `host.star`); под `stock` — лимит
  Docker. `seccomp = unconfined` и `memlock = -1` (MariaDB — io_uring, YDB —
  TCMalloc) платформа разрешает только новым одноразовым машинам
  (`pipelines/pack/bind/isolation.go`). `/dev/shm` PostgreSQL — 4096 МБ и
  под `stock`: без него параллельный запрос падает на нехватке разделяемой
  памяти, размер не может зависеть от машины (`shm_size_mb` — число).
- Профиль ядра под `auto` один на все движки: `baseline` из `stroppy/std`
  `host.star` на каждую машину базы — `vm.swappiness = 1`,
  `vm.dirty_ratio = 20`, `vm.dirty_background_ratio = 10`,
  `vm.max_map_count = 262144`, `fs.file-max`, `fs.aio-max-nr`,
  `net.core.somaxconn = 4096`, буферы сокетов, keepalive за минуты,
  `kernel.sem`; THP `never` с `defrag = never`. Движок дополняет его:
  PostgreSQL и OrioleDB — `vm.nr_hugepages` под весь сегмент разделяемой
  памяти, YDB — THP `madvise` с `defrag = defer+madvise` и overcommit 1,
  CockroachDB — ещё `host.clock_sync`; у семейства Greenplum свой профиль
  (`_host`, `mpp.md`). Под `stock` машина остаётся такой, какой её загрузил
  образ. Лимит памяти cgroup не ставится: профиль считается от RAM машины.

---

## 2. Профиль `auto` по движкам

Полные таблицы с источниками — в файле движка.

| Движок | Главное профиля | Файл |
|---|---|---|
| PostgreSQL 15–18 | `shared_buffers` 25% RAM, WAL 4% диска, чекпоинты по таймеру, autovacuum под TPC-C, huge pages; Patroni через DCS, PgBouncer | `postgres.md` |
| OrioleDB beta | `orioledb.main_buffers` 30% RAM, undo по слотам процессов, bgwriter'ы | `orioledb.md` |
| MySQL 8.0 / 8.4 | пул 70% RAM, redo четверть пула в пределах 10% диска, `io_capacity` от диска, WRITESET на 8.0 | `mysql.md` |
| MariaDB 10.11–11.8 | тот же пул, `sync_binlog = 1`, semi-sync настоящий, Galera с flow control и `wsrep_sync_wait = 0` | `mariadb.md` |
| CockroachDB 24–26 | `--cache` 35%, `--max-sql-memory` 20%, изоляция RR, выравнивание реплик до нагрузки, secure-режим | `cockroach.md` |
| YDB 25–26 | `cpu_count` от vCPU роли, memory controller, pdisk от диска, группы хранения по избыточности | `ydb.md` |
| Picodata 25–26 | арена memtx от RAM машины, инстанс на vCPU, SQL-пределы от VU | `picodata.md` |
| Greenplum и семейство | память сегментам по отчёту SynxDB, ядро под строгий overcommit | `mpp.md` |

---

## 3. Как проверяется на прогоне

- значения, которые стоит сервер: `SHOW ALL` (PostgreSQL, Greenplum),
  `SHOW GLOBAL VARIABLES` (MySQL, MariaDB), `SHOW CLUSTER SETTINGS`
  (CockroachDB), `pico.sql` (Picodata), счётчики `/actors` и `/counters`
  (YDB);
- PostgreSQL: `pg_stat_checkpointer.num_requested` ≈ 0; MySQL: checkpoint
  age < 75% redo; YDB: загрузка пулов и число партиций индексов; Picodata:
  загрузка ядер (`top -H`); CockroachDB: `SHOW transaction_isolation`;
  MariaDB: поднялся ли native AIO / io_uring (лог сервера);
- A/B `tuning = stock` против `auto` на одном стенде подтверждает каждый
  профиль.

## 4. Открыто

- Флаги достоверности после прогона: semi-sync ушёл в async, фактическая
  изоляция CockroachDB, чекпоинты PostgreSQL по размеру — собираются по
  метрикам и логам вручную.
- Схема нагрузки в репозитории stroppy: YDB (индексы одной партицией,
  монотонный `history`, `item`), CockroachDB split/scatter.
- PostgreSQL `shared_buffers` 25% против 40% — A/B.
- pg-noop: задержка и доля ошибок — запрос в репозиторий pg-noop
  (stroppy-io/pg-noop#10), пакет их не предлагает.
- Управляемая YDB: автомасштабирование, serverless и защита от удаления —
  вне платформы, пока провайдер crossplane YC даёт только фиксированный
  масштаб и не даёт удалить базу с включённой защитой.
