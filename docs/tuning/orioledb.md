# OrioleDB

Пакет `orioledb` берёт профиль PostgreSQL ([postgres.md](postgres.md)) и
кладёт поверх свой: таблицы живут в `orioledb.main_buffers`, а
`shared_buffers` держит только каталоги. OrioleDB — метод таблиц по
умолчанию для всей базы.

| Параметр | Значение | Почему |
|---|---|---|
| `orioledb.main_buffers` | 30 % RAM, вниз до 128 МБ | документация советует четверть RAM, когда все таблицы OrioleDB; 30 % — запас под TPC-C |
| `shared_buffers` | 256MB | документация: оставить 128 МБ; 256 экономят перечитывание каталога при сотне процессов |
| `orioledb.undo_buffers` | шестнадцатая часть `main_buffers`, не меньше 16 блоков на процесс и не больше 1 ГБ | недобор пишет undo на диск и поднимает p99 |
| `orioledb.xid_buffers` | 8MB | дефолтный мегабайт при тысячах транзакций в секунду пишет их статусы на диск |
| `orioledb.bgwriter_num_workers` | vCPU / 4, от 1 до 4 | больше одного — на многоядерных машинах |
| `orioledb.checkpoint_completion_ratio` | 1.0 | рекомендация для базы только с таблицами OrioleDB |
| `max_wal_size`, `checkpoint_timeout` | как у PostgreSQL: на своём диске журнала его половина и 1800 с | `engine(wal = "<диск>")`; так собран `tpcc-orioledb-patroni` |
| `orioledb.recovery_pool_size`, `recovery_idx_pool_size` | vCPU / 2 (от 3 до 32) и vCPU / 4 (от 3 до 16) | реплика и рестарт проигрывают журнал по ключам, каждый процесс свою долю |
| `max_worker_processes` | 2 · vCPU, не меньше 12 | вмещает bgwriter'ы и пулы восстановления |
| `jit` | off | длинный запрос обрывал процесс внутри LLVM |

**Huge pages** — под все буферы сразу (`huge_pages` продукта). **Аналитика** —
расчёт PostgreSQL ([postgres.md](postgres.md)) от того, что оставили буферы
OrioleDB: `work_mem` 104MB на 16 ГБ и 168MB на 128 ГБ.

**Экспортёр** идёт без коллектора `stat_user_tables`: `pg_table_size`
таблицы, у которой строится индекс, ронял процесс сервера. Страницы и undo
снимают свои запросы.

**Диск** — вчетверо больше данных (`DISK_FACTOR`): страничные файлы и undo
чистятся вслед за нагрузкой. TPC-DS SF1 на диске 8 ГБ упал на 85 % прогона
(`No space left on device`), на 32 ГБ прошёл.

**Кластер** — `patroni(engine = engine(...))`: тот же сервер и те же настройки
под Patroni. Образ свой (`images/patroni`), только для beta19. `pg_rewind`
выключен: таблицы OrioleDB он копирует целиком, поэтому бывший главный сервер
наливается заново. Авторы OrioleDB работу с Patroni не проверяют, переключение
главного мы не замеряли. Формат журнала меняется между бета-версиями.

## Источники

- https://www.orioledb.com/docs/usage/configuration
- https://raw.githubusercontent.com/orioledb/orioledb/main/src/orioledb.c
- https://github.com/orioledb/orioledb/issues/941 (undo)
