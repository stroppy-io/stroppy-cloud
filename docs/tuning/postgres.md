# PostgreSQL 15–18

Пакеты `postgres` (`tuned`, `settings_of`) и `patroni`, который берёт тот же
профиль. Пример в таблице — машина 8 vCPU, 32 ГБ, диск 200 ГБ.

| Параметр | Значение | Пример | Почему |
|---|---|---|---|
| `shared_buffers` | 25 % RAM, вниз до 128 МБ | 8192MB | документация: четверть RAM — разумное начало, больше 40 % вряд ли лучше; остальное остаётся кэшу ОС |
| `effective_cache_size` | 75 % RAM | 24576MB | подсказка планировщику, памяти не занимает |
| `work_mem` | 16MB | | предел на каждую операцию каждого процесса; для аналитики пакет считает своё (ниже) |
| `maintenance_work_mem` | RAM / 16, от 64 до 2048 МБ | 2048MB | ускоряет индексы после загрузки |
| `huge_pages` | `try` | | страницы даёт `database_host(huge_pages = сервер.huge_pages)`: общая память плюс десятая часть; без них сервер тихо берёт обычные |
| `random_page_cost` | 1.1 | | SSD |
| `effective_io_concurrency`, `maintenance_io_concurrency` | 200 до 17, 64 на 18 | | с 18 один процесс выполняет не больше 64 операций независимо от значения |
| `checkpoint_timeout`, `checkpoint_completion_target` | 900 с, 0.9 | | чекпоинты по таймеру, а не по объёму: после каждого первое изменение страницы пишет её в журнал целиком |
| `wal_buffers` | `shared_buffers` / 32, от 16 до 256 МБ | 256MB | дефолт сам останавливается на 16 МБ; на 52 vCPU под TPC-C в 10 000 складов буфер переполнялся тысячами раз в секунду, и больше половины сессий ждали `WALInsert` |
| `max_wal_size` | 10 % диска, от 2 до 256 ГБ | 20480MB | второй по важности параметр TPC-C после `shared_buffers`: при 64 ГБ и 400 МБ/с журнала чекпоинты шли по объёму каждые две-три минуты; больше — дольше восстановление после сбоя |
| `min_wal_size` | четверть `max_wal_size` | 5120MB | |
| `wal_compression` | `lz4` | | сжимает образы страниц в 2–3 раза за малый CPU |
| `autovacuum_naptime` | 10 с | | TPC-C без остановки обновляет маленькие горячие таблицы, они разбухают за минуты |
| `autovacuum_vacuum_scale_factor`, `…_analyze_…` | 0.05, 0.02 | | дефолт 0.2 на десяти миллионах строк `stock` — два миллиона мёртвых |
| `autovacuum_max_workers`, `…_cost_limit` | 5, 2000 | | предел делится между воркерами; дефолт 200 оставляет около 40 МБ/с |
| `autovacuum_work_mem` | RAM / 64, от 64 до 1024 МБ | 512MB | без него каждый из пяти воркеров вправе занять `maintenance_work_mem` |
| `max_parallel_maintenance_workers` | vCPU / 2, от 2 до 4 | 4 | индексы после загрузки |
| `io_workers` (18) | vCPU / 4, не меньше 3 | 3 | проверка внешних ключей, сбор статистики и сканирования читают через них |
| `max_connections` | клиенты + 30, не меньше 100 | | запас — экспортёру, Patroni и `psql` |

## Аналитика

Тест говорит, сколько аналитических запросов идёт одновременно (`queries`),
и пакет меняет профиль (`analytic`). Примеры: 4 vCPU, 16 ГБ, три потока и
32 vCPU, 128 ГБ, пять потоков.

| Параметр | Значение | 4 vCPU | 32 vCPU | Почему |
|---|---|---|---|---|
| `max_parallel_workers_per_gather` | vCPU / 2, от 4 до 16, не больше vCPU | 4 | 16 | дефолт 2 оставляет ядра без дела |
| `max_parallel_workers` | vCPU | 4 | 32 | |
| `work_mem` | половина памяти без буферов и системы / (процессы · 3 · 2) | 120MB | 184MB | три тяжёлые операции на процесс, хеш берёт вдвое больше `work_mem`; вторая половина — кэш ОС |
| `default_statistics_target` | 500 | | | точнее оценки на больших таблицах |
| `jit` | off | | | |

`work_mem` — предел на операцию, а не на сервер: расчёт выдерживает пять
тяжёлых операций сразу в каждом процессе. 16 воркеров против 8 не замерены.

`/dev/shm` контейнера — до 64 ГБ (`SHM_MB`): параллельный запрос делит через
него хеш-таблицы, и дефолтных 64 МБ Docker не хватило TPC-DS на четырёх
потоках (`could not resize shared memory segment`). Это предел, а не резерв.

**Надёжность** не ослабляется: `fsync`, `synchronous_commit`,
`full_page_writes` включены, контрольные суммы данных тоже.

**Patroni.** Параметры, которые у реплики обязаны быть не меньше, чем у
первичного (`max_connections`, `max_worker_processes`, слоты), идут через
etcd, остальное — в файле каждой машины. Секцию `bootstrap` несёт только
первая машина: с ней на всех лидером становился тот, кто стартовал первым.
`sync` — сколько реплик ждёт коммит.

## Источники

- https://www.postgresql.org/docs/18/runtime-config-resource.html и соседние
  разделы: wal, autovacuum, connection, query, replication
- https://patroni.readthedocs.io/en/latest/patroni_configuration.html
- https://www.enterprisedb.com/blog/tuning-maxwalsize-postgresql
- https://pgtune.leopard.in.ua
- https://www.postgresql.org/docs/18/runtime-config-resource.html (`work_mem`,
  `hash_mem_multiplier`, `autovacuum_work_mem`, `io_workers`)
