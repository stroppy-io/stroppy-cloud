# Packages: the Starlark platform and the registry

A test is a Starlark package: inputs, steps, measures, pages and the body
of the run are code; the core knows only the primitives. The design is
`.claude/out/v0.8.md` (§5–§13, §19, §21–§22); this page is how the
repository implements it today.

## Where things live

| Path | What |
|---|---|
| `pipelines/pack/abi` | every primitive of `@test`, `@stand`, `@source`, `@ui`, `@ctx`, `@testing` as typed Go descriptors (parameters, defaults, docs); the Go shapes and the manifest |
| `pipelines/pack/builtins` | Starlark values, descriptor-driven argument checking, module records |
| `pipelines/pack/decl` | constructor bodies; `input.*` on schemapb; lazy references; pages defaults; the manifest |
| `pipelines/pack/check` | the publication checks of §7.3 over the AST and the declarations |
| `pipelines/pack/ctx` | the recording fake of the `ctx` primitives (the interpreter gives them their acting bodies) |

| `pipelines/pack/testing` | `@testing`: stand fixtures, refusals, failures, golden files |
| `pipelines/pack/host` | the loader from a closure, limits, evaluate and test operations |
| `pipelines/pack/exec` | the `pack-exec` worker and the process pool (kernel-enforced memory bound, output cap) |
| `pipelines/pack/resolve` | MVS over a source; the `packs/` directory source |
| `packs/` | fixture packages: `stroppy/std`, `stroppy/postgres`, `stroppy/postgres-tpcc`, `acme/s3-compat` |
| `internal/domain/packages` | the registry: areas, publication pipeline, isolation, yank |
| `internal/infrastructure/{executor,blobs}` | the pool behind the registry; content by sha256 |
| `internal/cli` | `stroppy-cloud pack` |

## The language in one breath

```python
load("@test",   "test", "input", "step", "measure", "failure", "minutes")
load("@stand",  "role", "service", "link")
load("@source", "metric", "avg")
load("@ui",     "pages", "section", "grid", "stat", "chart")

warehouses = input.int("warehouses", min = 1, max = 10000, default = 1000)
s_run = step("run", expected = lambda i: minutes(30))
tps   = measure("tps", unit = "reqps", better = "higher",
                series = metric("sum(rate(tx_total[30s]))"), result = avg(over = s_run))
broken = failure("broken", params = ["check"])

def stand(i, env):
    db = role("db", size = "m")
    runner = role("runner", size = "s", generator = True)
    return [db, runner, service("svc", on = db, image = "image:tag", ports = [8080]), link(runner, db)]

def run(ctx, i, st):
    ctx.step(s_run)
    r = ctx.container(st.runner.first(), "image:tag", args = ["--warehouses", str(i.warehouses)])
    if not r.ok:
        ctx.fail(broken, check = "exit %d" % r.exit_code)

x = test("x", inputs = [warehouses], stand = stand, steps = [s_run], measures = [tps],
         failures = [broken], run = run,
         pages = pages(results = section("results", grid(stat(tps.value()), chart(tps.series())))))
```

Rules the checker enforces at publish (`pipelines/pack/check`):

- a key is `[a-z][a-z0-9_]*` and unique in its kind; `env`, `machines`,
  `links` are reserved for the stand;
- every object referenced anywhere is passed to `test(...)` (or returned by
  `stand`); nothing is passed twice; a variable named unlike its key is a
  warning (`s_load` for `load` is fine: a short kind prefix counts);
- every key has a text in `locales/en.json` and `locales/ru.json`:
  `tests.<key>`, `inputs.<key>`, `steps.<key>`, `measures.<key>`,
  `alerts.<key>`, `files.<key>`, `failures.<key>`, `refusals.<key>`,
  `ranks.<key>`, `columns.<key>`, `sections.<key>`, `texts.<key>`,
  `rules.<key>`;
- MetricsQL and CEL parse (CEL is parsed, not resolved: the runtime
  declares the variables). LogsQL has no parser but VictoriaLogs' own: the
  server sends every logs query to the installation's VictoriaLogs
  (`/select/logsql/query` with `limit=0`, bounded by
  `infra.packs.logsql_timeout`, a traced client) and the instance's
  message is the diagnostic, with the expression's position. VictoriaLogs
  unreachable, or none configured (`infra.packs.victoria_logs_url`
  empty), never passes silently: the diagnostic is a warning naming the
  cause (`query_invalid` with `unchecked` = `victorialogs_unreachable` or
  `no_victorialogs`), the editor shows it, and a publish refuses on it
  with the cause. `stroppy-cloud pack test` without a server skips the
  validation and prints that warning for every logs query;
- the keyword arguments of `ctx.fail`, `refuse` and `fmt` match the
  declared parameters and the locale placeholders `{name}`;
- `i.<field>`, `st.<field>` and `env.<field>` exist;
- `ctx.pause` only in a pre-release.

Two names differ from the design text because Starlark reserves them:
`role(..., generator = True)` (not `load`) and `cols.workload` (not
`cols.load`); `@ui`'s file link is `file_link` (`@test` exports `file`).

## Commands

```bash
go build -o bin/stroppy-cloud ./cmd/stroppy-cloud/        # server + pack CLI + pack-exec
./bin/stroppy-cloud pack new acme/demo                    # a template: every test(...) parameter commented
./bin/stroppy-cloud pack test packs/stroppy/postgres-tpcc@v0
STROPPY_PACK_TEST_UPDATE=1 ./bin/stroppy-cloud pack test packs/acme/s3-compat@v0   # rewrite goldens
./bin/stroppy-cloud pack publish packs/acme/s3-compat@v0 --server http://localhost:18347 --token stc_... --tenant acme
./bin/stroppy-cloud pack publish packs/stroppy/std@v0 --server ... --token ...   # stroppy/*: a platform admin's token
```

Publishing into `stroppy/*` is our CI's: a platform admin mints a CI token
while signed in, never with a token (`POST /api/v1/admin/ci-tokens`, the
secret is shown once; revoke with
`POST /api/v1/admin/ci-tokens/{id}:revoke`). The token publishes and yanks
in the shared scope and has no other right (no tenant, no admin). CI:

```bash
STROPPY_TOKEN=<ci token> ./bin/stroppy-cloud pack publish packs/stroppy/std@v0 --server https://cloud.stroppy.io
```

`pack test` resolves the package's dependencies from the nearest `packs/`
tree (`--packs DIR` overrides), runs its `*_test.star` in a `pack-exec`
worker and reports every case. `STROPPY_PACK_TEST_UPDATE=1` rewrites the
golden files. Without a server there is no VictoriaLogs to ask: every logs
query is reported unchecked, as a warning, and never as validated. The
pipeline packages are tested too:

```bash
cd pipelines && go test ./pack/...
```

An input without a default (the launch fills it in) keeps the stand on the
form's defaults out of the publication checks, and the `st.*` field check
with it; every static check still runs, and the stand and the form are
checked when the inputs are known (`runs:validate`, the launch).


## The editor

The language server is `pipelines/pack/lsp` on `go.lsp.dev/protocol`; the
same server serves every client. It analyses Starlark with
`go.starlark.net/syntax` and the resolver, and knows the builtins from the
ABI descriptors (`pipelines/pack/abi`) — no hand-written stubs.

What it gives:

- completion by type: the parameters a builtin wants (a `test(...)`, a
  `page`, a `step`), the members of a record, the names in scope, the
  builtins and the dependencies' exports
- hover (signature and doc), signature help, inlay hints for the defaults
  of omitted `test(...)` / `pages(...)` parameters
- go-to-definition and references across the whole closure, `std` and the
  other dependencies included (read-only); rename inside the package
- diagnostics: the §7.3 publication checks and a live evaluation of the
  files as the editor holds them
- the code lens «pack test» on every `test_*` case and on the test's
  declaration; the command `stroppy.packTest` runs it
- formatting (buildtools) and semantic tokens

A file is analysed even when the resolver finds an undefined name: the
error is a diagnostic, the symbols, jumps and completion stay.

Clients:

- **CLI**: `stroppy-cloud pack lsp [dir] [--packs DIR]` speaks LSP over
  stdio; the dependencies come from the nearest `packs/` tree.
- **VS Code**: `editors/vscode` is a thin extension that spawns the CLI
  (`stroppyPack.serverPath`, `stroppyPack.packsRoot`). Install from the
  sources: `cd editors/vscode && npx @vscode/vsce package` or open the
  folder with «Extension Development Host».
- **JetBrains** (IntelliJ, PyCharm): LSP4IJ — Settings → Languages &
  Frameworks → Language Servers → add a server: command
  `stroppy-cloud pack lsp <dir>`, stdio, language mappings `starlark`
  (file patterns `*.star`, `*.bzl`). Nothing else: the server is a plain
  stdio LSP.
- **The web editor**: `web/src/components/packs` — the registry list
  (`/t/<slug>/packs`, Library → Packages in the sidebar) and the editor at
  `/t/<slug/packs/edit?owner=O&name=N&version=V` (the latest version when
  `version` is omitted). The editor is VS Code's own workbench:
  `@codingame/monaco-vscode-api` 37.6.1 with `monaco-languageclient` 11.0.3
  (the client's declared peer range is `^37.6.0`), rendered once per
  application in a shadow root of the page (`ide/workbench.ts`), loaded
  with the page's chunk. The page passes its shadow root and the container
  is mounted into it before the services start: the api injects VS Code's
  stylesheets into the root its container is in at that moment, so a
  container mounted later lays out without styles. The layout of the
  markup's boxes (sidebar, activity bar, editors, panel, status bar) is the
  application's: `ide/layout.css`, and its test holds a rule for every id
  of the library's markup. VS Code's services are
  the editor's: explorer,
  editor groups (tabs, split, drag), search in files, problems, outline,
  breadcrumbs, quick access, peek, call hierarchy, workspace symbols,
  navigation history, keybindings, bulk edit (`ide/keybindings.ts`
  contributes IntelliJ IDEA's defaults as extension keybindings; the
  cheat sheet command lists them). The language client
  (`ide/lsp.ts`) speaks to the same door as the stdio clients — the header
  framing over WebSocket, the token as a subprotocol — and carries every
  VS Code capability, so each server feature works. The package's files
  are the workbench's file system (`ide/fs.ts`, a `file://` overlay): base
  files from the registry, drafts in IndexedDB per user, tenant, package
  and base version (`lib/pack-drafts.ts`, `ide/drafts.ts`; the Drafts view
  and the explorer badge `M`/`U`, «Discard draft»; the store is cleared on
  logout and when the signed-in user changes), dependencies read-only and
  fetched when a jump first needs them (the Dependencies view lists the
  closure from `packs:resolve`), the base version beside them for the
  review's diff. The workbench is the application's singleton; every mount
  binds its session through `openPackage` — the package, the tenant's own
  dependency loader, the drafts — and the previous session's editors close
  with nothing of it left; a check, a publish or a test run refuses when
  the files under the editor are not the session's. The `stroppy-pack`
  extension (`ide/manifest.ts`, `ide/extension.ts`) adds what VS Code has
  nothing for: the run panel — a TestController over `packs:check` with the
  tests on (`test_*` of `*_test.star`, or any function under `@test`;
  gutter run icons, per-test results, rerun failed); the publish flow —
  version picker (next rc first, then existing rc versions, or a typed
  `X.Y.Z[-rc.N]`), review of every changed file against the base in the
  multi-diff editor, a modal confirm, `packs:publish` with `pack.star`'s
  version bumped, the page then navigates to the published version; a
  check's and a publish's diagnostics as editor diagnostics; the language
  server's state in the status bar and a banner with «Reconnect». The page
  (`PackEditorPage.tsx`) owns the session: files, drafts, the client, the
  registry's verbs; states — loading, refused (the registry's cause),
  failed to start (the error, reload), read-only for a shared package
  (`stroppy/*`, published through the admin door), language server
  disconnected. The theme is VS Code's light or dark default with the
  Grafana palette in `workbench.colorCustomizations`, following the
  application's theme (`ide/theme.ts`); the workbench's own language
  follows the application's at start. Grafana's Monaco (0.34, the other
  editors) stays in its own lazy chunks; the two share
  `window.MonacoEnvironment` by adding to it (`components/code/monaco-setup.ts`).
  On the local stand: `make dev`, open `http://localhost:18347`, sign in;
  publish a package into your tenant (`stroppy-cloud pack publish
  packs/acme/s3-compat@v0 --server http://localhost:18347 --token stc_...
  --tenant <slug>`) and `stroppy/std@v0` into the shared area as the
  platform admin (the CI-token door above) — then Library → Packages →
  «Edit».
- **The door** (`GET /api/v1/t/{slug}/packs/lsp?owner=O&name=N&version=V`):
  a WebSocket carrying the protocol's header framing. The token never
  travels in the URL: a browser offers it as a subprotocol
  (`Sec-WebSocket-Protocol: stroppy.v1, bearer.<base64url(token)>`, the
  Kubernetes remote-console pattern; `internal/transport/wstoken`), the
  server verifies it before the upgrade and echoes only `stroppy.v1`; a
  non-browser client sends `Authorization: Bearer`. `?token=` is refused
  on both WebSocket doors (the live socket and this one), and the access
  log records the path only — never a query string or a header. Rules the
  door applies: a caller who is not a member of the tenant gets `403`
  before the upgrade; a package the tenant cannot see is `404`; every
  request on the session re-proves the token and the membership
  (`Options.Reauth`), so a revoked token ends the session at its next
  request. Every request is detached from the read loop and runs under
  `lsp_request_timeout`: one past it is cancelled and answered with the LSP
  `ServerCancelled` error, a panicking one is answered with an internal
  error and logged with its stack — in both cases the session goes on.
  The documents live under `/packs/<owner>/<name>@vN/<version>/`;
  dependencies are read-only, a definition into `std` lands in std's file
  of the closure, a foreign tenant's file is not a document of the session.

## The registry

- `POST /api/v1/t/{slug}/packs:publish` — the tenant door; the admin
  door `POST /api/v1/admin/packs:publish` is for `stroppy/*`. The
  request carries every file by path (base64). The server resolves the
  closure from the registry, evaluates the package, runs the checks and
  the `*_test.star` in the executor, and stores blobs (by sha256) and the
  release row only when everything passes. The answer carries
  diagnostics and test cases.
- `GET /api/v1/t/{slug}/packs`, `.../packs/{owner}/{name}`,
  `.../packs/{owner}/{name}/{version}` — what the tenant sees: the
  shared area and its own.
- `POST /api/v1/t/{slug}/packs:resolve` — the pinned closure by MVS
  (`{package: "owner/name@vN", deps: {...}}`); `deps` names a
  pre-release for a preset. A foreign name is not found.
- `POST .../packs/{owner}/{name}/{version}:yank` — new resolves skip it,
  pinned runs keep working.

Settings (`STROPPY_INFRA_PACKS_*`): `executor_pool` (2),
`executor_memory_mb` (2048: RLIMIT_DATA per worker, the collector's limit just under it; a worker that runs past it is killed and replaced, the package gets an `evaluation_failed`), `executor_timeout` (60s), `max_steps`
(50000000), `max_output_bytes` (8 MiB), `lsp_request_timeout` (90s: one
request of the web editor's language server past it is cancelled and answered
with an error, the session goes on; keep it above `executor_timeout`),
`victoria_logs_url` (empty: the VictoriaLogs the publication checks ask
about LogsQL; with none a publish refuses on every logs query and the
editor reports them unchecked), `logsql_timeout` (5s: one validation) and
the blob store `s3.*`:
`endpoint` (empty = AWS), `region` (us-east-1), `bucket`
(stroppy-packs), `prefix`, `path_style` (true), `access_key`,
`secret_key` (from the environment, never committed). The server creates
the bucket at start when it is missing (and waits for the store up to a
minute). The local stand (`make dev`) runs RustFS (S3-compatible;
MinIO's own image left Docker Hub) in the compose. Production needs an S3 bucket and credentials
provisioned by the user (`STROPPY_INFRA_PACKS_S3_BUCKET`,
`STROPPY_INFRA_PACKS_S3_ACCESS_KEY`, `STROPPY_INFRA_PACKS_S3_SECRET_KEY`,
and for an S3-compatible store `STROPPY_INFRA_PACKS_S3_ENDPOINT`).

Tables: `pack_packages`, `pack_releases` (manifest, tests, files by
hash, closure, yank) and `run_results` (§12.2: one row per run, measure
and labels; the platform labels on every row).
