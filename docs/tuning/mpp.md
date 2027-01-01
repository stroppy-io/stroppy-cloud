# Семейство Greenplum

Greenplum, Greengage, WarehousePG, OpenGPDB и Apache Cloudberry — пять
движков с одной формой развёртывания и одним набором параметров: пакет
`mpp`, движок и версия — его параметры; у каждого движка свои тесты
(`tpcc-greenplum`, `tpch-cloudberry-mirrors`). Стенд: координатор и
primary-сегменты, а с запасным координатором (`standby`) — ещё зеркало
каждого сегмента на соседнем хосте (`--mirror-mode=group`). Образы — по
контракту `github.com/stroppy-io/mpp-builds`; между узлами — SSH группы
прогона.

Формулы памяти в документации рассчитаны на безопасность продакшена и отдают
сегментам около половины памяти хоста; отчёт SynxDB по TPC-DS 1 ТБ — 91 %.
Профиль следует отчёту: цель — измерить движок, а не его защитный режим.

`Q` — аналитических запросов одновременно (`queries`); `Q = 0` — транзакции
от `clients` клиентов, у них свой профиль ниже. Сегментов на хост —
`per_host`, без него vCPU / 4, для транзакций vCPU / 8. `P` — сколько
экземпляров делят память хоста: сегменты, а с зеркалами вдвое больше, потому
что после потери соседа хост исполняет и его сегменты. Для координатора
`P = 1`.

| Параметр | Значение | Почему |
|---|---|---|
| `gp_vmem_protect_limit` | 0.9 · (RAM − резерв) / P МБ; резерв 2 ГБ до 32 ГБ RAM, выше — 3 ГБ | при строгом overcommit ядро отказывает всем процессам хоста, как только суммарный commit доходит до лимита: сегментам — 90% хоста (SynxDB: 15000 × 8 = 91%) [отчёт SYNX] |
| `max_statement_mem` | 0.9 · `gp_vmem_protect_limit` | [отчёт SYNX] 14000 из 15000; пишется раньше `statement_mem`, который обязан быть строго меньше [код] |
| `statement_mem` | одно значение на кластер: max(125 МБ, 0.75 · наименьший `gp_vmem_protect_limit` / Q), строго меньше наименьшего `max_statement_mem` | координатор передаёт значение сессии сегментам; деление на `Q` не даёт параллельным запросам обещать одну память дважды. У WarehousePG 7.6.1 доля 0.5: запрос берёт больше обещанного, и при 0.75 q17 из TPC-H SF 1000 упёрся в `gp_vmem_protect_limit` и упал с `Out of memory`, тогда как Greenplum 7.1.0 на том же q17 остался ниже лимита [проверено] |
| `work_mem` | clamp(0.1 · RAM / P, 32 МБ, 1 ГБ) | [KIT avamingli] min(1 ГБ, 10% RAM на сегмент); влияние на исполнитель в исходниках не проверено |
| `effective_cache_size` | 0.5 · RAM / P | оценка кэша ОС на сегмент для планировщика PostgreSQL; GPORCA её не читает |
| `runaway_detector_activation_percent` | 100 | [KIT cloudberry-contrib/TPC-H-Toolkit]; дефолт 90, а предел уже 90% хоста |
| `gp_resource_manager` | `queue` | [отчёт] образы без настройки cgroup; 7.x по умолчанию `none` — явное `queue` делает движки сравнимыми |
| `gp_autostats_mode` | `none` | [KIT]; stroppy сам делает `ANALYZE` после загрузки, автостатистика дублировала бы его |
| `autovacuum` | `off` (7.x, 8.x, Cloudberry) | [отчёт SYNX], [KIT]; в 6.x `gpconfig` это менять отказывает, там и так off [проверено] |
| `optimizer` | `on` | GPORCA; тест выключает через `settings`, источники о выигрыше расходятся |
| сегментов на хост (аналитика) | vCPU / 4 | Yandex для своего Greenplum советует 3 vCPU на сегмент и больше хостов с меньшим числом сегментов [док YC]. Обмен идёт по UDP, каждая пара процессов — соединение для облака, их число растёт как квадрат сегментов. При vCPU / 2 (64 сегмента) на TPC-DS и TPC-H SF 1000 машины сегментов теряли весь TCP на 1–8 минут, пока UDP шёл, и запросы падали с `Connection timed out` [проверено]; похоже на предел облака в 350 000 соединений машины за 180 секунд |
| `net.ipv4.tcp_keepalive_time` | 60 | облако забывает TCP-соединение, молчавшее 180 секунд [док YC] |
| `gp_max_packet_size` | 1420 | [док D6/D7] для MTU 1500; дефолт 8192 рассчитан на jumbo-кадры. MTU Yandex Cloud — как правило 1500, замерить `ip link` |
| `gp_interconnect_queue_depth`, `_snd_queue_depth` | 16, 16 | [KIT] два независимых набора; SynxDB: 10 / 8; дефолты 4 / 2 |
| `pg_default` `ACTIVE_STATEMENTS` | min(Q, 0.75 · `gp_vmem_protect_limit` / `statement_mem`), не меньше 20; для транзакций — `max_connections` | предел каталога — 20 запросов [код]: 32 и 128 сессий молча стояли бы в очереди; больше, чем хватает памяти, — отказы по памяти |
| `log_statement` | `none` | `gpinitsystem` пишет `all` [код]: в журнал шёл бы каждый запрос нагрузки |
| `max_prepared_transactions` | как `max_connections` | [док D7]; каждая распределённая транзакция готовится на сегментах |
| `track_io_timing`, `stats_queue_level` | `on` | метрики времени ввода-вывода и очереди |
| `max_connections` (координатор) | Q + 50 вверх до полусотни, не меньше 250; сегменты — втрое больше | дефолт `gpinitsystem` 250 [код]; сегментам не меньше, чем координатору [док D7] — `gpconfig` отказывает иначе [проверено] |
| `gp_fts_probe_timeout`, `gp_fts_probe_interval`, `gp_segment_connect_timeout` | 600, 600, 1800 с | [отчёт SYNX]; без зеркал сегмент, «упавший» под нагрузкой, останавливает кластер, а не переключается. С зеркалами — 120, 60, 600: мёртвый primary сменяется зеркалом за минуты, медленный не трогают |
| `max_slot_wal_keep_size` (с зеркалами) | десятая часть диска / P, не меньше 1 ГБ | дефолт не ограничен [код]: журнал для отставшего зеркала занял бы диск |
| `max_wal_size` (7.x, 8.x) | десятая часть диска / P, от 4 до 16 ГБ | вендоры не дают совета по загрузке; дефолт 1 ГБ |

Профиль транзакций (`queries = 0`) поверх этого:

| Параметр | Значение | Почему |
|---|---|---|
| `gp_enable_global_deadlock_detector` | `on`, период 10 с | [док D7]: без него `UPDATE` и `DELETE` блокируют таблицу целиком и идут по одному |
| `optimizer` | `off` | [док]: короткие запросы и DML планирует планировщик PostgreSQL |
| `autovacuum` (7.x, 8.x) | не выключается | обновления heap-таблиц оставляют мёртвые строки |
| `shared_buffers` | четверть RAM / P | таблицы и индексы — heap, им нужен свой кэш; эта память вычтена из `gp_vmem_protect_limit` |
| `random_page_cost` | 1.1 | дефолт 100 рассчитан на диски с движущейся головкой |
| `statement_mem` | 125 МБ | дефолт: короткой транзакции больше не нужно |

Не задаются: `shared_buffers` для аналитики (125 МБ; [KIT] «128 против 256 — разницы
нет»), `gp_interconnect_type` (`udpifc` — единственное поддерживаемое
значение [док D7]), `checkpoint_segments` в 6.x (`gpconfig` отказывает,
`gpinitsystem` доносит его только до координатора [проверено]),
`gp_workfile_compression`, `gp_resqueue_memory_policy`.

Пример: сегмент-хост 32 vCPU / 128 ГБ, P = 16, Q = 1, у координатора
не меньший лимит — `gp_vmem_protect_limit` 7200, `max_statement_mem`
6480 МБ, `statement_mem` 5400 МБ, `work_mem`
819 МБ, `effective_cache_size` 4096 МБ, `max_connections` 750.

## Диски

Координатор таблиц не хранит, но в фазах data maintenance TPC-DS занятое
место на нём растёт (около 15 ГБ на SF500; на SF1000 диск 20 ГБ кончился,
и координатор упал): тест даёт ему долю данных, а не минимум.

## Ядро хоста

Входит в пакет (`_kernel`), прозрачные huge pages — `never`:

| Параметр | Значение | Почему |
|---|---|---|
| `vm.overcommit_memory` | 2 | [док D6/D7 prep_os] |
| `vm.overcommit_ratio` | floor(100 · (RAM − 0.026 · P · `gp_vmem_protect_limit`) / RAM), 50…100 | формула D6/D7 с реальной суммой лимитов; при 90% хоста — 97 |
| `vm.dirty_background_ratio` / `vm.dirty_ratio` | 3 / 10 до 64 ГБ RAM; выше — целые проценты, ближайшие к 1.5 и 4 ГиБ (128 ГБ: 1 / 3) | [док D7 prep_os]: до 64 ГБ — ratio, выше — байты |
| `vm.min_free_kbytes` | 3% RAM | [док D7 prep_os], не больше 5% |
| `vm.swappiness` | 1 | |
| `net.core.rmem_max` / `wmem_max` | 16777216 | [док D6/D7 prep_os] |
| `nofile` контейнера | 1048576 | [док] 524288 для gpadmin |

Строгий overcommit при 90% памяти сегментам оставляет ядру 3% RAM сверх
общей памяти сегментов и самого хоста: на машине 16 ГБ запас около 500 МБ.

Не применяется (нет механизма или не относится к контейнеру): `kernel.shm*`
и `sem` (IPC — пространство имён контейнера), `ipfrag_*` (при пакете 1420
фрагментации нет), планировщик I/O, опции монтирования XFS, `RemoveIPC=no`,
`MaxStartups` sshd, `ip_local_port_range`. `blockdev --setra 16384`, который
советуют вендоры, не задан ни у одного движка семейства: они сравниваются на
одинаковых стендах, и менять его можно только у всех сразу.

## Диалект stroppy

Аналитические сценарии на этих движках идут с `--sql-dialect gp`
(stroppy-io/stroppy#259): иначе таблицы создаются без `DISTRIBUTED BY`, и
числа несопоставимы. Пакет называет его в `DIALECT`, тест передаёт нагрузке. TPC-H идёт во всех именованных режимах, с функциями
обновления: stroppy 6.7 держит `orders` и `lineitem` обычными heap-таблицами
(stroppy-io/stroppy#301), и RF2 удаляет из них. Нежурналируемых таблиц у
семейства нет.

## Что проверено

`make test-stands` поднимает кластер на настоящих образах и снимает метрики
координатора и сегментов. Метрики каждого сегмента (`gp_segment_db_*`,
`gp_spill_*`), очереди и зеркал собирает экспортёр координатора своими
запросами (`mpp_queries.star`); он ходит суперпользователем
`stroppy_watcher`, поэтому не стоит в очереди нагрузки.

## Источники

- Greenplum 6 / 7 (D6 / D7), techdocs.broadcom.com: `best_practices-sysconfig`, `admin_guide-wlmgmt_intro`, `install_guide-prep_os`, `public_cloud_requirements`, `ref_guide-config_params-guc-list`, `utility_guide-ref-gpinitsystem`, `utility_guide-ref-gpconfig`
- Cloudberry (CB), cloudberry.apache.org: `sizing/methodology`, `config-params-guc-list`, `best-practices/system-configuration`
- SynxDB, отчёт TPC-DS 1 ТБ на Greenplum 6.27.1, 7.1.0 и SynxDB (SYNX): https://docs.synxdata.com/synxdb-4/product-overview/tpc-ds-benchmark-report.html
- Наборы TPC-H / TPC-DS (KIT): cloudberry-contrib/TPC-H-Toolkit (`tpch_tools/set_gucs.sh`), cloudberry-contrib/TPC-DS-Toolkit, avamingli/cbdb_tpcds, pivotalguru/TPC-DS
- Greengage (GG): https://greengagedb.org/en/docs-gg/7
- Контракт образов: https://github.com/stroppy-io/mpp-builds

[док] — документация Greenplum; [док YC] — документация Yandex Cloud (ссылки — в `docs/stands.md`); [отчёт] — отчёт или набор вендора; [код] —
исходники форка; [проверено] — запуском на реальных образах.
