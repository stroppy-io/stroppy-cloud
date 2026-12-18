# Тюнинг OrioleDB: что ставит пакет `stroppy/orioledb@v0`

OrioleDB — таблицы PostgreSQL со своим хранением: кэш таблиц —
`orioledb.main_buffers`, а `shared_buffers` держит только heap (каталоги).
Пакет `packs/stroppy/orioledb@v0/orioledb.star` строит стенд семейства
(`postgres.star`: сервер, реплики, прокси) и добавляет свой блок настроек —
`oriole_settings(m, i, workload)`; общие параметры PostgreSQL приходят из
семейства (`postgres.md`) с подменами через `extra`: `shared_buffers` и
`segment_mb` (память сегмента под huge pages — `main_buffers` и
`undo_buffers`).

Режим: `oriole_by_default` — OrioleDB как метод таблиц по умолчанию
(«только OrioleDB-таблицы») или heap-таблицы рядом («смешанный»). Фиксированный
`main_buffers_mb` (в МБ) побеждает расчёт; класс нагрузки — как у семейства.

## Память (8 vCPU / 32 ГБ)

| Параметр | `auto` | только OrioleDB | смешанный | Почему |
|---|---|---|---|---|
| `orioledb.main_buffers` | 30% RAM / 12.5% RAM | 9830 МБ | 4096 МБ | [офиц] отправная точка — четверть RAM, когда все таблицы OrioleDB, по 1/8 при поровну heap и Oriole; 30% — запас: TPC-C 100 складов ≈ 10 ГБ, горячая часть меньше, остальное — backend'ы и кэш ОС |
| `shared_buffers` | 256 МБ / 12.5% RAM | 256 МБ | 4096 МБ | heap нужен каталогам и `pg_stat_statements`; [офиц] «оставьте 128 МБ», 256 экономят перечитывание каталога при 128 backend'ах [практика] |
| `orioledb.undo_buffers` | max(пол, main/16), потолок 1024 МБ; пол — 16 блоков по 8 КБ на слот процесса + 10%: `(max_procs · 11 + 79) // 80`, где `max_procs = max_connections + max_worker_processes + 10 + 5 + 10` | 614 МБ | | официальной формулы нет; дефолт в коде — `16 · max_procs` блоков [код]; недобор — запись undo на диск и p99 |
| `orioledb.xid_buffers` | 8 МБ | | | [офиц] мегабайт вмещает 65 тысяч xid-записей; при тысячах TPS дефолт 1 МБ заставляет писать xid-статусы на диск |
| `orioledb.temp_buffers` | 8 МБ | | | [офиц] выделяется на backend: 64 МБ на 128 backend'ов — лишний риск OOM |
| `orioledb.free_tree_buffers`, `orioledb.catalog_buffers` | 8 МБ | | | [офиц] дефолты; сжатие профиль не включает, TPC-C — девять таблиц |

Бюджет на эталонной машине (только OrioleDB): main 9,8 ГБ + undo 0,6 ГБ +
прочие пулы ~0,1 ГБ + backend'ы 1,5–2 ГБ + ОС, Docker, экспортёры ~1,5 ГБ ≈
14 ГБ; остаток — кэш ОС. Лимита памяти cgroup у контейнера нет, при OOM
ядра жертвой станет процесс с наибольшим RSS — postgres; потолок 45% RAM для
`main_buffers` — страховка.

## Фоновые процессы

| Параметр | `auto` | 8 vCPU | Почему |
|---|---|---|---|
| `orioledb.bgwriter_num_workers` | clamp(⌊vCPU/4⌋, 1, 4) | 2 | [офиц] больше одного на машинах со многими ядрами; потолок задаёт диск (около 100 МБ/с записи у `network-ssd` 200 ГБ), каждый воркер занимает слот `max_worker_processes` |
| `max_worker_processes` | max(8, 2 · vCPU) | 16 | должно вместить bgwriter'ы, пулы recovery и параллельные воркеры, иначе OrioleDB уходит в однопроцессное recovery и `CREATE INDEX` [офиц] |
| `max_parallel_workers` | min(max(1, vCPU), `max_worker_processes`) | 8 | |
| `max_connections` | max(100, ceil50(пул + 20)), пул — `runs.connections` (VU или воркеры загрузки, не больше 8 на vCPU) | 150 | как у семейства; входит в `max_procs` и тем самым в пол `undo_buffers` |
| `orioledb.checkpoint_completion_ratio` | 1.0 (только OrioleDB) | | [офиц] прямая рекомендация для стенда только с OrioleDB-таблицами: запись растягивается на всё окно чекпоинта |
| `orioledb.recovery_pool_size` / `recovery_idx_pool_size` | primary: 3 / 3 (дефолты); реплика: 75% vCPU пополам, `recovery_queue_size` 32 МБ | | [офиц] суммарно 50–100% ядер; реплика применяет WAL постоянно — отставание реплики |
| `jit` | off | | как в OLTP-профиле семейства; на beta19-pg17 длинный запрос обрывал backend внутри LLVM при свободной памяти |
| `max_parallel_workers_per_gather` | 0 | | OLTP |
| `orioledb.max_io_concurrency`, `use_mmap`, `device_length` | 0, off, 0 | | [офиц] asynchronous IO нужен, когда узкое место — ядро ОС; mmap — только для сырых устройств |

`wal_compression`, `max_wal_size`, `checkpoint_timeout`,
`random_page_cost`, `effective_cache_size` — профиль семейства
(`postgres.md`): чекпоинты по таймеру, WAL с lz4.

## Экспортёр

`postgres_exporter` запускается без коллектора `stat_user_tables`
(`exporter_cmd_of_engine`): на beta17-pg17 `pg_table_size` во время
`CREATE INDEX` ронял backend сегфолтом; запросы страниц и undo-журналов
пакета лежат в `queries` (`exporter_files`).

## Диск данных

`disk_need(workload.data_gb)` в `orioledb.star`: четыре объёма данных
нагрузки против одного у остальных движков. OrioleDB держит на диске свои
страничные файлы и журналы отмены и подчищает их вслед за нагрузкой, а не
впереди неё. Замер на TPC-DS benchmark SF1: объёма, которого хватает другим
движкам (5 ГБ, диск 8 ГБ), не хватило на 85 % прогона (`PANIC: could not
write page … to file orioledb_data/…: No space left on device`); тот же
прогон на диске 32 ГБ завершился. Пик не измерен: платформа не собирает
занятое место на дисках машин прогона, поэтому между 8 и 32 ГБ взято
запасом.

## Надёжность

Физическая репликация PostgreSQL: `pg_basebackup -R` копирует файлы OrioleDB
вместе с PGDATA [офиц getting-started]. Менеджера отказов нет: upstream не
интегрирован с Patroni, реплики не повышаются автоматически, коммит ждёт
только локального flush. Первичный ключ и WAL-формат меняются между бета-
релизами: primary и реплики — один тег образа (`image_tag`).

## Открыто

- Beta: WAL-версия менялась между релизами; поведение `temp_buffers` на
  backend, page cache против `main_buffers` и конфликты recovery при чтении
  с реплики в документации не описаны — проверять по RSS backend'ов и
  `/proc/<pid>/io` в прогоне.
- Huge pages: учитывают ли пулы OrioleDB `shared_memory_size_in_huge_pages` —
  после первого прогона.
- `/dev/shm` 64 МБ у контейнера при параллельных запросах и сборке индексов.
- Доля `main_buffers` 30% против официальных 25% — A/B.

## Источники

- OrioleDB configuration: https://www.orioledb.com/docs/usage/configuration
- OrioleDB getting started: https://raw.githubusercontent.com/orioledb/orioledb/main/doc/usage/getting-started.mdx
- OrioleDB `src/orioledb.c` (GUC defaults): https://raw.githubusercontent.com/orioledb/orioledb/main/src/orioledb.c
- Рецепт бенчмарка pgbench: https://www.orioledb.com/pgbench-benchmark
- Теги Docker Hub: https://hub.docker.com/r/orioledb/orioledb/tags
- CloudRaft CNPG: https://www.cloudraft.io/blog/postgres-optimization-with-orioledb
- Issue #941 (undo): https://github.com/orioledb/orioledb/issues/941
- PostgreSQL WAL configuration: https://www.postgresql.org/docs/current/wal-configuration.html
- Yandex Cloud disk limits: https://yandex.cloud/en/docs/compute/concepts/limits

[офиц] — документация OrioleDB; [код] — исходник OrioleDB; [практика] —
практика и конфигурации сообщества.
