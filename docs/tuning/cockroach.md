# Тюнинг CockroachDB: что ставит пакет `stroppy/cockroach@v0`

Пакет `packs/stroppy/cockroach@v0/cockroach.star` поднимает кластер из
`nodes` машин (нечётное число; одна машина — `start-single-node`) с
репликацией 3 и HAProxy по желанию. Профиль — флаги старта в `_command`,
кластерные настройки в `_settings` (применяет job `cockroach_init` после
готовности каждого узла) и пул драйвера в `std@v0/runs.star`. Общий механизм
(`tuning: auto | stock`) — в `README.md`.

Числа — для эталонной машины `README.md` (8 vCPU / 32 ГБ / 200 ГБ).

## Флаги узла (`auto`; `stock` — в скобках)

| Флаг | Значение | Почему |
|---|---|---|
| `--cache` | 35% (RAM ≥ 32 ГБ), иначе 30% (25%) | [офиц PC] для production 25% или больше, каждое можно пробовать поднимать до 35%; формула «2 × `--max-sql-memory` + `--cache` ≤ 80% RAM» |
| `--max-sql-memory` | 20% (25%) | TPC-C запросы короткие; 2 × 20 + 35 = 75% укладывается в формулу [офиц PC, практика] |
| `--max-tsdb-memory` | 64MiB | на SQL не влияет [офиц START] |
| `--store path=…,size=` | 80% (90%) | [офиц START] доля — мягкий лимит; временное хранилище не входит в учёт store, поэтому store и temp должны вместе помещаться на устройство |
| `--max-disk-temp-storage` | min(32 GiB, 15% диска) (32 GiB) | то же: 80% + 15% = 95% диска |
| `--max-offset` | 2s для кластера, 500ms для одного узла (500ms) | [офиц PC] дефолт 500 мс; ВМ под нагрузкой дрейфует даже с chrony, и узел убивает себя при расхождении с половиной остальных (`clock synchronization error`). На новых машинах пакета стоит `host.clock_sync` |
| `--locality` | по записи на узел (`locality`) | [практика] для одного региона не нужно |
| `--certs-dir` или `--insecure` | `secure` выбирает режим | insecure — только в приватной сети стенда; в secure узлы и клиенты на TLS, root входит по сертификату (`docs/packs.md`, «TLS between benchmark services») |

`nofile = 1048576` у контейнера узла: [офиц PC] минимум 1956, рекомендовано
не меньше 15000, официальный TPC-C гайд — 500000 на машину воркера.
Лимит памяти cgroup не ставится: проценты считаются от RAM машины.

## Кластерные настройки (`_settings`, `auto`)

| Настройка | Значение | Почему |
|---|---|---|
| `diagnostics.reporting.enabled` | false | [офиц CS] дефолт true; стенд живёт меньше семи дней, поэтому ограничение без телеметрии ему не грозит [офиц LIC] |
| `kv.range_merge.queue.enabled` | false | официальный TPC-C гайд ставит false: слияние диапазонов в окне замера не нужно [офиц TPCC-L] |
| `kv.snapshot_rebalance.max_rate` | 128MiB | в гайде 256 MiB; сеть и диск облачной ВМ слабее [практика] |
| `sql.txn.repeatable_read_isolation.enabled` | true, кроме 24.1 | stroppy запрашивает REPEATABLE READ; без настройки транзакция повышается до SERIALIZABLE [офиц TX]. В 24.1 настройка только для разработчиков и под лицензией [офиц CS]. Фактический уровень — `SHOW transaction_isolation` в прогоне |
| `gc.ttlseconds` (зона default) | max(600, 180 · ГБ данных) | меньше MVCC-мусора в коротком замере, но не меньше времени загрузки: COPY в `stock` на TPC-C 1000 складов на трёх узлах шёл дольше дефолтного окна [офиц TPCC-L, практика] |

`ALTER RANGE` и настройки применяются после того, как каждый узел ответил
`/health?ready=1`; затем `cockroach_init` ждёт нуля недореплицированных
диапазонов (`crdb_internal.kv_store_status`) — к моменту нагрузки кластер
выровнен.

## Клиент

- Пул — общий для движков (`README.md`, «Клиент»): соединение на
  виртуального пользователя, до восьми на vCPU машин базы. Ориентир
  CockroachLabs — активные соединения «не сильно больше 4 × vCPU» кластера
  [офиц PC]; транзакция TPC-C из восемнадцати запросов с сетевым обменом на
  каждый держит соединение простаивающим, поэтому потолок выше. Виртуальные
  пользователи сверх пула ждут соединение на клиенте.
- Загрузка идёт мелкими INSERT (`plain_bulk`): native COPY стримит раздел
  воркера одной транзакцией, под нагрузкой её commit deadline проходит, и
  загрузка падает с `RETRY_COMMIT_DEADLINE_EXCEEDED` (stroppy#303).
- Ретраи 40001 под SERIALIZABLE обязательны для клиента [офиц TX]: в
  запуске `retry_attempts` и `terminal_model` задают модель TPC-C
  (`docs/packs.md`).

## HAProxy

`httpchk GET /health?ready=1` на 8080 (`std@v0/haproxy.star`), баланс
`leastconn`: [офиц GEN] roundrobin; leastconn — выбор стенда [практика].
В secure-режиме HTTP узла слушает только loopback, и прокси проверяет
порт SQL.

## Надёжность и сравнение

- Запись идёт через Raft: коммит требует кворума и fsync журнала Raft на
  репликах. Настройка, отключающая fsync журнала, существует в коде
  (`kv.raft_log.disable_synchronization_unsafe`) и нигде не описана —
  пакет её не трогает. Один узел — одна реплика без кворума, три узла —
  кворум 2 из 3: сравнивать их как «масштабирование» нельзя.
- Изоляция по умолчанию SERIALIZABLE; официальные результаты TPC-C получены
  под ней [офиц PERF]. У потолка TPC-C на склад официальная страница
  значения не приводит.

## Открыто

- Фактический уровень изоляции и откаты ретраев — флаги достоверности
  после прогона (метрики `restarts`, `Upgrades of SQL transactions`).
- `storage.max_sync_duration` (20 с, fatal): следить за стойкостью fsync на
  сеточном SSD, не ослаблять заранее [офиц CS].
- `kvadmission.store.provisioned_bandwidth`: включение дросселирует
  фоновую запись диска под известную полку [офиц AC] — кандидат после
  замера диска стенда (`fio`).
- Split/scatter перед загрузкой: официальный `cockroach workload tpcc` их
  предлагает флагами, SQL-схема stroppy — нет (репозиторий stroppy).

## Источники

- Production checklist (PC): https://docs.cockroachlabs.com/docs/stable/recommended-production-settings
- `cockroach start` (START): https://docs.cockroachlabs.com/docs/stable/cockroach-start
- Cluster settings (CS): https://docs.cockroachlabs.com/docs/stable/cluster-settings
- Transactions (TX): https://docs.cockroachlabs.com/docs/stable/transactions
- Read committed: https://docs.cockroachlabs.com/docs/stable/read-committed
- Admission control (AC): https://docs.cockroachlabs.com/docs/stable/admission-control
- Performance (PERF): https://docs.cockroachlabs.com/docs/v25.2/performance
- TPC-C large (TPCC-L): https://docs.cockroachlabs.com/docs/v24.3/performance-benchmarking-with-tpcc-large
- `cockroach workload` (WL): https://docs.cockroachlabs.com/docs/stable/cockroach-workload
- Licensing (LIC): https://docs.cockroachlabs.com/docs/stable/licensing-faqs
- Yandex Cloud limits: https://yandex.cloud/en/docs/compute/concepts/limits
