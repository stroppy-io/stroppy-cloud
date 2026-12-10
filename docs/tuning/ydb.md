# Тюнинг YDB: что ставит пакет `stroppy/ydb@v0`

Пакет `packs/stroppy/ydb@v0/ydb.star` поднимает self-hosted YDB: роль `db`
— storage-узлы, роль `db_compute` — узлы базы, одна статическая группа
хранения, избыточность `none` (один storage-узел), `block-4-2` (от восьми)
или `mirror-3-dc` (от девяти, кратно трём, только в Yandex Cloud с тремя
зонами). Конфиг узла собирает `_config` (значения `auto` — `_auto_config`),
pdisk-файлы — `_storage_cmd`, группы базы — `_groups`. Общий механизм
(`tuning: auto | stock`, класс нагрузки, пул драйвера) — в `README.md`.
Управляемая база Yandex Cloud — отдельный пакет `stroppy/ydb-managed@v0`.

## Пулы CPU (`actor_system_config`)

`use_auto_config: true`: документация рекомендует авто-режим и советует
менять ручные пулы, только когда один из них перегружен [OFF actor_system].
Потоки PDisk и gRPC работают вне системы акторов и требуют запаса ядер
[OFF].

| Роль | `cpu_count` (`auto`) | 8 vCPU |
|---|---|---|
| STORAGE | vCPU − 1 (vCPU ≤ 8), иначе vCPU − 2; минимум 2 | 6 |
| COMPUTE | vCPU − 1 при vCPU ≥ 8, иначе vCPU | 7 |

Не задавать `cpu_count` нельзя: тогда остаётся дефолт 4, и storage на
8 vCPU использует четыре ядра, а compute на 4 vCPU получает по авто-таблице
пулы System/User/Batch/IC по одному потоку [SRC auto_config].

## Память (`memory_controller_config`)

| Параметр | STORAGE | COMPUTE | Почему |
|---|---|---|---|
| `hard_limit_bytes` | (RAM − 2 ГиБ)·2²⁰, при RAM > 32 ГиБ − 3 ГиБ | то же | лимита cgroup у контейнера нет; запас — ОС, Docker, агент, экспортёры [практика] |
| `target_utilization_percent` | 50 | 60 | кэш подстраивается под цель; у узлов базы она выше [практика, A/B] |
| `shared_cache_min_percent` / `max_percent` | 20 / 50 | 25 / 60 | чтение таблиц идёт из общего кэша; TPC-C 100 складов ≈ 10 ГБ [практика] |
| `resource_broker_config` (`queue_build_index`, cpu) | — | max(1, ⌊vCPU/4⌋) | построение индексов после загрузки отбирает ядра у системы |
| `query_limits.phase_limits.compute_node_memory_limit_bytes` | — | четверть `hard_limit`, только для аналитики | без предела один запрос упирается в 1 ГиБ сессии; TPC-DS SF10 q69 падал с `Memory limit exception` |

Дефолты движка пакет не меняет: `soft_limit_percent 75`, доли mem-table
и лимиты активностей [OFF memory_controller]. Spilling включён, каталог —
`/ydb_data/spilling`, до 20 ГиБ.

## Хранилище

| Что | Значение | Почему |
|---|---|---|
| pdisk-файл (`auto_size_pdisks`) | max(80, ⌊0.8 · (диск − 10) / pdisks⌋ ГБ) | [OFF] минимум 80 ГБ и журнал 25,6 ГБ на pdisk; запас — файловая система |
| группы хранения (`storage_groups` = 0) | `none`: 1; `mirror-3-dc`: clamp(2 · узлов базы · vCPU/4, 6, 24) в пределах восьми VDisk на pdisk; ширина группы `none` 1, `block-4-2` 8, `mirror-3-dc` 9 | больше групп — больше независимых журнальных потоков [практика]; автоматическая балансировка между группами появилась в 26.2 [OFF changelog] |
| диск storage-узла | ⌈данные · 1 (none) / 1.5 (block-4-2) / 3 (mirror-3-dc) / узлов⌉, не меньше 80 ГБ · pdisks + 20 | каждый файл pdisk требует 80 ГБ и запас файловой системы |
| `drive.type`, пул | `ssd`, `nvme` или `rot` по `disk_type` | [OFF host_configs] |
| fail domain | один storage-узел; в `mirror-3-dc` — зона и узел | [OFF topology] |

## Сеть и клиенты

- Узлы общаются по gRPC 2135 (storage) и 2136 (база), интерконнект 19001,
  сеть хоста. С `grpcs` узлы базы слушают ещё 2137 с сертификатами TLS-группы
  прогона; HAProxy перед узлами базы — по желанию.
- Пул драйвера — общий (`README.md`, «Клиент»): соединение на виртуального
  пользователя, до восьми на vCPU машин базы. Документация YDB: 5–10 сессий
  на ядро dynnode [OFF session pool];родной SDK ограничивает 50 сессий,
  `database/sql` — нет.
- Serializable с оптимистичными блокировками: конфликты (`ABORTED`,
  `LOCKS_BROKEN`) ожидаемы, повтор обязательны; в запуске для этого
  `retry_attempts` (`docs/packs.md`).

## Хост и контейнер

Под `auto` на машинах storage и базы: THP `madvise` и
`vm.overcommit_memory = 1` (TCMalloc: «включите THP и overcommit» [OFF
system-requirements]), контейнер — `nofile = 1048576` и `memlock = -1`.

## Надёжность

| Режим | Гарантия |
|---|---|
| `none`, один узел | одна копия данных на pdisk-файле; потеря узла или диска — потеря данных. Документация: только для разработки и тестов [OFF topology] |
| `block-4-2` | переживает потерю двух доменов, оверхед 1.5 × |
| `mirror-3-dc` | три реплики в трёх зонах, переживает потерю зоны и домена, оверхед 3 ×; запись подтверждается кворумом; чтобы пережить потерю зоны, storage нужен двукратный запас I/O, узлам базы — +35% CPU и RAM [OFF topology] |

Изоляция всегда serializable — уровень сменить нельзя; у PostgreSQL и MySQL
нагрузка идёт на REPEATABLE READ: различие фиксируется в описании сравнения.

## Открыто

- Схема TPC-C в репозитории stroppy: вторичные индексы стартуют одной
  партицией, `history` — монотонный ключ («горячий хвост»), `item` — одна
  партиция до автосплита. Проверять по `.sys/partition_stats`; контроль —
  `ydb workload tpcc` на том же кластере.
- Диск — главный потолок: pdisk-файл на сетевом диске; по документации
  рекомендованы `network-ssd-io-m3` или `nonreplicated` и блочное устройство
  вместо файла.
- `mem_table_max_percent` 3 → 5 для write-heavy — A/B; `tli_config`
  (диагностика инвалидации блокировок, 26.1+) — в профиле диагностики.
- Ядро ОС: рекомендовано ≥ 6.6, минимум 4.19 [OFF system-requirements] —
  зависит от образа ВМ.

## Источники

- actor_system_config: https://ydb.tech/docs/en/reference/configuration/actor_system_config
- memory_controller_config: https://ydb.tech/docs/en/reference/configuration/memory_controller_config
- table_service_config: https://ydb.tech/docs/en/reference/configuration/table_service_config
- resource_broker_config: https://ydb.tech/docs/en/reference/configuration/resource_broker_config
- blob_storage_config, host_configs: https://ydb.tech/docs/en/reference/configuration/blob_storage_config , https://ydb.tech/docs/en/reference/configuration/host_configs
- system requirements: https://ydb.tech/docs/en/devops/concepts/system-requirements
- topology: https://ydb.tech/docs/en/concepts/topology ; glossary: https://ydb.tech/docs/en/concepts/glossary
- row table partitioning: https://ydb.tech/docs/en/concepts/datamodel/table
- `ydb workload tpcc`: https://ydb.tech/docs/en/reference/ydb-cli/workload-tpcc
- session pool limit: https://ydb.tech/docs/en/recipes/ydb-sdk/session-pool-limit
- changelog: https://ydb.tech/docs/en/changelog-server
- авто-таблица пулов: https://raw.githubusercontent.com/ydb-platform/ydb/main/ydb/core/driver_lib/run/auto_config_initializer.cpp
- Yandex Cloud limits: https://yandex.cloud/en/docs/compute/concepts/limits

[OFF] — документация YDB; [SRC] — исходник YDB; [практика] — вывод, нужен
A/B на стенде.
