# Тюнинг MySQL 8.0 / 8.4: что ставит пакет `stroppy/mysql@v0`

Профиль InnoDB считает `innodb_settings(m, i, env, workload, primary_cpu,
maria)` в `packs/stroppy/mysql@v0/mysql.star`; `my_conf_text` собирает
`[mysqld]`: образ по умолчанию, значения профиля, топология. Той же функцией
пользуется MariaDB (`mariadb.md`). Общий механизм (`tuning: auto | stock`,
класс нагрузки, пул драйвера) — в `README.md`.

Входы: vCPU и RAM машины, размер диска данных, лимиты диска провайдера
(`write_limits`), пиковое число соединений нагрузки (`workload.vus`,
`load_workers`), число vCPU primary (для реплик и прокси — лимит соединений
на стороне primary), топология репликации.

`buffer_pool: auto | fixed | stock`: `fixed` берёт `buffer_pool_mb` вместо
доли RAM; `stock` — настройки движка без профиля.

Числа — для эталонной машины `README.md` (8 vCPU / 32 ГБ / 200 ГБ
`network-ssd`, 128 VU).

## Память

| Параметр | `auto` | 8/32 | Почему |
|---|---|---|---|
| `innodb_buffer_pool_size` | 70% RAM, округление **вниз** до кратного `128 МБ · instances`; или `buffer_pool_mb` | 22 ГБ | [док] на выделенном сервере до ~80% RAM; в процессе живут ещё буфер redo, performance schema, соединения, экспортёр и Docker |
| `innodb_buffer_pool_instances` | пул ≤ 1 ГБ — 1; иначе clamp(⌈vCPU/2⌉, 2, 16), но не меньше 1 ГБ на инстанс | 4 | дефолты 8.0 (8) и 8.4 (min(chunks/2, vCPU/4)) расходятся — фиксируем одинаково [док]; при `auto` пул уменьшается до кратного чанкам, чтобы ресайзился [док] |
| `innodb_page_cleaners` | = instances | 4 | [док] дефолт 8.4; в 8.0 равен 4 и обрезается до instances |
| `innodb_log_buffer_size` | 64M | | [док] 8.0 — 16M, 8.4 — 64M; большой буфер избавляет от записи redo до коммита крупных транзакций |
| `innodb_dedicated_server` | OFF | | алгоритмы 8.0 и 8.4 разные (8.4 считает redo от vCPU и не трогает flush method), значения не видны в конфиге, а производные считались бы от RAM при явно заданном пуле [док] |

## Redo, binlog, надёжность

| Параметр | `auto` | 200 ГБ | Почему |
|---|---|---|---|
| `innodb_redo_log_capacity` | clamp(пул/4, 2 ГБ, 32 ГБ) и не больше 10% диска | 5632M | [док] при заполнении ёмкости блокируются клиенты; с 8.0.30 емкость динамическая [док]. Слишком маленький redo (дефолт 100 МБ) — главный тормоз записи |
| `innodb_flush_log_at_trx_commit` | 1 | | durable-коммит, паритет с `synchronous_commit = on` PostgreSQL |
| `sync_binlog` | 1 | | то же; групповой коммит амортизирует fsync |
| `innodb_flush_method` | O_DIRECT | | [док] `O_DIRECT_NO_FSYNC` допустим с 8.0.14, выигрыш невелик |
| `innodb_use_fdatasync` | ON | | [док] 8.4 — ON, 8.0 — OFF; fdatasync не сбрасывает лишние метаданные |
| `innodb_doublewrite` | ON | | паритет с `full_page_writes` PostgreSQL |
| `binlog_expire_logs_seconds` | 86400 | | место на диске стенда |
| `binlog_row_image` | full | | `minimal` ломает часть проверок Group Replication |

Дефолты движка пакет не трогает: `innodb_dedicated_server = OFF`,
`tmp_table_size`/`max_heap_table_size` 16M (TPC-C почти не использует
временные таблицы), `performance_schema = ON` (нужен экспортёру и
проверкам реплик; накладные расходы в несколько процентов — константа
стенда для честного сравнения). `log_bin` включён и на single: как WAL
PostgreSQL. Замечание о сравнении: при включённом binlog на коммит
приходится два fsync (redo и binlog), у PostgreSQL один WAL.

## I/O и фоновые потоки

Лимит записи диска — из модели провайдера (`write_limits`, только Yandex
Cloud; у других провайдеров остаются дефолты движка): блок, IOPS и МБ/с на
блок, потолки диска и ВМ на vCPU — таблица в `README.md`.

| Параметр | `auto` | 200 ГБ `network-ssd` | Почему |
|---|---|---|---|
| `innodb_io_capacity` | min(0.5 · IOPSзап, 0.4 · МБ/с · 1024/16) страниц/с, округление вниз до сотни | 2600 | [док] бюджет фоновой записи, «как можно ниже без отставания» [практика Percona: 2000–2500 для NVMe] |
| `innodb_io_capacity_max` | min(IOPSзап, 0.7 · МБ/с · 1024/16) | 4500 | [док] верхняя граница при отставании; дефолты 2000 (8.0) и 20000 (8.4) физически недостижимы на сетевом диске |
| `innodb_purge_threads` | 4 при vCPU ≥ 8, иначе max(1, ⌊vCPU/2⌋) | 4 | TPC-C создаёт много undo; отстающий purge раздувает history list. Дефолт 8.4 — 1 [док] |
| `innodb_adaptive_hash_index` | OFF | | [док] дефолт 8.4; [практика Percona] AHI — точка контеншна при высокой конкурентности |
| `innodb_change_buffering` | none | | [док] в 8.4 не удалён, лишь дефолт `none`; при полностью кэшированном наборе TPC-C эффект около нуля |
| `innodb_flush_neighbors` | 0 | | SSD |

## Соединения

`max_connections = max(500, 1.5 · min(пик, 8 · vCPU) + 100)` (округление до
чётного): дефолт 151 впритык для 128 VU. Для эталонной машины — 500.
`skip_name_resolve = ON` — обратный DNS на каждом подключении [док];
`open_files_limit = min(nofile, max(65535, 10 + max_connections +
2 · table_open_cache))`; контейнер получает `nofile = 1048576`.
`innodb_thread_concurrency = 0`, как дефолт: на 8 vCPU работает
адаптивный режим.

## Репликация

- Streaming: `replica_parallel_workers = 4`, `replica_preserve_commit_order
  = ON`, на 8.0 — `replica_parallel_type = LOGICAL_CLOCK`; 8.0 получает
  `binlog_transaction_dependency_tracking = WRITESET` и
  `transaction_write_set_extraction = XXHASH64` во всех режимах (в 8.4
  WRITESET всегда) — иначе реплика отстаёт и ProxySQL шунит читателей.
- Semi-sync: `rpl_semi_sync_source_wait_point = AFTER_SYNC` (lossless
  [док]), `rpl_semi_sync_source_timeout = 10000`,
  `rpl_semi_sync_source_wait_for_replica_count` — вход формы. Реплика под
  `auto` получает `SET PERSIST super_read_only = ON` (`replica_sql_text`);
  в `my.cnf` его не пишут: образ не поднял бы сервер инициализации.
- Group Replication: `group_replication_consistency = BEFORE`,
  `group_replication_exit_state_action = READ_ONLY` (в 8.4 дефолт
  `OFFLINE_MODE`), `loose-group_replication_paxos_single_leader` не
  задаётся.

## ProxySQL

`proxysql_conf`, от машины прокси:

| Параметр | `auto` | Почему |
|---|---|---|
| `threads` | clamp(vCPU прокси, 1, 16) | [док] число потоков равно числу ядер; дефолт 4 |
| `mysql-max_connections` | max(2048, 2 · VU) | не меньше клиентов |
| `mysql_servers.max_connections` | `max_connections` сервера − 50 | не больше, чем примет бэкенд |
| `query_retries_on_failure` | 0 | повтор `CREATE INDEX` на замершем писателе давал `1061 Duplicate key name` |
| `monitor_*_healthcheck_timeout` / `_max_timeout_count` | 5000 мс / 10 (только для Group Replication) | член кластера под массовой нагрузкой отвечает на проверку дольше 800 мс, и ProxySQL переводил живого писателя в `OFFLINE_HARD`, обрывая клиентов (TPC-C 1000 складов) |
| `server_version` | `8.0.36` | |

Мультиплексирование включено (дефолт): TPC-C исполняет явные транзакции,
поэтому на время транзакции оно отключено, и выигрыш — только между
транзакциями [док]. Хоп ProxySQL стоит 0,1–0,3 мс на запрос [практика, не
измерено]: режим с прокси — отдельный вариант матрицы.

## Хост и контейнер

`host_settings` (`auto`): `vm.swappiness = 1`, `vm.overcommit_memory = 0`,
`vm.dirty_ratio` 20 / `vm.dirty_background_ratio` 10, `vm.max_map_count`
262144, `kernel.sem`, `fs.file-max` 2097152, `fs.aio-max-nr = 1048576`
(InnoDB на libaio; дефолта 65536 мало нескольким I/O-потокам [док kernel]),
`net.core.somaxconn` 4096, keepalive; THP — `never` (`enabled` и `defrag`):
THP даёт непредсказуемые паузы [практика Percona]. Лимит памяти cgroup не
ставится: пул считается от RAM машины.

## Открыто

- `rpl_semi_sync_source_timeout`: по таймауту источник уходит в async; для
  честного замера — ловить `Rpl_semi_sync_source_status` после прогона или
  запретить уход.
- `binlog_group_commit_sync_delay` 200–1000 мкс — кандидат на эксперимент
  при fsync сетевого SSD ~1–2 мс: tps ценой латентности.
- `group_replication_consistency`: пакет ставит `BEFORE` (чтения ждут
  применения); `EVENTUAL` быстрее и сравним с остальными движками — вопрос
  продукта.
- Потолок — диск: redo, binlog, doublewrite и данные делят одну полосу
  сетевого SSD.

## Источники

- MySQL 8.4 «What Is New»: https://dev.mysql.com/doc/refman/8.4/en/mysql-nutshell.html
- `innodb_dedicated_server`: https://dev.mysql.com/doc/refman/8.4/en/innodb-dedicated-server.html
- Redo log: https://dev.mysql.com/doc/refman/8.4/en/innodb-redo-log.html
- Buffer pool resize: https://dev.mysql.com/doc/refman/8.4/en/innodb-buffer-pool-resize.html
- InnoDB parameters: https://dev.mysql.com/doc/refman/8.4/en/innodb-parameters.html
- Semi-sync: https://dev.mysql.com/doc/refman/8.4/en/replication-semisync.html
- Group Replication variables: https://dev.mysql.com/doc/refman/8.4/en/group-replication-system-variables.html
- ProxySQL multiplexing: https://proxysql.com/documentation/multiplexing/
- ProxySQL global variables: https://proxysql.com/documentation/global-variables/mysql-variables/
- Percona: https://www.percona.com/blog/mysql-8-0-dynamic-redo-log-sizing/ , https://www.percona.com/blog/more-on-checkpoints-in-innodb-mysql-8/
- Dimitri Kravtchuk, checkpointing: http://dimitrik.free.fr/blog/posts/mysql-80-innodb-checkpointing.html
- Yandex Cloud limits: https://yandex.cloud/en/docs/compute/concepts/limits
