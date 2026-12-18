# Тюнинг Picodata 25.3 / 26.1 / 26.2: что ставит пакет `stroppy/picodata@v0`

Пакет `packs/stroppy/picodata@v0/picodata.star` поднимает кластер в слотах
машин: инстанс `n` — на машине `n mod machines`, в слоте `n div machines`;
слот `k` слушает 3301, 4327 (PostgreSQL-протокол) и 8081 плюс `k`, каталог —
`/data/stroppy/picodata/<k>`. Тиры (`tiers`, типизированный список; пусто — один тир
`default` на все машины с `replication_factor` запуска) задают имя, число
инстансов, `replication_factor` (до 9), `can_vote`, `bucket_count`,
`replication_mode` (`async` или `sync`), а на 26.2 — `wal_mode`. Один тир
должен называться `default`, имена уникальны, хотя бы один тир голосует —
правила формы. Профиль: `_arena_mb` (память движка),
`_statements` (SQL-пределы, их применяет init-контейнер через `pico.sql`),
`_per_machine` (инстансы). Общий механизм (`tuning: auto | stock`) — в
`README.md`.

## Инстансы на машину

`instances_per_machine`: число — сколько задано; `0` под `auto` — инстанс на
каждый vCPU машины, под `stock` — один. Движок в памяти однопоточный:
инстанс на 8 vCPU загружает одно-два ядра, а Picodata закладывает на
memtx-инстанс одно ядро [оф sizing]. Память делится на инстансы машины.
Отказоустойчивость на уровне машины: реплики одного реплика-сета не
оказываются на одной машине. Клиенты доходят до всех инстансов только через
HAProxy (`haproxy ≥ 1`): без него весь SQL идёт через первый инстанс.

Топология «три узла с RF 3» — один шард из трёх реплик, а не
масштабирование; для масштабирования — RF 1 на нескольких машинах.

## Память движка (memtx)

| Что | Значение | Почему |
|---|---|---|
| `memtx.memory` инстанса | `auto`: (RAM − резерв) / инстансов − 256 МБ системной арены − 256 МБ для vinyl, разделить на 1.15, вниз до 256 МБ, минимум 32 МБ; резерв — max(2 ГБ, 8% RAM). `stock` или заданный `memtx_memory_mb` — это число | [оф config] дефолт 64M, при исчерпании INSERT падает с `ER_MEMORY_ISSUE`; реальный размер кортежа на 5–20% больше оценки [оф sizing]; 15% — куча sbroad, волокна, read view [практика] |
| отказ до запуска | данные нагрузки × 1.2 должны поместиться в арены тира `default` (сумма арен / `replication_factor`) | TPC-C 1000 складов на машине 128 ГБ падал на загрузке с `Failed to allocate … for memtx_tuple` |

На машине класса `s` (16 ГБ, один инстанс) арена — 11.6 ГБ; сто
складов TPC-C по оценке 12 ГБ на ней не помещаются — нужен класс побольше
(`db_size`) или RF 1 на нескольких машинах.

## SQL-пределы

Входы формы (`sql_*`, 0 — «по умолчанию» или значение `auto`):

| Настройка | `auto` | Почему |
|---|---|---|
| `sql_vdbe_opcode_max` | значение формы (дефолт 0) | дефолт движка 45000 ломает full scan (валидация GROUP BY по `orders` на 100 складов) [оф]; смысл 0 в документации не раскрыт [проверено на 26.2.1] |
| `sql_runtime_concurrency_max` | max(50, round(1.5 · VU / pg-эндпоинтов)); на 25.3 настройки нет | дефолт 50 — при 128 VU на одном инстансе запросы упираются в него [оф db_config] |
| `sql_storage_cache_count_max` | 200 | LRU подготовленных планов на storage; дефолт 50 вытесняется десятками разных запросов [гипотеза] |
| `sql_storage_cache_size_max` | 32 МБ | дефолт 5 МБ [оф settings]; A/B |
| `sql_motion_row_max` | OLTP: 50000 · инстансов; TPC-H: 1.1 · 6 001 215 (строки `lineitem`) · SF, с отказом до запуска, если машина столько не держит | [оф db_config] дефолт 5000 — максимум строк виртуальной таблицы, собирающей результаты локальных запросов; иначе `Exceeded maximum number of rows (N) in virtual table` |

Значение формы побеждает `auto`. При `stock` init задаёт `sql_vdbe_opcode_max`
(в том числе 0) и остальные явно указанные SQL-пределы. Init-контейнер ждёт,
пока все инстансы станут Online, и сигнализирует готовность только после того,
как `pico.sql` применит все настройки.

## Совместимость сценариев

Проверено на stroppy 6.7.1 (`v6.7.1.79`) против Picodata 25.3.8 и 26.1.3.
На 25.3 TPC-H и TPC-DS не загружаются: сценарий передаёт дату без времени
в столбец `timestamptz`, и 25.3 её отвергает (`'1996-01-02' is not a valid
timestamptz`); banking не проходит проверку суммы: драйвер читает её как
`Int8`, а 25.3 отвечает decimal. Пакет отказывает эти три сценария на 25.3
до очереди (`script_needs_26`); на 26.1 все три проходят. TPC-C идёт на обеих
версиях, если снят лимит `sql_vdbe_opcode_max` (пакет ставит 0: проверка
наполнения иначе упирается в 45000 опкодов). Baseline не создаёт таблицу ни
на одной версии: Picodata требует первичный ключ, а DDL сценария его не
задаёт (stroppy#309).

## WAL и надёжность

- `wal_mode` тира (26.2.1+): под `auto` — `fsync` (коммит ждёт fsync
  журнала, как у остальных движков), под `stock` — `write` (дефолт
  Picodata: волокно ждёт записи в WAL без fsync [оф Tarantool]); поле
  формы задаёт его явно. 25.3 и 26.1 этого ключа не имеют и всегда пишут
  без fsync.
- `replication_mode` (26.2.1+): `async` (дефолт) или `sync` — запись ждёт
  реплик реплика-сета.
- Durable-коммит PostgreSQL и MySQL (`synchronous_commit = on`,
  `innodb_flush_log_at_trx_commit = 1`) соответствует только `fsync`;
  Picodata в `write` теряет хвост журнала при падении хоста, без потери
  целостности. Паритет по надёжности достижим только на 26.2; сравнение с
  остальными движками это фиксирует.

## Хост и контейнер

Контейнеры в сети хоста; лимит памяти cgroup не ставится (иначе OOM ядра
раньше `ER_MEMORY_ISSUE`). Снапшот memtx: `memtx_checkpoint_interval`
(дефолт 3600 с) и `memtx_checkpoint_count` (1) — за 10-минутный прогон не
больше одного; оставить [оф db_config].

## Открыто

- Смысл `sql_vdbe_opcode_max = 0` проверен только на 26.2.1 — smoke на
  25.3 и 26.1.
- Поведение при превышении `sql_runtime_concurrency_max` (ожидание или
  ошибка) в документации не описано — проверить по логам на 128 VU.
- `wal_mode = fsync` на 26.2: стоимость на сетевом SSD — измерить
  `write` против `fsync`.
- Загрузка ядер по потокам (`top -H`): сколько из восьми vCPU реально
  занято.

## Источники

- Picodata config: https://docs.picodata.io/picodata/26.2/reference/config/
- Settings (`ALTER SYSTEM`): https://docs.picodata.io/picodata/26.2/reference/settings/
- Database configuration: https://docs.picodata.io/picodata/26.2/reference/db_config/
- Non-block: https://docs.picodata.io/picodata/24.5/reference/sql/non_block/
- Sizing: https://docs.picodata.io/picodata/stable/admin/sizing/
- Tarantool `box.cfg`: https://www.tarantool.io/en/doc/latest/reference/configuration/configuration_reference/
- sbroad: https://github.com/picodata/sbroad

[оф] — документация Picodata / Tarantool; [практика] — вывод; [гипотеза] —
нужен прогон.
