# web — SPA Stroppy Cloud

Фронтенд продукта: React 19 + Vite + TypeScript, дизайн-система
`@grafana/ui`. Собирается в `web/dist` и встраивается в бинарник сервера
(`web/embed.go`, отдаётся на все не-API пути). Это текущее состояние решений,
не лог: правило меняется — правится здесь же.

Референс по инженерным практикам — `naukograd-software/komeet`
(`AGENTS.md`, `apps/komeet/AGENTS.md`): слоистая раскладка, формы, i18n,
дисциплина токенов. Мобильную вёрстку и shadcn/tailwind оттуда НЕ берём.

## 1. Что это за продукт и как выглядит

Stroppy Cloud запускает тесты. Тест — самостоятельная сущность: код, который
собирает стенд из небольших пакетов (базы, балансировщика, хранилища,
нагрузки) и объявляет входы, шаги, итог и страницы. Прогон запускает версию
теста, пресет — тест с заполненными входами, матрицы
перебирают входы, расписания запускают пресеты или матрицы. Консоль также
показывает живые прогоны, сравнения, рейтинги, публикации и настройки.
Объектная модель и полная карта ресурсов — `STROPPY.MD` §16 (16.0 модель,
16.12 таблица ресурс → ручки → формы); `openapi/openapi.yaml` — контракт.

Визуальный язык — **Grafana × GitHub**:

- **Grafana** даёт материал: тема (`GrafanaTheme2`), плотность, панели
  (`PanelChrome`), формы, таблицы, графики uPlot, drawer/modal, теги, бейджи.
  Тёмная тема по умолчанию, светлая поддерживается с первого дня.
- **GitHub** даёт структуру страниц: заголовок сущности с табами
  (`Overview | Runs | Settings …`), list → detail, фильтры в URL, sidebar
  метаданных справа, action-кнопки в правом верхнем углу, breadcrumbs
  `tenant / resource / item`. Плотные списки с иконкой статуса слева.
- Цвет несёт смысл, а не декор: статус рана, severity валидации, diff.
  Никаких градиентов, иллюстраций, маркетинга внутри приложения.

## 2. Стек (версии фиксируем, меняем осознанно)

| Слой | Библиотека | Примечание |
|---|---|---|
| Runtime | react 19, react-dom 19 | peer `@grafana/ui` = `react >=19` |
| Сборка | vite 8 (rolldown), @vitejs/plugin-react 6, typescript 5.8+ strict | node 22. Оптимизатор зависимостей rolldown переписывает `import.meta.url` в адреса исходных файлов, поэтому `@codingame/monaco-vscode-api` в dev находит свои ресурсы (vite 7 с esbuild отдавал 404 на темы `extension-file://…`). Воркеры редактора (Monaco, TextMate, extension host) объявлены в `ide/services.ts` через `useWorkerFactory`: Vite резолвит `new URL('<модуль>', import.meta.url)` только в модулях приложения, а дефолтная фабрика клиента называет голые пути — в dev воркеры не грузятся |
| Дизайн-система | `@grafana/ui` 13.2.x, `@grafana/data` 13.2.x | **единственный** UI-кит; версии ui/data совпадают |
| Иконки | `Icon` из `@grafana/ui`; чего в его наборе нет — `@iconscout/react-unicons` 2.2.5 через `components/ProductIcon` | то же семейство Unicons, что у Grafana, поэтому стиль один; иконка добавляется в `ProductIcon` по имени, только если у `Icon` замены нет |
| Стили | emotion через `useStyles2(theme => css({...}))` | tailwind, radix, shadcn, cva — **нет** |
| Роутинг | `@tanstack/react-router` 1.170+ + `@tanstack/router-plugin` (vite, file-based) | типизированные params, `validateSearch` zod-схемой (Standard Schema, без адаптера); grafana `Link`/`LinkButton`/`PageToolbar` тянут `react-router-dom-v5-compat` — не использовать |
| Данные | `openapi-typescript` (типы) + `openapi-fetch` (клиент) + `@tanstack/react-query` 5 | кэш, инвалидация, WS → `setQueryData`; loaders роутера → `ensureQueryData` |
| Формы | `@tanstack/react-form` 1.33+ + zod 4 | Standard Schema на поле/форму, `onChangeAsync`+`asyncDebounceMs`, `setErrorMap` для серверных ошибок; контролы — grafana `Field`/`Input`/`Select`/`Combobox`/`Switch`/… через `form.Field` |
| Таблицы списков | `@tanstack/react-table` 9 (headless) + `@tanstack/react-virtual` 3 | стили — grafana-токены; grafana `InteractiveTable` (react-table v7) не используем; `TableNG` — только DataFrame-метрики |
| Тайминг/шорткаты | `@tanstack/react-pacer`, `@tanstack/react-hotkeys` | debounce/throttle/batch (валидация, WS-батчи логов); GitHub-style `g r`, `/`, `?` |
| Devtools | `@tanstack/react-devtools` + query/router плагины | dev-only |
| i18n | i18next + react-i18next, локали `ru`/`en` | как в komeet; мажоры i18next/react-i18next = те, что требует `@grafana/i18n` (один экземпляр на приложение) |
| Схема стенда | `@xyflow/react` 12 рисует, `elkjs` 0.12.2 раскладывает | ELK грузится лениво и считает в воркере (`runs/topology/elk.ts`) |
| Тосты | sonner, стилизован через `useTheme2` | в `@grafana/ui` тостов нет (они в runtime) |
| Тесты | vitest (+ существующий node contract-тест) | `yarn test` |
| Линт/формат | biome | 2 пробела, width 100, single quotes, без `;` |
| Редакторы | grafana `CodeEditor` (monaco, lazy) для YAML/JSON | `CodeMirrorEditor` из `@grafana/ui/unstable` — только после проверки |
| Редактор пакетов | своя IntelliJ-оболочка (`components/packs/ide/PackIde.tsx`) над редакторами Monaco и сервисами VS Code: `@codingame/monaco-vscode-api` 37.6.1 + `monaco-languageclient` 11.0.3 (его peer-диапазон `^37.6.0`) + только нужные `*-service-override` (keybindings, localization, bulk-edit, files, configuration, editor); интерфейса VS Code нет. Сервисы стартуют один раз на приложение (`ide/services.ts`), их стили включаются в документе только пока редактор смонтирован. Иконки — набор JetBrains New UI в `ide/icons/` (Apache 2.0, `NOTICE.md`); файл теста (`*_test.star`) носит зелёную метку теста IntelliJ поверх иконки Starlark (`FileIcon`), а не собственную иконку, которая читалась как ошибка | Grafana Monaco (0.34) остаётся для остальных редакторов в своих lazy-чанках и стилизует те же классы, поэтому стили VS Code выключаются при уходе со страницы; `window.MonacoEnvironment` общий — дополняется, не заменяется (`components/code/monaco-setup.ts`). Типы api ссылаются на `monaco-editor` (у нас это 0.34): редакторы и модели берутся из `@codingame/monaco-vscode-editor-api`, модели — через `monaco.editor.getModel(uri)` |

Не тащим: `react-router`, `react-hook-form` (транзитивно внутри
`@grafana/ui` — не импортировать), `recharts` (есть uPlot-панели),
`lucide-react` и другие наборы иконок (есть `Icon` + `ProductIcon`), `nanostores`/`@tanstack/store` (серверное
состояние — Query, фильтры — URL роутера, локальное — React; Store допустим
только для cross-component UI-state, если появится), `@tanstack/db`,
`@tanstack/start`, `@tanstack/config` (не для приложения), `next-themes`.

Новая зависимость — только после обсуждения: зачем, что легче, что уже
есть в `@grafana/ui`.

## 3. Раскладка `src/` (слоистая, по komeet)

```
src/
├── main.tsx              # корень: ThemeProvider, GlobalStyles, QueryClient, i18n, RouterProvider
├── routeTree.gen.ts      # generated: @tanstack/router-plugin — не править руками
├── routes/               # file-based маршруты (ТОНКИЕ): validateSearch, loader, component = композиция фич
├── app/                  # каркас приложения: AppShell, TopNav, TenantSwitcher, PageHeader, Breadcrumbs
├── components/
│   ├── <Shared>.tsx      # одиночный переиспользуемый (StatusBadge.tsx, RelativeTime.tsx)
│   ├── <family>/         # семейство домен-виджетов: run/ (RunStatusIcon, RunPhaseBar), schema/ (SchemaForm …)
│   └── <feature>/        # фичевые каскады: library/, runs/, suites/, settings/, admin/, results/
├── hooks/                # shared React-хуки (useTenant, useUrlFilters, useRunLive …)
├── api/
│   ├── schema.d.ts       # generated: openapi-typescript (make generate-ts) — не править руками
│   ├── enums.ts          # generated: значения enum'ов контракта (scripts/openapi_enums.py) — не править руками
│   ├── client.ts         # openapi-fetch instance + auth middleware + problem+json → ApiError
│   ├── json.ts           # bigint-safe JSON граница (уже есть)
│   ├── ws.ts             # WS-клиент /api/v1/ws: subscribe/resume/reconnect (без React)
│   └── queries/          # react-query: ключи + queryOptions + mutations per ресурс (runs.ts, tests.ts …)
├── schemas/              # generated: schemapb protoJSON + TS (make schemas-export) — не править руками
├── lib/                  # framework-agnostic инфраструктура: auth.ts, config.ts (public config), storage, env
├── helpers/              # чистые функции: format*, parse*, date, bytes, duration; без React и I/O
├── locales/              # ru/*.json, en/*.json
├── styles/               # theme.ts (createTheme + overrides), global.ts (дополнения к GlobalStyles)
└── types/                # ambient .d.ts
```

Правила слоёв:

- `helpers/` — чистые функции, ничего не импортируют сверху.
- `lib/` — синглтоны/адаптеры, без React/JSX/хуков. `api/` — то же, кроме
  `api/queries/*` (там `queryOptions`, тоже без JSX).
- `hooks/` — React поверх `api/` и `lib/`.
- `components/` — рендер. **Компонент не вызывает `fetch`/клиент напрямую** —
  только через `useQuery(queries.runs.detail(...))` / `useMutation`.
- `routes/` — только сборка: `createFileRoute` с `validateSearch` (zod),
  `loader` (`queryClient.ensureQueryData`), `component` из фич. Никакой
  логики и page-scoped компонентов внутри `routes/`.
- **Feature → feature запрещён.** Общее — в family/shared, композиция — на
  уровне page. Глубина фичи ≤ 3 (`<feature>/<sub>/File.tsx`).
- Приватный вспомогательный компонент лежит рядом с владельцем в
  `components/` его папки; понадобился второму — поднимается.
- **Нет barrel-файлов.** Импорты через алиасы (`@/`, `@components/*`,
  `@hooks/*`, `@api/*`, `@lib/*`, `@helpers/*`, `@app/*`, `@routes/*`), объявлены в
  `tsconfig.json` + `vite.config.ts` синхронно.
- Файлы компонентов PascalCase, route-файлы по конвенции роутера (`$id.tsx`, `_layout.tsx`, `index.tsx`), хуки `useX.ts`, остальное kebab/lower.
  Обработчики `handle*`, булевы `is/has/should*`. `any` — только после
  обсуждения. Мёртвый код удаляется.

## 4. Тема и стили

- Один источник токенов — `GrafanaTheme2`. `styles/theme.ts`:
  `createTheme({ colors: { mode } })`; переопределения (если понадобятся)
  только там. Режим `dark|light|system` — в `preferences.theme` профиля
  (`PATCH /me`) + localStorage до логина.
- Хранилище страницы. Тема до входа, закрепление сайдбара, плотность таблиц
  и раскладка редактора пакета живут в `localStorage`. Браузер может отказать
  странице в хранилище (данные сайта запрещены для адреса, профиль их не
  хранит — Firefox отвечает `NS_ERROR_FAILURE`), а Grafana читает его во
  время загрузки своих модулей: без запасного консоль открывалась пустой.
  `keepStorageWorking()` (`app/storage-fallback.ts`) — первый вызов входа
  `main.tsx`, до импорта приложения: отказавшие `localStorage` и
  `sessionStorage` заменяются хранилищем в памяти до конца вкладки. Консоль
  работает; перечисленное не переживает перезагрузку. Новая настройка,
  которая читает `localStorage` при загрузке модуля, идёт после этого вызова
  (приложение импортируется динамически), а не рядом со статическими
  импортами входа.
- Провайдер: `<ThemeContext.Provider value={theme}>` (из `@grafana/data`) →
  `<GlobalStyles/>` → приложение. Никакого второго reset'а. Для `details::details-content` сохраняется `border-box`: иначе Firefox прибавляет padding и рамку полей к ширине колонки, и соседние поля перекрываются.
- Ширина страницы (`app/Page`): рабочая страница раздела — список, конструктор,
  детали — всегда `width="wide"`: она занимает всю область контента. Ширина
  по умолчанию (1440px по центру) оставляет на широком экране пустые поля
  слева и справа — она не для рабочих страниц; `width="narrow"` — короткая
  форма. Состояние загрузки той же страницы — той же ширины, что и готовая.
- Стили компонентов: `const styles = useStyles2(getStyles)`,
  `getStyles = (theme: GrafanaTheme2) => ({ root: css({ ... }) })`.
  Отступы — `theme.spacing(n)`, цвета — `theme.colors.*`, шрифты —
  `theme.typography.*`, радиусы — `theme.shape.radius.*`, тени —
  `theme.shadows.*`, z-index — `theme.zIndex.*`.
- **Запрещены литералы цветов/размеров** в css: `#…`, `rgb(…)`, `white`,
  `12px` для шрифтов, `8px` для отступов. Проверка перед сдачей:
  `grep -rnE "#[0-9a-fA-F]{3,8}|rgba?\(|[0-9]+px" src --include=*.tsx` — каждое
  попадание объяснимо (1px border через `theme.colors.border.*` допустим).
- Layout — `Stack`, `Box`, `Grid`, `Space`, `Divider`, `ScrollContainer`;
  текст — `Text`; не `HorizontalGroup`/`VerticalGroup` (deprecated).
- Статусные цвета — из темы: `theme.visualization.getColorByName`,
  `theme.colors.success|warning|error|info`. Маппинг статус рана → цвет —
  один хелпер `helpers/run-status.ts`, не по компонентам.
- Ассеты `@grafana/ui`: иконки — SVG из `node_modules/@grafana/ui/dist/public/img/icons`,
  путь строится из `window.__grafana_public_path__` (`<path>build/img/icons/…`).
  Шрифты Inter/Roboto Mono в пакете **нет**, `GlobalStyles` ждёт их под
  `<path>fonts/…`. Решение: `window.__grafana_public_path__ = '/gf/'`,
  vite копирует иконки в `dist/gf/build/img/`, woff2 кладём в
  `public/gf/fonts/{inter,roboto}/`. В dev — то же через `publicDir`.
- Тестировать вид в **обеих** темах. Скриншот в PR для UI-изменений.
- Один primary на экране. На сетке карточек действия карточек —
  secondary, второе действие — текстовая кнопка. Переключатель фильтра —
  `RadioButtonGroup`, не синие кнопки. Действие, которое уже есть в шапке,
  не повторяется в пустом состоянии списка. Остановка или удаление
  многих объектов подтверждаются диалогом с числом затронутых.
- В `Page fill` шапка и полоса вкладок не сжимаются и отделены от
  содержимого отступом: сжатая полоса вкладок становится прокруткой и
  обрезает подчёркивание активной вкладки.
- Заголовки секций — обычным регистром (`Text` `h3`/`h5`, `KeyValueList`
  `title`), без `uppercase` и разрядки. Исключение — подписи групп
  навигации в сайдбаре.

## 4a. UI kit (`src/kit/`)

Наш внешний вид без привязки к фреймворку: токены (`tokens.json` —
источник), `tokens.css` (переменные `--st-*`), `base.css` (голый HTML внутри
`.st-doc`), шрифты, логотип. Уедет в `stroppy-ui`, поэтому ничего не
импортирует из приложения (правило biome). Тема Grafana из токенов —
`createStroppyTheme` в `styles/theme.ts`, это адаптер приложения, не кита.
Витрина — `/kit` в dev-сборке: палитры, Grafana в нашей теме рядом с
текущей, HTML на `base.css`, график кита рядом с `TimeSeries`. График —
`kit/chart.ts` на uPlot (единственная внешняя зависимость кита). Бандл для
HTML-отчётов — `yarn build:kit` / `make kit-bundle`, релиз прикладывает
`stroppy-kit-<версия>.tar.gz`. Подробности — `src/kit/README.md`.

## 5. Компоненты: сначала `@grafana/ui`, своё — по недостатку

Порядок выбора: готовый компонент `@grafana/ui` → композиция из них →
свой на `useStyles2` в токенах. Не оборачивать grafana-компоненты «на
всякий случай»; обёртка появляется, когда есть доменное знание
(`RunStatusBadge` поверх `Badge`).

Что берём под что:

| Задача | Компонент |
|---|---|
| Кнопки, меню, тулбар | `Button`, `ButtonGroup`, `IconButton`, `ToolbarButton`, `Dropdown`+`Menu`, `ConfirmButton`, `DeleteButton`, `ClipboardButton` |
| Формы | `Field`, `FieldSet`, `InlineField`, `Input`, `TextArea`, `SecretInput`, `Select`/`Combobox` (только обёртка `@components/Combobox`: графановский роняет страницу на Enter сразу после набора)/`MultiCombobox`, `Switch`, `Checkbox`, `RadioButtonGroup`, `Slider`, `TagsInput`, `DateTimePicker`, `TimeZonePicker`, `FileDropzone` |
| Списки/таблицы сущностей | свой `DataTable` на `@tanstack/react-table` 9 + `react-virtual`, ячейки/шапка в grafana-токенах; `FilterInput`, `FilterPill`, `Pagination` |
| Данные/метрики | `TableNG` (unstable, DataFrame), `TimeSeries`, `Sparkline`, `BigValue`, `BarGauge`, `VizLegend`, `VizTooltip`, `PanelChrome` |
| Статус/метки | `Badge`, `Tag`, `TagList`, `Spinner`, `LoadingBar`, `LoadingPlaceholder`, `Counter`, `Avatar`, `UsersIndicator` |
| Оверлеи | `Modal`, `ConfirmModal`, `Drawer`, `Tooltip`, `Toggletip`, `Popover`, `ContextMenu`, `Portal` |
| Структура | `TabsBar`+`Tab`+`TabContent`, `CollapsableSection`, `Card`, `EmptyState`, `Alert`, `Divider`, `Sidebar` |
| Код | `CodeEditor` (monaco, `React.lazy`), `JsonExplorer`, `JSONFormatter` |
| Текст/ссылки | `Text`, `TextLink` (только `href` наружу), `RenderUserContentAsHTML` для markdown notes |

Не используем: `Link`, `LinkButton`, `PageToolbar` (router v5), `InteractiveTable` (react-table v7), `Form`,
`LegacyForms`, `InputControl`, `HorizontalGroup`, `VerticalGroup`,
`Segment*` (query-editor специфика), `DataSourceHttpSettings` и прочие
Grafana-плагин-ориентированные компоненты.

Своё, что точно пишем: `AppShell` (topnav + контент), `PageHeader`
(GitHub-style заголовок с табами и actions), `AppLink` (router `Link` в стилях
`TextLink`), `StatusIcon`/`StatusBadge` рана, `PhaseTimeline`, `RunProgress`,
`TopologyView`, `SchemaForm` (generic schemapb-рендерер), `LogView`
(виртуализированный tail на `react-virtual`), `Toast` (sonner в теме), `KeyValueList`
(sidebar метаданных), `DiffView`.

## 6. Роутинг и URL (TanStack Router)

- File-based routes в `src/routes/`, `routeTree.gen.ts` генерирует
  `@tanstack/router-plugin`. `createRouter({ routeTree, context: { queryClient },
  defaultPreload: 'intent' })`. Ошибки — `errorComponent` на layout-маршруте
  (`ErrorBoundary` из `@grafana/ui` внутри), `notFoundComponent` один.
- Навигация только типизированная: `<Link to="/t/$slug/runs/$id" params search>`
  через свой `AppLink`, `useNavigate()`; строковые URL руками — нет.
- Тенант в пути: `/t/:slug/...` — зеркало API `/api/v1/t/{slug}/...`.
  Корень `/` → редирект на `default_tenant` из `/me` или на создание тенанта.
- **URL — источник правды для фильтров, сортировки, курсора, активной
  вкладки, выбранного диапазона.** Каждый list/detail-маршрут объявляет
  `validateSearch: z.object({...}).default/.catch` — типизированный
  `Route.useSearch()`, запись через `navigate({ search: prev => ({...prev,
  page: 2}) })`. Дефолты стрипаются из URL (`stripSearchParams`), общие
  ключи (`range`) переживают переходы через `retainSearchParams`. Никаких
  фильтров в React-state, которые теряются на F5 или при копировании ссылки.
- `loader` маршрута = `context.queryClient.ensureQueryData(queries.runs.list(
  slug, search))` — данные в кэше к моменту рендера, компонент читает
  `useSuspenseQuery` тем же ключом. Loader не заменяет Query, он его греет.
- Карта маршрутов (следует §16.12; в файлах — `$slug`, `$id`):

```
/                                  → гостю — сайт, вошедшему — welcome / тенант
/land, /how                        → переход на сайт проекта
/leaderboard[?test&period&origin&rank] → публичный рейтинг тестов (тест, период, происхождение железа — в URL, тёмный)
/embed/leaderboard[?theme&test&period&origin&rank&limit&filters&bg] → виджет рейтинга для iframe (без шапки), протокол — §6a
/t/:slug                           → Dashboard (GET /t/{slug}/dashboard)
/t/:slug/launch[?source&q]          → выбор запуска из пресетов, примеров или тестов
/t/:slug/runs[?filters]            → RunList (+facets)
/t/:slug/runs/:id[/overview|results|events|logs|metrics|grafana|artifacts|spec]
/t/:slug/compare?runs=a,b,…        → Compare
/t/:slug/tests[?q&page]             → Tests: название, адрес, версия, число прогонов; «Запустить» и «Копировать» в строке
/t/:slug/tests/:owner/:name[?tab&version] → страница теста: обзор (параметры, шаги, что измеряет, из чего собран), пресеты, прогоны
/t/:slug/packs[?q]                  → Packages: из чего собирают тесты
/t/:slug/packs/:owner/:name/:version → страница пакета: что это, версии, зависимости
/t/:slug/(tests|packs)/edit?owner&name&version → один редактор для тестов и пакетов (`PackEditorPage`)
/t/:slug/presets[?q]                → Presets: сохранённые тесты с входами (список, `/new`, `/$id` — форма, проверка запуска, Run)
/t/:slug/matrices[?q&view]               → Matrices: пресеты × значения входов (список, `/new`, `/$id` — форма и ячейки)
/t/:slug/matrix-runs/:id[?state]    → один запуск матрицы с фильтром по исходу
/t/:slug/stands[?q]                 → Stands: списки стендов и `/stands/:id` — факты, машины, действия
/t/:slug/queries[?…]                → Queries: конструктор вопроса (величина, окно, группировки, фильтры), ответ, сохранённые
/t/:slug/schedules[/:id]
/t/:slug/rating
/t/:slug/shares
/t/:slug/settings/(general|members|providers|quotas|webhooks|tokens|audit)
/me/(profile|tokens|security|invites)
/login · /register · /verify · /recovery · /auth/error   → вход (bare, публичные)
/admin/(status|tenants|users|runs|settings|audit)
/examples[?use&pack]                → галерея примеров (сохранить как пресет / запустить — тенант выбирается в окне)
/s/:token                          → публичный lab-report (без auth, без AppShell)
```

## 6a. Эмбеды для сайта (`/embed/*`)

Сайт (stroppy.io, репо `stroppy-io.github.io`) встраивает облако через
`<iframe>` и сам читает публичный рейтинг из браузера.

- **CORS** только для `/api/v1/public/*`: GET/HEAD (+ preflight OPTIONS), без
  credentials, для origin'ов из `http.public_cors_origins`
  (`STROPPY_HTTP_PUBLIC_CORS_ORIGINS`, по умолчанию `https://stroppy.io`;
  dev-стенд добавляет `http://localhost:3000` и `http://127.0.0.1:3000`).
  Остальной API этим origin'ам закрыт; `http.cors_origins` (Vite dev) — отдельный
  список на весь API. Тот же список приходит фронту в `PublicConfig.embed_origins`.
- **`/embed/leaderboard`, параметры URL:**

  | Параметр | Значение |
  |---|---|
  | `theme` | `dark` (по умолчанию) или `light`; с `bg=transparent` — тема страницы-хозяина, иначе текст сливается с её фоном |
  | `filters` | `1` — вся доска (`PackLeaderboard`) с её фильтрами; без него — компактный виджет |
  | `test`, `period`, `origin`, `rank` | что показать — как на `/leaderboard`; без `test` — первый тест рейтинга за период |
  | `limit` | число строк, только компактный виджет (1–50, по умолчанию 10) |
  | `bg` | `transparent` — без своего фона, просвечивает страница; у `<iframe>` должен быть `style="color-scheme: normal"` (иначе браузер подкладывает непрозрачный фон под фрейм с другой цветовой схемой) |

  С `filters=1` фильтры живут в URL фрейма (`replace`). Доска (та же на
  `/leaderboard` и в рейтинге тенанта): тест → происхождение железа → период;
  строки и подвал открывают облако в новой вкладке. Данные доски —
  `/api/v1/public/tests/rated` (список тестов), `/public/tests/rating` (строки),
  `/public/tests/texts` (слова релиза на языке читателя); 404
  `public_rating_not_found` — установка держит рейтинг выключенным, доска
  пишет об этом plainly. Выпадающие меню рендерятся в
  `#grafana-portal-container` внутри корня эмбеда.
- **postMessage** (`hooks/useEmbedBridge.ts`), для обоих вариантов:

  | Направление | Сообщение |
  |---|---|
  | эмбед → страница | `{type: 'stroppy-embed:ready'}` — один раз, когда данные отрисованы (или пришла ошибка) |
  | эмбед → страница | `{type: 'stroppy-embed:height', height: <int px>}` — `ResizeObserver` на корне, только при изменении, округлено вверх |
  | страница → эмбед | `{type: 'stroppy-embed:theme', theme: 'dark' \| 'light'}` — сменить тему без перезагрузки |

  Навигация из фрейма за пределы `/embed/*` (строка, ссылка, что угодно) не
  уходит во фрейм: строки и ссылки открывают облако в новой вкладке сами,
  за ними стоит `useEmbedNavigationGuard` (блокер роутера). Поэтому переходы
  в общих компонентах идут через роутер, не через `history.pushState`.
  На публичных страницах (`isPublicPath`) 401 не уводит на вход.

  Эмбед шлёт с `targetOrigin '*'` (данные публичные). Команды принимает
  только от `window.parent` с origin из `embed_origins`, остальное игнорирует.
  У корня эмбеда нет `min-height: 100vh`: высоту задаёт содержимое, иначе она
  зацикливается с авто-высотой фрейма.

  Пример на странице сайта:

  ```html
  <iframe id="rating" src="https://cloud.stroppy.io/embed/leaderboard?filters=1&bg=transparent"
          style="width:100%;border:0;color-scheme:normal" loading="lazy"></iframe>
  <script>
    const frame = document.getElementById('rating')
    addEventListener('message', (e) => {
      if (e.source !== frame.contentWindow) return
      if (e.data?.type === 'stroppy-embed:height') frame.style.height = e.data.height + 'px'
    })
    // при смене темы сайта:
    frame.contentWindow.postMessage({ type: 'stroppy-embed:theme', theme: 'light' }, 'https://cloud.stroppy.io')
  </script>
  ```

## 7. Данные: OpenAPI + react-query

- Типы — `api/schema.d.ts` (`make generate-ts`). Клиент — `openapi-fetch`
  `createClient<paths>({ baseUrl: '' })` в `api/client.ts` с middleware:
  `Authorization: Bearer` из `lib/auth.ts`, `Idempotency-Key` на `:launch`/
  `POST runs`/`POST suite-runs`, сериализация тела через `stringifyRequest`
  (bigint-safe), парсинг `application/problem+json` в `ApiError{status,
  code, title, detail, validation?}`.
- Списки — `{ data[], meta{ next_cursor, has_more } }`; `useInfiniteQuery`
  с `getNextPageParam = meta.next_cursor`. Фасеты — отдельный запрос `:facets`.
- `api/queries/<resource>.ts`: фабрика ключей `[ 't', slug, 'runs', 'list',
  filters ]` + `queryOptions(...)` + мутации с инвалидацией по префиксу.
  Ключ **всегда** начинается с `['t', slug]` (или `['me']`, `['admin']`,
  `['catalog']`) — смена тенанта = чистый срез кэша.
- Каталог (`/catalog/*`, схемы schemapb) — `staleTime: Infinity`,
  инвалидация по `X-Stroppy-Version`.
- Ошибки: `ApiError` → `Alert` в месте запроса (list/detail) или тост для
  мутаций; 401 → сброс auth; 403 → страница «нет доступа»; `validation` →
  в форму (см. §9).
- Optimistic UI не делаем без запроса; `favorite` — единственное
  исключение (toggle с откатом).

## 8. Realtime: один WS

- `api/ws.ts` — один сокет на вкладку к `/api/v1/ws?token=…` (браузер не
  умеет заголовок). Фреймы `{type, topic, sub_id, cursor?, payload}`;
  клиент → `subscribe|unsubscribe|ping`, сервер → `ack|event|error|pong`.
  **Правда — код сервера** (`internal/transport/ws`, `internal/api/streams.go`),
  `openapi/README.md` частично устарел (`ready/dropped/closed`, auth первым
  сообщением там описаны, в коде нет).
- Топики: `run.overview/{id}`, `run/{id}`, `run.tree/{id}`, `run.events/{id}`,
  `run.logs/{id}`, `tenant.runs/{slug}`.
  `agent.pty/{run}/{machine}` открывает двустороннюю оболочку из топологии
  для участника тенанта и выше, пока машина живого или сохранённого стенда
  доступна. Для пакета сервер выбирает фактически наблюдавшегося агента.
  До отправки `closed` сервер удаляет подписку; ввод после `closed`
  получает `shell_not_found`.
- Хук `useTopic(topic, { cursor, enabled })` → пишет в react-query
  (`setQueryData` по тому же ключу, что и REST-запрос), поэтому компонент
  читает **один** `useQuery`, не зная про WS. Частые события `run.logs` батчатся `useBatchedCallback` (pacer, `wait: 100`) в один
  `setQueryData`. Реконнект с backoff, resume по `cursor`, при
  недоступности WS — `refetchInterval` (polling fallback остаётся).
- Подписка живёт, пока смонтирован потребитель; терминальный статус рана
  → отписка.

## 9. Формы: TanStack Form + zod + grafana Field

Каждая форма — `useForm` из `@tanstack/react-form` + zod (Standard Schema)
+ grafana `Field` + `form.Field`. Никаких per-field `useState`.

- `defaultValues` для каждого поля (не `undefined`); тип формы выводится из
  `defaultValues`/`z.infer`; zod-схема экспортируется и лежит рядом с формой
  (в `useMemo(() => …, [t])` из-за локализованных сообщений).
- Один `form.Field name="…"` на поле; `<Field label invalid={isInvalid}
  error={errors[0]} htmlFor={field.name}>` + контрол с `id={field.name}`,
  `value={field.state.value}`, `onBlur={field.handleBlur}`,
  `onChange={e => field.handleChange(...)}`, `aria-invalid`.
- **Сервер — источник правды.** Лимиты/enum в zod зеркалят OpenAPI
  (`minLength`, `pattern`, `enum` из `schema.d.ts`), с комментарием-ссылкой
  на поле. Доменная валидация (`fits/suggested`, требования к железу,
  schemapb) — **только** сервером через `:validate`/`:preview`: поле или
  форма объявляет `validators.onChangeAsync` с `asyncDebounceMs: 400`,
  ответ мапится на поля по `path`. Клиент правила не дублирует.
- Тайминг «reward early, punish late» — один на все формы: `...REWARD_EARLY`
  (`helpers/form.ts`) в `useForm`. Схема `onDynamic` проверяет поле на
  потере фокуса до первого сабмита и на каждом изменении после; поле, у
  которого уже висит ошибка, перепроверяется прямо при вводе — иначе ошибка
  исчезала бы на blur от клика по кнопке, форма сжималась под курсором и
  клик терялся. `onChangeAsync` — только после валидного формата
  (`fieldApi.parseValueWithSchema` первым шагом).
- Серверные ошибки при submit → `form.setErrorMap({ onServer: { fields:
  { [path]: message }, form: rootMessage } })` из `ApiError.validation.
  issues[]{path, code, severity, suggested}`; неатрибутируемое — в `form`,
  рендерится у кнопки. Ввод при отказе не теряется.
- Submit не дизейблится за невалидность — `form.handleSubmit()` показывает
  ошибки, а `REWARD_EARLY.onSubmitInvalid` фокусирует первое по странице
  невалидное поле (контрол несёт `id={field.name}`).
- Разбор вставленного документа — значение, не исключение
  (`readPresetDocument`: пусто, синтаксис, форма): исключение внутри
  проверки схемы роняет валидацию формы молча. Дизейбл — только
  `form.state.isSubmitting` (через `form.Subscribe`).
- Успех виден: переход/закрытие/тост.
- Конец формы — `components/FormActions`: ошибка сервера без поля, затем
  кнопки. Отправка — primary (или `destructive`) на внешнем краю ряда: на
  странице первой слева, в диалоге и выезжающей панели (`end`, через
  `Modal.ButtonRow`) последней справа. «Отмена» — `onCancel`, secondary
  outline, как у диалогов Grafana. Во время отправки кнопка показывает
  спиннер и сохраняет подпись: текст «Сохраняю…» не подставляется.
  Состояние отправки читается подпиской `form.Subscribe`, не
  `form.state` в теле компонента. Редакторы сущностей (пресет, матрица)
  держат «Сохранить» и «Запустить» в шапке страницы.
- Длинная форма делится на `components/FormSection` в порядке работы
  человека: что запускается, параметры, когда, имя последним. Свёрнутая
  секция показывает в заголовке текущее значение. Подпись поля, которая
  повторяет заголовок секции, не ставится — у поля остаётся `aria-label`.
- Интервал между полями даёт сам `Field` (нижний отступ): колонка полей —
  `Stack direction="column" gap={0}` или блок без `gap`. `gap` поверх
  `Field` удваивает расстояние. Текст перед полями — в `Box marginBottom`.
  Короткие связанные поля стоят в одной строке (адрес и пользователь ssh).
  Флажок, который уточняет поле, стоит сразу под ним (`Checkbox` с
  `description`), не отдельным переключателем.
- `SchemaForm`: контролы заполняют колонку сетки (без фиксированной ширины),
  группы — `FormSection level="h4"`, свёрнутая группа называет число
  изменённых входов; набор вариантов — флажки сеткой; дискриминатор
  варианта подписан полем, не своим ключом. «Изменено» считается от
  `defaults` — того, с чего форма начинается (входы теста, сохранённые
  настройки профиля), а не от умолчаний схемы.
- Схема и значения с сервера проходят границу один раз: `parseSchema` и
  `asValues` из `components/schema/engine`; дальше код верит типам, без
  `as`.
- Загрузка — `components/Skeleton` (`PageSkeleton` страницы,
  `ContentSkeleton` блока, `SkeletonLine` строки таблицы) в форме того,
  что придёт, а не текст «Загрузка…».
- Колонки таблицы в `useMemo` получают действия строки через
  `useStableCallback`: колонки не пересобираются, действие видит состояние
  текущего рендера (идущая мутация гасит пункт меню).
- Вход и его значение в подписи (рейтинг, ячейка матрицы, пресет, пример)
  называются словами теста: `inputSummary(..., word)` и `inputEntries(…, word)`
  со словами из `hooks/useTestWords.ts` (`useInputWords`), ключ — только
  когда слов нет. Шаг живого прогона — `useStepWords`.
- Плитка-счётчик открывает список ровно тех прогонов, что посчитаны
  (статус и окно в параметрах ссылки).
- Многошаговый диалог: выбор на шаге, который им исчерпывается (облако
  провайдера), сразу ведёт на следующий шаг.
- Поле с несколькими контролами или с простым содержимым оборачивается в
  `components/Controls`: `Field` клонирует ребёнка с `invalid`, и голый
  `<div>` получил бы его атрибутом DOM. Так же `SchemaForm` оборачивает
  варианты, списки, наборы флажков и значения только для чтения.
- Нормализация: `.trim()` везде; name-подобные схлопывают пробелы; id-подобные
  (slug) нормализуются до валидации — в `listeners.onBlur`/`transform`.
- Массивы — `form.Field mode="array"` с `pushValue/removeValue`, ключ —
  стабильный id элемента, не индекс.
- Текст ошибки — что не так и как исправить, с примером. Не «Invalid».
- Общий валидатор переиспользуемого поля (slug, cron, cidr) — один модуль в
  `helpers/validators/`, импортируется формами.

**schemapb-формы** (`x-schema` в OpenAPI: params БД, конфиги ПО, сегменты
workload, провайдеры, sizes): generic-рендерер `components/schema/SchemaForm`
поверх protoJSON-схемы из `/catalog/schemas/{id}` (TS-типы уже в
`src/schemas/`). Виджет по типу поля → grafana-контрол; `FieldActive`/
`ChoiceOptions`/`ListCount` считаются нативным TS-движком; custom-виджеты
по `schema id/path` (топология-превью, сегменты). Значение хранится
целиком, отправляется `stringifyRequest`. Валидация — `:validate` на
сервере через `validators.onChangeAsync` формы (debounce 400 мс),
результат подсвечивает поля по `path`.

## 10. i18n

- i18next, локали `src/locales/{ru,en}/*.json`, `keySeparator: '.'`.
  Ключи по областям: `common.*`, `nav.*`, `runs.*`, `library.*`, `suites.*`,
  `settings.*`, `admin.*`, `public.*`.
- Ни одного захардкоженного пользовательского литерала. Оба языка в одном
  изменении, одинаковая структура ключей; русские plurals `_few/_many`.
- Переводимо: JSX-текст, `placeholder`, `title`, `aria-label`, тултипы,
  тосты, ошибки zod (схема в `useMemo(() => …, [t])`). Не переводимо:
  `console.*`, enum/API-имена, URL, id, имена БД/провайдеров.
- Диагностики редактора пакетов приходят с кодом проверки и параметрами
  (LSP `data`), не с текстом: сообщение строится в `ide/checks.ts` из
  `packs.checks.<code>` (en и ru) до того, как Monaco его увидит
  (middleware `handleDiagnostics` в `ide/lsp.ts`); за текстом идёт деталь
  самого инструмента (ошибка парсера, вывод теста). Документация ABI
  (hover, completion) — английские строки дескрипторов, не переводится.
- Внутренние строки `@grafana/ui`/`@grafana/data` (TimeRangePicker,
  RefreshPicker, Select/Combobox, Modal, Pagination, ConfirmModal…) идут через
  `@grafana/i18n` в **тот же** экземпляр i18next: ключи Grafana — полные пути в
  дефолтном namespace (`grafana-ui.select.placeholder`,
  `time-picker.range-content.from-input`). Английский — дефолты из кода
  Grafana; русский — `locales/grafana/ru.json`, генерируется
  `node scripts/gen-grafana-ru.mjs` из официального ru-RU `grafana.json` той же
  версии по ключам, которые реально вызывает dist, + `ru.overrides.json`
  (пробелы Crowdin и наши формулировки). После апгрейда `@grafana/ui` —
  перегенерировать; скрипт падает, если ключ остался без перевода.
  `lib/i18n.ts` вызывает `initPluginTranslations('translation')`, иначе `t`
  Grafana не привязан (в dev бросает). Смена языка ремонтирует дерево роутера
  (`App.tsx`, `key={i18n.language}`): Grafana читает строки без подписки и
  мемоизирует части пикеров. Не переводятся (захардкожены в Grafana):
  «Browser Time»/«Default» в TimeZonePicker, дефолтный `loadingMessage` Select.
  Проверка — `src/lib/i18n.test.ts`.

## 11. Авторизация: Kratos (локальный JWT) + dev-режим

- Сервер в kratos-режиме (прод/compose) проверяет Bearer-JWT **локально**
  (`deployments/kratos/`). Статические bearer'ы (`STROPPY_DEV_USERS=…`) —
  это dev-режим установки без Kratos (тесты, локальный запуск без Kratos):
  токен — единственный способ входа. Вместе с Kratos сервер не стартует
  (ошибка называет `STROPPY_DEV_USERS` и настройки Kratos): статический
  токен рядом с настоящим входом — чёрный ход; dev-режим локален по
  определению — не-loopback слушатель тоже отказ. Режим решает одна функция
  сервера (`resolveAuthMode`): прокси, верификатор и
  `GET /api/v1/public/config` (`auth{mode: kratos|dev, kratos{public_url}}`)
  не расходятся. Стенд — только Kratos: `make stand-seed` создаёт
  идентичность `dev@stroppy.local` (владелец `acme`, платформенный админ),
  вход — через форму Kratos.
- SPA: `lib/auth.ts` — единственный модуль, знающий про токены и Kratos.
  Kratos на том же origin под `/v1` (прокси сервера); все self-service
  flow'ы — browser-флоу с `Accept: application/json` (`getFlow(kind, id?)`,
  `submitFlow`): cookie-сессия Kratos → JWT через
  `/v1/sessions/whoami?tokenize_as=stroppy` (TTL 10м); `getAccessToken()` —
  Bearer для API и `?token=` для WS, рефреш тихий. Экраны —
  `components/auth/` (`/login`, `/register`, `/verify`, `/recovery`,
  `/auth/error`, bare, публичные префиксы гейта) и `components/me/SecurityPage`
  (`/me/security`: почта, смена пароля; сюда же приходит восстановление).
  Карта flow → экран — `deployments/kratos/README.md`. Гейт — `beforeLoad`
  корневого роута: без сессии в kratos-режиме → `/login?next=…`. 401 из API →
  `notifyAuthLost()`: сброс кэша + `/login`.
- Ошибки Kratos — только через `components/auth/kratos-errors.ts`:
  `applyKratosErrors(form, e, t, { '<kratos node>': '<поле формы>' })`
  кладёт сообщение под поле, остальное — в ошибку формы; тексты по
  числовому `id` сообщения (`auth.kratos.<id>`, значения из `context`), по
  `error.id` (`auth.kratosError.<id>`). Английский текст Kratos — только
  fallback неизвестного id. Формы входа, как все формы, — `revalidateLogic`.
- Неподтверждённая почта: баннер `app/VerifyEmailBanner` в каркасе
  (claim `email_verified` JWT).
- Dev-режим: страница логина превращается в поле ввода статического токена.
  Роли (`owner|admin|member|viewer`) читаются из `/me.tenants[].role` и
  скрывают/дизейблят действия (`useCan(action)`).
- `Me.email` отсутствует, пока адрес не подтверждён в Kratos; инвайты и
  админство матчатся сервером только по verified email.

## 11a. Первый вход и обучение

- `/` ведёт на `/welcome` (bare), пока `Me.onboarding.welcome_done` ложно.
  Три ветки: почта не подтверждена (приглашение применится после
  подтверждения), уже в тенанте (по приглашению) — «перейти», ничего нет —
  «создать тенант» и `PublicConfig.demo_report_url`, если он задан. Ниже —
  карта понятий (`components/onboarding/ConceptMap`), она же открывается из
  меню пользователя.
- Тур по интерфейсу — `components/onboarding/tour.tsx` на driver.js,
  оформление переопределено токенами темы. Шаги цепляются к `data-tour`
  (пункты сайдбара `nav-<id>`, `search`, `tenant`, `user-menu`); шаг без
  якоря выпадает. Стартует сам один раз в тенанте после приветствия,
  повторно — «Пройти обучение» в меню; завершение пишет `tour_done`.
- Дашборд: чек-лист первого прогона (`components/dashboard/Onboarding`) —
  тенант → провайдер (с инструкцией по ключам YC/AWS) → тест → запуск →
  результаты; шаги отмечаются по данным тенанта, «Скрыть» пишет
  `checklist_hidden`. Пустые списки объясняют раздел (`onboarding.empty.*`).
- Состояние — на сервере (`Me.onboarding`, `PATCH /me {onboarding}` сливает
  флаги), хук `hooks/useOnboarding`.

## 12. Живой ран (Run detail) — ядро продукта

Вкладки: `Overview` (фазы + прогресс + компоненты/машины + sidebar:
снапшот (профиль провайдера, keep), provider, rating, labels, notes), `Events` (таймлайн
`RunEvent`), `Logs` (типизированные фильтры role/machine/container/stream/
phase/search, `wrap=true` и `tail=false` в URL; WS tail, `:raw` LogsQL в
advanced; контейнер — сервис стенда или джоб пакета `ctx.container` с именем
`<машина>-ctx-<n>`: строки джоба сервер узнаёт по атрибуту `job`,
`internal/domain/observe/identity.go`), `Metrics` (записанные серии прогона, `TimeSeries` на `DataFrame`;
дополнительный запрос PromQL), `Grafana`
(iframe через same-origin relay `/grafana`, сессия `POST grafana-session`),
`Artifacts`, `Spec` (RunSpec read-only, `CodeEditor` YAML/JSON + diff со
снапшотом). Действия в header: cancel / rerun / clone / share / keep extend-release / favorite / delete (по роли).

Overview — единственный экран, который обязан быть «живым» с первой
секунды: `run.overview` + `run` через WS, `source: live|persisted|synthetic`
и `degraded_reasons` показываются явно. Если Graphene сообщает повтор
activity, пакетный обзор показывает платформенный таймлайн фаз с номером
наблюдавшейся попытки, отдельно от шагов Starlark. Завершение без номера
не стирает уже наблюдавшуюся попытку. В таймлайне у шага со временем начала
есть ссылки на логи и метрики за его интервал (`from`/`to` в URL). У текущей
попытки верхняя граница — `now`; предыдущий финиш не используется. Без
достоверных границ ссылки нет. У мгновенно завершившегося шага нет
непустого окна, поэтому ссылки на его интервал тоже нет. Список, шапка,
дашборд и ячейка матрицы
используют `stageText` для текущего пакетного шага. Измеренный `pack_step.ratio`
имеет приоритет над часами старой нагрузки; если замера нет, остаётся время
по плану, а на дашборде не появляется выдуманный процент шага. Часы шага
отсчитывают активное время: во время паузы таймер заморожен, после неё
продолжается с остатка. Перерасход считается без паузы, только если тест
объявил ожидаемое время. Карточки
живых и недавних пакетных прогонов показывают `pages.tile` теста, не
фиксированный набор `subject/workload/result` из таблицы. `tile` и `row`
имеют отдельные ключи кэша. Ссылка на прогон находится в названии, не
вокруг виджета пакета. Компактный рендер показывает первую вкладку без
переключателя; полный рендер сохраняет выбор в URL.

Число в плитке метрик (`components/metrics/StatValue.tsx`, Grafana `BigValue`)
показывает итог, если он записан, иначе последний замер выбранного интервала.
Среднее и максимум остаются отдельными подписями. Отсутствующее значение
не подменяется нулём или предыдущим замером; формат и цвет задаёт поле Grafana.

Прогон пакета (`Run.pack`) показывает свои страницы через серверный рендер
(`components/runs/detail/PackRunPage.tsx`): вкладка «Результаты» —
`pages.results` в окне, общем с телеметрией (`from`/`to`/`refresh` в URL,
выбор вкладок страницы — `pageTabs`); «Обзор» — `pages.overview`, под ним
таймлайн шагов и фаз (`PackRunTimeline`, `GET …/timeline`); сайдбар —
`pages.sidebar` над полями ядра. Панели старого отчёта workload для такого
прогона скрыты. Пакетный сайдбар не выводит поля базы, топологии, нагрузки,
сегментов, протокола и старых размеров: над общими фактами отображается
только содержание `pages.sidebar`. Шаг с наблюдаемыми границами ведёт на логи и метрики своего
окна; на «Обзоре» и «Результатах» кнопка ставит это окно в URL. `checks`
рисует вердикт сервера (`ok` отсутствует — «не определено»), клиент CEL не
считает. `file_link` находит артефакт по имени `<id прогона>-file-<ключ>`,
которое интерпретатор даёт сохранённому файлу (`ctx.save`, `spec.ArtifactName`; при
нескольких повторах шага — `-<имя повтора>` после ключа, берётся последний):
`packRunFiles(id, artifacts)` в `pack-pages/run-links.ts` не принимает запись другого
прогона. ID берётся из списка артефактов прогона, не из имени, выбранного пакетом.

**«Спека» пакетного прогона** читает `Run.pack_spec`: входы без секретов,
план стенда на момент постановки в очередь, привязки ролей к стендам и
ключи внешних ресурсов. Адреса и секреты внешних ресурсов не выходят в API.
Если план не был сохранён, вкладка не подменяет его текущей декларацией.

**Вкладка «Трасса»** (`components/runs/trace/RunTraceTab.tsx`) рисует прогон
как Grafana: панель `PanelChrome` на каждый трейс, `Stat` длительности,
числа спанов и ошибок, полоса фаз и водопад строк (`SpanRowView`, своя
кнопка `<button type="button" aria-expanded>`), деталь спана — `KeyValueList`
со ссылками на логи и метрики за его окно. Модель и ось — `trace-model.ts`.
Вкладка живёт в общем окне телеметрии (`from`/`to`/`refresh`).
Фильтры `status`, `role` (`graphene.role`), `agent` (`graphene.agent`) и
поиск в URL должны совпасть на одном спане. Для пакетного прогона `step`
оставляет спаны, начавшиеся в одном из сохранённых окон указанного шага.
Водопад показывает найденный трейс целиком, сохраняя связи между спанами.
Наблюдавшиеся шаги пакета выводятся отдельной дорожкой на той же оси, что
фазы и спаны. В детали спана позиция `file:line:column` берётся только из его
`source_position`, которую сервер читает из трёх атрибутов OpenTelemetry.
Абсолютный или неполный адрес не показывается. Позиция не вычисляется по
времени соседних событий. Вышедшие из окна границы обрезаются; отсутствующий
конец шага закрытого прогона не додумывается.

**Машины прогона** (таблица машин обзора, деталь машины в топологии)
показывают vCPU и RAM, платформу, модель CPU и измеренный класс: пока
прогон идёт — заказанное из снимка, после итога — факты агента и
калибровки (`machineHardware` в `internal/api/runs.go`, поля
`RunOverview.machines`). Неизвестное — прочерк, не класс линейки.

**Топология прогона** (`components/runs/topology`) — инженерный чертёж
стенда: что стоит на каждой машине и кто к кому ходит.

- `model.ts` собирает роли, компоненты и связи из плана прогона
  (`Run.pack_spec.topology`), а у прогона без компонентов в плане — из
  `RunOverview`. Состояния (`statesOf`) — только живые: записи Graphene
  (`run.tree`, метки `machine` и `service`), машины и связь с агентом из
  `run.overview`. План за развёрнутое не выдаётся: чего ещё нет, то ждёт.
- Связи идут между компонентами, не между машинами. Одна к одной — линия с
  подписью; если экземпляров несколько, все сходятся в одну именованную
  шину. Экспортёр стоит под тем, что он читает; node-exporter и агент —
  внизу каждой машины. Диск — строка в шапке машины.
- Путь метрик виден сразу: источник → агент → Graphene → Victoria.
- `layout.ts` раскладывает схему через ELK в воркере (`elk.ts`): приход
  состояний её не перекладывает. Ничего не перетаскивается.
- `software.ts` красит, не зная продуктов: один образ — один цвет, цвета
  выдаются в порядке, в котором запрос доходит от нагрузки. Зелёный,
  жёлтый и красный — только состояния. На карточке только имя, порт и тег
  образа; слово о состоянии появляется, когда оно не «работает».
- Роли раскрыты до каждой машины; стенд больше 12 машин открывается
  свёрнутым. Детали выбранного — панель рядом со схемой.

Если путей для проверки не было, обзор не показывает успешную связность.

**Список прогонов тенанта** (`components/runs/RunListPage.tsx`) — три
общих столбца, одинаковых для любого теста: Run, Setup, Results
(`components/runs/list/RunListCells.tsx`). Тест колонок не объявляет: он
называет систему (`system`), вид входа (`facet`) и итог (`score`)
(`docs/packs.md`), остальное рисует платформа. Строки приходят целиком
одним запросом: `GET /runs?cards=<язык>` кладёт в каждый прогон `card`
(название теста, чипы, шаги, итог, ряд, прошлый прогон, сбой). Второго
запроса у таблицы нет, и добавлять его нельзя. Обновление по WS карточки не
несёт: строка держит прежнюю до следующего чтения списка. Модель —
`helpers/run-card.ts` (дельта, стадии, машины), чистая, с тестами.
Каждая ячейка — строка-заголовок высотой `HEAD_LINE` и подписанные строки
под ней (`dl`, подписи по содержимому), `DataTable rowAlign="top"` ставит
галочку и меню строки на заголовок. Run: статус и название теста одной
строкой (своего имени у прогона нет, есть заметка), кто запустил с
аватаркой, начало (дата, если не сегодня),
длительность («… so far» у живого), кто и откуда запустил (пресет и
расписание — ссылки), очередь, полоса стадий живого прогона
(`ProgressLine`, полное название шага словами теста и его процент) и причина
сбоя (`failure` карточки). Setup: тест — ссылка на его страницу, система — какая
конфигурация проверялась (первый чип — имя системы с версией, синий; дальше
только включённые опции, количества узлов — в строке стенда; остальные чипы приглушённые
`tokens.series` по порядку объявления, без цветов статуса), нагрузка —
чипы `scale` (фиолетовые) и `workload`, стенд — ссылка и строка машин
(«N machines · X vCPU · Y GB», роли, после трёх — «+N roles»). Results:
итог (`score`) с дельтой к прошлому сравнимому прогону (ссылка на
сравнение, «≈ previous» в пределах 1 %), ряд итога спарклайном, алерты,
число величин и ссылки на метрики, логи, отчёт. Пустые состояния — словами
(«No results yet: …»), не прочерком и не «none». Ширины — доли 28 : 44 : 28
с минимумом и потолком (`maxWidth`, `DataTable/fit.ts`): на широком экране
таблица перестаёт расти, а не разносит столбцы.

**Список прогонов админки и строки матрицы.** Ячейки пакетного прогона — `pages.row` его
закреплённого теста: сервер отдаёт поверхность списка пакетами до 100
прогонов (`POST /runs:render`, для списка админки — `POST /admin/runs:render`,
ручки `internal/api/run_pages.go`, `admin.go`), внутри пакета страница —
один раз на тест, ряды — отдельно на прогон. Хук `hooks/usePackRows.ts`
объединяет пакеты результата и принимает область чтения
(`{ slug }` или `'admin'`) и список прогонов. Ключ запроса называет каждый
прогон, поэтому другой состав строк — другой запрос, а при смене страницы
или фильтра список сначала перечитывает сам себя и только потом ячейки.
Пока нового ответа нет, показываются прежние ячейки (`packRowsShown`):
колонки списка не пропадают между обновлениями, когда появился новый прогон,
первый завершился или сменился фильтр. Другой тенант начинается без ячеек
предыдущего. `helpers/pack-rows.ts` считает
из ответа колонки (`packRowKeys`, заголовок `columns.<ключ>`) и ячейку
(`packCell`). `components/pack-pages/PackRunCell`
рисует ячейку в компактном режиме (`RenderedPackPage compact`): `grid` —
одна строка, `stat` — подпись над значением, `sparkline` — одна линия
(`MetricSparkline`, 112×28) без подписи, её значение несёт `title`; ряд
величины с `series = metric(...)` сервер называет именем и единицей
величины. Линия без своего цвета рисуется основным цветом темы. Подпись
строки — причина отказа или операция
стенда; операция стенда в работе показывает
операцию и фазу, без полосы фаз и процента. Список и
админка не добавляют фиксированные колонки базы, нагрузки и метрик, даже
если в ответе есть старый прогон. Платформенная колонка провайдера показывает профиль, тип и
заказанные машины ролей (vCPU и RAM) из плана только для создаваемых машин. «Открыть
тест» ведёт на страницу теста.
«Сравнить с предыдущим» просит один более старый прогон (`created_before`,
сортировка `created_at desc`) того же теста (`test`).
Продление и освобождение доступны только для сохранённого стенда.
Снимок показывает запрошенный срок хранения (`snapshot.keep`), а шапка —
фактический срок сохранённого стенда (`keep_until`). Продление задаёт срок
от текущего момента. Освобождение требует подтверждения из списка и из шапки.
«Повторить с настройками» меняет заметку и срок хранения. Существующий стенд выбирают через явную привязку роли пакета, а не через
режим повтора. Форма не
показывает и не отправляет поля старого пути, которые пакетный API отклоняет.
Адрес списка прогонов принимает сортировку по величине
`sort=measure:<ключ>` (сервер — `sort=measure&measure=<ключ>`,
`components/runs/run-list-search.ts`). Админский список без фильтра по
статусу показывает и активные, и завершённые запуски. Подтверждение отмены
просит остановить запуск; тост сообщает о принятом запросе, а итог виден в
статусе строки.

**Страницы пакета по набору прогонов** (`POST /compare:render`,
`components/runs/compare/ComparePackPages.tsx`): страница `compare` каждого
закреплённого теста один раз, рядом — по прогону. `RenderedPackPage` с
пропом `compare` читает один общий набор рядов (`mergedBatch`): серия
каждого прогона названа тестом прогона (`compareLabels`, при
повторах — с номером), поэтому график накладывает ряды и различает их в
легенде. `stat` и `checks` в этом режиме — таблицы по прогонам
(`PackCompareTables`): значение с дельтой от базового (deadband и
`higher_is_better` из ответа сравнения; вердикт как на сервере —
`verdictOf`), проверка с вердиктом каждого прогона. Страница кладётся в
одну колонку. Модель — `pack-pages/compare-model.ts`, чистая и с тестами.


В завершённом пакетном прогоне сводка полного прогона берётся из `pages.row`,
а не из текущего окна. При ошибке и отмене таймлайн идёт перед виджетами.
Из меню машины на обзоре доступны логи и метрики с фильтром машины. В логах
`filters=true` открывает дополнительные фильтры; применённые всегда видны.
На метриках `chartsOnly=true` скрывает каталог при наличии графиков. В трассе
можно перейти к первому по времени спану с ошибкой. На спецификации хеш раскрывается отдельно.

**Сравнение пакетных прогонов** (`components/runs/compare/ComparePage.tsx`):
фильтр `changes=true` оставляет различия и пропуски в таблице величин.
Повторяющиеся имена различаются номером. Различия спецификации идут перед страницами пакетов.
Таблица величин с дельтой (`helpers/comparison.ts`, один знак после
запятой). В шапке прогона — только колонки, которые объявляет его
`pages.row`, в порядке объявления; нет обязательных ключей стенда или
нагрузки. Название величины — слова пакета (`measures.<ключ>`), а не каталог
старого пути. Дифф спецификации для пакетного прогона — секции `inputs`
(входы запуска без секретов, из снимка прогона) и `package` (закреплённый
тест и замыкание). Адрес страницы читает список через запятую
(`compare-search.ts`: `?runs=a,b` и массив роутера).

**Публикация пакетного прогона** — снимок на момент публикации.
Прогон, сравнение и запуск матрицы используют `components/ShareModal`:
абсолютный URL из ответа не дополняется origin повторно. Отчёт матрицы
читает статусы и величины из снимка её ячеек, без результатов приватной
базы сравнения. Данные пакетного снимка
(`SharedRun.pack`) собирает `internal/domain/packpages/report.go`: закреплённый тест,
входы без секретов, стенд, шаги и слова пакета на обоих языках приходят при
любом охвате, страница отчёта (`pages.report`) — только с охватом
`metrics` и `configs`. Публичная страница (`components/public/PackReport.tsx`)
показывает шапку (`ReportHero`: тест, входы, факт прогона — без плиток,
у снимка нет поля headline), вкладки «Результаты» (страница отчёта, без
ссылок в тенант), «Установки» (тест, файлы пакета, входы, машины) и
«Журнал» (`PackSteps`); проводника метрик и конфигов у такого отчёта нет.
Отчёт прогона старого пути (`SharedRun.pack` отсутствует) показывает, что
ещё верно: шапку, записанные серии проводником (`ReportExplorer`, только с
охватом `metrics`) и журнал (`ReportTimeline`); сегменты, результат и
конфиги ушли вместе с моделью. В окне публикации (`ShareModal
configs={false}`)
у пакетного прогона нет охвата с конфигами. Публикация сравнения хранит
типизированные поля пакета (`inputs.*`, `package.*`) и дельту величин.

**Пресеты** (`components/presets/`): сохранённый тест с входами, профилем
провайдера и связыванием. Адрес теста — имя и линия (`@v1` следует за
стабильными релизами) или точная версия (`TestPicker`); новый пресет
открывается уже с тестом по `?test=`. Форму входов даёт манифест релиза, к которому линия
разрешается сейчас (`useTestSource`: список тестов → версии → релиз →
словарь). `usePresetForm` держит форму на TanStack Form и тот же источник
теста через `useStore(form.baseStore)`: изменение поля перерисовывает само
поле, а не владельца формы, поэтому читать `form.state.values` в теле
компонента нельзя — только по подписке. Тело сравнивается с сохранённым
канонически (`sameWrite`, ключи отсортированы), поэтому «есть изменения» не
зависит от порядка ключей. Без изменений «Запустить» использует сохранённый пресет.
После правки доступны сохранение и отдельный запуск теста без записи пресета.
Форма пресета идёт секциями `components/FormSection` в порядке работы:
тест, входы, где запускается (профиль и ваши стенды), машины, имя и
описание. Секция «Машины» (`components/machines/MachinesEditor`, общая с
панелью запуска теста) читает роли стенда на текущих входах
(`POST /runs:roles`, запрос ждёт 400 мс и ключуется текстом тела) и даёт
каждой роли, которую не взял стенд, vCPU, RAM, платформу и размеры
дисков (пустой диск берёт нужду нагрузки, она — подсказка поля);
«Одна машина для всех ролей» заполняет все роли разом, диски ролей
сохраняются. Модель — `helpers/machine.ts` (`orderedRoles`,
`withMachine`, `withMachineForAll`, `missingMachines`, `machineShape`).
Пакет машин не называет: без машины роли запуск отказан
(`pack_machine_not_given`). «Срок прогона» (`run_timeout`, длительность
вида `36h`) — в секции «Где запускается» и в панели запуска теста;
пусто — срок инсталляции, выше её потолка — отказ `run_timeout_too_long`.
У сохранённого пресета все секции, кроме входов, свёрнуты, а в заголовке
видно их текущее значение. Пока тест сохранённого пресета читается, пресет
не считается изменённым: кнопки сохранения и отмены не появляются.
Проверка запуска начинается с вердикта («Можно запускать»), затем
ожидаемое время и машины ролей: новые машины с vCPU и RAM и ваши машины.
Разовый запуск идёт через `POST /runs` и не считается запуском пресета.
Проверка (`PresetCheck`) сохранённого пресета идёт через `POST /presets/{id}:validate`,
черновика по запросу через `POST /runs:validate`. Меняется тест, профиль, привязка
или входы — старая проверка скрывается. Имя и описание на план не влияют.
Квоты сгруппированы по зонам и раскрываются отдельно.
`GET /presets/{id}:describe` — тест, который пресет называет сейчас (точный
адрес с мажором и версией, замыкание, манифест): по нему матрица читает виды
входов. Список прогонов фильтруется по `preset` и `matrixRun` в адресе
(`runs.filters.*`).

**Стенды** (`components/stands/`): списки стендов (`StandListPage`) и один
стенд (`StandPage`): состояние (свободен / занят / изменён — бейдж со
словом и иконкой, `StandStateBadge`), происхождение, метки, кто держит
(ссылки на прогоны), таблица машин (`StandMachines`: агент, адрес, размер
по данным агента, калибровка — индекс и эффективный класс, сервисы).
Действия — диалоги `StandDialogs`: изменить метки (имя после создания не
меняется), добавить машину по ssh (агент ставится обычным прогоном тенанта; после
запуска открывается его страница, шапка называет операцию `stand_op` и
стенд, обзор — стенд, машины и итог, а при отказе — таймлайн платформы
(`PackRunTimeline steps={false}`); полосы фаз, рейтинга, срока хранения,
пустых топологии и машин у операции нет; необязательный «Каталог для данных» — `data_dir`, куда пакеты
кладут данные своих сервисов на этой машине, колонка в таблице машин), «Развернуть стенд теста» по пресету (точный адрес теста
берётся из `GET /presets/{id}:describe`), освободить аренду (с опцией
забыть «изменённость»), разобрать (занятый стенд нельзя). Имя стенда —
`STAND_NAME` (`[a-z0-9-]`, без дефиса по краям). Словари `StandState` и
`StandOrigin` — в `lib/vocab.test.ts`, тексты в `locales/*/stands.json`.

**Запросы** (`components/queries/`): адрес страницы — сам вопрос
(`querySearchSchema`: `measure`, `test`, `aggregate`, `window`, `rows` —
список через запятую, `filter` — `измерение:значение,значение`); `?id=`
один — ссылка на сохранённый запрос, загрузчик маршрута раскрывает её в
полный вопрос. Дефолты убираются из адреса middleware'ом
`stripSearchParams`, пустые списки не пишутся (`addressOf`), а поля вне
текущей правки остаются в адресе. `filter` допускает черновик `измерение:`:
строка переживает перезагрузку, но в `where` запроса не попадает. Значения
кодируются отдельно, чтобы запятая внутри значения не разделяла фильтр.
Конструктор
предлагает только то, что реально записано: величины —
`GET /queries:measures`, значения измерений — `POST /queries:catalog`
(колонки и фильтры, до шести измерений). Выбор называет тест и показатель
словами релиза, с которым величина записана последней (`pack` ответа
`queries:measures`, словари — `usePackDictionaries`); единица — как её
печатает Grafana (`unitText`: `reqps` → `req/s`), без кода единицы. Без группировки единственная строка
показана числом с контекстом; иначе ответ — `DataTable`. Для медианы ссылка
ведёт к ближайшему прогону. Вкладка `saved=true` показывает сохранённые запросы; сохранение — `SaveQueryModal` (TanStack Form), замена — когда
адрес всё ещё называет сохранённый запрос. Модель — `query-model.ts`, чистая
и с тестами.

**Галерея примеров** (`components/examples/`): пример — тест
`stroppy/*` с готовыми входами (`docs/packs.md`, «The gallery of
examples»). Сервер шлёт только данные: `id` и `use` — словари контракта
(`ExampleId`, `ExampleUse`), `test` — адрес теста, названия
и описания — в `locales/*/examples.json` (`examples.items.<id>.*`),
переводы каждого значения проверяет `lib/vocab.test.ts`. Карточка
(`ExampleCard`): назначение, описание, адрес теста, входы как
`key: value` (`inputEntries` из `helpers/test-address.ts`); структурированное
значение (список запусков `runs`, объект) чипом не печатается — в сводках
списков (`inputSummary`) оно считается в остатке `+N`, а не идёт JSON-строкой. «Сохранить как
пресет» (`CloneModal`) → `POST /examples/{id}:clone` → страница пресета;
«Запустить» (`QuickRunModal`) → `:quick-run` → страница прогона; тенант и
профиль провайдера выбираются в окне (`TenantField`). Фильтры — в адресе
(`example-model.ts`): назначение и тест (`GET /catalog/examples?test=`).
Адрес теста, его релиз и сводка входов — общие
помощники `helpers/test-address.ts`: ими пользуются пресеты, матрицы и
галерея, разделы друг из друга не импортируются.
Словарь релиза теста уже слит с сервера и лежит как `Map` (`releaseTexts`):
его не собирают заново через `Object.entries`.

**Тексты пакета с параметрами**: текст сбоя или отказа (`failures.<key>`,
`refusals.<key>`) содержит плейсхолдеры `{name}`; таймлайн прогона несёт
только объявленные объявлением параметры (`failure.params`,
`refusal.params`). Эти параметры доступны только в закрытом таймлайне:
в публичном отчёте оставлены ключи и времена, без произвольной диагностики.
Текст всегда проходит через `fillText` (`helpers/pack-texts.ts`): плейсхолдер
без значения не попадает на страницу.
Сбой, который подняла платформа (`failure.platform`, словарь
`PackPlatformFailure`), пишется текстом SPA (`runs.pack.platformFailure.<key>`),
а его параметры — место сбоя (машина, образ, сервис) — строкой под ним;
вывод контейнера (параметр `tail`) — лог, а не часть фразы: на странице прогона
он отдельным блоком с последними строками (`FailureOutput`), в таблицу не попадает;
текст сбоя выбирает `packFailureText`.

**Матрицы** (`components/matrices/`): пресеты × оси; ось подставляет каждое
своё значение вместо одного входа всех пресетов. Ось «Машина всех ролей»
(`MACHINE_AXIS`, в контракте `{machine: true}`) даёт каждой роли, которую
пресет заказывает, машину строки `vCPU/RAM[/платформа]` (`8/32`,
`16/64/highfreq-v3`), диски пресета остаются; ячейка несёт `machine`. Редактор предлагает общие параметры одинакового типа. Числа вводятся через запятую,
строки по одной на строку, логические значения выбираются флажками. Подписи стоят
над полями. Оба поля и удаление выровнены по верхнему краю контролов; высота
списка значений не сдвигает соседние поля. Состав показывает до 30 комбинаций,
не утверждая, что они пройдут проверку. Проверка относится к сохранённой матрице.
Редактор идёт теми же секциями, что пресет: пресеты, параметры, имя и
описание (у сохранённой матрицы свёрнуто). Сводка справа рисует план
сеткой `MatrixGrid`: строка на пресет, квадрат на прогон (до 240 прогонов,
дальше только число). На странице запуска та же сетка красит квадрат по
исходу ячейки (`cellState`), подсказка называет входы и исход словом, квадрат
с прогоном открывает его. Порядок строк — `gridRows`. «Проверить ячейки» — `POST /matrices/{id}:preview`, таблица
`MatrixCells` (пресет, входы, тест, время шагов по плану, если тест объявил
его в `step.expected`, и результат: «Можно запустить», отказ кодом с
текстом из `common.errors.reasons.*` или ссылка на прогон); она же
показывает отправку на странице запуска матрицы. Сумма планового
времени шагов есть только при полной оценке, это не время окончания матрицы.
Запуск из списка и со страницы открывает один диалог: срок сохранения
стендов и участие в рейтинге тенанта для всех ячеек. Прогоны ячеек — обычный
список прогонов с фильтром `matrixRun`; у ручного запуска источник `matrix`,
у запущенного расписанием — `schedule`. Страница запуска читает их статусы
(`runQueries.list` с `matrix_run_id`) и показывает их у каждой ячейки.
Колонки результата и их содержимое задаёт `pages.row` закреплённого теста,
как в списке прогонов. Рендерятся текущие попытки ячеек, не заменённые
повтором прогоны; отказ остаётся статусом и не получает данные другой строки.
Дашборд читает последние пять запусков матриц с той же ручки истории.
Карточка показывает число созданных прогонов и отказов, не выводит статус
бенчмарка по факту его постановки в очередь. Старого блока сьютов и общего топа TPS на дашборде нет. В первом запуске
чек-лист ведёт к пресету: `N` открывает новый пресет, `G T` — тесты, `G E` — пресеты,
`G U` — матрицы, `G P` — пакеты. Поиск в шапке возвращает прогоны, тесты,
пресеты, матрицы и пакеты.
Вкладка истории (`view=history`) показывает созданные прогоны и отказы отдельно.
У одного запуска `state` отбирает строки по исходу. Ячейка без отказа и `run_id`
в истории не сообщает о готовности к запуску. Если `run_id` есть, но статус ещё
не прочитан, повтор заблокирован. Подтверждение повтора показывает состав всей
матрицы, а не текущего фильтра. Повтор касается ошибок, отмен, отказов и ячеек без прогона.
Действия запуска — «Остановить» (`POST /matrix-runs/{id}:cancel`) и «Повторить» (`:retry-failed` с ключом идемпотентности —
тот же ключ повторяет тот же запрос); что ещё можно сделать, считает
`cellCounts` по статусам прогонов. Отключённое действие объясняет себя
подсказкой (`Action`). «Поделиться» сохраняет публичный снимок запуска
(`POST /matrix-runs/{id}:share`). Публичная таблица (`MatrixReport`) показывает
закреплённые тесты, статусы, отказы и, если включены метрики, записанные
величины. Она не показывает входы запуска и не ведёт по ссылкам в тенант. На закрытой
странице запуска `GET /matrix-runs/{id}/summary` даёт предыдущий запуск и
вердикты сравнимых завершённых ячеек; по счётчику открывается сравнение двух
конкретных прогонов. Порядок строк в матрице не определяет пары.

**Расписания**: действие в строке пресета или матрицы заполняет `kind` и `target`.
Пустой список не показывает пагинацию. Новое расписание по умолчанию выбирает пресет; матрица
доступна из того же селектора. Пакетная цель принимает профиль провайдера и
срок хранения, не размеры по старым ролям и не флаги рейтинга. Выбранные
пресет и матрица подписываются именем из API. Список, последний запуск,
история и «Запустить сейчас» строят адрес через `schedule-links.ts`, в том
числе `/matrix-runs/:id` для результата матрицы.

В служебных токенах `q` ищет по имени, `state=active|expired` выбирает состояние.
Профиль провайдера и его квоты связаны ссылками с идентификатором профиля в якоре.
Массовая синхронизация пространств имён требует подтверждения.

**Рейтинг тестов**: обе версии виджета завершают ожидание и отправляют `ready`
даже при пустом списке тестов, ошибке или выключенном рейтинге. Отдельная таблица для каждого `table_id`, то есть
объявленного ранга и общих значений сравнения (`PackRatingTable`, общая
рейтингу тенанта и публичной доске). В рейтинге тенанта можно
выбрать версии внутри одной таблицы и открыть сравнение их текущих
представительных прогонов. Глобальный рейтинг не строит приватных ссылок
сравнения. Публичная доска (`/leaderboard`, `components/leaderboard/`) —
та же таблица над публичными ручками: линии из `/public/tests/rated`
(по умолчанию первая), строки `/public/tests/rating`, слова релиза
`/public/tests/texts` (`usePublicPackTexts`), тест, период и
происхождение железа — в URL (`packRatingSearchSchema`); 404
`public_rating_not_found` — plain-сообщение «рейтинг выключен». Колонка
«Железо» — класс словом («Класс m») и строки машин представительного
прогона (`machines`: процессор, vCPU, ГБ, платформа; группа одинаковых —
одной строкой с числом). Строка публичной доски открывает публичный отчёт
прогона (`share_token` → `/s/$token`), когда он есть. Эмбед
(`/embed/leaderboard`) без `filters=1` показывает `limit` строк одной
линии темой страницы-хозяина. Дашборд показывает лидеров отдельных групп последнего
завершённого теста, включённого в рейтинг тенанта. Он не строит
общий порядок для результатов разных групп или единиц. В сайдбаре
прогона место показывается только для строки, которую он представляет в
рейтинге, со ссылкой на её доску.

**Метрики пакетного прогона**: у пакета нет каталога по kind БД, поэтому
проводник показывает все записанные рядом (`metrics:names`,
`metrics:series`), не запрашивая старый каталог; величины пакета — на
«Результатах». Отдельной страницы метрик нет: тест задаёт лишь то, с чем
проводник открывается, — `metrics = [pick(...)]` (`docs/packs.md`), и сервер
присылает эти выборы с именами метрик (`picks` ответа `metrics:names`, слова
на языке `locale`). Пока адрес не задаёт `m`, открыты выборы теста в их
порядке (`picksOf`, `helpers/metric-explorer.ts`); выбор теста записан в
адрес ключом (`m=["key:tx"]`), изменённый на вкладке — целиком, вместе со
словом; `m=["-"]` — «ничего не выбрано», иначе пустой адрес снова открыл бы
выборы теста. Панель выбора озаглавлена его словом (`title`); выбор с
выражением (`source.expr`) идёт через `metrics:series?expr=` и не предлагает
ни «Значение / В секунду», ни другую группировку: выражение агрегирует само.
Щелчок по строке имени, которое тест выбрал, добавляет его с настройками и
словом теста. Ручное и автоматическое обновление читают список имён и
открытые графики этого прогона. В живом окне без явного периода метрики
показывают и используют `30s`. Явный `refresh=off` остаётся в URL,
переносится между вкладками и выключает опрос; подписки WS управляются
отдельно. Вид «Сетка / Список» относится и к открытым графикам проводника.
Хранилище не сообщает тип метрики, поэтому у пакетного прогона счётчик
узнаётся по суффиксу имени (`_total`, `_count`, `_sum`, `_bucket`) и
открывается как скорость; имя без суффикса остаётся `unknown` и рисуется
исходным значением; пользователь может выбрать скорость.
Если адрес не задаёт окно, точные границы выбирает сервер, включая PromQL.
Клиент проверяет сырой ответ PromQL как матрицу Prometheus
(`api/prom-range.ts`), переводит секунды в миллисекунды и отбрасывает
нечисловые замеры. Наблюдаемая точка не обрезается округлением границы,
которую пользователь не задавал.

## 13. Порядок реализации

1. **Spike (полдня):** пустой Vite + `@grafana/ui`: `createTheme` +
   `GlobalStyles`, иконки/шрифты через `__grafana_public_path__`,
   `TimeSeries` на DataFrame, `Drawer`, `CodeEditor` lazy, `TableNG` из
   unstable; TanStack Router file-based + `validateSearch` zod 4 +
   devtools; TanStack Form с grafana `Field` + `setErrorMap`. Фиксируем
   находки здесь (§4 ассеты, warnings `@grafana/i18n`).
2. Каркас: `main.tsx`, тема, `AppShell`, `routes/__root.tsx` + layout
   `/t/$slug`, `api/client.ts`, `lib/auth.ts` (dev), `/me` + переключатель
   тенанта, i18n, тосты, hotkeys-скелет, `DataTable`. Удаление
   tailwind/radix/recharts/react-router/lucide из `package.json` и
   `components/ui`.
3. Runs: list (фильтры/фасеты/курсор) + detail Overview/Events/Logs через
   WS. Это первый экран, который показываем.
4. Library: Database/Workload/Test list+detail, `SchemaForm`, Test
   wizard (draft на сервере), Launch → Run.
5. Metrics/Grafana/Artifacts/Spec, Compare, favorites, share, публичный `/s/:token`.
6. Suites/SuiteRuns/Schedules; Settings (providers+verify, quotas, webhooks,
   members, tokens, audit); Dashboard; Rating; Examples.
7. Admin.

Каждый этап приёмка — живой прогон против локального сервера
(`make dev` / `make web-dev`), не unit-тесты сами по себе.

## 14. Команды

```bash
make web-install        # yarn install --frozen-lockfile
make web-dev            # vite на :5173 (слушает 127.0.0.1: Node держит localhost только на ::1), proxy /api, /v1, /grafana → :18347; WebSocket-двери (/api/v1/ws, packs/lsp) идут с Origin стенда (`rewriteWsOrigin`), иначе дверь отвечает 403 на origin, которого нет в `cors_origins`
make web-build          # tsc -b && vite build → web/dist (встраивается в make build)
make generate-ts        # openapi → src/api/schema.d.ts
make schemas-export     # schemapb → src/schemas
make contract-check     # tests/contract.test.mjs
cd web && yarn test     # vitest
cd web && yarn lint     # biome check
```

Перед сдачей: `yarn build` зелёный, `yarn lint` чистый, greps из §4 и §10,
обе темы, скриншот.

## Локальные промо-скриншоты

`web/.env.development.local` с `VITE_API_MODE=mock` включает мок-данные на
`http://localhost:5173` (`yarn dev`). Файл локальный и игнорируется Git;
для возврата к API удалить эту строку или файл. Production всегда использует API.
В режиме mock отображается плашка; TanStack Devtools доступны в dev-сборке.
Обычный локальный режим — `VITE_API_MODE=real`. `seed.ts` содержит
согласованную историю пакетных прогонов двух тенантов (`main`, `acme`),
участников, провайдеров, расписаний и публикаций; обновление страницы
сбрасывает мок-состояние. `UserAvatar` строит стабильный identicon по ID
без внешних запросов. Прогоны закрепляют тесты
из `api/mock/seed.ts` (`TESTS`: шаги, величины, ранги, слова обоих языков); величины
завершённых прогонов считает `measuresOf` из входов. С live-прогонами
каждую секунду идёт `simulation.ts`: фазы, шаг пакета с `pack_step.ratio`,
сэмплы host-метрик, логи; события — только типы контракта. Запуск примера —
`run-factory.ts` (`launchPackRun` по адресу теста). Сортировка прогонов
(`sort` enum listRuns/adminListRuns, `default` = избранные → живые → новые,
пустые значения в конце) — `api/mock/run-sort.ts`. Рейтинг (тенантный и
публичный `/public/tests/*`) собирается из тех же завершённых прогонов с
флагами `rating.*`. Не обслуживаются (страницы покажут ошибку или пустое
состояние): страницы тестов и пакетов, редактор, пресеты, матрицы, стенды,
запросы, страницы пакета `:render`.

## 15. Открытое

- Режим по умолчанию — real (vite proxy → `:18347`, `make dev`); мок только
  `VITE_API_MODE=mock` в dev-сборке, грузится лениво и в прод-бандл не попадает.
- Живой сервер: `Run.summary.pack_step` — текущий шаг пакета (`ratio`,
  `expected_ms`); список, шапка и дашборд читают его через `stageText`.
- Prod-сборка: Monaco берётся из бандла с воркерами (`components/code/
  monaco-setup.ts`), не с CDN; чанк-ошибки после деплоя → авто-перезагрузка
  один раз (`routes/__root.tsx`).
- Логи: у каждой строки стабильный `seq` (микросекунда от начала запуска + слот), он же курсор — `?line=<seq>` открывает строку на живом сервере. Страница логов ~230 мс (перечитывание граничной микросекунды).
- `rerun {resume}` на сервере всегда деградирует до обычного rerun с пометкой в
  notes: attach к живому стенду в пайплайне не реализован (STROPPY.MD §14).

- `TableNG` — unstable API; если ломается, метрики на свой `DataTable` (react-table 9) поверх DataFrame.
- Шрифты: положить woff2 в репо или CDN — решить на spike.
- `@tanstack/react-pacer` 0.x и `react-hotkeys` 0.x — API может двигаться; пиним минор.

## 16. Как устроен код сейчас (ориентир для параллельной работы)

Фундамент готов и зелёный (`yarn typecheck`, `yarn lint`). Эталон экрана —
`components/runs/RunListPage.tsx` + `routes/t/$slug/runs/index.tsx`: копировать
паттерн, не изобретать.

- **API**: `api/client.ts` (`api`, `unwrap`), `api/errors.ts` (`ApiError`,
  `fieldErrorsFrom`), `api/types.ts` (алиасы схем), `api/queries/<area>.ts`
  (`xQueries` = `queryOptions`/`infiniteQueryOptions`, `xMutations` = функции).
  Ключи через `keys.t(slug)` / `keys.me()` / `keys.catalog()` / `keys.admin()`.
- **Mock**: `api/mock/handlers/<area>.ts` регистрирует `route(method, pattern,
  handler)`; паттерн `'/api/v1/t/:slug/runs/:id:cancel'`; ответ `{ json }`,
  `{ status: 201, json }`, `noContent()`, `problem(400, 'validation_failed',
  detail, { validation: { errors: [{ path, code, severity, message }] } })`.
  Данные — `store.tenant(slug)` (`TenantData`), сид — `api/mock/seed.ts`,
  live-прогоны — `api/mock/simulation.ts`, запуск рана — `run-factory.ts`
  (`launchFromTest`). Новый файл хендлеров добавляется в
  `api/mock/handlers/index.ts`. Списки — `paginate(items, parseListQuery(q))`.
- **Breadcrumbs — фича роутера, не страницы.** Цепочка строится из
  `useMatches()` в `app/crumbs.ts` и рендерится в `app/Breadcrumbs.tsx` внутри
  `AppShell`. Маршрут отдаёт свой crumb одним из двух способов: layout/список —
  `staticData: { crumb: 'nav.runs' }` (i18n-ключ); detail — `loader` возвращает
  `{ crumb: entity.name }`. Каждая секция имеет layout-роут
  `routes/t/$slug/<section>/route.tsx` со `staticData.crumb`, табы detail —
  `staticData: { crumb: 'runs.tabs.logs' }`. `PageHeader.breadcrumbs` ничего не
  рисует (устарел, не использовать). Публичные страницы: `staticData.bare: true`
  прячут sidebar и crumbs.
- **Каркас (`app/AppShell.tsx`)**: шелл владеет вьюпортом — `root` = `100vh`,
  `overflow: hidden`, `body { overflow: hidden }` (`App.tsx`). Шапка 48px
  (`HEADER_HEIGHT`): бренд · `GlobalSearch` по центру · `TenantSwitcher` ·
  `UserMenu`. Ниже `body` = sidebar + `main`; в `main` — crumb-бар 36px
  (`CRUMB_BAR_HEIGHT`) и `content` (`flex:1; overflow:auto`,
  `data-scroll-restoration-id="app-content"`) — **скроллится только он**.
  Страница, которой нужна высота панели «до низа», считает
  `100vh - HEADER_HEIGHT - CRUMB_BAR_HEIGHT - …` или `useOffsetTop`.
  Никаких page-level скроллбаров ни по одной оси.
- **Sidebar (`app/Sidebar.tsx`)** — рельса как в Supabase console: 56px
  иконки (`SIDEBAR_RAIL`), при hover или фокусе клавиатурой раскрывается до
  232px (`SIDEBAR_EXPANDED`, 150 мс) **поверх** контента; кнопка «Закрепить»
  (`IconButton`, низ) держит её раскрытой и **толкает** контент. В localStorage
  `stroppy.sidebar` хранится только `{ pinned }`; ресайза нет. Секции —
  uppercase-заголовок + тонкий divider над каждой (кроме первой), пункты с
  отступом; в рельсе — только divider'ы и `Tooltip placement="right"`. Низ
  (Настройки / Админ / pin) — `margin-top: auto`, всегда у нижнего
  края. Пункт добавляется в `SECTIONS`/`BOTTOM` там же, ключ — `nav.*`.
  Тенанта в sidebar нет. Сначала идут главная и прогоны; в «Запуске» тесты, пресеты,
  матрицы, расписания и примеры, в «Анализе» сравнение, запросы, рейтинг и
  публикации, в «Ресурсах» стенды, провайдеры и пакеты. Порядок совпадает с туром.
  На главной и в прогонах «Запустить тест» открывает `app/LaunchPage`.
  Страница запуска — карточки (`components/ChoiceCard`, сетка `choiceGrid`):
  пресет запускается с карточки одним нажатием или открывается в редакторе;
  примеры сгруппированы по назначению (`ExampleGroups`, порядок словаря
  `ExampleUse`: быстрая проверка, нагрузочный тест, аналитика) и
  запускаются как есть (`QuickRunModal`) или открываются новым пресетом с
  `example`; тесты — таблица. Галерея `/examples` использует те же группы.
  Переход к настройкам ничего не запускает. Пример задаёт `example` в адресе
  нового пресета. При отсутствии пресетов первым открывается список примеров.
- **TenantSwitcher (`app/TenantSwitcher.tsx`)** — в шапке слева от аватара:
  `Dropdown` + `Menu` (группа «Тенанты» с check на текущем, `slug · роль`
  в description, divider, «Создать тенант»), триггер — `ToolbarButton
  icon="building" isOpen` (шеврон рисует сам ToolbarButton).
- **Самодельных контролов в шелле нет**: поиск — grafana `Input`
  (`suffix`/`loading`) + `Menu`/`Menu.Item` в позиционированном
  контейнере; аватар — `ToolbarButton` с `UserAvatar` (URL пользователя или стабильный
  GitHub-подобный identicon по ID; общий для профиля, участников и авторов); подсказки клавиш — `Text variant="bodySmall"
  color="secondary"`, без своих `kbd`. Интерактивное в sidebar — `Icon`,
  `Tooltip`, `IconButton`; сам пункт — `AppLink` + emotion (nav-компонента
  standalone в `@grafana/ui` нет).
- **Route**: `validateSearch` zod-схемой (`.optional().catch(undefined)` для
  фильтров, `.default(x).catch(x)` для sort/order) + `stripSearchParams` для
  дефолтов; `loaderDeps` + `loader: ensureQueryData`; компонент читает
  `Route.useSearch()` и пишет `navigate({ search: prev => ({...prev, ...next}),
  replace: true })`.
- **Live**: `useTopic({ topic, queryKey, merge, batchMs })` кладёт WS-ивенты в
  тот же ключ, что REST. Топики: `run/{id}`, `run.overview/{id}`, `run.tree/{id}`,
  `run.events/{id}`, `run.logs/{id}`,
  `tenant.runs/{slug}`.
- **UI-кит**: `app/Page`, `app/PageHeader` (crumbs/title/badge/actions/tabs),
  `app/AppLink`, `app/ErrorState`, `app/Toaster` (`toast.success/error`),
  `components/DataTable` (+ `Toolbar`), `StatusBadge`, `RelativeTime`,
  `KeyValueList`, `CopyText`, `ConfirmAction`, `TagsEditor`, `FavoriteButton`,
  `components/schema/SchemaForm` (+ `engine.ts`, `hooks/useSchemaValidate`).
  Хуки: `useTenant()` → `{ slug, tenant, role, can(action), me }`, `useMe()`.
- **Локали**: `locales/{en,ru}/<area>.json`, ключ `t('<area>.x.y')`; `common.*`
  и `nav.*` — общие. Оба языка в одном изменении.

## 17. Таблицы списков: сортировки, фильтры, экшены (эталон — main-v0 Runs)

**Что и почему — `web/docs/tables-guide.md`** (задачи таблицы, типы ячеек,
плотность, состояния, чек-лист приёмки). Здесь — как это устроено в коде.

- **Колонки только через фабрики `col.*`** (`DataTable/columns.tsx`):
  `identity` (имя + подстрока + ссылка, закреплена слева, не скрывается),
  `status` (иконка, закреплена слева), `statusText`, `text`, `pair` («postgres
  17»), `number` (справа, моно, `unit` через `formatMetric`, `bar` — полоска
  против максимума страницы), `duration`, `time`, `tags`, `link`, `bool`,
  `favorite`, `actions`, `custom` (редкий выход — тренд, размеры). Фабрика
  фиксирует ширину (`WIDTH`), выравнивание и ячейку; руками `cell:` в
  страницах не пишем.
- **Ячейки** (`DataTable/cells.tsx`): `IdentityCell`, `PairCell`,
  `NumberCell`, `TagsCell`, `LinkCell`, `BoolCell`, `TextCell`, `Dash` («—»
  для отсутствующего значения, никогда пусто/`0`/«n/a»).
- **Вид таблицы per-viewer**: `const prefs = useTablePrefs('<tableId>',
  columns)` → `<DataTable columns={prefs.visible} density={prefs.density}>` и
  `<DataTableToolbar settings={<TableSettings prefs={prefs} />}>`. Колонка
  задаёт `defaultHidden` (выключена по умолчанию) и `hideable: false`
  (идентификатор, действия). Хранится в localStorage `stroppy.table.<id>`
  дельтой к дефолтам колонок.
- **Состояния** — пропсы `DataTable`, не разметка страницы: `loading` (скелет
  строк), `error` + `onRetry`, `empty={{ message, button }}` (данных нет —
  призыв к действию), `filtered` + `onClearFilters` («ничего не найдено» +
  сброс). `bulkActions={(ids) => …}` — панель «Выбрано N» над таблицей при
  выборе строк.
- **Закрепление**: `sticky: 'left'` — ведущий префикс колонок (статус, имя),
  `sticky: 'right'` — избранное и действия; фабрики ставят это сами.
- **Клавиатура**: кликабельная строка фокусируется Tab, Enter открывает её.


Все списки сущностей (Runs, Tests, Databases, Workloads, Suites, Schedules,
Shares) строятся на `components/DataTable` и обязаны давать сортировку и
фильтр по каждому полю, у которого есть серверный ключ, плюс меню действий в
строке. Эталон кода — `components/runs/RunListPage.tsx`.

- **Шапка колонки** — `DataTable/ColumnHeader`: три слота `[⇅ сорт] Метка
  [фильтр]`, ширина слотов резервируется всегда, чтобы метки выравнивались.
  Сортировка тристабильная: нейтрально → asc → desc → нейтрально (страница
  восстанавливает дефолт). Колонка объявляет `sortKey` (серверный ключ из
  `sort` enum OpenAPI); нет ключа — нет слота сортировки. `clientSort` — только
  для ограниченных in-memory списков (рейтинг).
- **Фильтр колонки** — `filter: { kind: 'checklist' | 'text' | 'date' |
  'number', … }` (`DataTable/types.ts`, тела в `DataTable/filters.tsx`).
  Checklist берёт варианты с count'ами из фасетов (`:facets`) или из
  загруженных строк; `single: true`, если серверный параметр одиночный
  (author). Text/number применяются по Enter/blur, date — два `DateTimePicker`.
  Popover — grafana `Toggletip` с контролируемым `show`; открытая колонка
  хранится в `DataTable` (по id колонки), поэтому refetch его не закрывает.
- **Закреплённые колонки** — `sticky: 'right'` на колонке (`fav`, `actions`
  во всех списках): `position: sticky` с непрозрачным фоном, всегда видны при
  горизонтальном скролле широкой таблицы. Экшены строки никогда не должны
  уезжать за край — новая таблица обязана помечать их `sticky`.
- **Экшены строки** — `DataTable/RowActionsMenu` (кебаб `ellipsis-v`, grafana
  `Dropdown`+`Menu`). `col.actions` передаёт данные в `rowMenu`; `DataTable`
  держит один `RowActionsMenu` на ячейку, чтобы пересчёт колонок не закрывал
  меню и не сбрасывал фокус. Рендерятся **все** действия сущности; недоступные —
  `disabled` с причиной в `disabledReason` (никогда не скрываются),
  деструктивные — `destructive` + `group: true` перед ними. Клики не
  пробрасываются в навигацию строки (`data-no-row-click`). Подтверждение
  удаления — один `ConfirmModal` на страницу. Звезда избранного —
  `FavoriteButton` в своей колонке, где сущность это поддерживает.
- **Состояние — только URL** (`validateSearch` zod в route, общие куски в
  `DataTable/list-search.ts`): `q` (поиск), `name` и прочие фильтры по
  колонкам, `sort` + `order`, `size` (25/50/100), `refresh`
  (`off|5s|15s|30s|1m`; дефолт `5s` у Runs и Schedules, `off` у остальных).
  Дефолты стрипаются `stripSearchParams(<PAGE>_DEFAULTS)`. Курсорная
  пагинация — `useInfiniteQuery`, целиком в `DataTable` через `more={list}`:
  следующая страница грузится у нижней границы, в футере счётчик и «Показать
  ещё»; отказ повторяет только кнопка. Список не таблицей — `<LoadMore query>`.
- **Ячейки не перемонтируются**: `DataTable` вызывает `cell`, а не монтирует её
  как компонент, поэтому хуков в `cell` нет, они живут в компоненте, который
  `cell` возвращает. Секундные часы (`useNow`) — внутри ячейки, не в
  зависимостях колонок.
- **Панель над таблицей** — `DataTable/Toolbar`: поиск (debounce 300 мс),
  булевы `Checkbox`-переключатели («Только избранные», «Живые стенды»),
  чипы активных фильтров + «Сбросить фильтры», счётчик строк, размер
  страницы, интервал автообновления и кнопка «Обновить». Пилюль-пресетов
  («Все / Выполняются / Мои») нет — это фильтры колонок.
- **Автообновление** — `DataTable/useAutoRefresh(refresh)` → `refetchInterval`;
  `DataTable.onOverlayChange` ставит его на паузу, пока открыт фильтр или
  меню строки (иначе refetch выдёргивал бы UI из-под пользователя).
- Сервер без параметра (поиск у schedules/shares, `target`) — фильтр
  применяется client-side к загруженной странице с комментарием в `to*Query`;
  кастов `as never` под несуществующие параметры не делаем.
- **Иконки**: только имена из `IconName`, для которых есть SVG в
  `public/gf/build/img/icons/unicons` (`flask` в типе есть, файла нет → `vial`).

В модели строк пакетов (`helpers/pack-rows.ts`) общими для видимых
прогонов являются только ключи колонок из `pages.row`. Виджет, подписи и
источники берутся из манифеста конкретной строки, не из первого пакета
с этим ключом. Одиночный виджет и готовую сетку по умолчанию UI помещает
целиком в колонку `result`, не вычисляя состав величин повторно. Единицы
оси и значения в ячейке разрешаются через `grafanaUnit` (`helpers/format.ts`):
код Grafana сохраняет смысл (`percentunit` — доля, `percent` — проценты),
а незнакомая единица пакета, например `tpmC`, выводится как суффикс.
`MetricSparkline` рисует один временной ряд через Grafana `Sparkline`. В строке
прогона одиночная точка не изображает тренд. Если итога величины нет,
ячейка подписывает последний замер ряда; если пришли только ряды без итога,
первый доступный показатель виден и в компактной таблице.

При скрытии вкладки и закрытии редактора черновик собирается из снимка
текущей сессии и ещё не сохранённых моделей Monaco. Таймер автосохранения
для этого не нужен. Путь не доказывает владение сессией: каждое открытие
получает собственный маркер, даже если координаты релиза те же.
Редактор и LSP используют `PackRelease.closure` открытой версии, не новый
`packs:resolve`. Путь `/packs/owner/name@vN/version/file` содержит major самой
версии; сверяются и линия, и точная версия зависимости перед чтением файла.

**Тесты и пакеты** (`components/tests/`, `components/packs/`). Список и
страница теста читают `GET /t/{slug}/tests[/{owner}/{name}]`: название,
описание, версии, число прогонов. Обзор показывает параметры по умолчанию
словами теста, шаги, величины и точные версии пакетов, из которых он
собран (`release-parts.ts`), со ссылками на них. «Копировать»
(`copy-test.ts`) кладёт код поставляемого теста черновиком под именем
тенанта и открывает редактор. Страница пакета теста не запускает: у пакета
нет ни входов запуска, ни шагов. Адрес релиза теста под `/packs/…`
переводит на страницу теста.
Умолчания скрыты для секретных входов и при неполной схеме. Это защита показа,
не способ хранить секрет в публикуемом пакете. `fmt` заменяет `{name}` один раз:
локальные ссылки берут подготовленные значения, а удалённые — ответы на явно
объявленные `sources`. Имя `placeholder` не входит в ключ запроса.

`components/pack-pages/PackPageLayout.tsx` раскладывает `section`, `grid`
и `tabs` из опубликованного `PackWidget`. Данные листовых виджетов передаёт
владелец страницы. Каждый кадр ответа получает свой `refId`
(`rendered-page.ts`), а `FrameChart` перед отрисовкой применяет к кадрам
полевые overrides (`applyFieldOverrides`), как проводник метрик: без того и
другого Grafana `TimeSeries` подписывает ось Y словом `undefined`. Линии
графика — источника-метрики, не меры — различаются метками поля значения
(свои метки метрики, `machine`, `container`) и зовутся ими (`lineName` в
`widget-frames.ts`: контейнер, называющий свою машину, заменяет её —
`db-1-postgres`, а не `machine · db-1-postgres`; затем остальные метки по
имени); одна линия — без легенды. Пустой контейнер не занимает места;
`grid.cols` задаёт
максимум колонок, на узкой панели их меньше. Выбор вкладок хранит маршрут
в `pageTabs`, отдельно для каждого узла и поверхности. Первая вкладка —
умолчание без параметра. Работающий пример — `/kit` в dev-режиме.
`pageSources` обходит ту же видимую часть дерева и собирает явные `sources`
одним списком в порядке первого появления. Два источника с одинаковыми
метками в разном порядке читаются один раз. Значения `params` не трактуются
как запросы. Ключ источника различает ответы внутри одного окна прогона;
сам по себе он не является ключом кэша между тенантами или прогонами.
`PackDataWidget` берёт `text` из словаря текущего пакета (`texts.<key>`),
`code` выводит литерал или содержимое источника как текст, без разбора HTML.
`kv` сохраняет порядок ключей из манифеста и показывает последнее значение
каждого поля со своей меткой, в том числе ноль и `false`.
`stat`, `sparkline`, `chart`, `bargauge` и `table` читают данные из одного
набора ответов. На источник может прийти несколько DataFrame; числовые поля
с разными метками остаются отдельными величинами. График получает временную
ось из ответа: записанному скаляру время не придумывается.
`bargauge` сравнивает последние замеры с одинаковой единицей по общей шкале;
диапазон подписан у каждой полосы. Пропуск не отображается как нулевая
полоса. Настройки `field` принадлежат виджету, не меняют общий DataFrame:
единица, точность, границы, цвет, пороги и переопределения полей по имени,
списку имён, типу либо refId. Неподдерживаемое правило отображается как
ошибка настроек только этого виджета.
`state_timeline` показывает дорожку для каждого поля состояния и ограничивает
интервалы выбранным окном. Одно временное поле задаёт моменты изменений: состояние
действует до следующей записи или правого края окна. Два временных поля задают
явные границы; между такими интервалами состояние не домысливается. `null` —
разрыв, `false` и `0` — значения. Соседние одинаковые состояния объединяются.
Под каждой дорожкой доступны точные начало, конец и состояние в таблице.
`heatmap` принимает явные ячейки (`xMin`/`xMax` — время, `yMin`/`yMax` —
числовые границы одной единицы, `count` — количество). Для каждой серии
цвет меняется линейно от нуля до максимума в видимом окне: замер с нулём
имеет заливку, `null` — пунктирную рамку, отсутствующая ячейка — пустое место.
При частичном пересечении окна подсказка и таблица сохраняют полные границы
и исходное количество. Накопительные счётчики не выдаются за готовые ячейки.
`histogram` принимает измеренные бакеты Grafana (`xMin` и `xMax`, либо
`BucketMin` и `BucketMax`, и числовые поля количества). Ширина столбца —
ширина интервала, высота — количество / ширина. Каждая серия количеств —
отдельный график; границы и исходные значения доступны в таблице. Пропуск
не становится нулём, отсутствующие границы не вычисляются по соседям.
`percentiles` строит полосы между соседними измеренными квантилями (`quantile`
от 0 до 1). Прочие метки и единица определяют группу: разные транзакции не
попадают в одну полосу. Ряды совмещаются по времени, пропуски остаются
разрывами; под графиком доступна таблица тех же значений. Повтор ранга или
ряд без метки не превращается в выдуманный процентиль.
`logs` открывает вкладку логов этого прогона с выбранными `from`/`to`.
`logs(query=...)` передаёт LogsQL в поле `logsQL` URL, не в поиск по тексту
сообщений. Редактор открывается сразу, но отправляет запрос только кнопкой
запуска. `file_link` открывает вкладку файлов с `artifact=<id>` из результата
прогона; имена не используются как ID, фильтр можно снять. Без контекста
прогона эти виджеты не строят приватных ссылок.
`bar` использует категориальный uPlot из кита. Первая строковая или временная
колонка задаёт категории; повторные имена не суммируются. Каждая числовая
колонка имеет свою панель и единицу. Однострочные скаляры без оси сравниваются
по подписям полей только в пределах одной единицы и точности. Для числовой
матрицы без категорий диаграмма сообщает об ошибке, не придумывая ось.
Виджет `table` использует `TableNG` над одним DataFrame. `sort` задаёт поле
начальной сортировки по возрастанию, в том числе скрытое; `columns` — порядок
отображаемых полей. Исходный фрейм не меняется. Отсутствующая колонка
показывает прочерки, а при нуле строк остаются заголовки.

## 18. Один скролл на экран

На экране ровно **один** прокручиваемый контейнер — тот, где данные. Шапка
страницы, табы, тулбар и фильтры стоят на месте; страница целиком не
скроллится никогда. Второй скролл страницы поверх скролла таблицы/лога — баг.

- **Список** (таблица сущностей): `<Page fill>` + `<DataTable fill>` — строки
  прокручиваются внутри таблицы под sticky-шапкой, «Показать ещё» — в футере
  таблицы.
- **Detail с вкладками**: `<Page fill>` → `PageHeader` (с табами) →
  `<PageFill scroll>{вкладка}</PageFill>`. Вкладка с обычным контентом
  (обзор, артефакты) прокручивается в `PageFill`; вкладка с «окном» данных
  (логи, метрики, события, топология, спека) заполняет его сама
  (`TelemetryLayout`, `flex: 1; min-height: 0`) и скроллит только своё окно.
- **Никаких `calc(100vh - Npx)` и `useOffsetTop` для высоты** — только
  flex-колонка «заполнить остаток» (`flex: 1 1 auto; min-height: 0`) от
  `Page fill` вниз. Ручная математика ломается от любого отступа и даёт
  второй скролл.
- Monaco в заполняющем блоке — `CodeEditorLazy height="fill"` (Grafana
  `CodeEditor` сам по себе не растягивается).
- Проверка: на 1920×1080 и на ноутбуке у страницы нет вертикального
  скроллбара; в DOM ровно один элемент с `overflow: auto`, у которого
  `scrollHeight > clientHeight`.

## 19. Ошибки и тосты

- **Тост — только `toast` из `@app/Toaster`** (одна Grafana-карточка: иконка
  по severity, заголовок, пояснение, список проблем валидации, ID запроса с
  копированием, закрытие). `sonner` напрямую не импортировать.
- **Ошибку передавать целиком**: `onError: (e) => toast.error(e)` или
  `toast.error(e, { title: t('…failed') })`, когда нужно назвать действие.
- **Текст ошибки — по `reason` сервера.** Problem несёт `code` (вид сбоя) и
  `reason` + `params` (почему именно: `tenant_slug_taken {slug}`,
  `limit_concurrent_runs {live, limit}`, `<сущность>_not_found`). Текст —
  `common.errors.reasons.<reason>` (ru/en, значения из `params`); без
  известной причины — вид сбоя по `code` (`common.errors.codes.*`) и
  английский `detail` пояснением. HTTP-заголовок («Service Unavailable»)
  пользователю не показывается никогда. Всё это — `api/errors.ts`
  (`reasonText`, `codeText`, `issueText`); `describeError` (тосты) и
  `serverErrors` (формы) им пользуются.
- Сервер: каждая ошибка, которую видит пользователь, ставит причину —
  `errs.Invalid("…").Because("<reason>", "k", v…)`; `errs.NotFound(what)`
  ставит `<what>_not_found` сам. Go-тест `internal/domain/errs/reasons_test.go`
  падает, если у причины нет текста в обеих локалях.
- Проверки полей schemapb (`ERROR_CODE_GTE_VIOLATED` и т. п.) переводятся
  по коду (`common.errors.checks.*`, значение — `constraint`); проверки
  ресурсов и пригодности (`capacity_*`, `disk_*`) пока идут текстом сервера.
- `ApiError` строится из тела, уже разобранного openapi-fetch
  (`toApiError(response, error)`): поток ответа к этому моменту прочитан.
- Формы: ошибки полей — в `setErrorMap` у полей; тост — для того, что к полю
  не привязано (и только если оно есть).
- Форма запуска пакета (drawer и пресет) говорит словами пакета
  (`serverErrors`, `formSays` в `helpers/form.ts`): правило всей формы —
  `rules.<id>`; объявленный отказ — `refusals.<key>` через `fillText` с его
  параметрами, отказ одного входа — под этим входом. Несколько предложений
  разделяются точкой. Когда форма сама объясняет отказ, общий текст рядом не
  повторяется; иначе пишется слово причины (`common.errors.reasons.*`), не
  английский `title` сервера. Отказ стенда приходит причиной
  `package_launch_refused` с текстом `fail` в `message`. Значения выбора
  (`choice`) показывается словом пакета `inputs.<path>.<value>`, если пакет
  его написал (режимы репликации, тюнинга, отказоустойчивости), иначе — как есть.
  Отказ с полем `platform` (словарь контракта `PackPlatformRefusal`)
  подняла платформа: его текст — `common.errors.refusals.<key>` в словарях
  SPA, с теми же параметрами; без поля отказ объявлен пакетом.
- Предотвращать лучше, чем сообщать: действие, недоступное в текущем
  состоянии, заранее `disabled` с причиной (см. §17), а не 409 в тосте.
