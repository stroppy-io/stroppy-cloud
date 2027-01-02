# Боевые стенды

Стенд собирается так, как этот движок ставят в эксплуатацию: по документации
вендора, с отказоустойчивостью и входом для приложений. Параметры движка —
в [tuning/](tuning/README.md), здесь — из каких машин стоит стенд и почему.

## Общие условия

- **Одна нагрузка всем.** TPC-C: 10 000 складов, паузы терминалов по
  спецификации, 1 024 клиента, разгон 30 минут, замер 120 минут. Меняется
  стенд, а не число складов.
- **Одна гарантия.** Подтверждённая транзакция переживает потерю любой одной
  машины, журнал сброшен на диск.
- **Одинаковое железо базы.** Около 156 vCPU и 1 250 ГБ на машинах с данными.
  Исключение — Picodata: данные целиком в памяти, и 10 000 складов в трёх
  копиях занимают около 2,7 ТБ.
- **Вход — две машины.** Прокси на одной машине — единая точка отказа.
  Приложение видит один адрес: в облаке его даёт балансировщик сети или VIP,
  на стенде — HAProxy на самом генераторе (`balancer`).
- **Одна зона.** Поэтому YDB работает в `block-4-2`, а не в `mirror-3-dc`.
- Диск машины в Yandex Cloud отдаёт не больше 1 ГБ/с и 100 000 операций в
  секунду на ВМ. Движок с одним пишущим сервером упирается в этот предел
  один раз, распределённый — на каждом узле.

## TPC-C

| База, тест | Данные | Служебные | Вход |
|---|---|---|---|
| PostgreSQL 18, `tpcc-patroni-pgbouncer` | 3 × 52 vCPU / 416 ГБ, диски `data` 4 092 и `wal` 1 302 ГБ | etcd 3 × 2/4 | 2 × 8/16: HAProxy и PgBouncer |
| OrioleDB, `tpcc-orioledb-patroni-pgbouncer` | то же | то же | то же |
| MySQL 8.4, `tpcc-mysql-group-proxysql` | 3 × 52/416, `data` 4 092 и `log` 2 976 ГБ | — | 2 × 8/16: ProxySQL |
| MariaDB 11.8, `tpcc-mariadb-galera-proxysql` | то же | — | то же |
| CockroachDB 26.3, `tpcc-cockroach-cluster` | 5 × 32/256, `data` 2 604 ГБ | — | 2 × 8/16: HAProxy |
| YDB 26.3, `tpcc-ydb-block` | хранение 10 × 6/48, `data` 930 ГБ; запросы 3 × 32/256 | — | клиент сам распределяет запросы |
| Picodata 26.2, `tpcc-picodata-cluster` | 9 × 48/384, `data` 1 302 ГБ | голосующие 3 × 2/4 | 2 × 8/16: HAProxy |

**PostgreSQL, OrioleDB.** Patroni с `synchronous_mode: quorum`: коммит ждёт
любую одну из двух реплик, как большинство в MySQL и CockroachDB. HAProxy
спрашивает Patroni, кто главный; PgBouncer стоит за ним на той же машине и
отдаёт соединения на время транзакции. PgBouncer работает на одном ядре,
поэтому процессов половина от числа ядер, остальное — HAProxy. Загрузка идёт
мимо пула: ей нужны долгие соединения.

**MySQL, MariaDB.** Redo, binlog и relay log лежат на своём диске: коммит ждёт
их, а загрузка терабайта оставляет столько же binlog. Пишет один сервер,
ProxySQL находит его сам и отдаёт соединения на время транзакции, 4 на vCPU
базы.

**CockroachDB.** Вендор советует от 8 до 64 vCPU на узел, не меньше 4 ГБ на
vCPU и 30 МБ/с диска на vCPU. У 52 vCPU это 1,5 ГБ/с — больше, чем отдаёт
машина, поэтому узлов пять по 32.

**YDB.** `block-4-2` требует восемь машин хранения, вендор советует десять:
восстанавливать потерянную есть где. Групп хранения столько же, сколько
машин, — диски нагружены поровну. Узлы запросов — от 10 до 32 ядер.

**Picodata.** При трёх копиях репликация синхронная: коммит ждёт две из трёх.
Состояние кластера хранят отдельные машины без данных (`voters`), иначе
нагрузка мешает им вовремя отвечать.

## Другие нагрузки на те же базы

Тесты `tpcb-`, `banking-`, `tpch-` и `tpcds-` с теми же окончаниями имён
(`patroni-pgbouncer`, `orioledb-patroni-pgbouncer`, `mysql-group-proxysql`,
`mariadb-galera-proxysql`, `cockroach-cluster`, `ydb-block`,
`picodata-cluster`) стоят на тех же ролях. Отличие одно: в TPC-H и TPC-DS нет
отдельного диска журнала — запросы только читают.

## Lakehouse

Один стенд на все тесты `tpch-<движок>-<хранилище>-<каталог>` и `tpcds-…`:

| Роль | Машины | Что на ней |
|---|---|---|
| `storage` | 6 × 16/64, четыре диска по 279 ГБ | хранилище S3 |
| `meta` | 3 × 4/16, диск 93 ГБ | etcd, PostgreSQL под Patroni, каталог (Lakekeeper или Polaris) |
| `head` | 16/64 | координатор Trino; у Impala ещё catalogd, statestored и Hive Metastore |
| `engine` | 3 × 32/256, у Impala ещё диск `scratch` 930 ГБ | только выполняют запросы; на `scratch` Impala выгружает то, что не поместилось в память |
| `runner` | 32/64 | генератор |

- **Шесть машин хранилища.** Код 2+2 требует четыре, пятая нужна, чтобы
  восстановить потерянную; S3R держит записи об объектах в трёх копиях, и
  машин должно быть кратно трём. MinIO, Ceph и S3R переживают две машины,
  SeaweedFS хранит две копии и переживает одну.
- **Координатор отдельно.** Так советуют и Trino, и Impala (один координатор
  до десяти исполнителей). Он один: горячего резерва у Trino нет.
- **Каталог в трёх копиях** с общей базой; базу ведёт Patroni, коммит ждёт
  реплику. SeaweedFS держит имена файлов в той же базе.
- Ranger и Hive Metastore — по одному: запросы в них не ходят, Ranger отдаёт
  Polaris политики раз в 30 секунд.

## MPP

`tpch-<движок>-mirrors`, `tpcds-…`, `tpcb-…`, `tpcc-…`: координатор 16/64,
резервный координатор 16/64, четыре машины сегментов 32/256. На машине 8
основных сегментов — по одному на 4 vCPU — и столько же зеркал соседей.
Yandex советует для Greenplum 3 vCPU на сегмент, а при многих запросах сразу
больше; от числа сегментов зависит и то, хватит ли предела соединений машины
(`docs/tuning/mpp.md`).

## Источники

- https://yandex.cloud/en/docs/managed-greenplum/concepts/calculate-specs,
  https://yandex.cloud/en/docs/vpc/concepts/limits
- Patroni: https://patroni.readthedocs.io/en/latest/replication_modes.html;
  Percona HA: https://docs.percona.com/postgresql/18/solutions/high-availability.html
- https://dev.mysql.com/doc/refman/8.4/en/group-replication.html,
  https://proxysql.com/documentation/
- https://www.cockroachlabs.com/docs/stable/recommended-production-settings
- https://ydb.tech/docs/en/concepts/topology
- https://trino.io/docs/current/installation/deployment.html,
  https://impala.apache.org/docs/build/html/topics/impala_dedicated_coordinator.html
- https://docs.lakekeeper.io/docs/latest/production/,
  https://min.io/docs/minio/linux/operations/concepts/erasure-coding.html
- https://docs.picodata.io/picodata/stable/basics/sync_replication/,
  https://docs.picodata.io/picodata/devel/architecture/raft_failover/
