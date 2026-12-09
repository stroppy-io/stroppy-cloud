# pipelines — Graphene-пайплайны stroppy

Отдельный Go-модуль `github.com/stroppy-io/stroppy-cloud/pipelines`. Без
go.work: сервер подключает `schemas`/`spec` как обычную зависимость по версии
(тег `pipelines/vX.Y.Z`). Четыре публикуемых бинарника, каждый — один `pipeline.Main`:

| Бинарник | id | Что делает |
|---|---|---|
| `cmd/provider-verify` | `stroppy-provider-verify` | Проверка ключа/прав провайдера, read-only, ничего не создаёт |
| `cmd/provider-config` | `stroppy-provider-config` | Проверка YC/AWS + постоянная конфигурация профиля; удаление с проверкой использования |
| `cmd/quotas` | `stroppy-quotas` | Квоты и usage compute/vpc провайдера |
| `cmd/pack-run` | `stroppy-pack-run` | Интерпретатор 0.8: `run(ctx, i, st)` опубликованного теста на стенде, который платформа провижнит, разворачивает и сносит вокруг него (`internal/packrun`, вход — `spec.PackRun`, выход — `spec.PackResult`; правила — `docs/packs.md`) |

Все входы/выходы — `spec/` (Go-зеркало схем `schemas/spec/*`), протестировано
на совпадение через `Bake` (`spec/spec_test.go`).

## Раскладка

```
spec/                 Run, ProviderVerify, Quotas + Result'ы; Duration ("5m")
schemas/              все schemapb-схемы продукта (свой AGENTS.md)
workflows/            публичная дверь к телу stroppy-run: id, Run,
                      wire-имена activities + алиасы payload'ов, имена milestones —
                      для симуляции настоящего workflow вне модуля (e2e сервера)
internal/run          workflow stroppy-run: run.go (фазы), deploy.go, workload.go,
                      template.go (${ip:...}), phase.go (milestones+parallel), record.go
internal/provision    Provider{Kind,Scheme,Provision,Record}: yandex.go, aws.go → Infra
internal/activities   тела activities (воркер: creds.go; агент: hostprep/files/docker/stroppy)
internal/cloud        SDK-клиенты yc/aws для verify/quotas
internal/probe        тела пайплайнов verify/quotas
internal/events       Emit(ctx, name, payload) — milestones для проекции сервера
internal/topo         toposort/GroupBy/Slug — чистые, тестируемые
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
несколько ролей; ниже номинала — предупреждение; `reuse` → `spec_mismatch`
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
`pack/decl`). `ulimits` — только `nofile` и `nproc`, конечные, до 1048576
(`abi.UlimitAllowed`). Из `security_opt` допустим только
`no-new-privileges`; `/dev/shm` не больше 8192 МБ. Проверки стоят в четырёх
местах: конструктор (`pack/decl`), публикация (`check.mounts`,
`check.mountOverlap`), связывание (`bind.checkMounts`, `checkMountOverlap`)
и перед созданием контейнера (`prepareMounts`, `applyContainerSettings`).
Вид, которому нужно больше (pg-noop — `seccomp=unconfined`, `memlock -1`),
просит платформу, а не пакет.

Примитивы 1.7: `ref.instances()` (`decl.instancesBuiltin`, резолвер
`Instances(service, sel)` в `internal/packrun/bind.go`) — инстансы сервиса на
каждой машине выборки, разрешаются при развёртывании; `host.sysctl(values)`
принимает функцию машины (`abi.HostSetting.ValuesFn`, движок вычисляет один
раз на машину после связывания — `resolveHostValues` в `hosts.go`, фазы
деплоя Старларк не вызывают); `fmt` выносит удалённые зависимости в
`Widget.Sources` с `Placeholder` (`fmtParam` в `decl.go`), в params — только
локальные значения и литералы. `ctx.save` пишет канонический JSON через
`json.encode` и заполняет `FileRef.SHA256`. В пакете нет `math` и встроенных
`min`/`max` (это агрегаты `@test`): арифметика пакета — целочисленная
(`-(-v // step) * step`), свои `_min`/`_max`. Ключи ролей — `[a-z][a-z0-9_]*`
(старые `db-replica` → `db_replica`). Золотой паритет старого компилятора. Оракул объёма 0.7 — старый каталог;
`internal/domain/compile/parity_matrix_test.go` держит три факта: каждая
клетка каталога (kind × протокол × скрипт, 220 клеток; виды, к которым
платформа только подключается, — по протоколам) названа в `workloadTests`, и
каждый названный тест грузится; каждый пакет `packs/stroppy` проходит проверки
публикации без ошибок и не содержит теста вне матрицы (`stroppy/iceberg` —
новинка 0.8); языки пакета называют одни ключи. Стенды:
`parity_test.go` — PostgreSQL и OrioleDB, `parity_{mysql,mpp,distributed,
picodata,pg_noop}_test.go` — остальные kind'ы, каждый на всех версиях
каталога. Нагрузки: `parity_workloads_test.go` — каждый скрипт каталога на
каждом движке, который ему дал каталог (стенд, argv stroppy против старого
конфига, итоги против старого headline на реальных отчётах 6.6.0). Движки —
`packs/stroppy/postgres@v0` 0.7.0 (семейство: `plain_services(...,
engine)`, `postgres_engine(i)`) и `packs/stroppy/orioledb@v0` 0.1.0
(`orioledb_engine(i)` поверх кусочков семейства). Проверяются обе роли БД
(тюнинг и huge pages реплики — отдельно). Проверки публикации читают тест
пакета по его собственным объявлениям и стендам соседних тестов
(`check.Input.PackageStands`): пакет с несколькими тестами делит исходники. Для латентности std задаёт ранги
`latency_quantiles` через MetricsQL `label_set` (проверка на реальной
Victoria: `TestIntegrationLatencySeries`; у тестового экземпляра
`-search.latencyOffset=1s`, иначе свежие семплы не видны запросам).
Правило пакета: `i` несёт только входы теста; чужое читается через аргументы.
## Машины (1.5, §10)

Линейка — конфиг ядра (`infra.packs.run.lineup`: vCPU и индекс класса, ГБ/vCPU
профиля памяти), ключи — словарь языка (`pack/abi.Sizes/Mems`), сервер не
стартует с иной. `pack/bind.Bind(..., lineup, ...)` читает её из входа прогона;
провайдер даёт семейство по профилю памяти (`host.Provider.Platform`,
yandex: standard-v3/highcpu-v3/highmem-v3). Калибровка — `activities.CalibJob`
(контейнер `deployments/calib`, `make calib-image`) + `activities.ParseCalib`,
`NameHostStat` до и после (`activities.StealPct`), идёт в `prepareMachines`
параллельно с pull; индекс = 100 × cpu_mt / `reference_st` (пока 0 — не
считается), эффективный класс — `spec.Lineup.NearestClass`; отпечаток —
`spec.HardwareKey` из фактов агента (`NameMachineFacts`, blob из worker plane).
`agentfacts.FromAgent` переводит тот же инвентарь из записи Graphene для
предпросмотра стендов: известный недостаток vCPU даёт предупреждение, а не
отказ. Без фактов сравнение не делается.
Шум — `armNoise`/`pollSteal` за время теста, p95 против `steal_threshold`.
Кэш замера — `PackRun.Calibs` по имени машины (заполняет стенд, 1.6).

## Правила workflow-кода (`internal/run`, `internal/probe`)

- **Recording pass.** `record.go` объявляет ВСЕ activities, kinds (оба
  провайдера), docker/agent/artifact/stand на нулевом проходе. Новая
  activity → `activities.Register` + константа `Name*`; новый k8s kind →
  `Provider.Record`. Проверка публикуемого пакета: `GRAPHENE_MANIFEST=1 ./stroppy-pack-run`.
- Детерминизм: итерация только по `infra.Order`, `topo.SortedKeys`,
  `topo.GroupBy`; никаких `map` range в workflow.
- `parallel()` — workflow-горутины; внутри НЕ вызывать `ToStand`
  (`pipeline.Context{Context: gctx}` теряет pipelineId).
- Фазы: `provisioning → deploying → workload → collecting → teardown`,
  каждая через `phase[T]` (milestones `phase.started/finished/failed`, panic
  от `Ready` перехватывается и перекидывается).
- Deploy после пользовательских host_prep обеспечивает Docker через
  `dockerlib.Install()` на первом runner и всех машинах с контейнерами.
  Установка идемпотентна, машины готовятся параллельно; ошибка останавливает
  deploy и запускает cleanup. Входу не нужны install-скрипты для Docker.
  Docker library 0.3.4 отправляет heartbeat сразу и каждые 15 секунд;
  pipeline задаёт минутный heartbeat timeout и 15 минут на попытку установки.
- Проверка связности (`netcheck.go`) — последний шаг deploy, после healthy
  всех контейнеров и до workload. Каждая машина через `stroppy.net.probe`
  параллельно TCP-дозванивается до опубликованных host-портов
  (`spec.Container.Ports`) всех остальных машин, runner — ещё и до endpoint
  workload (кроме noop и managed YDB; совпадает с портом базы — тот помечается
  обязательным). Dial 3 с, неудачный путь повторяется до окна 60 с, activity
  2 мин, `AtMostOnce`; здоровый прогон тратит один раунд. Окно покрывает машину,
  чьи опубликованные порты открываются через несколько секунд после healthy
  контейнеров (правила SG свежей YC-ВМ устаканиваются поздно): окно 10 с валило
  узел Picodata, который слушал на 38-й секунде. Исход пути:
  `ok | refused | timeout | other` (enum `ConnectivityOutcome`).
- Для машин на обоих концах неудачного пути `stroppy.net.snapshot` снимает
  на хосте (`machine.Shell`, только чтение, 10 с и 64 KiB на команду):
  `ip -br addr`, `ip route`, `ip neigh`, `ss -ltnp`, `ss -tn state syn-sent`,
  `iptables-save`/`nft list ruleset` (если есть), sysctl портов/rp_filter/
  forward, хвост `dmesg`, `/etc/sysctl.d/90-stroppy-*.conf`, журналы ядра и
  системы с уровня warning с момента загрузки (soft lockup, RCU stall, OOM,
  watchdog сервисов), `/proc/cmdline` и `kernel.printk` (консоль, куда ядро
  пишет), процессы с nice/приоритетом/CPU, PSI и `meminfo`, как завершились
  контейнеры (exit code, OOMKilled), `df -h` и крупнейшие каталоги `/data`
  (`du`), ошибки из логов СУБД в каталогах `/data` (activity 5 мин на все
  команды). Файл
  `netdiag/<probe|reach>-<machine>.txt` → артефакт
  `<run8>-netdiag-<probe|reach>-<machine>` на 30 дней.
- Политика: неудачный путь до порта контейнера kind `database`/`proxy`/
  `coordinator` (без kind — serving-контейнер роли) или до endpoint валит
  deploy ПОСЛЕ снимков: `connectivity: db-3:26257 unreachable from db-1
  (timeout)`. Порты `exporter`/`addon` только предупреждают: экспортёр на
  localhost или завершившийся init-сайдкар не повод терять прогон. Отказ
  самой probe-activity — тоже предупреждение (пути записаны как `other`).
  Упавшее ожидание `stroppy.database.reachable` в workload записывает путь
  runner → endpoint, снимает оба конца (`reach`) и повторяет milestone.
- Упавший deploy или workload (не отменённый) снимает тем же
  `stroppy.net.snapshot` каждую машину, у которой ещё нет снимка, до
  teardown: хвост `dmesg` и сеть называют то, чего нет в ошибке прогона
  (OOM, ошибка диска, обрыв связи). Артефакт
  `<run8>-netdiag-failure-<machine>` на 30 дней, в `result.artifacts`.
  Прогон с завершившимся workload снимает каждую машину так же в конце
  (`<run8>-netdiag-final-<machine>`): остановки ядра и заполнение дисков,
  которые не уронили прогон, видны по успешным прогонам тоже.
- Milestone `network.checked`: `stage` (deploy|workload), `total`, `failed`,
  `critical`, `pairs[]` (неудачные первыми, не больше 2000), `snapshots[]`
  (`machine`, `artifact`). Артефакты снимков входят в `result.artifacts`,
  в том числе частичного результата провалившегося deploy.
- Уже скачанный образ с `@sha256:` используется локально без обращения
  в registry; mutable tag всегда обновляется. Сетевые ошибки pull (в том
  числе запоздавший ответ зеркала) повторяются до пяти раз с растущей паузой
  в пределах activity deadline; auth/manifest ошибки не превращаются в
  бесконечные повторы.
- Загрузка образа отправляет heartbeat сразу и каждые 15 секунд независимо
  от Docker progress, включая ожидание HTTP-ответа registry. Молчание Docker
  не означает потерю activity; общий deadline загрузки продолжает действовать.
- Node-exporter читает rootfs, procfs, sysfs и udev машины через read-only
  `/host`; `--path.rootfs` сам по себе не перенаправляет остальные пути.
  Версия 1.12.1 читает `ID_SERIAL` virtio-дисков YC, включая имя `data`.
- Healthcheck принимает Docker-формы `CMD` и `CMD-SHELL`, а также прямой argv.
  `CMD-SHELL` использует shell образа (по умолчанию `/bin/sh -c`); маркеры
  не передаются как имена исполняемых файлов. Ошибка exec сохраняется в диагностике.
- Развёрнутая БД перед первым сегментом ждётся с раннера по TCP
  (`stroppy.database.reachable`, до 5 минут): healthcheck контейнера идёт на
  машине БД, а путь от раннера (правила SG новой сети) может открыться позже,
  чем Stroppy ждёт первого подключения (5 с). DSN без host:port и noop не ждутся.
- Managed YDB перед workload проверяется тем же образом Stroppy: TCP, TLS/IAM
  и read-only SELECT 1. Readiness ограничена пятью минутами, не входит в нагрузку;
  её конфиг и журнал попыток сохраняются отдельными артефактами с общим retention.
- Managed YDB использует JSON-ключ сервисного аккаунта из профиля Graphene.
  Образ с capability `ydb_service_account_key_file=1` получает отдельный
  приватный key-файл 0600 и runtime-конфиг с `serviceAccountKeyFile`.
  IAM-токены получает и обновляет официальный YDB SDK внутри Stroppy;
  собственного refresh loop и изменяемого token-файла нет. Проверка TLS
  IAM включена независимо от настройки TLS базы. Файлы удаляются после run,
  включая ошибку/отмену; публичный конфиг и артефакты ключа не содержат.
  Для старых образов остаётся разовый IAM-токен только при deadline activity
  минимум за минуту до expiry; длинный сегмент требует поддержки key-файла.
  Возможность проверяется через `stroppy version --json`, а не по имени тега.
- Отменённая или просроченная activity сегмента останавливает свой контейнер
  stroppy (SIGTERM, 10 с на отчёт, затем kill) на собственном дедлайне:
  брошенная нагрузка не должна грузить базу под следующим сегментом.
- Сегменты workload — последовательно, `AtMostOnce`, таймаут
  `duration*1.5 + warmup + 30m + 3 мин на ГБ загружаемых данных`
  (`spec.SegmentDataGB`, если шаги сегмента включают `load_data`) по
  умолчанию; явный segment.timeout
  задаёт deadline activity после отдельного idle wait warmup.
- `Keep` → `ToStand(infra.Root, KeepFor)` после результата; иначе cleanup
  interceptor Graphene сносит всё каскадом от корня прогона (YC — его SG,
  AWS — VPC). Сеть профиля YC корнем прогона не является и с ним не удаляется.
- Загруженные артефакты перед возвратом результата передаются stand:
  конфиги без TTL (до явного удаления), логи сегментов и baseline — 30 дней.
  Они переживают cleanup run; срок не зависит от Keep инфраструктуры.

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

## Плейсхолдеры и env (контракт с сервером)

- `${ip:<machine>}`, `${ip:role:<role>}`, `${ips:role:<role>}`,
  `${public_ip:<machine>}` — в env/cmd/files контейнеров и env workload.
  Неизвестное имя/роль — ошибка до деплоя.
- Подключение к БД: `workload.url` RunSpec (с плейсхолдерами) + `driver_type`
  + `driver` (lowerCamel-ключи `drivers.default` stroppy-config.json) — пайплайн
  только пишет их в конфиг. Никакого env-моста: stroppy 6 типизирован.
- Имена облачных ресурсов: `stroppy-<tenant>-<run8>-...`; агенты
  `<run8>-<machine>`. Сеть профиля YC — `<ProviderConfig>-net/-nat/-routes`.
- Сеть YC: одна на профиль (квота `vpc.networks.count` — дефицитная). Прогон
  создаёт в ней только свою SG и по подсети на зону (`spec.YandexZones`:
  машины по порядку, затем зоны dedicated YDB). CIDR подсетей выделяет сервер
  из `pool_cidr` профиля при допуске и кладёт в `network.subnets`; без блока
  для зоны provision падает до объявления чего-либо — своего диапазона прогон
  не придумывает. SG пускает внутренний трафик только из своих подсетей, так
  что соседние прогоны в одной сети изолированы. Приватным машинам — таблица
  маршрутов профиля; если её у профиля нет (public-профиль с приватной
  машиной, `existing` без `route_table_id`), прогон создаёт свой NAT и маршруты.
- Машины YC с `core_fraction` 100 создаются с программно ускоренной сетью
  (`networkAccelerationType: software_accelerated`): пакеты обрабатывают
  ядра хоста, и задержка раннер → база не конкурирует с нагрузкой. Ниже
  полного ядра YC её не включает — такие машины остаются `standard`.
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
- Контейнеры Docker и их Graphene-записи именуются `<полный-run-UUID>-<name>`;
  логическое имя остаётся в RunSpec, depends_on, событиях и метке
  `stroppy-container`. Healthcheck и flow-ссылки используют физическое имя.
  Это разделяет одновременно работающие прогоны в одном namespace.

## Зависимости (не трогать без причины)

- provider-yc v0.14.0 (импорт только versioned `apis/cluster/*/v1alpha1`,
  корень `apis` тянет pre-release `common/v2`), provider-aws/v2 v2.6.0
  (типы с суффиксом `_2`), crossplane-runtime/v2 **v2.2.0** (≥2.3.3 без
  `apis/common/v1`), k8s 0.36.3, controller-runtime 0.24.0, docker
  v28.5.2+incompatible (v29 переехал в moby/moby/api).

## Симуляция прогона (pipelinetest)

`internal/run/sim_test.go` гоняет ВЕСЬ workflow `stroppy-run` на
`pipeline/pkg/pipelinetest` (Temporal testsuite + модель ресурсов/агентов/
cleanup/stand) с адаптерами `library/k8s/k8stest` (Crossplane-объекты
становятся Ready фикстурами в виртуальном времени) и
`library/docker/dockertest`. Activities машин — моки `OnAgentActivity` по
агенту; run-queue контракты (`check-config`, события) — `Handle1`. Ни
облака, ни docker, ни сервера: `go test ./internal/run -run TestSimulated`.
Покрыто (`sim_test.go`, `sim_more_test.go`, 16 сценариев): happy path
postgres/yandex и noop/aws; неизвестный провайдер и отказ `check-config`
(ничего не создано); отказ VM (квота) и агент без коннекта (таймаут) —
чистый каскад; healthcheck-fail останавливает deploy; слои `depends_on` на
двух машинах, `${ip:<m>}`/`${ips:role}`; baseline-fail и артефакт-fail
нефатальны; два сегмента, `result_expectations` → degraded; потеря
activity сегмента (AtMostOnce, без повтора); cancel в provisioning и в
workload; `keep` → stand (SG прогона с подсетями) + TTL и `keep`
игнорируется после провала. `sim_network_test.go` — сеть профиля: созданная
(ссылка по имени, intra-run только свои блоки, сеть прогон не объявляет),
`existing` (`networkId`), приватный прогон на маршрутах профиля, отказ без
них и без выделенных подсетей (ничего не создано). `sim_resume_test.go` —
resume ничего не создаёт и не выделяет. `sim_netcheck_test.go` — проверка
связности: все пути ok (milestone без снимков); недоступный порт базы →
снимки обоих концов → провал до workload с причиной; недоступный экспортёр
только предупреждает; провал reachability-ожидания снимает `reach`; потеря
probe-activity не валит прогон. `internal/providerconfig/*_test.go` —
ensure/delete сети профиля (fake dynamic client) и порядок activities.
`internal/probe/sim_test.go` — verify/quotas. `internal/packrun/sim_test.go`
— весь workflow `stroppy-pack-run` на `pipelines/packruntest` (11 сценариев:
happy path, ненулевой exit как данные, `ctx.fail` test/tool, ошибка пакета с
позицией, `service_not_ready`, registry недоступен, cancel на pause, pause +
signal continue, `keep` → stand, `bind.stand` → отказ; `sim_calib_test.go` — калибровка: замер → индекс →
эффективный класс, кэш замера пропускает замер, незамеренная машина бежит
дальше, шум p95 → `noisy`, тихая машина — нет). Правило:
любой новый шаг workflow — сначала сюда, потом на кластер.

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
ложный сигнал. Каждая симуляция ставит `pipelinetest.Install(...,
worker.Options{DeadlockDetectionTimeout: simDeadlock})` (`simDeadlock` =
стеночный таймаут среды, 10 с): настоящий блокирующий вызов всё равно
падает — по таймауту среды.

## Проверка

```
cd pipelines
go test ./... -count=1               # 113 тестов, golden: -update
go test ./pack/... -count=1 -race    # платформа пакетов
golangci-lint run --config ../.golangci.yaml ./...
make -C .. build-pipelines           # bin/stroppy-*
GRAPHENE_MANIFEST=1 ../bin/stroppy-pack-run | jq '.activities|length'
```

## stroppy 6 (без фолбеков на v5)

Пакет `stroppycfg/` — чистая половина запуска stroppy: рендер
`stroppy-config.json` и командной строки, разбор вывода. Источник правды —
чекаут `~/devel/github/stroppy-io/stroppy` (`stroppy probe -o json`,
`stroppy run <workload> --help`, `stroppy help config-file|drivers|steps`).

- Образ: `ghcr.io/stroppy-io/stroppy:v6.5.0.76` (тег = релиз + номер сборки),
  entrypoint `stroppy`, WORKDIR `/workspace`; контейнер на host-сети,
  директория сегмента примонтирована как `/workspace`.
- Команда: `run -f /workspace/stroppy-config.json --log-mode production
  --log-level <lvl> [--<extra>=<v>…]`. Конфиг: `script`, `global{runId,
  metadata, logger, exporter.otlpExport}`, `drivers.default`, `run{executor, vus,
  duration|iterations, queryTimeout}`, `params{<lowerCamel>}`, `steps/noSteps`.
  Snake_case ключи схемы → lowerCamel (`scale_factor` → `scaleFactor`);
  `sql_file`/`schema_file` с именем файла из `files` → `/workspace/<name>`.
- Итоги: для образов с `--report-file` (проверка через `run --help`)
  используется JSON schema 1 / kind run. Отчёт — источник метрик и статуса,
  его исходный файл сохраняется как `stroppy-<segment>-report` на 30 дней.
  Процесс с JSON-report запускается с UID/GID агента: отчёт создаётся 0600
  и должен быть доступен этому же агенту для чтения/загрузки.
  Полный JSON передаётся в result.segment.report до 64 KiB на сегмент / 256 KiB
  на run; большие отчёты доступны по report_artifact с report_omitted. Отчёт
  читается и разбирается до 512 MiB: TPC-H full хранит каждую возвращённую
  строку, и его конверт вырастает до десятков MiB при завершённом бенчмарке —
  метрики и QphH берутся из него, а не отбрасываются.
  Неизвестная версия/повреждение/отсутствие — явная ошибка без text fallback.
  Старые образы используют полный файл лога с bench summary/compliance.
  Отчёты failed/canceled сохраняются; completed_with_errors проходит обычные
  thresholds. Пайплайн управляет report CLI-флагами. OTLP остаётся независимым.
- Шаги зависят от режима скрипта: `terminal_model` у TPC-C (`stress`,
  `strict`), `mode` у TPC-H и TPC-DS (`benchmark=true` у TPC-DS — режим
  `benchmark`). `workload.Modes`/`Steps`/`Measured` — инвентарь каждого
  режима; фильтр шагов сегмента проверяется по шагам выбранного режима.
  Источник — `stroppy probe <script> --resolved` каждого режима, фикстура
  `stroppycfg/testdata/stroppy-probe-modes.json` (`check_contract.py`).
- Strict TPC-C пишет отложенные Delivery в `delivery_results` (по умолчанию
  `tpcc-delivery.jsonl`) в каталоге сегмента; файл — артефакт
  `stroppy-<segment>-delivery` на 30 дней.
- Baseline: `stroppy baseline --json --no-save --download always [...]` до
  сегментов на runner-машине; отчёт schema 1 → `result.baseline`; fail
  вердикта не валит прогон.
- Сборки с коммита: версия `nightly-<sha>` (так печатает `stroppy version`),
  образ задаёт каталог. Параметры новых сборок, не описанные схемой, идут через
  `extra_params` как типизированные флаги.

## Native workload metrics

When no explicit standalone OTLP override is supplied, activities resolve the
executor-local `machine.OTLPEndpoint(false)` while rendering the Stroppy config.
The server does not configure telemetry backend addresses or credentials.

The workflow stamps the actual Graphene namespace/run and tenant; config rendering
adds the segment name without mutating caller labels. Explicit workload parameters
are scalars next to `script`, never a nested `params` object. Parameter-shape
validation runs before provisioning. CLI failure summaries retain the leading
`Error:` message even when Stroppy prints usage afterward.

The pipeline copies native `tps`, `iterations_per_second`, `queries_per_second`
and `measurement_seconds`, adding units without computing throughput. Workloads
without logical transactions do not report TPS. Full metrics and workload-specific
reports remain available alongside the compact headline. A TPC-DS `--benchmark`
run whose `tpcds.benchmark` workload report carries
`qphds_at_sf` adds it as the segment metric `tpcds_qphds` (unit QphDS); Stroppy
omits the score for an incomplete or failed sequence, and so does the segment.
A TPC-H `--mode full` run (stroppy 6.5.0) whose `tpch.benchmark` report carries
`qphh_at_size` adds it as `tpch_qphh` (unit QphH); Stroppy reports it only for an
eligible complete two-run schedule (standard scale factor, enough streams,
logged built-in SQL, a real database).

Native Stroppy fixes are temporarily tested on YC using development images built
from the working tree (now preserved in Stroppy PR #166), with inputs pinned to immutable image digests.
See [the temporary build procedure](live/tests/README.md#dev-сборки-stroppy)
for provenance requirements and the source-preservation limitation. Retire this
workaround only after the upstream PR is merged, an official image is published,
and equivalent checks pass with its digest. Do not infer permission to commit or
create that PR from this temporary testing agreement.


## MySQL family live checks

The compiler selects `cfg.my.cnf@8` for MySQL 8.0, `@8.4` for 8.4 and
`cfg.mariadb.cnf@<selected-version>` for MariaDB. Semisync plugin options use
`loose-` because fresh mysqld initialization skips plugin loading; readiness
requires the plugin afterwards. Replica `read_only=ON` belongs in the permanent
config, since initdb `SET GLOBAL` does not survive the temporary-server restart.
A healthy listener alone is insufficient: verify receiver, applier, semisync
status and replicated test rows. `live/tools/mysql_probe.py` uses ordinary SQL access
and does not require sudo or Docker access in an agent shell.

Run results allow 2048 metrics per segment (`SegmentMetricsMax`: a query-set
workload projects nine values per query histogram, TPC-DS has 103 statements)
and 64 segments, so aggregate metrics must not reuse the per-segment cap. Each
segment also carries the report's step timings (`steps`) and the measured
step's `workers`, outside the inline report, which is dropped when large. Artifact capacity is config + log + report + strict Delivery record per segment
plus the optional baseline log and two managed-readiness artifacts. Preserve every native metric instead of truncating.

SDK 0.2.5 bounds OTLP metric requests to 2 MiB by splitting complete protobuf
collections/points before gRPC export. Resource identity, labels, timestamps and
metric semantics are preserved; receiver partial rejections remain errors. Large
YDB scrapes require this SDK in the published worker. The server receive limit
and the separate database histogram/summary scrape gap are unchanged.

## Pipeline input contract

The versioned handoff is [live/tests/platform/contracts/HANDOFF.md](live/tests/platform/contracts/HANDOFF.md).
`spec.ContractVersion` and `contract.lock.json` identify the reviewed interface.
Run `make contract-check` from the repository root. Do not silently change
field meanings/defaults, merge rules, diagnostic scopes or result projections
under the same contract version; follow the handoff compatibility policy.

Inputs use the existing schemas end to end, including
segments, native driver options and machine baseline. See
[live/tests/platform/contracts/README.md](live/tests/platform/contracts/README.md)
for server/UI mapping, validation evidence and explicit execution limits.
`live/tools/check_contract.py` checks against a local Stroppy binary on noop;
it does not deploy or start cloud resources.

Docker library 0.3.4 and pipeline SDK 0.2.13 ship scraped metrics as samples
with their original timestamps and kinds. Do not route scraped counters through
periodically re-exported gauges. Live CPU acceptance includes exporter shutdown
and the interval after teardown, not only the workload phase.
