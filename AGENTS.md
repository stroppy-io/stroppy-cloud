# stroppy-cloud — Repository Guidelines

Stroppy Cloud: сервер-фасад над Graphene CI (тенанты, модель бенчмарков,
результаты, SPA). Провижн, агенты, исполнение и наблюдаемость — Graphene;
identity — self-hosted Ory Kratos (`deployments/kratos/`). Рабочий документ
решений — `STROPPY.MD` в корне (§16 — фасад продукта: модель, ресурсы,
ручки, формы).

## Layout

| Путь | Что | Локальные правила |
|---|---|---|
| `cmd/stroppy-cloud/` | бинарник сервера: API + встроенная SPA | — |
| `internal/` | код сервера (домен, api, transport, oas generated) | — |
| `openapi/parts/` | источник контракта; `make openapi` → `openapi.yaml` → ogen Go + TS-типы | `openapi/README.md` |
| `pipelines/` | Graphene-пайплайны, отдельный Go-модуль; `pipelines/spec` — RunSpec; `pipelines/pack` — платформа пакетов на Starlark (ABI, хост, проверки, исполнитель, резолвер) | `pipelines/AGENTS.md`, `docs/packs.md` |
| `packs/` | пакеты-фикстуры: `stroppy/std`, `stroppy/postgres`, `stroppy/postgres-tpcc`, `acme/s3-compat` | `docs/packs.md` |
| `internal/domain/packages`, `internal/infrastructure/{executor,blobs}`, `internal/cli` | registry пакетов, пул процессов-исполнителей, блобы по sha256, `stroppy-cloud pack` | `docs/packs.md` |
| `pipelines/schemas/` | schemapb-схемы форм/конфигов (источник для UI и сервера) | `pipelines/schemas/AGENTS.md` |
| `web/` | SPA: React 19 + Vite + `@grafana/ui` | `web/AGENTS.md` |
| `deployments/` | Dockerfile, compose | `deployments/README.md` |
| `docs/` | заметки и перенос знаний из `main-v0` | — |

## Component-level instructions

Подсистема несёт свой `AGENTS.md`. Перед работой в каталоге прочитать его и
родительские; локальные правила уточняют этот файл и имеют приоритет в
своей области. Правило меняется — правится там же (документ = текущее
состояние, не лог).

## Kind базы данных

Всё, что продукт знает о kind'е, кроме развёртывания, — один файл в
`internal/domain/dbkind/<kind>.go`: запись каталога (роли, версии,
протоколы, шаблоны), план машин из параметров, логин клиента, протоколы
workload, долю набора данных на машину каждой роли (`Plan.DataShare`: по
умолчанию полная копия на `db` и `db-replica`; распределённые kind'ы делят
по узлам с учётом копий). Диск данных = рекомендация по объёму × эта доля
(`library.DataDiskGB`), роль без доли получает диск своего размера. URL подключения строит `dbkind.URL` из плана. Развёртывание —
рецепт в `internal/domain/compile/recipe_<kind>.go`, регистрация в
`compile.recipes`. Параметры — схема `pipelines/schemas/dbparams/<kind>.go`.

Протоколы kind'а и скриптов — только те, что stroppy реально тянет
(драйвер и SQL-диалект есть в `stroppy/workloads/*`, `pkg/driver/*`):
протоколы kind'а — в `dbkind/<kind>.go`, скрипт × протокол — в
`catalog/stroppy.go`, опции драйвера × протокол — правила
`pipelines/schemas/workload`. Валидация теста отказывает в
несовместимой связке до запуска.

Семейство Greenplum (Greenplum, Greengage, WarehousePG, OpenGPDB, Cloudberry) —
пять kind'ов с одной формой развёртывания: один `dbkind/mpp.go`, один рецепт
`compile/recipe_mpp.go`, одна схема параметров на kind и общие `cfg.mpp.*`;
аналитические движки, сценарии TPC-C/TPC-B им отказаны (`docs/tuning/mpp.md`).

Новый kind = схема + файл в `dbkind` (и строка в `kinds()`) + рецепт +
значение в enum `DatabaseKind` контракта. Свитчей по kind вне этих мест нет;
тест `TestEveryDeployableKindHasRecipe` ловит kind без рецепта.

## Словари

Любой набор значений, который сервер отдаёт (kind'ы БД, роли топологии,
события прогона, причины ожидания в очереди, действия и объекты аудита,
ключи и группы метрик, квоты и их единицы, уровни логов, причины ошибок), —
enum в контракте (`openapi/parts/15-vocabularies.yaml` и рядом с полем).
Доменный список живёт в домене; `internal/api/vocab_test.go` держит его
равным enum'у. Тексты — только в `web/src/locales`: `web/src/lib/vocab.test.ts`
проверяет перевод каждого значения на обоих языках. Новое значение =
правка домена, контракта и локалей в одном изменении; сервер прозы не шлёт.

## Пакеты (0.8)

Платформа пакетов на Starlark описана в `docs/packs.md`: язык (`@test`,
`@stand`, `@source`, `@ui`, `@ctx`), проверки публикации, `packs/`,
registry, CLI `stroppy-cloud pack new|test|publish`. Ядро не знает
домена: в `internal/` нет слов `postgres`, `tpcc`, `stroppy-config` вне
старого пути (он удаляется задачей 1.10). Примитивы объявлены один раз в
`pipelines/pack/abi`; новое значение словаря `PackCheckCode` = правка
`pipelines/pack/check.Codes`, enum контракта и локалей.

Каждый тест, который запускал v0.7, — пакетный тест. Оракул объёма —
старый каталог: `internal/domain/compile/parity_matrix_test.go` требует,
чтобы каждая клетка «kind × протокол × скрипт», которую каталог пускает хотя
бы на одной версии и топологии, была названа в `workloadTests` (220 клеток,
247 тестов `packs/stroppy`), чтобы каждый пакет проходил проверки публикации
без ошибок и чтобы языки пакета называли одни ключи. Новый kind или скрипт
без пакетного теста и тест вне матрицы падают здесь. Паритет со старым
компилятором — стенды на каждой версии каталога и каждая нагрузка на каждом
движке (`docs/packs.md`, «Parity with the old compiler»). Тексты пакетов —
на обоих языках обычными словами: название теста — «что на чём»
(`TPC-B on MariaDB`, «TPC-B на MariaDB»).

## Generated code — не править руками

`internal/oas/*` (ogen), `web/src/api/schema.d.ts` (openapi-typescript),
`web/src/api/enums.ts` (`scripts/openapi_enums.py`),
`web/src/schemas/*` (schemapb export). Меняется источник
(`openapi/parts`, `pipelines/schemas`) → `make openapi generate-go
generate-ts schemas-export`.

## Commands

```bash
make configure          # проверка тулчейна
make build              # web-build + бинарник с встроенной SPA
make test lint          # Go
make dev                # compose: сервер + Postgres, встроенная UI
make web-dev            # vite dev с proxy на :18347
go build -o bin/stroppy-cloud ./cmd/stroppy-cloud/   # сервер + pack CLI + pack-exec
./bin/stroppy-cloud pack test packs/stroppy/postgres-tpcc@v0
(cd pipelines && go test ./pack/...)
```

Git: Conventional Commits, без co-author-футеров. Коммит/пуш — только по
явной просьбе.
