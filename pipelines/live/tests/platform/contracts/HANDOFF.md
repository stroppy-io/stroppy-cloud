# Контракт server / UI / pipeline

Контракт фиксирует интерфейс между сервером, UI и пайплайнами Graphene. Он
не означает прохождение сценариев на реальном облаке.

## Источники истины

| Область | Источник | Кто меняет |
|---|---|---|
| Язык пакетов, примитивы, проверки публикации | `pipelines/pack/abi`, `pipelines/pack/check`, `docs/packs.md` | Владелец платформы пакетов |
| Вход и результат пакетного прогона | `pipelines/spec/pack.go` (`PackRun`, `PackResult`) | Владелец пайплайнов |
| Служебные пайплайны (проверка профиля, квоты, конфиг провайдера) | `pipelines/spec`, схемы `pipelines/schemas/spec` | Владелец пайплайнов |
| Формы профиля провайдера и вебхука тенанта | `pipelines/schemas/{provider,system}` | Владелец контракта |
| HTTP API | `openapi/parts`, объединённый `openapi/openapi.yaml` | Серверный агент |
| Go HTTP-типы | `internal/oas` | Только `make generate-go` |
| TypeScript HTTP-типы и enum'ы | `web/src/api/schema.d.ts`, `web/src/api/enums.ts` | Только `make generate-ts` |
| Типы динамических форм | `web/src/schemas` | Только `make schemas-export` |

## JSON на границе браузера

- Отсутствие поля сохраняет основу. `false`, `0`, `""`, `[]`, `{}` и
  допустимый `null` имеют отдельный смысл; нельзя подменять их через
  `value || default`.
- Большие целые API возвращает десятичными строками. `18446744073709551615`
  нельзя преобразовывать в JS Number.
- Запросы и JSON-редактор сериализует `web/src/api/json.ts`: он отвергает
  небезопасные числовые литералы, bigint отправляет строкой. Фикстура
  `test-patch.json` и `web/tests/contract.test.mjs` держат это правило.

## Версия и приёмка

Пока контракт `0.x`, его версия идёт вместе с продуктом: сервер, UI и
пайплайны собираются из одного коммита, контракт меняется вместе с кодом, а
релиз, который несёт изменение контракта, поднимает minor (`0.7.0` →
`0.8.0`). `contract_lock.py --write` в `0.x` записывает проверенный снимок.
С `1.0.0` ломающее изменение (переименование или удаление поля, смена
смысла, дефолтов, обязательности) требует новой major, совместимое
расширение — minor.

`contract.lock.json` фиксирует схемы и их golden-файлы, Go-входы и
результаты пайплайнов, TypeScript-экспорты и OpenAPI. Сама перезапись lock
не доказывает совместимость.

После изменения фиксируемых артефактов:

```sh
make openapi generate-go generate-ts schemas-export
python3 pipelines/live/tools/contract_lock.py --write
make contract-check
go test -race ./internal/... ./cmd/...
(cd pipelines && go test ./...)
go test -race -tags integration ./cmd/stroppy-cloud/application -count=1 -timeout=30m
```

Интеграционные тесты поднимают PostgreSQL, настоящий HTTP API и
подставной Graphene с настоящим пакетным интерпретатором. Это проверка
стыка, а не реальный запуск нагрузки в облаке.
