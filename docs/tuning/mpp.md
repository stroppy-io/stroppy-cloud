# Тюнинг семейства Greenplum: что ставит пакет `stroppy/mpp@v0`

Greenplum, Greengage, WarehousePG, OpenGPDB и Apache Cloudberry — пять
движков с одной формой развёртывания и одним набором параметров. Пакет
`packs/stroppy/mpp@v0/mpp.star` — общий (`mpp_engine`: топология, тюнинг,
bootstrap); тонкий пакет на движок задаёт образы и версии. Стенд: один
координатор и primary-сегменты, без зеркал и standby, по контракту образов
`github.com/stroppy-io/mpp-builds`; между узлами — SSH группы прогона.

Настройки нигде не сверены прогоном на кластере в облаке; раздел «Что
проверено» — в конце.

## Профиль `auto`

Единого вендорского автотюна для бенчмарка нет. Формулы памяти в
документации рассчитаны на безопасность продакшена и отдают сегментам около
половины памяти хоста; отчёт SynxDB по TPC-DS 1 ТБ — 91%. Профиль следует
отчёту: цель — измерить движок, а не его защитный режим. Это не настройки
продакшена; `stock` оставляет дефолты движка.

Входы (`_gucs`, `_vmem`, `_host`): RAM машины, `P` — сегментов на хост
(`segments_per_host`; при 0 — max(1, ⌊vCPU/2⌋) самой маленькой
сегмент-машины [отчёт SYNX]), `Q` — виртуальные пользователи самой
нагруженной серии запусков. Для координатора `P = 1`. Список сегментов
считается по самой маленькой машине роли.

| Параметр | `auto` | Почему |
|---|---|---|
| `gp_vmem_protect_limit` | 0.9 · (RAM − резерв) / P МБ; резерв 2 ГБ до 32 ГБ RAM, выше — 3 ГБ | при строгом overcommit ядро отказывает всем процессам хоста, как только суммарный commit доходит до лимита: сегментам — 90% хоста (SynxDB: 15000 × 8 = 91%) [отчёт SYNX] |
| `max_statement_mem` | 0.9 · `gp_vmem_protect_limit` | [отчёт SYNX] 14000 из 15000; пишется раньше `statement_mem`, который обязан быть строго меньше [код] |
| `statement_mem` | одно значение на кластер: max(125 МБ, 0.75 · наименьший `gp_vmem_protect_limit` / Q), строго меньше наименьшего `max_statement_mem` | координатор передаёт значение сессии сегментам; деление на `Q` не даёт параллельным запросам обещать одну память дважды |
| `work_mem` | clamp(0.1 · RAM / P, 32 МБ, 1 ГБ) | [KIT avamingli] min(1 ГБ, 10% RAM на сегмент); влияние на исполнитель в исходниках не проверено |
| `effective_cache_size` | 0.5 · RAM / P | оценка кэша ОС на сегмент для планировщика PostgreSQL; GPORCA её не читает |
| `runaway_detector_activation_percent` | 100 | [KIT cloudberry-contrib/TPC-H-Toolkit]; дефолт 90, а предел уже 90% хоста |
| `gp_resource_manager` | `queue` | [отчёт] образы без настройки cgroup; 7.x по умолчанию `none` — явное `queue` делает движки сравнимыми |
| `gp_autostats_mode` | `none` | [KIT]; stroppy сам делает `ANALYZE` после загрузки, автостатистика дублировала бы его |
| `autovacuum` | `off` (7.x, 8.x, Cloudberry) | [отчёт SYNX], [KIT]; в 6.x `gpconfig` это менять отказывает, там и так off [проверено] |
| `optimizer` | `on` для `orca`, `off` для `postgres` — параметр базы, пишется и под `stock` | источники расходятся: правильно прогнать оба варианта на каждом движке |
| `gp_max_packet_size` | 1420 | [док D6/D7] для MTU 1500; дефолт 8192 рассчитан на jumbo-кадры. MTU Yandex Cloud — как правило 1500, замерить `ip link` |
| `gp_interconnect_queue_depth`, `_snd_queue_depth` | 16, 16 | [KIT] два независимых набора; SynxDB: 10 / 8; дефолты 4 / 2 |
| `max_connections` (координатор) | max(250, ceil50(пул + 50)); сегменты — втрое больше | дефолт `gpinitsystem` 250 [код]; сегментам не меньше, чем координатору [док D7] — `gpconfig` отказывает иначе [проверено] |
| `gp_fts_probe_timeout`, `gp_fts_probe_interval`, `gp_segment_connect_timeout` | 600, 600, 1800 с | [отчёт SYNX]; без зеркал сегмент, «упавший» под нагрузкой, останавливает кластер, а не переключается |
| `max_wal_size` (7.x, 8.x) | 4096MB | вендоры не дают совета по загрузке; дефолт 1 ГБ |

Не задаются: `shared_buffers` (125 МБ; [KIT] «128 против 256 — разницы
нет»), `gp_interconnect_type` (`udpifc` — единственное поддерживаемое
значение [док D7]), `checkpoint_segments` в 6.x (`gpconfig` отказывает,
`gpinitsystem` доносит его только до координатора [проверено]),
`gp_workfile_compression`, `gp_resqueue_memory_policy`.

Пример: сегмент-хост 32 vCPU / 128 ГБ, P = 16, Q = 1, у координатора
не меньший лимит — `gp_vmem_protect_limit` 7200, `max_statement_mem`
6480 МБ, `statement_mem` 5400 МБ, `work_mem`
819 МБ, `effective_cache_size` 4096 МБ, `max_connections` 750.

## Диски

Сегмент-машины делят бюджет данных нагрузки (`workload.data_gb`) поровну.
Координатор таблиц не хранит, но в фазах data maintenance TPC-DS занятое
место на нём растёт (около 15 ГБ на SF500; на SF1000 диск 20 ГБ кончился,
и координатор упал), поэтому ему даётся 2% бюджета, не меньше гигабайта.
Классы машин роли `coordinator` и `db` и размеры дисков задаются запуском
(`machines.star`; класс сегментов по умолчанию — `xl`, свыше 16 сегментов
на хост — `xxl`, свыше 32 — `3xl`).

## Ядро хоста (`auto`)

`host.sysctl` на машинах координатора и сегментов, THP — `never`:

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
фрагментации нет), `blockdev --setra`, планировщик I/O, опции монтирования
XFS, `RemoveIPC=no`, `MaxStartups` sshd, `ip_local_port_range`.

## Диалект stroppy

Аналитические сценарии на этих движках идут с `--sql-dialect gp`
(stroppy-io/stroppy#259): иначе таблицы создаются без `DISTRIBUTED BY`, и
числа несопоставимы. Пакет задаёт диалект `gp` для `tpch/tx` и `tpcds`
(`dialects`). TPC-H идёт во всех именованных режимах, с функциями
обновления: stroppy 6.7 держит `orders` и `lineitem` обычными heap-таблицами
(stroppy-io/stroppy#301), и RF2 удаляет из них. Нежурналируемых таблиц у
семейства нет.

## Что проверено запуском

Форма развёртывания со скриптами и файлами, как их собирает платформа
(1 координатор и 2 сегмент-хоста по 2 сегмента), запущена на реальных
образах по трём контейнерам на docker-сети: `greengage:7.5.1`,
`greengage:6.32.0`, `greenplum:6.27.1`, `greenplum:7.1.0`,
`warehousepg:6.27.7`, `warehousepg:7.6.1`, `opengpdb:6.30.2`,
`cloudberry:2.1.0-incubating`, `greengage:8.0.0-alpha.1`. Кластер
поднимается, все GUC применены (`gpconfig -s`), `optimizer` совпадает с
параметром, stroppy входит по паролю с другого хоста. На `greengage:7.5.1`
stroppy с диалектом `gp` отработал `tpch/tx` (22 запроса), `tpcds` и
`simple`, перезапуск контейнера координатора возвращает работающий кластер.
На `greenplum:7.1.0` сценарий `simple` проходит со стандартной раскладкой:
четыре хоста по четыре сегмента, единый `statement_mem` и разные лимиты
памяти координатора и сегментов.

Не проверено: ядро хоста на настоящих ВМ, `--network host`, MTU в Yandex
Cloud, зеркала и standby (не предлагаются), IPv6, влияние `work_mem` на
исполнитель, ORCA против планировщика на SF ≥ 100.

## Источники

- Greenplum 6 / 7 (D6 / D7), techdocs.broadcom.com: `best_practices-sysconfig`, `admin_guide-wlmgmt_intro`, `install_guide-prep_os`, `public_cloud_requirements`, `ref_guide-config_params-guc-list`, `utility_guide-ref-gpinitsystem`, `utility_guide-ref-gpconfig`
- Cloudberry (CB), cloudberry.apache.org: `sizing/methodology`, `config-params-guc-list`, `best-practices/system-configuration`
- SynxDB, отчёт TPC-DS 1 ТБ на Greenplum 6.27.1, 7.1.0 и SynxDB (SYNX): https://docs.synxdata.com/synxdb-4/product-overview/tpc-ds-benchmark-report.html
- Наборы TPC-H / TPC-DS (KIT): cloudberry-contrib/TPC-H-Toolkit (`tpch_tools/set_gucs.sh`), cloudberry-contrib/TPC-DS-Toolkit, avamingli/cbdb_tpcds, pivotalguru/TPC-DS
- Greengage (GG): https://greengagedb.org/en/docs-gg/7
- Контракт образов: https://github.com/stroppy-io/mpp-builds

[док] — документация Greenplum; [отчёт] — отчёт или набор вендора; [код] —
исходники форка; [проверено] — запуском на реальных образах.
