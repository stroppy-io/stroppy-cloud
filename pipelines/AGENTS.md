# pipelines — Graphene-пайплайны stroppy

Отдельный Go-модуль `github.com/stroppy-io/stroppy-cloud/pipelines` в том
же репозитории. Оба модуля образуют Go workspace (`go.work` в корне):
сервер требует этот модуль по его последней опубликованной версии (тег
`pipelines/v0.1.0`), а workspace подставляет вместо неё каталог
репозитория — локально, в CI и в образе (`deployments/Dockerfile` копирует
`go.work`). `replace` в `go.mod` запрещён. Оба модуля строятся из общего
списка зависимостей workspace: после изменения требований любого из них
запускается `go work sync` (он приводит `go.mod` обоих к общему списку).
`GOWORK=off` для корня не поддерживается, пока модуль не опубликован по
актуальной версии. Четыре публикуемых бинарника, каждый — один `pipeline.Main`:

| Бинарник | id | Что делает |
|---|---|---|
| `cmd/provider-verify` | `stroppy-provider-verify` | Проверка ключа/прав провайдера, read-only, ничего не создаёт |
| `cmd/provider-config` | `stroppy-provider-config` | Проверка YC/AWS + постоянная конфигурация профиля; удаление с проверкой использования |
| `cmd/quotas` | `stroppy-quotas` | Квоты и usage compute/vpc провайдера и список машин аккаунта с именем `stroppy-*` (`QuotasResult.Machines`; без права на список — `machines_unavailable=permission_denied`) |
| `cmd/pack-run` | `stroppy-pack-run` | Интерпретатор 0.8: `run(ctx, i, st)` опубликованного теста на стенде, который платформа провижнит, разворачивает и сносит вокруг него (`internal/packrun`, вход — `spec.PackRun`, выход — `spec.PackResult`; правила — `docs/packs.md`) |

Все входы/выходы — `spec/`; входы служебных пайплайнов зеркалят схемы
`schemas/spec/*` и проверяются на совпадение через `Bake` (`spec/spec_test.go`).

## Раскладка

```
spec/                 PackRun/PackResult, Run (стенд: провайдер, сеть, машины),
                      ProviderVerify, Quotas, ProviderConfig + Result'ы; Duration ("5m")
schemas/              schemapb-схемы форм и служебных пайплайнов (свой AGENTS.md)
workflows/            публичная дверь к телу stroppy-pack-run: id, PackRun,
                      wire-имена activities + алиасы payload'ов, имена milestones —
                      для симуляции настоящего workflow вне модуля (e2e сервера)
internal/packrun      workflow stroppy-pack-run: bind, deploy, hosts, ctx (примитивы
                      @ctx), netcheck, calibrate, stands, record
internal/provision    Provider{Kind,Scheme,Provision,Record}: yandex.go, aws.go → Infra
internal/providerconfig  ProviderConfig, Secret и сеть профиля YC
internal/activities   тела activities (воркер: creds, closure; агент: hostprep/files/
                      docker/netprobe/hostcommand/calibrate)
internal/cloud        SDK-клиенты yc/aws для verify/quotas
internal/probe        тела пайплайнов verify/quotas
internal/events       Emit(ctx, name, payload) — milestones для проекции сервера
internal/topo         toposort/Slug — чистые, тестируемые
packruntest/          мир симуляции stroppy-pack-run для тестов модуля и сервера
pack/             платформа пакетов на Starlark (docs/packs.md в корне):
                  abi (дескрипторы примитивов и формы), builtins, decl, check,
                  ctx (fake), testing (@testing), host, exec, resolve, path, version
```

Для матрицы нет отдельного пайплайна. Сервер ставит каждую допустимую
ячейку в обычную очередь тенанта как `stroppy-pack-run`; применяются
те же квоты, что и для отдельного пакетного прогона.

## Стенды (1.6, §9)

Стенд — именованный владелец в Graphene (`stand/<id>`), записи `agent/*` и
контейнеры под ним. Сервер держит строку (аренда, грязь, origin), читает
машины через `graphene.Client.Machines` (дерево + состояние агента), создаёт
и удаляет стенд через `Resources.Apply/Delete`. Интерпретатор: `bind.Bind`
принимает `stands` из входа (по именам или `select` по меткам; одна машина —
несколько ролей; машина стенда — какой её называют её факты; `reuse` → `spec_mismatch`
с диффом), привязанные машины `pipeline.AttachAgent` вместо объявления (ВМ для
них нет), сервис при reuse — `dockerlib.AttachContainer`, `ctx.command`/job на
привязанной машине → `PackResult.Dirty`, `KeepStand` → `pipeline.OnStand`,
`PackRun.Stand` — режимы `enroll` (`NewAgentViaSSH`) и `deploy` (без `run()`).
Симуляция: `sim_stands_test.go` (агенты стенда — `w.SeedAgent` до запуска,
именованный стенд — `w.Stand(id)`, `docker.attach` — `w.Handle`).

## Контейнеры пакетов (1.7)

`service(...)`/`job(...)` принимают `mounts`, `restart`, `ulimits`,
`shm_size_mb`, `security_opt`. Хост-сторона монтирования — только
платформенная: `mounts` называет диск роли и чистый относительный путь под
ним (`{"/var/lib/postgresql/data": "data/pg"}`), движок разрешает его в
`<точка монтирования диска>/stroppy/<путь>` (`mountSource` в
`internal/packrun/deploy.go`). Свой путь хоста пакет объявить не может.
У принесённой машины (ssh-стенд) диска платформы нет: монтирование на ней
разрешается в `<data_dir>/stroppy/<диск>/<путь>`, где `data_dir` — каталог,
который владелец отдал платформе при подключении машины
(`spec.SSHMachine.DataDir`, правило пути — `spec.ValidMountPoint`; едет на
записи агента меткой `data-dir` → `BroughtMachine.DataDir`, `platformRoot`).
Перед контейнером `data_dir` доказывается настоящим каталогом
(`test -d`, `readlink -f` — путь разрешается в себя) вместо `findmnt`.
Без `data_dir` монтирование на принесённой машине отказано. Монтирования — листья: никакое не лежит под другим монтированием
той же роли (`bind.checkMountOverlap`), включая то, что пишут сохранённые
сервисы стенда (метка контейнера `stroppy-mounts` → `BroughtService.Mounts`).
Перед созданием контейнера платформа сама создаёт каталоги и доказывает их
на машине (`mountPlan`/`confineMounts`: `mkdir`, `findmnt` — смонтированная
ФС в точке диска, `test -d`, `test ! -L`, `readlink -f` — путь разрешается
в себя); иначе отказ `mount_refused`. Точка монтирования диска — вне
системных каталогов, пути — только `[A-Za-z0-9._/-]` (`validMountPoint` в
`pack/decl`). `ulimits` — только `nofile`, `nproc` и `memlock`: конечные до
1048576, `memlock` допускает `-1` (`abi.UlimitAllowed`, `abi.ValidUlimit`).
Из `security_opt` допустимы `no-new-privileges` и `seccomp=unconfined`
(`abi.SecurityOptionAllowed`). `memlock` и `seccomp=unconfined` (MariaDB —
io_uring, YDB — TCMalloc) платформа разрешает только новым одноразовым
машинам (`abi.RequiresDedicatedMachine`; то же — `host.clock_sync`):
`bind.CheckContainerRequirements` отказывает до очереди, когда прогон
сохраняет стенд, привязывает существующий или ставит контейнер на
принесённую либо переиспользуемую машину (`pack/bind/isolation.go`). `/dev/shm` не больше 8192 МБ. Проверки стоят в
пяти местах: конструктор (`pack/decl`), публикация (`check.mounts`,
`check.mountOverlap`), связывание (`bind.checkMounts`, `checkMountOverlap`,
изоляция) и перед созданием контейнера (`prepareMounts`,
`applyContainerSettings`).

Примитивы 1.7: `ref.instances()` (`decl.instancesBuiltin`, резолвер
`Instances(service, sel)` в `internal/packrun/bind.go`) — инстансы сервиса на
каждой машине выборки, разрешаются при развёртывании; `host.sysctl(values)`
принимает функцию машины (`abi.HostSetting.ValuesFn`, движок вычисляет один
раз на машину после связывания — `resolveHostValues` в `hosts.go`, фазы
деплоя Старларк не вызывают); `fmt` выносит удалённые зависимости в
`Widget.Sources` с `Placeholder` (`fmtParam` в `decl.go`), в params — только
локальные значения и литералы. `ctx.save` пишет канонический JSON через
`json.encode` (у файла машины sha256 и размер измеряет сама машина) и
заполняет `FileRef.SHA256`; запись артефакта называется
`<uuid прогона>-file-<ключ>[-<имя повтора шага>]` (`spec.ArtifactName`):
Graphene знает запись по имени в namespace, и имя без id прогона делало одну
запись на все прогоны пайплайна — следующий цеплялся к чужой через
`CreateOrAttach` и терял свой отчёт (121 завершённый прогон на проде без
артефакта, 2026-12-11; симуляция этого не видит). То же правило, что у
контейнеров (`spec.ContainerName`). В пакете нет `math` и встроенных
`min`/`max` (это агрегаты `@test`): арифметика пакета — целочисленная
(`-(-v // step) * step`), свои `_min`/`_max`. Ключи ролей — `[a-z][a-z0-9_]*`
(старые `db-replica` → `db_replica`). Оракул объёма 0.7 — `packs/testdata/v07-pack-coverage.json` и
`packs/parity_test.go` (220 клеток каталога v0.7.71, 262 теста — по тесту на режим
там, где v0.7 запускал клетку в нескольких режимах; каждый
пакет проходит проверки публикации и каждый тест грузится). Старый
компилятор удалён в 0.8; что пакеты воспроизводят и какие различия
записаны — `docs/packs.md`, «Parity with the old compiler». Движки —
`packs/stroppy/postgres@v0` 0.7.0 (семейство: `plain_services(...,
engine)`, `postgres_engine(i)`) и `packs/stroppy/orioledb@v0` 0.1.0
(`orioledb_engine(i)` поверх кусочков семейства). Проверяются обе роли БД
(тюнинг и huge pages реплики — отдельно). Проверки публикации читают тест
пакета по его собственным объявлениям и стендам соседних тестов
(`check.Input.PackageStands`): пакет с несколькими тестами делит исходники.
Замыкание релиза — модуль без `testdata` (`host.ModuleFiles` для присланных
файлов, `resolve.ReadModule` для каталога): фикстуры тестов пакета читает
только `pack test` из каталога пакета. Документ замыкания едет в прогон
одним результатом activity (`stroppy.pack.closure`), движок принимает
полезную нагрузку до 2 МиБ: проверка `closure_too_large` (`host.ClosureSize`,
лимит `spec.MaxClosureBytes` = 1 МиБ) отказывает на публикации, и её
называет локальный `pack test`. Эталонные отчёты тестов `postgres-tpch`
(`testdata/report-full.json`, 32 МБ) делали замыкание в 33 МБ — на
настоящем Graphene каждый его прогон падал с `closure_unavailable`
(`TMPRL1103`, payload exceeded the error limit), а симуляция (`packruntest`
отвечает activity из памяти) этого не видит. Новый код проверки =
`check.Codes` + enum контракта + локали.
Телеметрия прогона: контейнеры получают `OTEL_RESOURCE_ATTRIBUTES`
(`stroppy_run_id`, `stroppy_tenant`, `stroppy_machine`, `stroppy_step`) —
это метки их серий: Victoria хранит имя атрибута как есть (с точкой или
подчёркиванием). Область запроса прогона — метки исполнителя
`graphene.run` и `graphene.namespace` (`spec.ScopeRun`,
`spec.ScopeNamespace`; `runLabels()` в `ctx.go`, `Observability.Labels` от
сервера, прогресс шага в сервере): их несёт каждый ряд прогона — и
собственный ряд контейнера, и ряд, снятый с экспортера (`scrape`), на
котором меток `stroppy_*` нет, — а контейнер их подделать не может. До
0.8.38 область была `stroppy_run_id`, и запросы пакетов по рядам
экспортеров (`db_cpu`, `repl_lag`) ничего не находили. Проверено на проде 2026-12-11: серии
`service.name=stroppy` приходят с `graphene.run`, `graphene.agent`,
`graphene.role=workload` — метки памяти и видимости хранят точки. Исполнитель на каждой машине открывает
локальный приёмник OTLP (SDK `pkg/obs.StartReceiver`, роль `machine`:
loopback и docker0, один случайный порт; адреса — в env исполнителя
`GRAPHENE_OTLP_ENDPOINT` и `…_BRIDGE`), ставит на ресурс метки
`graphene.run/agent/namespace/role` и пересылает в дверь под своей учётной
записью — токен и адрес двери контейнер не знает. Activity
`stroppy.agent.collector` (`activities.Collector`, очередь агента, один раз
на машину) возвращает оба адреса; `r.collectorOf(ctx, agent)` (`ctx.go`) даёт
коллектор машины: адрес из входа прогона (`Observability.OTLPEndpoint`,
осталось от 0.7, сервер 0.8 его не заполняет), иначе loopback приёмника как
`http://host:port`. `Observability.OTLPHeaders` пайплайн не читает, и у
сервера нет настройки, которая его заполнила бы: заголовки коллектора —
учётные данные инсталляции, а контейнеры и пакеты прогона принадлежат
тенанту. Контейнер
`ctx.container`/`ctx.start` идёт в сети хоста и получает его в
`OTEL_EXPORTER_OTLP_ENDPOINT`; сервисы с `scrape` читает исполнитель
(`dockerlib.Spec.Scrape`, серия `scope.name="graphene.obs"`), им адрес не
нужен. `scrape` сервиса — `:9187/metrics` (порт с путём) или путь на первом
порту (`/metrics`); адрес на loopback машины собирает одна функция,
`abi.Service.ScrapeURL`, иная форма — отказ на объявлении сервиса. Адрес
строился из первого порта сервиса при любом значении, и с `:9187/metrics`
получался `127.0.0.1:9187:9187`: до 0.8.20 метрики PostgreSQL, OrioleDB, MPP,
CockroachDB, Picodata и YDB не собирались. `metrics = [pick(...)]` теста —
то, с чем открывается вкладка «Метрики» (проводник метрик с уже выбранными
метриками; `abi.Pick`, ключ уникален в своём роде, слово — `metrics.<key>`):
`name` читается с `fn`, `by`, `agg`, `expr` — целое MetricsQL-выражение без
них; `check` парсит выражение (`queryWidgets`). Кадр серии источника-метрики
страницы пакета несёт метки, которыми легенда различает линии (свои метки
метрики, `machine` без префикса рана, `container`; `metricFrames` в адаптере
Graphene). Воркер прежней версии не знает аргумент `metrics` у `test(...)` и
отказывает пакеты, которые его используют, — сначала выпуск, потом
публикация таких пакетов.
Примитив `ctx.collector(m)` отдаёт пакету объект `collector{endpoint}`:
`std` пишет экспортер в конфиг stroppy (`runs.otlp_export`; stroppy
6.6 не читает OTEL-env, но ресурс берёт из `OTEL_RESOURCE_ATTRIBUTES` через
`resource.Default()`). Без `metrics_url` окно, которое открывает метрика
(`at(...)`), падает `metrics_unavailable` при открытии шага (`openWindows`), а
не опрашивает пустой адрес до лимита шага. На проде
`STROPPY_INFRA_PACKS_RUN_METRICS_URL=http://vmsingle-vm.observability.svc.cluster.local:8428`
(воркер прогона в кластере). Важно: публичный `otel.stroppy.io` с bearer-токеном
для прогонов не нужен и неверен — тот коллектор пишет в Victoria через
`prometheusremotewrite` (атрибуты ресурса уходят в `target_info`), а Graphene
пишет в родной OTLP-приёмник Victoria, где атрибуты ресурса становятся
метками (на сериях 0.7: `graphene_run`, `service_name`).
**Лимит полезной нагрузки.** Всё, что пересекает границу workflow ↔ activity
(аргумент или результат), — одна полезная нагрузка, и движок отказывает в ней
свыше 2 МиБ (`spec.MaxPayloadBytes`, `PayloadSizeLimit` Graphene):
отправленное как есть, вызов не может даже сообщить о сбое и повторяется без
конца (`[TMPRL1103] Attempted to upload payloads with size that exceeded the
error limit`; на проде 2026-12-11 пять прогонов «TPC-H full SF1» висели так в
`stroppy.file.read`, попытки 39–57). Поэтому всё, что растёт с данными
прогона, спрашивается до отправки: `activities.PayloadSize`/`PayloadFits`
(JSON, байты как base64). `ctx.file.read` отвечает `ok=False,
error="too_large"` (`FileReadResult.TooLarge`); `ctx.files.write`, файлы
`service`/`job`/`ctx.container` (`containerFiles`), файл шага хоста и
`ctx.save` (байты — аргумент `graphene.blob.upload-bytes`) валят прогон
типизированным `too_large` (`tooLarge` в `failure.go`; ключ в контракте и
локализациях). Симуляция (`packruntest`) предела движка не видит: обработчик
`stroppy.file.read` в мире применяет то же правило сам; тесты —
`TestHostFSReadFileRefusesWhatTheEngineCannotCarry`, `TestPayloadFits` и
случаи `TestSimulatedPackRun` про too_large (`seed` кладёт файл на машину
через `World.SetFile`).

**Отчёт без лишнего и файл машины.** Отчёт полного набора запросов больше
предела, поэтому его не читают целиком. `ctx.file.read(m, path, omit = [...])`
убирает из JSON-файла члены по пути на самой машине (`pack/jsonomit` — общий
пакет агента и фейка `pack/ctx`: точки разделяют имена, `*` — каждый член
объекта и элемент массива; неверный путь — ошибка пакета до чтения; файл до
64 МиБ, `omitReadMax`; остаток обязан влезть в предел). Документ фильтруется
как байты: член читается сырым (`json.RawMessage`) и разбирается, только пока
путь в него ведёт, — в объекты он не превращается, память агента растёт на
несколько копий файла и не больше; остальное копируется как написано. `ctx.save(f, m =
machine, path = ...)` хранит файл машины как он есть, без предела:
`stroppy.file.digest` даёт sha256 и размер, `artifact.FromAgentFile` грузит
файл агент (`storedFile` в `ctx.go`). Обе формы объявлены в проходе записи
(`recordWalk`), мир симуляции отвечает на них (`graphene.blob.upload-file`
читает файлы мира `packruntest`). `std._collect` читает отчёт без
`metrics.*.series` и без `workload_reports.*.data.runs.*.*.streams.*.queries.*.rows`
(строки результатов запросов — основная масса отчёта полного бенчмарка: 24 МБ
против 71 КБ без них) и сохраняет файл stroppy целиком.

**Запись сохранённого файла — в контексте прогона.** `ctx.save` создаёт артефакт под `r.ctx`,
не под контекстом шага (`frame.ctx` = `workloadContext`): тот отменяется, как только `run()`
вернулся, а загрузка и объявление записи ещё идут — `TryReady` отвечал `canceled`, `keep()`
лишь предупреждал (`saved file upload failed`), и файл не передавался стенду. Так на проде
терялся каждый отчёт (после уникальных имён из 0.8.15 история контрольного прогона показала
успешный declare без всякого transfer). Симуляция не видела этого, пока загрузка отвечала
мгновенно: `TestSimulatedPackRunKeepsFileUploadedAfterTheStep` держит загрузку дольше шага.
Лог воркера прогона читается по имени пода (`kubectl -n graphene logs <pod> -c run`), не по
Deployment, и воркер исчезает через несколько минут после закрытия прогона.

`st.<role>` несёт `vcpu`/`ram_gb`/`generator`, `st.<service>` и `st.<job>` —
что объявили (`image`, `cmd`, `entrypoint`, `files`, `tls`, …). `failure(...)`
хранит позицию: проверка reachable матчит отказ, переданный тесту через
функцию чужого пакета, по месту объявления. TLS-группа прогона — `tls(group,
dir, user)` у service/job и `tls=` у `ctx.container`/`ctx.start`:
activities `stroppy.tls.authority`/`stroppy.tls.key`/`stroppy.tls.sign`
(`internal/activities/tls.go`), монтаж — `internal/packrun/tls.go`; CA на
первой по имени машине узлов группы, ключ узла не покидает свою машину,
между машинами едут только сертификаты. Узловой сертификат именует все
машины стенда, loopback и localhost. Симуляция — `TestSimulatedTLSMounts`.
Параметры скриптов stroppy — `packs/testdata/stroppy-probe.json` (`stroppy
probe -o json`) → генерация `std@v0/stroppy_params.star`
(`packs/stroppy_params_test.go`); при новом релизе stroppy сохранить probe и
перегенерировать (`STROPPY_PARAMS_UPDATE=1`). Для латентности std задаёт ранги
`latency_quantiles` через MetricsQL `label_set` (проверка на реальной
Victoria: `TestIntegrationLatencySeries`; у тестового экземпляра
`-search.latencyOffset=1s`, иначе свежие семплы не видны запросам).
Правило пакета: `i` несёт только входы теста; чужое читается через аргументы.
## Машины (1.5, §10)

Пакет машин не выбирает. Машину каждой роли задаёт привязка запуска:
`spec.Binding.Machines` (`{vcpu, ram_gb, platform, disks}`) или машины
стенда; умолчания нет (`bind.machineOf`: `pack_machine_not_given`,
`pack_machine_invalid`, `pack_machine_and_stand`; диск без `need` и без
размера — `pack_disk_not_sized`). Пустая платформа — семейство провайдера
по умолчанию (`host.Provider.Platform`, yandex — `standard-v3`). Стенд
читает машину в `env.machine(role)` (`bind.RoleMachines`: заказанная или
наименьшая из машин стенда; при проверке публикации — None), `st.<role>`
несёт `vcpu`, `ram_gb`, `generator`. `bind.Declare` — роли, их число и
диски с нуждой на этих входах до связывания (операция исполнителя `roles`,
ручка `POST /runs:roles`). Тесты пакетов `t.stand`/`t.run` принимают
`machines = {role: {...}}`, иначе машина фикстуры 4 vCPU / 16 ГБ; тесты Go
берут `pack/bind/bindtest.Every`. Линейка (`infra.packs.run.lineup`: vCPU
и индекс класса) машин не заказывает — по ней калибровка называет класс
измеренной машины. Калибровка — `activities.CalibJob`
(контейнер `deployments/calib`, `make calib-image`) + `activities.ParseCalib`,
`NameHostStat` до и после (`activities.StealPct`), идёт в `prepareMachines`
параллельно с pull; индекс = 100 × cpu_mt / `reference_vcpu` (пока 0 — не
считается), эффективный класс — `spec.Lineup.NearestClass`; отпечаток —
`spec.HardwareKey` из фактов агента (`NameMachineFacts`, blob из worker plane).
`agentfacts.FromAgent` переводит тот же инвентарь из записи Graphene для
предпросмотра стендов: факты машины стенда — её vCPU и RAM для
`env.machine` и `st.<role>`.
Шум — `armNoise`/`pollSteal` за время теста, p95 против `steal_threshold`: stealing
семплируется отрезками (`stroppy.noise.sample`, одна activity на отрезок: первый
отрезок — два интервала, каждый следующий вдвое длиннее, до `noiseSpan` = 5 минут);
открытый отрезок в конце теста теряется, поэтому короткий тест читается часто, а
длинный платит историей по отрезку, а не по чтению.
Кэш замера — `PackRun.Calibs` по имени машины (заполняет стенд, 1.6).

## Правила workflow-кода (`internal/packrun`, `internal/probe`)

- **Recording pass.** `recordWalk` (`packrun.go`) объявляет ВСЕ activities,
  kinds (оба провайдера), docker/agent/artifact/stand на нулевом проходе.
  Новая activity → `activities.Register` + константа `Name*`; новый k8s kind →
  `Provider.Record`. `TestRecordingDeclaresEveryActivity` (`internal/packrun`)
  прогоняет проход через `pipeline.Prepare` и требует каждую константу `Name*`
  пакета `activities` среди обнаруженных: на настоящем Graphene необъявленная
  activity падает как `undiscovered-activity` при первом вызове, а симуляция
  (`packruntest`) отвечает активности сама и пропуска не замечает. Число для
  сверки: `GRAPHENE_MANIFEST=1 ./stroppy-pack-run | jq '.activities|length'`.
  Библиотека Docker держит имена при себе: тест требует и их (`docker.install`,
  `docker.container.run`, `docker.container.remove`, `docker.job`); `docker.job` —
  вызов, а не ресурс, проход видит его только через
  `activity.Activity(ctx, agent, dockerlib.Job(...))` в `recordWalk`.
- Долгая activity молчит не дольше `longSilence` (30 минут): контейнер шага, ожидание
  метрики, отрезок шума (`agentOptions`, `awaitMetric`, `pollSteal`). Агент
  переподключается к двери около ста секунд при рестарте Graphene; сердцебиение
  в минуту движок приняло за мёртвого исполнителя и перезапустило загрузку TPC-DS
  на MySQL с нуля (прогон `0ac5ffb9`, 2026-12-11: `docker.job` и
  `stroppy.metric.await`, попытка 2, `activity Heartbeat timeout`). Пять минут
  не пережили одиннадцать минут простоя кластера с Graphene (2026-12-17): повтор
  `docker.job` заменил контейнер, и бенчмарк TPC-DS через три часа начался
  заново. Короткие activity держат минуту: их повтор дёшев и приходит скорее.
- Activity, молчащая дольше своего heartbeat (по умолчанию 30 с), убивается
  Graphene («Heartbeat timeout»). Долгие тела бьют сердце сами: pull и job —
  через `operationHeartbeat`, проба сети — на каждую попытку dial (`probeBeat`).
  Тест считает удары через контекст (`probeBeatKey`): Temporal доставляет удары
  воркера пачками.
- Сбой ctx-примитива внутри `run()` (контейнер, файл, команда хоста) —
  типизированный сбой платформы (`platform(spec.FailDeploy, …)`); Starlark лишь
  выносит ошибку из `run()`, и `outcomeOf` сохраняет её тип и ключ: это
  ключ платформы (`deploy_failed`) с шагом пакета, а не
  `package`/`evaluation_failed`.
- Идентичность машины (`stroppy.agent.facts`) — состояние записи агента
  (entity `agent`, describe-запрос через клиент воркера, `activities.IdentityOf`):
  инвентарь из hello лежит на записи, отдельного блоба нет. Activity идёт в
  очередь run-воркера; неудачное чтение лишает отчёт идентичности (отпечаток
  тогда по классу), а не прогон.
- Детерминизм: итерация только по отсортированным ключам
  (`slices.Sorted(maps.Keys(...))`, `topo.SortedKeys`); никаких `map` range
  в workflow.
- `parallel()` — workflow-горутины; внутри НЕ вызывать `ToStand`
  (`pipeline.Context{Context: gctx}` теряет pipelineId).
- Deploy обеспечивает Docker через `dockerlib.Install()` на машинах с
  контейнерами; установка идемпотентна, машины готовятся параллельно, ошибка
  останавливает deploy и запускает cleanup.
- Проверка связности (`netcheck.go`, `netPlan`) — последний шаг deploy:
  каждая объявленная связь стенда (`Stand.Links`) дозванивается до
  обслуживающего порта сервиса (первого объявленного) или ssh машины —
  критично; каждый порт каждого сервиса набирается со всех остальных машин
  мягко (порт, который открывает не каждый узел — master, monitor, — уронил
  бы исправный стенд): неудача мягкого пути — предупреждение и путь в
  отчёте (`critical: false`), прогон идёт. Всё через `stroppy.net.probe`
  (dial 3 с, окно 60 с, activity 2 мин, `AtMostOnce`). Неудачный путь снимает оба конца
  `stroppy.net.snapshot` (метка `probe`) и валит deploy. Упавший прогон
  снимает каждую ещё не снятую машину (`failure`), завершённый — каждую
  (`final`), `ctx.snapshot(machine)` пакета — `snapshot<n>` (`snapshotAll`,
  `capture` в `netcheck.go`). Снимок — артефакт
  `spec.SnapshotArtifactName` (`<run>-netdiag-<метка>-<машина>`), запись в
  `r.ctx`, передача стенду на `spec.ArtifactRetention` — в `keep` вместе с
  сохранёнными файлами (ToStand из фазы невозможен). Milestone
  `network.checked` повторяется после каждого снимка и несёт все пути и
  все снимки на этот момент (`snapshots: [{machine, artifact}]`): сервер
  берёт последний.
  Путь в milestone — `activities.NetPath` (`from` — машина, которая набирала,
  `to` — машина, которую набирали; порт, адрес, исход): его читает сервер
  (`internal/domain/run/connectivity.go`), и `TestConnectivityReadsThePipelinesPath`
  держит обе стороны на одном типе. Проба набирает порт на адресе
  (`dialAddress`), а не голый адрес.
- **История рана растёт от изменений, не от времени.** Ран — один workflow
  без continue-as-new (в SDK его нет: рана — живое состояние Go, нить Starlark
  и корутины), а Temporal завершает выполнение на `limit.historyCount.error`
  (51 200 событий) или `limit.historySize.error` (50 МБ): identity
  `history-service`, reason `Workflow history count exceeds limit.`, без
  уборки — машины рана остаются до удаления рана. Поэтому из workflow ничего
  не опрашивает по таймеру: ожидание метрики — одна activity
  `stroppy.metric.await` (`activities.MetricAwait`: сама спрашивает Victoria
  каждые `ProgressIntervalMS`, бьёт сердцебиение, отвечает, когда значение
  broke bound и продержалось `Hold`), а прогресс открытого шага сервер
  читает из Victoria сам (`run.Progress` в сервере: окно при открытии несёт
  выражения `spec.StepWindow.Ratio`/`Activities`, событие `run.progress`
  удалено). `watchSignals`, `waitUntil` и `armAlerts` ходят через
  `awaitMetric` (`ctx.go`); `armProgress` и `r.metric` удалены. Замер шума —
  отрезками `stroppy.noise.sample` (`pollSteal` в `calibrate.go`): до этого
  каждые 30 секунд на машину писались таймер, activity и задача workflow
  (54 события в минуту на две машины — единственный периодический источник
  после выноса опросов). Каждый
  вызов activity — 3 события истории, каждая задача workflow — 3, каждый
  `events.Emit` — ещё и сигнал `entity-note` в историю рана (≈8 событий на
  веху): в историю пишутся только вехи, меняющие решения. Мерить:
  `temporal workflow describe run/<uuid> --output json` →
  `workflowExecutionInfo.historyLength` (до изменения: контрольный прогон
  TPC-C, 15 минут, 4334 события, ≈17 тыс. в час — три часа жизни).
  Завершение по лимиту выглядит в консоли как `failed`; причина из Temporal
  попадает в событие `run-terminated` Graphene с его следующей версией.
- У шага нет предела: план (`expected`) — только оценка для формы и ETA,
  TPC-DS на большом масштабе законно идёт сутками. Единственная граница
  времени — `run_timeout` прогона (`execute` в `packrun.go`): по его
  истечении отменяется контекст фаз, действие (`ctx.container`, `ctx.start`,
  `ctx.command`, `ctx.sleep`) останавливается сразу (activity `docker.job`
  библиотеки при отмене снимает контейнер), и прогон ждёт фазы, прежде чем
  вернуть `run_timeout`. Симуляция: `JobHang` в
  `packruntest.Options` держит job до отмены activity (`World.StoppedJobs`),
  случай «the run's bound stops a hanging container»; подвешивать только
  job'ы `-ctx-`, иначе зависает калибровочный `stroppy-calib` этапа
  развёртывания. `println` и логгер workflow в симуляции не видны —
  отлаживать через состояние мира.
- Уже скачанный образ с `@sha256:` используется локально без обращения
  в registry; mutable tag всегда обновляется. Сетевые ошибки pull
  повторяются с растущей паузой в пределах activity deadline; auth/manifest
  ошибки не превращаются в бесконечные повторы.
- Healthcheck принимает Docker-формы `CMD` и `CMD-SHELL`, а также прямой argv.
- `keep` → `ToStand(infra.Root, KeepFor)` после результата; иначе cleanup
  interceptor Graphene сносит всё каскадом от корня прогона. Сохранённые
  файлы и артефакты передаются stand на `spec.ArtifactRetention`.

## Правила activities (`internal/activities`)

- Heartbeat вложенных Docker/auth/readiness-операций использует исходный
  контекст activity. Temporal сохраняет первый контекст для отложенной отправки;
  отмена краткого probe не должна отменять всю activity. Bind выполняется
  один раз, дочерние операции сохраняют собственные deadline.
- Тело = чистая функция `(ctx, Req) (Res, error)`; `Res` обязателен
  (`activity.Fn`). Ошибка = ретрай по политике, поэтому «плохой результат»
  (нет прав, сломан профиль) возвращается В результате с `nil` err.
- Агентские activities работают в run-workspace агента
  (`machine.Workspace()`); относительный `Dir` резолвится от него, путь
  одинаков на хосте, в контейнере агента и для docker daemon (bind-mount).
- Kubernetes-доступ принадлежит инсталляции Graphene: `k8slib.NewClientInCluster`
  использует projected ServiceAccount воркера, назначенную через
  `managed.pod_template`. Сервер Stroppy Cloud не имеет Kubernetes-клиента или
  kubeconfig. Настройка YC-инсталляции: `live/tools/install_graphene_access.py`.
- `stroppy-provider-config` проверяет cloud-реквизиты и создаёт через activity
  адаптера постоянные `ProviderConfig` и Secret профиля. Имя включает хеш
  namespace и UUID профиля; Secret живёт в `stroppy-provider-credentials`.
  Реквизиты разрешаются в activity; в Temporal передаются только ссылки.
- Сеть профиля YC (`providerconfig/network.go`, activity
  `stroppy.provider.network`, heartbeat): при `network.kind=create` ensure
  создаёт `vpc.Network` `spec.ProfileNetworkName(<ProviderConfig>)`, а при
  `public_ips: false` — общий NAT `-nat` и `RouteTable` `-routes`
  (0.0.0.0/0 → NAT), с метками профиля, и ждёт Ready (отказ облака по
  квоте/правам — сразу ошибка). Уже существующий свой объект не меняется;
  объекты, которых настройки больше не просят, удаляются, когда прогонов нет.
  `existing` — сеть пользователя (`network_id`, `route_table_id`), ничего не
  создаётся. Свои сетевые объекты профиля не считаются использованием
  ProviderConfig. Ensure: verify → ProviderConfig → сеть; delete: сеть
  (`unused`: ни одной подсети/VM прогонов, затем routes → nat → net с
  ожиданием) → ProviderConfig → Secret.
- Обычный run выполняет `stroppy.provider.check-config`, без записи конфигурации:
  ProviderConfig и сеть профиля должны существовать и быть Ready; результат
  отдаёт id общей таблицы маршрутов (`provision.Shared`). Завершение run не
  удаляет настройки профиля. Удаление профиля — отдельный lifecycle run (см.
  выше). После успеха сервер удаляет Graphene-секреты и запись профиля. Чужие
  ресурсы не перезаписываются.
- `bootstrap.py` и `bootstrap-token.yaml` относятся к историческим прогонам
  контракта 1.x. Новым tenant не нужны kubeconfig и постоянные K8s-токены.

## Имена и сеть

- Имена облачных ресурсов: `stroppy-<tenant>-<run8>-...`
  (`spec.CloudNamePrefix`, `provision.NewNames`); сервер читает прогон из
  имени машины обратно (`spec.RunOfCloudName`) — так он находит утёкшие машины; агенты `<run8>-<machine>` (`spec.AgentName`). Сеть профиля YC — `<ProviderConfig>-net/-nat/-routes`.
- Сеть YC: одна на профиль (квота `vpc.networks.count` — дефицитная). Прогон
  создаёт в ней только свою SG и по подсети на зону (`spec.YandexZones`:
  машины по порядку, затем зоны dedicated YDB). CIDR подсетей выделяет сервер
  из `pool_cidr` профиля при допуске и кладёт в `network.subnets`; без блока
  для зоны provision падает до объявления чего-либо — своего диапазона прогон
  не придумывает. SG пускает внутренний трафик только из своих подсетей, так
  что соседние прогоны в одной сети изолированы. Приватным машинам — таблица
  маршрутов профиля; если её у профиля нет (public-профиль с приватной
  машиной, `existing` без `route_table_id`), прогон создаёт свой NAT и маршруты.
- Дерево владения (`pipeline.Parent`) = порядок удаления: Graphene удаляет
  детей раньше родителя, сиблингов — одновременно. Ресурс, который облако
  не удалит, пока жив другой (сеть с подсетями, подсеть с VM, шлюз AWS с
  публичными адресами машин), — предок того. Сейчас цепочки линейные: YC
  SG → (свой шлюз → маршруты) → подсети → VM/диски (managed YDB — под
  подсетями), сеть профиля вне дерева; AWS VPC → IGW → маршруты → подсеть →
  SG → VM. Каждый облачный ресурс объявляется с `failedOn[T]()`:
  отказ облака по квоте/правам завершает объявление сразу. Лимит частоты
  запросов к API (YC `ResourceExhausted … Request quota exceeded`, AWS
  `RequestLimitExceeded`/`Throttling`) отказом не считается: контроллер
  повторяет вызов сам, объявление ждёт до своего таймаута.
- Контейнеры Docker и их Graphene-записи именуются `<полный-run-UUID>-<name>`
  (`spec.ContainerName`): это разделяет одновременно работающие прогоны в
  одном namespace.

## Зависимости (не трогать без причины)

- provider-yc v0.14.0 (импорт только versioned `apis/cluster/*/v1alpha1`,
  корень `apis` тянет pre-release `common/v2`), provider-aws/v2 v2.6.0
  (типы с суффиксом `_2`), crossplane-runtime/v2 **v2.2.0** (≥2.3.3 без
  `apis/common/v1`), k8s 0.36.3, controller-runtime 0.24.0, docker
  v28.5.2+incompatible (v29 переехал в moby/moby/api).

## Симуляция прогона (pipelinetest)

`internal/packrun/sim_*_test.go` гоняют ВЕСЬ workflow `stroppy-pack-run` на
`pipelines/packruntest` поверх `pipeline/pkg/pipelinetest` (Temporal testsuite
+ модель ресурсов/агентов/cleanup/stand) с адаптерами `library/k8s/k8stest`
и `library/docker/dockertest`: ни облака, ни docker, ни сервера. Покрыто:
happy path, ненулевой exit как данные, `ctx.fail` test/tool, ошибка пакета с
позицией, `service_not_ready`, registry недоступен, cancel во время шага,
срок прогона, `keep` → stand, `bind.stand` → отказ (`sim_test.go`);
калибровка, кэш замера и шум (`sim_calib_test.go`); стенды и принесённые
машины (`sim_stands_test.go`); диски, монтирования, хост, sysfs, workspace,
`ctx.save`. `internal/providerconfig/*_test.go` — ensure/delete сети профиля
(fake dynamic client) и порядок activities. `internal/probe/sim_test.go` —
verify/quotas. Правило: любой новый шаг workflow — сначала сюда, потом на
кластер.

Ловушка Temporal: контексты выводятся по конкретному типу — в
`workflow.WithCancel/Go/NewWaitGroup/AwaitWithTimeout` отдавать
`ctx.Context` (встроенный `workflow.Context`), не `pipeline.Context`,
иначе `panic: cancelCtx not found` на первом же параллельном ожидании.
Вторая ловушка того же рода: блокироваться (`Future.Get`, `Receive`,
`events.Emit`, activity) можно только контекстом своей корутины — внутри
`workflow.Go` тело берёт свой параметр, а фаза, работающая в корутине,
эмитит через контекст фазы, не через корневой `r.ctx`: иначе
`trying to block on coroutine which is already blocked`. И третья:
`OnAgentActivity` — конфигурация до запуска; из `OnDeclare` во время
выполнения нельзя, для activity по имени используйте `w.Handle`.
Четвёртая: детектор дедлока Temporal меряет стеночное время одной задачи
workflow — на проде 1 с; в виртуальном времени под загруженным `-race`
один ход занимает дольше, и `[TMPRL1101] Potential deadlock detected` —
ложный сигнал. С pipeline v0.2.31 `pipelinetest.Install` сам ставит
детектору дедлока и таймаут среды 10 секунд (`testTimeout`): явные
`worker.Options{DeadlockDetectionTimeout: ...}` не нужны, а настоящий
блокирующий вызов всё равно падает — по таймауту среды.

## Проверка

```
cd pipelines
go test ./... -count=1               # golden: -update
go test ./pack/... -count=1 -race    # платформа пакетов
golangci-lint run --config ../.golangci.yaml ./...
make -C .. build-pipelines           # bin/stroppy-*
GRAPHENE_MANIFEST=1 ../bin/stroppy-pack-run | jq '.activities|length'
```

## Pipeline input contract

The versioned handoff is [live/tests/platform/contracts/HANDOFF.md](live/tests/platform/contracts/HANDOFF.md).
`spec.ContractVersion` and `contract.lock.json` identify the reviewed interface.
Run `make contract-check` from the repository root. Do not silently change
field meanings/defaults, merge rules, diagnostic scopes or result projections
under the same contract version; follow the handoff compatibility policy.

A package run's input is `spec.PackRun`; the service pipelines take
`spec.ProviderVerify`, `spec.Quotas` and `spec.ProviderConfig`, each with
its schema under `schemas/spec`.

Docker library 0.3.4 and pipeline SDK 0.2.13 ship scraped metrics as samples
with their original timestamps and kinds. Do not route scraped counters through
periodically re-exported gauges. Live CPU acceptance includes exporter shutdown
and the interval after teardown, not only the workload phase.
