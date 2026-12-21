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
| `pipelines/` | Graphene-пайплайны, отдельный Go-модуль того же репозитория (два модуля — один Go workspace, `go.work` в корне; `replace` в `go.mod` запрещён); `pipelines/spec` — входы и результаты пайплайнов; `pipelines/pack` — платформа пакетов на Starlark (ABI, хост, проверки, исполнитель, резолвер) | `pipelines/AGENTS.md`, `docs/packs.md` |
| `packs/` | пакеты `stroppy/*` (движки, сценарии, `std`) и фикстура `acme/s3-compat`; оракул объёма v0.7 | `docs/packs.md` |
| `internal/domain/packages`, `internal/infrastructure/{executor,blobs}`, `internal/cli` | registry пакетов, пул процессов-исполнителей, блобы по sha256, `stroppy-cloud pack` | `docs/packs.md` |
| `pipelines/schemas/` | schemapb-схемы: формы профиля провайдера, вебхука тенанта и входы служебных пайплайнов | `pipelines/schemas/AGENTS.md` |
| `web/` | SPA: React 19 + Vite + `@grafana/ui` | `web/AGENTS.md` |
| `deployments/` | Dockerfile, compose | `deployments/README.md` |
| `docs/` | заметки и перенос знаний из `main-v0` | — |

## Component-level instructions

Подсистема несёт свой `AGENTS.md`. Перед работой в каталоге прочитать его и
родительские; локальные правила уточняют этот файл и имеют приоритет в
своей области. Правило меняется — правится там же (документ = текущее
состояние, не лог).

## Движки баз данных

Сервер не знает kind'ов БД: всё о движке — развёртывание, версии, роли,
протоколы, тюнинг — живёт в его пакете (`packs/stroppy/<engine>@v0`),
нагрузки — в пакетах сценариев (`postgres-tpcc`, `postgres-tpcb`, …).
Новый движок или сценарий = новый пакет или тест в пакете
(`docs/packs.md`), без правки `internal/`. Семейство Greenplum
(Greenplum, Greengage, WarehousePG, OpenGPDB, Cloudberry) — общий пакет
`stroppy/mpp` и тонкий пакет на каждый движок (`docs/tuning/mpp.md`).

## Словари

Любой набор значений, который сервер отдаёт (события прогона, причины
ожидания в очереди, действия и объекты аудита, квоты и их единицы, уровни
логов, причины ошибок, коды проверок пакетов, отказы платформы), —
enum в контракте (`openapi/parts/15-vocabularies.yaml` и рядом с полем).
Доменный список живёт в домене; `internal/api/vocab_test.go` держит его
равным enum'у. Тексты — только в `web/src/locales`: `web/src/lib/vocab.test.ts`
проверяет перевод каждого значения на обоих языках. Новое значение =
правка домена, контракта и локалей в одном изменении; сервер прозы не шлёт.

## Утёкшие машины

Машины прогона живут, пока жив прогон (или сохранён его стенд). Graphene,
потерявший воркеров прогона, хоронит его записи без финализаторов, и ВМ
остаются в облаке. Поэтому пайплайн квот вместе с квотами отдаёт машины
аккаунта с именем `stroppy-*`; профиль хранит последний список
(`provider_profiles.cloud_machines`, обновляется раз в 15 минут).
`internal/domain/leaks` сверяет имя `stroppy-<тенант>-<run8>-…` с прогонами
тенанта: утечка — прогон закончился больше 15 минут назад и стенд не
сохранён (`run_finished`), удалён (`run_deleted`) или неизвестен
(`run_unknown`, машина старше 15 минут). Видно: `GET /t/{slug}/leaks`,
баннер на дашборде, предупреждение в логе сервера на каждом проходе.
Удаляет машины человек в консоли облака: сервер облако не трогает.

## Пакеты (0.8)

Платформа пакетов на Starlark описана в `docs/packs.md`: язык (`@test`,
`@stand`, `@source`, `@ui`, `@ctx`), проверки публикации, `packs/`,
registry, CLI `stroppy-cloud pack new|test|publish`. Ядро не знает
домена: в `internal/` нет слов `postgres`, `tpcc`, `stroppy-config`.
Прогоны v0.7 остаются в базе как история: список и страница прогона
показывают их без данных старой модели. Примитивы объявлены один раз в
`pipelines/pack/abi`; новое значение словаря `PackCheckCode` = правка
`pipelines/pack/check.Codes`, enum контракта и локалей.

Каждый тест, который запускал v0.7, — пакетный тест. Оракул объёма —
`packs/testdata/v07-pack-coverage.json`: опись каталога v0.7.71, снятая
независимо от его компилятора, — 220 клеток «kind × протокол × скрипт» и
262 теста `packs/stroppy` (клетка, которую v0.7 запускал в нескольких
режимах, — тест на режим). `packs/parity_test.go` требует, чтобы каждая
клетка была названа, каждый адрес встречался один раз, каждый пакет
проходил проверки публикации без ошибок и каждый тест загружался. Тексты пакетов —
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
