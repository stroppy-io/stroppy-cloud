# MySQL 8.0, 8.4 и MariaDB 10.11–11.8

Оба пакета берут один профиль (`_tuned` в `mysql.star`). Пример в таблице —
машина 8 vCPU, 32 ГБ, диск 200 ГБ.

| Параметр | Значение | Пример | Почему |
|---|---|---|---|
| `innodb_buffer_pool_size` | 70 % RAM | 22 ГБ | документация: до 80 % на выделенном сервере; остальное — соединения, журнал, экспортёр |
| `innodb_buffer_pool_instances`, `innodb_page_cleaners` (MySQL) | vCPU / 2, от 1 до 16, не меньше 1 ГБ на часть | 4 | дефолты 8.0 и 8.4 разные, здесь одинаково |
| `innodb_redo_log_capacity` / `innodb_log_file_size` | четверть пула, от 2 до 32 ГБ (MariaDB — до 16), не больше десятой части диска | 5,6 ГБ | маленький redo (дефолт около 100 МБ) — главный тормоз записи |
| `innodb_log_buffer_size` | 64M | | крупная транзакция не пишет redo до коммита |
| `innodb_io_capacity`, `…_max` | половина `iops` и `iops` | 2000, 4000 | сколько страниц сбрасывать в фоне. `iops` — параметр пакета (4000): тест на быстром диске задаёт своё |
| `sync_binlog` | 1 | | у MariaDB дефолт 0: журнал не переживает сбой; 1 равняет её с MySQL и PostgreSQL |
| `innodb_flush_method`, `innodb_use_fdatasync` (MySQL) | O_DIRECT, ON | | без второго кэша в ОС и лишних метаданных |
| `innodb_adaptive_hash_index`, `innodb_change_buffering`, `innodb_flush_neighbors` (MySQL) | OFF, none, 0 | | дефолты 8.4: точка контеншна, лишнее при наборе в памяти, лишнее на SSD |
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
реплика получила журнал. По таймауту (дефолт 10 с) источник молча уходит в
асинхронный режим — смотреть `Rpl_semi_sync_source_status`. `group` —
Group Replication с одним писателем, `consistency = BEFORE` (чтение ждёт
применения). `galera` — `gcache` 5 % диска, от 128 МБ до 2 ГБ, чтобы
отставший узел догонял журналом, а не полной копией; `fc_limit = 128` для
одного писателя; потоков применения — по числу vCPU.

## Источники

- https://dev.mysql.com/doc/refman/8.4/en/innodb-parameters.html,
  …/innodb-redo-log.html, …/replication-semisync.html,
  …/group-replication-system-variables.html
- https://mariadb.com/docs/server/server-usage/storage-engines/innodb/innodb-system-variables
- https://mariadb.com/docs/galera-cluster/reference/wsrep-variable-details/wsrep_provider_options
- https://www.percona.com/blog/mysql-8-0-dynamic-redo-log-sizing/
- io_uring в Docker: https://github.com/MariaDB/mariadb-docker/issues/454
