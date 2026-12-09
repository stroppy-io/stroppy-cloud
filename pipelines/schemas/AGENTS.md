# schemas — правила для всех схем

Пакет `github.com/stroppy-io/stroppy-cloud/pipelines/schemas` — источник
schemapb-схем продукта: формы профиля провайдера (`provider.*`), вебхука
тенанта (`tenant.webhook`) и входы/результаты служебных пайплайнов
(`spec.provider_verify`, `spec.provider_config`, `spec.quotas` и их
`spec.result.*`). Импортируют сервер (формы, валидация) и пайплайны. TS
получает их как protoJSON из `testdata/<id>.json` (golden, генерируется
тестами) и `make schemas-export`. Формы пакетных тестов — не schemapb, их
объявляет сам пакет (`docs/packs.md`).

## Раскладка

```
schemas/
  all.go                 All(), Registry(), ByID(): все схемы, id → *Schema
  ids/                   namespaces + helper ID()
  provider/*.go          provider.<kind>.settings|credentials, provider.registry.credentials
  spec/*.go              spec.* (служебные пайплайны)
  system/*.go            tenant.*
  internal/schematest    общий тест-харнесс
  testdata/<id>.json     golden protoJSON схемы (коммитится)
```

Одна схема — один файл, одна функция `func X() *schemapb.Schema`, одна
запись в `all.go` (через `All()` своего пакета). Тест рядом: `<file>_test.go`.

## Как писать схему

```go
func YandexSettings() *schemapb.Schema {
	return schemapb.NewSchema(ids.Provider("yandex", "settings", 1)).
		Descr("Yandex Cloud profile settings").
		Strict().Coerce().
		Fields(
			schemapb.Str("folder_id").Title("Folder").Group("Account").
				Desc("Folder the runs are created in").Pattern(`^[a-z0-9]{20}$`).Required(),
			// ...
		).
		MustBuild()
}
```

Обязательно для каждого поля: `Title`, `Desc` (что делает, единица,
ограничение), `Group` (секция формы). Enum — `Choice` с человеческими
лейблами (`Opt(value, label)`), не `Str().In`. Секреты — `.Secret()`.
Производные значения — `Computed` (CEL), условные поля — `.When(cel)`,
кросс-полевые инварианты — `Rules(...)` с `ID`. Неизвестных ключей нет:
`Strict()`.

## Тест каждой схемы

```go
func TestYandexSettings(t *testing.T) {
	schematest.Run(t, YandexSettings(), schematest.Cases{
		Valid:   []map[string]any{{...минимальный...}, {...полный...}},
		Invalid: []schematest.Invalid{{Value: map[string]any{...}, Code: "REQUIRED_MISSING", Path: "folder_id"}},
	})
}
```

`schematest.Run`: Build, Compile, CheckDescriptor, валидные значения
проходят Bake, невалидные дают ожидаемый code на ожидаемом path, и **golden**: protoJSON схемы
сравнивается с `testdata/<id>.json`; `-update` перезаписывает.
