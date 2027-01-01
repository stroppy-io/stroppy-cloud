# Тюнинг баз данных

Профиль движка считает его пакет (`packs/stroppy/<движок>@v1`) по машине,
которую дал запуск: vCPU и RAM роли, размер диска данных, число клиентов
(`clients`). Здесь — почему значения такие и откуда они взяты; сами
значения — в файле пакета, рядом с кодом.

| Движок | Главное | Файл |
|---|---|---|
| PostgreSQL, Patroni | четверть RAM под `shared_buffers`, чекпоинты по таймеру, частый автовакуум, huge pages | [postgres.md](postgres.md) |
| OrioleDB | 30 % RAM под `orioledb.main_buffers`, undo по числу процессов | [orioledb.md](orioledb.md) |
| MySQL, MariaDB | 70 % RAM под пул InnoDB, redo в четверть пула, полный durable-коммит | [innodb.md](innodb.md) |
| CockroachDB, YDB, Picodata | доли памяти, пулы ядер, пределы SQL | [distributed.md](distributed.md) |
| Семейство Greenplum | 90 % RAM сегментам, строгий overcommit | [mpp.md](mpp.md) |
| Trino, Impala, хранилища S3, каталоги | память движка за вычетом соседей по машине, статистика таблиц, xfs, одинаковая надёжность записи | [lakehouse.md](lakehouse.md) |

## Кто что решает

- **Пакет** даёт значения, которые подходят машине. Решений за тест он не
  принимает.
- **Тест** меняет любое через `settings = {...}`: его значение ложится поверх
  расчёта. PostgreSQL отказывает на несуществующем параметре до создания
  машин (`known`).
- **Ядро машины** — тоже решение теста: он добавляет `database_host(роль, ...)`
  из `std`. Без него машина остаётся такой, какой её загрузил образ. У
  семейства Greenplum настройки ядра входят в пакет: без строгого overcommit
  его профиль памяти неверен.

## Профиль ядра (`database_host`)

`vm.swappiness = 1`, `vm.dirty_ratio = 20`, `vm.dirty_background_ratio = 10`,
`vm.max_map_count = 262144`, `fs.file-max`, `fs.aio-max-nr = 1048576` (дефолта
65536 мало нескольким потокам ввода-вывода InnoDB), `net.core.somaxconn =
4096`, буферы сокетов 16 МБ, keepalive через 60 секунд (облако забывает
соединение, молчавшее 180); прозрачные huge pages —
`never`. PostgreSQL добавляет `vm.nr_hugepages` под общую память
(`huge_pages` продукта), YDB — `madvise` и `vm.overcommit_memory = 1`
(`kernel` пакета).

Контейнеры идут в сети хоста и без лимита памяти cgroup: профиль считается
от RAM машины. Серверы получают `nofile = 1048576`. `seccomp = unconfined` и
`memlock = -1` (io_uring у MariaDB, TCMalloc у YDB) платформа даёт только
новым одноразовым машинам.

## Клиент

stroppy держит по соединению на виртуального пользователя (`target` пакета
`stroppy`: `postgres.maxConns = minConns` или `sql.maxOpenConns =
maxIdleConns`). `max_connections` сервера считается от того же числа.
CockroachDB загружается вставками (`plain_bulk`): COPY передаёт долю воркера
одной транзакцией и не успевает к сроку коммита (stroppy#303).

## Диски Yandex Cloud

Эффективный предел записи — меньшее из пределов диска и ВМ. Диск — общее
узкое место: данные, журнал и компакции делят одну полосу.

| Тип | Блок | На блок записи | Потолок диска (запись) | На vCPU (ВМ) |
|---|---|---|---|---|
| `network-ssd` | 32 ГБ | 1000 IOPS, 15 МБ/с | 40000 IOPS, 450 МБ/с | 3500 IOPS, 45 МБ/с |
| `network-ssd-nonreplicated` | 93 ГБ | 5600 IOPS, 82 МБ/с | 75000 IOPS, 1 ГБ/с | 10000 IOPS, 100 МБ/с |
| `network-ssd-io-m3` | 93 ГБ | 5600 IOPS, 82 МБ/с | 40000 IOPS, 1 ГБ/с | 10000 IOPS, 100 МБ/с |
| `network-hdd` | 256 ГБ | 300 IOPS, 30 МБ/с | 11000 IOPS, 240 МБ/с | 3500 IOPS, 45 МБ/с |

Источник: https://yandex.cloud/en/docs/compute/concepts/limits

## Как проверить на прогоне

`SHOW ALL` (PostgreSQL, Greenplum), `SHOW GLOBAL VARIABLES` (MySQL, MariaDB),
`SHOW CLUSTER SETTINGS` (CockroachDB), счётчики `/actors` (YDB). PostgreSQL:
`pg_stat_checkpointer.num_requested` около нуля. MySQL: возраст чекпоинта
меньше 75 % redo. MariaDB: лог сервера сообщает, поднялся ли io_uring.
CockroachDB: `SHOW transaction_isolation`.
