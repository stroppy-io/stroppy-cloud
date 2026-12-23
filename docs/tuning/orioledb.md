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
| `max_worker_processes` | 2 · vCPU, не меньше 8 | вмещает bgwriter'ы и пулы восстановления |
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

Один сервер: с Patroni проект не интегрирован. Формат журнала меняется между
бета-версиями.

## Источники

- https://www.orioledb.com/docs/usage/configuration
- https://raw.githubusercontent.com/orioledb/orioledb/main/src/orioledb.c
- https://github.com/orioledb/orioledb/issues/941 (undo)
