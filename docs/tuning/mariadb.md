# Тюнинг MariaDB 10.11 / 11.4 / 11.8: что ставит пакет `stroppy/mysql@v0`

MariaDB — топология того же пакета `packs/stroppy/mysql@v0`
(`mariadb.star` собирает конфиг и стенд, `mysql.star` считает профиль
`innodb_settings`). Формулы InnoDB общие с MySQL (`mysql.md`); здесь —
отличия.

Топологии: `async` (primary и streaming-реплики), `semi_sync`, `galera`
(`galera_nodes` от 3 до 7); прокси — ProxySQL (`proxysql`) и MaxScale
(`maxscale`). Числа — для эталонной машины `README.md`.

## InnoDB и надёжность

| Параметр | `auto` | 8/32/200 | Почему |
|---|---|---|---|
| `innodb_buffer_pool_size` | 70% RAM; или `buffer_pool_mb` | 22 ГБ | как MySQL; без деления на инстансы — у MariaDB пул один |
| `innodb_log_file_size` | clamp(пул/4, 2 ГБ, 16 ГБ) и не больше 10% диска | 5632M | дефолт 96 МБ — главный тормоз записи |
| `innodb_log_buffer_size` | 64M | | |
| `innodb_io_capacity` / `_max` | от диска, общая формула с MySQL | 2600 / 4500 | |
| `sync_binlog` | 1 | | дефолт upstream — 0: binlog не переживает сбой; 1 — паритет с MySQL и с `synchronous_commit = on` PostgreSQL. Групповой коммит амортизирует fsync |
| `innodb_flush_log_at_trx_commit` | 1 | | образ по умолчанию, пакет не меняет |
| `innodb_doublewrite` | ON | | |

Всегда: `innodb_autoinc_lock_mode = 2` под Galera (иначе 1);
`innodb_snapshot_isolation = ON` на 11.8 — поведение этой версии, его и
мерим; на 10.11 — `O_DIRECT` и `change_buffering = none`, на 11.4 и 11.8 —
`innodb_log_file_buffering = OFF` и `innodb_data_file_buffering = OFF`.
`performance_schema = OFF` (у MySQL включена — известное различие стендов).

## Репликация

- Async: реплика получает `CHANGE MASTER ... MASTER_USE_GTID = slave_pos`
  и `read_only = ON` (`replica_sql_text`).
- Semi-sync: плагины источника и реплики, `rpl_semi_sync_master_enabled` /
  `rpl_semi_sync_slave_enabled` по роли, `rpl_semi_sync_master_wait_point =
  AFTER_SYNC`, таймаут 10 с.

## Galera

`galera_conf` и профиль:

| Параметр | `auto` | Почему |
|---|---|---|
| `wsrep_slave_threads` | clamp(vCPU, 1, 64) | 8 на эталонной машине; дефолт 1 — репликация write-set'ов одним потоком [офиц] |
| `gcache.size` | 2G; на диске меньше 40 ГБ — 5% диска, но не меньше 128M | [офиц] дефолт 128M — кольцо write-set'ов для IST; отставший на секунды узел получит SST вместо IST |
| `gcs.fc_limit = 128`, `gcs.fc_factor = 0.8` | | [офиц] дефолт MariaDB; [практика Percona] для одного писателя предел выше |
| `gcs.fc_single_primary = yes`, `evs.suspect_timeout = PT10S`, `evs.inactive_timeout = PT30S`, `evs.install_timeout = PT15S` | | [практика Severalnines] широкий таймаут членства под загрузкой |
| `wsrep_sync_wait` | 0 глобально | [офиц] проверки здоровья должны использовать 0: глобальное 1 наследуют мониторы ProxySQL и MaxScale, во время DDL (`create_indexes`) они висят, узел уходит в `SHUNNED`, соединения рвутся. Гарантия чтения — на клиентских сессиях, где она нужна |
| `wsrep_sst_method` | mariabackup | |

## ProxySQL и MaxScale

- ProxySQL (`proxysql_conf`): `server_version = "<версия>.0-MariaDB"`
  (драйвер выбирает возможности протокола по версии), `use_ssl = 0`;
  hostgroups Galera — `writer_is_also_reader = 1`,
  `max_transactions_behind = 100`; проверки Galera — таймаут 5000 мс и 10
  таймаутов подряд: под нагрузкой узел отвечает дольше 800 мс, и живой
  писатель уходил в `OFFLINE_HARD`.
- MaxScale (`maxscale_conf`): `readwritesplit`, монитор `galeramon` под
  Galera (`use_priority = true`) и `mariadbmon` иначе (`auto_failover =
  false`, `auto_rejoin = false`); `causal_reads = none` под Galera и
  `global` иначе: [офиц MaxScale] режимы `local`/`global` на
  `MASTER_GTID_WAIT` с Galera не работают. Под Galera чтения идут на
  primary (`max_slave_connections = 0`).

## Контейнер

Под `auto` сервер MariaDB получает `memlock = -1` и
`seccomp = unconfined` (`limits`, `uses_io_uring`): без них `io_uring` в
контейнере не поднимается, InnoDB пишет «falling back to
innodb_use_native_aio = OFF» и теряет native AIO [практика: mariadb-docker
#454, MDEV-36234]. Платформа даёт эти две настройки только новым
одноразовым машинам. Хост — как у MySQL (`host_settings`).

## Открыто

- Flow control Galera: `gcs.fc_limit` по документации Codership для Galera 4
  — сверить по `SHOW VARIABLES LIKE 'wsrep_provider_options'`.
- `wsrep_slave_threads` на 11.4: MDEV-30418 — проверить, ушла ли проблема
  параллельного применения.
- Thread pool (Enterprise/коммерческие сборки): на Community остаётся
  поток на соединение; ограничивает параллелизм ProxySQL.

## Источники

- InnoDB system variables: https://mariadb.com/docs/server/server-usage/storage-engines/innodb/innodb-system-variables
- InnoDB redo log: https://mariadb.com/docs/server/server-usage/storage-engines/innodb/innodb-redo-log
- Replication and binary log variables: https://mariadb.com/docs/server/ha-and-performance/standard-replication/replication-and-binary-log-system-variables/
- Galera system variables: https://mariadb.com/docs/galera-cluster/reference/galera-cluster-system-variables
- `wsrep_provider_options`: https://mariadb.com/docs/galera-cluster/reference/wsrep-variable-details/wsrep_provider_options
- Galera configuration: https://mariadb.com/docs/galera-cluster/galera-management/configuration/configuring-mariadb-galera-cluster
- Schema upgrades (TOI/RSU/NBO): https://mariadb.com/docs/galera-cluster/galera-management/general-operations/performing-schema-upgrades-in-galera-cluster/
- MaxScale readwritesplit: https://mariadb.com/docs/maxscale/reference/maxscale-routers/maxscale-readwritesplit
- ProxySQL Galera: https://proxysql.com/documentation/galera-configuration/
- Percona, flow control: https://www.percona.com/blog/galera-flow-control-in-percona-xtradb-cluster-for-mysql/
- ProxySQL native Galera support: https://proxysql.com/blog/proxysql-native-galera-support/
- Severalnines, Galera performance: https://severalnines.com/blog/how-improve-replication-performance-mysql-or-mariadb-galera-cluster/
- io_uring в Docker: https://github.com/MariaDB/mariadb-docker/issues/454 , MDEV-36234
- MDEV-30418: https://jira.mariadb.org/browse/MDEV-30418
