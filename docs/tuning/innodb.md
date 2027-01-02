# MySQL 8.0, 8.4 и MariaDB 10.11–11.8

Оба пакета берут один профиль (`_tuned` в `mysql.star`). Пример в таблице —
машина 8 vCPU, 32 ГБ, диск 200 ГБ.

| Параметр | Значение | Пример | Почему |
|---|---|---|---|
| `innodb_buffer_pool_size` | 70 % RAM | 22 ГБ | документация: до 80 % на выделенном сервере; остальное — соединения, журнал, экспортёр |
| `innodb_buffer_pool_instances`, `innodb_page_cleaners` (MySQL) | vCPU / 2, от 1 до 16, не меньше 1 ГБ на часть | 4 | дефолты 8.0 и 8.4 разные, здесь одинаково |
| `innodb_redo_log_capacity` / `innodb_log_file_size` | четверть пула, от 2 до 128 ГБ, не больше десятой части диска | 5,6 ГБ | маленький redo (дефолт около 100 МБ) — главный тормоз записи |
| `innodb_log_buffer_size` | 64M | | крупная транзакция не пишет redo до коммита |
| `innodb_io_capacity`, `…_max` | половина `iops` и `iops` | 2700, 5400 | сколько страниц сбрасывать в фоне. `iops` — параметр пакета; без него считается по диску: каждая страница 16 КБ пишется дважды в полосу 82 МБ/с на 93 ГБ и 100 МБ/с на vCPU, от 2000 до 30000 |
| `sync_binlog` | 1 | | у MariaDB дефолт 0: журнал не переживает сбой; 1 равняет её с MySQL и PostgreSQL |
| `innodb_flush_method`, `innodb_use_fdatasync` (MySQL) | O_DIRECT, ON | | без второго кэша в ОС и лишних метаданных |
| `innodb_adaptive_hash_index`, `innodb_change_buffering` (MySQL) | OFF, none | | дефолты 8.4: точка контеншна, лишнее при наборе в памяти |
| `innodb_flush_neighbors` | 0 | | соседние страницы сбрасывают ради HDD; у MariaDB дефолт 1 |
| `replica_parallel_workers` / `slave_parallel_threads` | vCPU, от 4 до 32 | 8 | у MariaDB дефолт 0: реплика применяет журнал одним потоком |
| `binlog_transaction_dependency_tracking` (8.0) | WRITESET | | иначе реплике нечего применять параллельно; 8.4 делает так всегда |
| `innodb_purge_threads` (MySQL) | vCPU / 2, от 1 до 4 | 4 | отстающая очистка раздувает историю версий |
| `max_connections` | клиенты · 1.5 + 100, не меньше 300 | | |
| `skip_name_resolve` | ON | | без обратного DNS на каждом подключении |

`innodb_flush_log_at_trx_commit = 1` и doublewrite остаются включёнными. С
binlog на коммит приходится два fsync, у PostgreSQL один — свойство движка.
У MariaDB `performance_schema` выключена, у MySQL включена.

MariaDB работает через io_uring, который профиль Docker запрещает:
контейнер получает `memlock = -1` и `seccomp = unconfined`, иначе InnoDB
теряет асинхронный ввод-вывод.

**Репликация.** `semi_sync` — `AFTER_SYNC`: коммит виден после того, как
реплика получила журнал. По таймауту (дефолт 10 с) источник молча ушёл бы в
асинхронный режим, поэтому задание `<сервер>_semi_sync` снимает таймаут, когда
реплики уже подключились: на первом старте ждать ещё некого. `group` —
Group Replication с одним писателем: к остальным никто не обращается,
поэтому `consistency = BEFORE_ON_PRIMARY_FAILOVER` (дефолт 8.4) и
`paxos_single_leader = ON`. Участник группы держит память и вне InnoDB (до
гигабайта сообщений, сертификация строк загрузки), поэтому буферный пул
оставляет машине не меньше 3 ГБ. `galera` — `gcache` 5 % диска, от 128 МБ до 2 ГБ, чтобы
отставший узел догонял журналом, а не полной копией; `fc_limit = 128` для
одного писателя; потоков применения — по числу vCPU.

**ProxySQL.** На сервер приходится 4 соединения на vCPU, от 20 до 256 на все
прокси вместе, как у PgBouncer; остальные клиенты ждут очереди до двух минут
(`connect_timeout_server_max`), простаивающие соединения не закрываются
(`free_connections_pct = 100`). Без предела MariaDB на 52 vCPU и 10 000
складах держала 1 000 работающих потоков: 45 ядер уходило в ядро ОС, 550
коммитов в секунду вместо 2 400–2 900, которые шли, пока Galera потоки
придерживала.

**Журналы на своём диске.** `mysql(log = "<диск>")` и `mariadb(log = …)`
кладут туда redo, binlog и relay log: коммит ждёт их и не стоит в очереди за
чтением таблиц. Redo тогда — десятая часть этого диска, до 256 ГБ.

## Аналитика

`queries` — сколько аналитических запросов идёт одновременно (`_analytic`).
Примеры: 16 ГБ и три потока, 128 ГБ и пять.

| Параметр | Значение | 16 ГБ | 128 ГБ | Почему |
|---|---|---|---|---|
| `join_buffer_size` | десятая часть RAM / (4 · запросы), от 16 МБ до 1 ГБ | 128M | 640M | хеш-соединение без индекса уходит на диск, когда не помещается |
| `sort_buffer_size` | RAM / 1024, от 4 до 64 МБ | 16M | 64M | |
| `tmp_table_size`, `max_heap_table_size` | RAM / 128 | 128M | 1024M | |
| `temptable_max_ram` (MySQL) | RAM / 32, от 512 МБ до 8 ГБ | 512M | 4096M | |
| `join_cache_level`, `join_buffer_space_limit` (MariaDB) | 8, четыре буфера | | | дефолт 2 хеш-соединений не даёт вовсе |
| `optimizer_switch` (MariaDB) | `mrr=on,mrr_sort_keys=on` | | | пакетный доступ по индексу |

## Источники

- https://dev.mysql.com/doc/refman/8.4/en/innodb-parameters.html,
  …/innodb-redo-log.html, …/replication-semisync.html,
  …/group-replication-system-variables.html
- https://mariadb.com/docs/server/server-usage/storage-engines/innodb/innodb-system-variables
- https://mariadb.com/docs/galera-cluster/reference/wsrep-variable-details/wsrep_provider_options
- https://www.percona.com/blog/mysql-8-0-dynamic-redo-log-sizing/
- io_uring в Docker: https://github.com/MariaDB/mariadb-docker/issues/454
