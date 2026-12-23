# CockroachDB, YDB, Picodata

## CockroachDB

Флаги старта и настройки кластера, которые применяет задание `cockroach_init`
после готовности каждого узла.

| Что | Значение | Почему |
|---|---|---|
| `--cache`, `--max-sql-memory` | 35 %, 20 % RAM | документация: 2 · SQL + кэш не больше 80 % RAM |
| `--store … size` | 80 % диска | предел мягкий, временные файлы в него не входят |
| `--max-offset` | 2s у кластера | часы ВМ под нагрузкой расходятся, и узел останавливает себя; пакет ставит ещё `host.clock_sync` |
| `kv.snapshot_rebalance.max_rate` | 128MiB | в гайде 256, сеть и диск облачной ВМ слабее |
| `sql.txn.repeatable_read_isolation.enabled` | true | stroppy просит REPEATABLE READ; иначе транзакция повышается до SERIALIZABLE |
| `gc.ttlseconds` | 600 (`gc_seconds`) | меньше старых версий строк; долгой загрузке нужно больше |

Число узлов нечётное. Один узел пишет без кворума, три — с кворумом 2 из 3:
сравнивать их как масштабирование нельзя.

## YDB

| Что | Значение | Почему |
|---|---|---|
| `actor_system_config` | авто, `cpu_count` — vCPU − 1, от девяти vCPU − 2 (узел базы меньше 8 vCPU — все) | без `cpu_count` остаётся дефолт 4; ядра нужны и потокам вне системы акторов |
| `memory_controller_config.hard_limit_bytes` | RAM минус 2 ГиБ, от 32 ГиБ — минус 3 | лимита cgroup у контейнера нет |
| доли общего кэша | хранилище 20–50 %, база 25–60 % | чтение таблиц идёт из него |
| файл pdisk | 80 % диска, не меньше 80 ГБ | минимум документации |
| `groups` | 4 | больше групп — больше независимых потоков журнала; параметр пакета |

`none` — одна копия данных, `block-4-2` требует восьми узлов хранения,
`mirror-3-dc` — девяти в трёх зонах. Изоляция всегда serializable: у
PostgreSQL и MySQL нагрузка идёт на REPEATABLE READ.

Ядро (`kernel` пакета): `madvise` и `vm.overcommit_memory = 1` — так просит
TCMalloc.

## Picodata

По инстансу на машину.

| Что | Значение | Почему |
|---|---|---|
| `memtx.memory` | RAM минус 8 % (не меньше 2 ГБ) минус 512 МБ, делить на 1.15 | при исчерпании вставка падает; кортеж на 5–20 % больше оценки |
| `wal_mode` (26.2) | `fsync` | коммит ждёт диска, как у остальных движков; дефолт `write` теряет хвост журнала при падении машины. На 26.1 ключа нет, там всегда без fsync |
| `sql_vdbe_opcode_max` | 0 | дефолт 45000 не даёт прочитать таблицу целиком |
| `sql_runtime_concurrency_max` | 1.5 · клиентов, не меньше 50 | |
| `sql_motion_row_max` | 50000 · машин | дефолт 5000 строк промежуточного результата мал уже для TPC-C |
| `sql_storage_cache_*` | 200 планов, 32 МБ | дефолты вытесняются десятками разных запросов |

Любой предел тест меняет через `sql = {...}`.

## Источники

- https://docs.cockroachlabs.com/docs/stable/recommended-production-settings,
  …/cluster-settings, …/transactions
- https://ydb.tech/docs/en/reference/configuration/actor_system_config,
  …/memory_controller_config, …/blob_storage_config;
  https://ydb.tech/docs/en/concepts/topology
- https://docs.picodata.io/picodata/26.2/reference/config/, …/db_config/;
  https://docs.picodata.io/picodata/stable/admin/sizing/
