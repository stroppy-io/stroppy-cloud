# PostgreSQL 17 и 18

Пакеты `postgres` (`tuned`, `settings_of`) и `patroni`, который берёт тот же
профиль. Пример в таблице — машина 8 vCPU, 32 ГБ, диск 200 ГБ.

| Параметр | Значение | Пример | Почему |
|---|---|---|---|
| `shared_buffers` | 25 % RAM, вниз до 128 МБ | 8192MB | документация: четверть RAM — разумное начало, больше 40 % вряд ли лучше; остальное остаётся кэшу ОС |
| `effective_cache_size` | 75 % RAM | 24576MB | подсказка планировщику, памяти не занимает |
| `work_mem` | 16MB | | предел на каждую операцию каждого процесса; аналитическому тесту нужно больше — он задаёт своё через `settings` |
| `maintenance_work_mem` | RAM / 16, от 64 до 2048 МБ | 2048MB | ускоряет индексы после загрузки |
| `huge_pages` | `try` | | страницы даёт `database_host(huge_pages = сервер.huge_pages)`: общая память плюс десятая часть; без них сервер тихо берёт обычные |
| `random_page_cost` | 1.1 | | SSD |
| `effective_io_concurrency`, `maintenance_io_concurrency` | 200 на 17, 64 на 18 | | с 18 один процесс выполняет не больше 64 операций независимо от значения |
| `checkpoint_timeout`, `checkpoint_completion_target` | 900 с, 0.9 | | чекпоинты по таймеру, а не по объёму: после каждого первое изменение страницы пишет её в журнал целиком |
| `max_wal_size` | 4 % диска, от 2 до 32 ГБ | 8192MB | второй по важности параметр TPC-C после `shared_buffers`; больше — дольше восстановление после сбоя |
| `min_wal_size` | четверть `max_wal_size` | 2048MB | |
| `wal_compression` | `lz4` | | сжимает образы страниц в 2–3 раза за малый CPU |
| `autovacuum_naptime` | 10 с | | TPC-C без остановки обновляет маленькие горячие таблицы, они разбухают за минуты |
| `autovacuum_vacuum_scale_factor`, `…_analyze_…` | 0.05, 0.02 | | дефолт 0.2 на десяти миллионах строк `stock` — два миллиона мёртвых |
| `autovacuum_max_workers`, `…_cost_limit` | 5, 2000 | | предел делится между воркерами; дефолт 200 оставляет около 40 МБ/с |
| `max_connections` | клиенты + 30, не меньше 100 | | запас — экспортёру, Patroni и `psql` |

`/dev/shm` контейнера — 4096 МБ: параллельный запрос делит через него
хеш-таблицы, и дефолтных 64 МБ Docker не хватило TPC-DS на четырёх потоках
(`could not resize shared memory segment`). Это предел, а не резерв.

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
