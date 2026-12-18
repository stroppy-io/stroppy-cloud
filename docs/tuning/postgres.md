# Тюнинг PostgreSQL 15–18: что ставит пакет `stroppy/postgres@v0`

Профиль сервера считает `server_settings(m, i, workload, disk_type, extra,
major)` в `packs/stroppy/postgres@v0/postgres.star`. Тот же профиль —
семейство: OrioleDB (`orioledb.md`) передаёт свои значения через `extra`.
Общий механизм (`tuning: auto | stock`, класс нагрузки, пул драйвера,
диски) — в `README.md`.

Входы расчёта: машина роли (`m.hardware`: vCPU и RAM; `m.disk("data")`:
размер), число виртуальных пользователей самой нагруженной серии запусков
(`workload.vus`), класс нагрузки (`workload.analytics`: TPC-H и TPC-DS),
число реплик, major-версия, `init_sql`.

Числа ниже — для эталонной машины `README.md` (8 vCPU / 32 ГБ / 200 ГБ
`network-ssd`, 128 VU), если не сказано иное.

## Память

| Параметр | `auto` | 8/32 | Почему |
|---|---|---|---|
| `shared_buffers` | 25% RAM, округление до 128 МБ | 4096MB | [док rcr] «25% RAM — разумное начало; больше 40% вряд ли лучше». Остаток остаётся кэшу ОС |
| `effective_cache_size` | 75% RAM | 12288MB | совет планировщику, памяти не выделяет [практика PGTune] |
| `work_mem` | 16MB (OLTP); аналитика — `(RAM − shared_buffers) / ((max_connections + vCPU) · 3) / 2`, не меньше 4 МБ | 16MB | [док rcr] лимит на каждую операцию и каждого параллельного воркера. TPC-C — индексные точечные запросы; аналитика — профиль хранилища данных PGTune: `work_mem` на соединения и их воркеров, три операции каждое, пополам |
| `maintenance_work_mem` | min(2048 МБ, RAM/16), не меньше 64 МБ | 1024MB | ускоряет `CREATE INDEX` после загрузки [практика] |
| `autovacuum_work_mem` | min(1024 МБ, половина `maintenance_work_mem`) | 512MB | [док rcr] явный предел, чтобы пять воркеров не заняли всю память; до 16 включительно vacuum не берёт больше 1 ГБ на массив мёртвых строк [практика] |
| `huge_pages` | `try`; ядру машины — `vm.nr_hugepages` (см. «Хост») | | [док rcr] huge pages рекомендованы; пакет считает страницы на весь сегмент разделяемой памяти сервера (`huge_pages`): общая память с запасом в десятую часть плюс 64 страницы |

## CPU и параллелизм

| Параметр | OLTP (`tpcc/*`, `tpcb/*`) | аналитика (`tpch/tx`, `tpcds`) |
|---|---|---|
| `max_worker_processes` | max(8, vCPU) | то же |
| `max_parallel_workers` | min(vCPU, `max_worker_processes`) | то же |
| `max_parallel_workers_per_gather` | 0 | min(⌈vCPU/2⌉, max(4, ⌊vCPU/4⌋)) |
| `max_parallel_maintenance_workers` | default движка | min(4, ⌈vCPU/2⌉) |
| `jit` | off | on |

OLTP — короткие индексные запросы: 128 VU на 8 vCPU и так загружают ядра,
параллельные планы и JIT только добавляют латентность [практика; док rcq].
Аналитика берёт профиль PGTune для хранилища данных: половина ядер на
gather, четыре запроса одновременно.

## Планировщик и I/O на SSD

Только для дисков SSD-класса (`ssd(disk_type)`): `random_page_cost = 1.1`
[практика PGTune]; `effective_io_concurrency` и
`maintenance_io_concurrency` — 200 до 17 включительно, 64 с 18: [док rcr]
до 17 параметр влияет лишь на bitmap heap scan, с 18 один процесс выполняет
не больше 64 I/O независимо от значения.

## WAL и чекпоинты

Цель — чекпоинты по таймеру, а не по объёму: после каждого чекпоинта первое
изменение страницы пишет в WAL полностраничный образ, и частые чекпоинты
раздувают WAL на порядок (EDB, Dave Page, Tuning max_wal_size: после
`shared_buffers` это второй по важности параметр TPC-C).

| Параметр | `auto` | 200 ГБ |
|---|---|---|
| `max_wal_size` | clamp(4% диска, 2048 МБ, 32768 МБ) | 8192MB |
| `min_wal_size` | четверть `max_wal_size` | 2048MB |
| `checkpoint_timeout` | 900 с | |
| `checkpoint_completion_target` | 0.9 | |
| `wal_compression` | `lz4`: сжимает полностраничные образы в 2–3 раза за малый CPU; официальные образы и пакеты PGDG собраны с lz4 | |
| `wal_keep_size` | 2048MB при репликах без слотов | |

`max_wal_size` держится от диска: большой журнал удлиняет восстановление
после сбоя [док rcw], а запас нужен отставающей реплике.

## Автовакуум

TPC-C без остановки обновляет маленькие горячые таблицы (`warehouse`,
`district`) и большие (`stock`, `customer`) — они разбухают за минуты.

| Параметр | `auto` | Почему |
|---|---|---|
| `autovacuum_naptime` | 10 с | [док rca]; после загрузки быстрее приходит ANALYZE |
| `autovacuum_vacuum_scale_factor` | 0.05 | на `stock` с десятью миллионами строк в `stock` дефолт 0.2 — это два миллиона мёртвых строк, слишком поздно [практика] |
| `autovacuum_analyze_scale_factor` | 0.02 | то же |
| `autovacuum_max_workers` | 5 | больше таблиц одновременно [практика] |
| `autovacuum_vacuum_cost_limit` | 2000 | [док rca] предел делится между воркерами; дефолт 200 оставляет воркерам около 40 МБ/с записи |

`fillfactor` горячих таблиц и свои `autovacuum_*` на таблицу — через
`init_sql`: это схема нагрузки, а не профиль сервера.

## Соединения

`max_connections = max(100, ceil50(пул + 20))`, где пул — соединения
клиента: по одному на виртуального пользователя или воркера загрузки, не
больше восьми на vCPU машины базы (`runs.connections` в `stroppy/std`, тот
же расчёт задаёт пул драйвера stroppy). Виртуальные пользователи сверх пула
ждут соединения на клиенте; двадцать — экспортёрам, Patroni и `psql` [док
rcc: реплика не меньше primary — число считается от нагрузки, одинаково на
primary и репликах]. TPC-C на 1000 VU на 4 vCPU — пул 32, 100 соединений.

## Репликация

- Streaming (`ha = none`): реплика поднимается `pg_basebackup -R` с
  `application_name` (`replica_bootstrap`), поэтому
  `sync_replicas > 0` работает и без Patroni: primary получает
  `synchronous_standby_names = 'ANY N ("db_replica-1", …)'`
  (`synchronous_standbys`). Это ожидание flush на реплике, не apply —
  `remote_apply` не используется [док rcw].
- Patroni: параметры, которые реплика-кандидат должна иметь не меньше
  primary, едут через DCS (`bootstrap.dcs.postgresql.parameters` в
  `patroni_conf_text`): `max_connections`, `max_worker_processes`,
  `max_locks_per_transaction`, `max_wal_senders`,
  `max_replication_slots`, `wal_keep_size`. Память и I/O остаются
  per-node: `custom_conf` указывает Patroni на `postgresql.conf` пакета,
  `hba_file` — на `pg_hba.conf` пакета. Слоты и `pg_rewind` включены:
  старый primary после failover догоняет нового без полного клона; кластер
  Patroni инициализируется как обычный сервер (`initdb`: checksums, `locale`
  входа, UTF8);
  `synchronous_mode_strict` и `synchronous_node_count` повторяют
  `sync_replicas`; watchdog выключен.
  Секцию `bootstrap` несёт только primary (`db-1`): узел с ней поднимает новый
  кластер, не найдя лидера, поэтому при ней на обоих узлах лидером становился
  тот, кто стартовал первым. Реплика без неё ждёт лидера и присоединяется
  (проверено на настоящем Patroni 4.1.5).
- etcd — отдельные машины (`etcd_nodes`) с настройками по умолчанию.

## PgBouncer

`pgbouncer_settings`: режим transaction, каждое виртуальное приложение —
клиент пуллера.

| Параметр | `auto` | 8 vCPU | Почему |
|---|---|---|---|
| `max_client_conn` | max(1000, 4 · VU) | 1000 | дефолт 100 не пустил бы 128 VU [док pgbouncer] |
| `default_pool_size` | clamp(4 · vCPU базы, 20, 100) | 32 | 2–4 серверных соединения на ядро [практика] |
| `min_pool_size` | = `default_pool_size` | 32 | пул прогрет до замера |
| `reserve_pool_size` | 5 | | [док] дефолт 0 |
| `max_db_connections` | `default_pool_size` + 5 | 37 | |
| `max_prepared_statements` | 200 | | [док pgbouncer] протокольные prepared statements в transaction mode; stroppy на pgx использует закэшированные операторы |

Пуллер однопоточный: один инстанс упрётся в одно ядро [док pgbouncer]; его
счётчики снимает `pgbouncer-exporter`.

## HAProxy

`haproxy_conf` (`postgres@v0/postgres.star`; `proxy_timeout` — из
`std@v0/haproxy.star`): `maxconn 20000`. За Patroni каждый слушатель
перечисляет все узлы кластера (`proxy_members`): `rw` держит те, что
отвечают 200 на `/primary`, `ro` — на `/replica`, по REST 8008, — запись
идёт за лидером, кто бы им ни стал. Готовность прокси (`proxy_ready`):
конфигурация верна, у каждого слушателя есть сервер, прошедший проверку
(статистика HAProxy на loopback, порт 8406), метрики отвечают; одно лишь
«процесс слушает» ничего не говорит о пути, по которому пойдёт нагрузка.
`timeout client` и `timeout server` равны бюджету самого длинного шага
нагрузки (`clamp(1800, budget, 86400)`): сервер молчит до конца долгого
COPY или запроса, и дефолт 1800 с обрывал COPY `order_line` на TPC-C 1000
складов.

## Хост и контейнер

- `vm.nr_hugepages` на каждой машине базы (`host.sysctl` в `stand`), пока
  включён `auto`: контейнер использует hugetlb ядра, `--privileged` не
  нужен.
- `nofile = 1048576` у контейнера сервера (`ulimits`): соединения, файлы
  таблиц, сегменты WAL.
- `/dev/shm` контейнера сервера — `shm_size_mb = 4096`, в обеих топологиях
  (plain и Patroni), у первичного и у реплики. Параллельный запрос делит
  хеш-таблицы и очереди кортежей через общую память POSIX; стандартные для
  Docker 64 МБ закончили силовой тест TPC-DS на четырёх потоках ошибкой
  `could not resize shared memory segment ... No space left on device`
  (SQLSTATE 53100, прод 2026-12-11). Это предел tmpfs, а не резерв: память
  занимает только то, что запросы реально делят, а это ограничено их
  `work_mem`. [док] Образ postgres: `--shm-size` нужно увеличить для
  параллельных запросов. Тест пакета:
  `test_the_server_shares_memory_enough_for_parallel_queries`
  (`postgres-tpcds`).
- Контейнеры в сети хоста, настройки `net.*` ядра не нужны.

## Надёжность

Дефолты движка пакет не меняет: `fsync = on`, `synchronous_commit = on`,
`full_page_writes = on`; `data-checksums` включены (`POSTGRES_INITDB_ARGS`,
initdb Patroni). Это полный durable-коммит: COMMIT ждёт записи WAL на
диск, с синхронной репликой — и её flush [док rcw]. У MySQL с включённым
binlog на коммит приходится два fsync (redo и binlog), у PostgreSQL один WAL —
свойство движка, а не недочёт сравнения.

Ослабленный режим (`synchronous_commit = off` — потеря не больше чем
последних `3 × wal_writer_delay` коммитов [док rcw]) пакет не предлагает:
`fsync = off` и `full_page_writes = off` небезопасны, а смешивать
durable и relaxed на одной диаграмме нельзя. Сетевой диск облака
реплицирован, fsync на нём стоит около миллисекунды: «durable» здесь —
подтверждение записи хранилищем.

## Открыто

- `shared_buffers` 25% против 40% — A/B на перезапуске матрицы; [док rcr]
  выше 40% вряд ли лучше.
- Окно замера и чекпоинты: за 10 минут при `checkpoint_timeout = 15 мин`
  чекпоинта может не быть вовсе; для сравнения с InnoDB (непрерывный
  сброс) — длинный прогон либо `CHECKPOINT` после загрузки.
- Huge pages в контейнере на облачной ВМ: при нехватке `nr_hugepages`
  `try` тихо отступает на обычные страницы — проверять по
  `SHOW huge_pages_status` (17+) или `HugePages_Free` в `/proc/meminfo`.
- Пуллер и транзакционный режим: session-level состояние, advisory locks и
  `SET` несовместимы с transaction mode; совместимость нагрузки stroppy
  подтверждается на стенде.

## Источники

- PostgreSQL 18 docs: runtime-config-resource, -wal, -autovacuum,
  -connection, -query, -replication — https://www.postgresql.org/docs/18/
  ([док rcr] resource, [док rcw] wal, [док rca] autovacuum, [док rcc]
  connections, [док rcq] query)
- Patroni: https://patroni.readthedocs.io/en/latest/patroni_configuration.html
- PgBouncer: https://www.pgbouncer.org/config.html
- EDB (Dave Page), Tuning max_wal_size: https://www.enterprisedb.com/blog/tuning-maxwalsize-postgresql
- EDB HammerDB howto: https://www.enterprisedb.com/blog/how-to-benchmark-postgresql-using-hammerdb-open-source-tool
- pgEdge performance tuning: https://www.pgedge.com/blog/postgresql-performance-tuning
- PGTune: https://pgtune.leopard.in.ua
