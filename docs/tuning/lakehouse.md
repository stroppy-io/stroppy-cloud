# Lakehouse: движок, каталог, хранилище

Тест — `tpcds-<движок>-<хранилище>-<каталог>`: четыре машины хранилища по
четыре диска, три машины движка, генератор. Первая машина движка держит ещё
каталог, его базу, Ranger, а у Impala — Hive Metastore, catalogd и
statestored. Каждый клиент ходит в хранилище через свой HAProxy на
`127.0.0.1:9000`: так ни одно хранилище не меряется через сеть одного узла.

## Движки

| Параметр | Значение | Почему |
|---|---|---|
| память Trino | 80 % от RAM без `beside_gb`, одинаково на всех узлах | запрос делится поровну, и самый тесный узел решает за всех |
| `query.max-memory-per-node` | 40 % кучи | ещё 30 % Trino оставляет себе запасом |
| флаги JVM Trino | список из документации 484, включая `jdk.incubator.vector` и пределы перекомпиляции | файл пакета заменяет тот, что в образе |
| `iceberg.parquet-footer-cache.type` | memory | в файлах stroppy много групп строк, их описания читаются при каждом запросе |
| `mem_limit` Impala | 90 % от RAM без `beside_gb`, вместе с JVM | то же деление поровну |
| `max-query-mem-limit` Impala | память узла без кучи JVM, делённая на число одновременных запросов, но не меньше 2 ГБ на поток `mt_dop` | без предела запрос вправе занять почти весь узел: четыре потока TPC-DS падали с `Memory limit exceeded`; при `mt_dop=4` q64 не стартует ниже 5,4 ГБ, а q14 после обновления данных — ниже 6,2 ГБ [проверено] |
| `maxResources`, `pool-queue-timeout-ms` Impala | вся память узлов; сутки | включают очередь: запрос, которому не хватило памяти, ждёт, а не падает; по умолчанию ждёт минуту |
| `mt_dop` Impala | половина vCPU, не больше 32 | физические ядра; чего нельзя выполнить параллельно, Impala выполняет обычным способом |
| `scratch_dirs` Impala | 15 ГБ системного диска | дисков у движка нет, а переполненный системный диск останавливает машину |

`beside_gb` — память соседей на первой машине. Trino: 3 ГБ с Lakekeeper, 5 с
Polaris, 7 с Polaris и Ranger. У Impala на 4 ГБ больше.

**Статистика** собирается отдельным шагом после загрузки: `ANALYZE` в Trino,
`COMPUTE STATS` в Impala. Без неё планировщик знает только размеры файлов.

**Impala** работает с таблицами каталога только на чтение, поэтому полная
последовательность меняет копии, которые stroppy делает в `tpcds_iceberg`.
Она понимает адреса `s3a://` и никаких других. Встроенный каталог SeaweedFS
принимает только `s3://`, поэтому такого теста нет.

## Хранилища

| Хранилище | Настройка | Почему |
|---|---|---|
| все | диски в xfs | MinIO не советует ext4: он не соблюдает O_DIRECT и fdatasync; Garage советует xfs |
| все | `database_host(thp = "madvise")`, `vm.max_map_count = 524288`, `net.core.somaxconn = 16384`, `net.ipv4.tcp_slow_start_after_idle = 0` | профиль MinIO, общий для всех, чтобы сравнение было честным |
| MinIO | EC:4 на шестнадцати дисках | переживает машину |
| Ceph | 2+2, `osd_memory_target` = (70 % RAM − 2 ГБ) на диск | на 16 ГБ прежние 6 ГБ на диск не помещались |
| Garage | три копии, блок 8 МиБ, без сжатия, `metadata_fsync` и `data_fsync` | Parquet уже сжат; остальные хранилища тоже сбрасывают запись на диск |
| SeaweedFS | две копии, имена файлов в общем PostgreSQL, `-filer.maxMB=32` | отдельные filer за балансировщиком отвечали бы разными списками файлов |
| S3R | 2+2, `memtx` — четверть RAM | рекомендация вендора |

База каталога и имён файлов — PostgreSQL с `modest`: 1 ГБ `shared_buffers`.
Она занимает мегабайты, а машина нужна соседям.

## Источники

- https://trino.io/docs/484/installation/deployment.html
- https://github.com/apache/impala/tree/4.5.3/docker
- https://raw.githubusercontent.com/minio/minio/RELEASE.2025-10-15T17-29-55Z/docs/tuning/tuned.conf
- https://raw.githubusercontent.com/ceph/ceph/v21.2.0/doc/start/hardware-recommendations.rst
- https://github.com/seaweedfs/seaweedfs/wiki/Filer-Store-Replication
