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
| `pipelines/` | Graphene-пайплайны, отдельный Go-модуль того же репозитория (два модуля — один Go workspace, `go.work` в корне; `replace` в `go.mod` запрещён); `pipelines/spec` — входы и результаты пайплайнов; `pipelines/pack` — платформа тестов и пакетов на Starlark (ABI, хост, проверки, исполнитель, резолвер) | `pipelines/AGENTS.md`, `docs/packs.md` |
| `packs/` | поставляемые пакеты `stroppy/*`: база, балансировщик, хранилище, нагрузка — по одной вещи на пакет | `docs/packs.md` |
| `tests/` | поставляемые тесты `stroppy/*`, собранные из пакетов; фикстура `tests/testdata/s3-compat` | `docs/packs.md` |
| `internal/domain/packages`, `internal/infrastructure/{executor,blobs}`, `internal/cli` | registry пакетов, пул процессов-исполнителей, блобы по sha256, `stroppy-cloud pack` | `docs/packs.md` |
| `pipelines/schemas/` | schemapb-схемы: формы профиля провайдера, вебхука тенанта и входы служебных пайплайнов | `pipelines/schemas/AGENTS.md` |
| `web/` | SPA: React 19 + Vite + `@grafana/ui` | `web/AGENTS.md` |
| `deployments/` | Dockerfile, compose | `deployments/README.md` |
| `docs/` | заметки и перенос знаний из `main-v0` | — |
| `docs/stands.md` | боевые стенды: из каких машин стоит каждая база и почему | — |
| `docs/launches/launches.xlsx` | таблица прогонов: дерево баз и топологий на дерево тестов; заполняется руками, правки вносятся в сам файл, а не пересборкой | — |

## Component-level instructions

Подсистема несёт свой `AGENTS.md`. Перед работой в каталоге прочитать его и
родительские; локальные правила уточняют этот файл и имеют приоритет в
своей области. Правило меняется — правится там же (документ = текущее
состояние, не лог).

## Движки баз данных

Сервер не знает kind'ов БД: всё о движке — развёртывание, версии,
протоколы, тюнинг — живёт в его пакете (`packs/stroppy/<engine>@v1`),
нагрузка — в своём (`tpcc`, `tpch`, …), стенд и порядок работы — в тесте
(`tests/<имя>`). Один тест = одна база × одна топология × одна нагрузка,
`<нагрузка>-<база>[-<топология>][-<прокси>]`; версия, размеры, число узлов —
параметры. Новый движок = новый пакет и его тесты (`docs/packs.md`), без
правки `internal/`.
Семейство Greenplum (Greenplum, Greengage, WarehousePG, OpenGPDB,
Cloudberry) — один пакет `mpp`, движок — его параметр.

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

## Архив телеметрии

Метрики, логи и трейсы прогонов из рейтинга (тенанта или публичного) и
прогонов с рабочей ссылкой копируются в отдельные Victoria без срока хранения и уходят оттуда
только вместе с прогоном. Правила, настройки и флаги хранилищ —
`docs/archive.md`.

## Тесты и пакеты

**Пакет** — одна небольшая часть: своя версия, тексты и проверка на живом
сервере. Пакет не содержит тестов, полей формы, шагов и итога и не решает,
сколько машин. **Тест** — отдельная сущность, код, который собирает стенд из
пакетов и держит все решения: роли, связи, порядок работы, поля формы,
страницы, итог. **Пресет** — тест с заполненными параметрами. **Прогон**
запускает версию теста с параметрами и машинами; версии пакетов закрепляются
сами. Тест не собирают из другого теста.

Платформа описана в `docs/packs.md`: язык (`@test`, `@stand`, `@source`,
`@ui`, `@ctx`), проверки публикации, registry, CLI `stroppy-cloud pack new
test|package`, `test`, `publish`. Ядро не знает домена: в `internal/` нет
слов `postgres`, `tpcc`, `stroppy-config`. Примитивы объявлены один раз в
`pipelines/pack/abi`; новое значение словаря `PackCheckCode` = правка
`pipelines/pack/check.Codes`, enum контракта и локалей.

`packs/corpus_test.go` держит каждый поставляемый пакет и тест: проверки
публикации, свои `*_test.star`, метрики и связи каждого сервиса, порты.
`make test-stands` поднимает стенды и нагрузки на живых серверах в Docker.
Тексты — на обоих языках обычными словами: название теста — «что на чём»
(«TPC-C на PostgreSQL с Patroni»).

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
./bin/stroppy-cloud pack test tests/tpcc-patroni --packs packs
make test-stands        # стенды и нагрузки на живых серверах в Docker
(cd pipelines && go test ./pack/...)
```

Git: Conventional Commits, без co-author-футеров. Коммит/пуш — только по
явной просьбе.
