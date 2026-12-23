-- Authoritative schema of the stroppy-cloud server. Migrations are diffs of
-- this file (make migrate-generate name=...); generated queries live in
-- gen/db. Keep it readable: one section per aggregate, comments say why.

-- profiles: people, keyed by the Kratos identity id. Created lazily on the
-- first authenticated call; email and display name mirror the session JWT's
-- claims (email only once Kratos confirmed the address).
CREATE TABLE profiles (
    id            uuid        PRIMARY KEY,
    email         text        NOT NULL DEFAULT '',
    display_name  text        NOT NULL DEFAULT '',
    avatar        text        NOT NULL DEFAULT '',
    is_platform_admin boolean NOT NULL DEFAULT false,
    preferences   jsonb       NOT NULL DEFAULT '{}'::jsonb,
    notifications jsonb       NOT NULL DEFAULT '{}'::jsonb,
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now()
);

-- tenants: the organisation. One owned tenant per account; membership in
-- others unlimited. graphene_namespace is t-<slug>, created with the row.
-- Deleting is a soft delete: the namespace retires, the row keeps history.
CREATE TABLE tenants (
    retiring boolean NOT NULL DEFAULT false,
    id                 uuid        PRIMARY KEY,
    slug               text        NOT NULL,
    name               text        NOT NULL,
    description        text        NOT NULL DEFAULT '',
    public_name        text,
    status             text        NOT NULL DEFAULT 'active',
    suspended_reason   text        NOT NULL DEFAULT '',
    owner_id           uuid        NOT NULL REFERENCES profiles (id),
    graphene_namespace text        NOT NULL,
    created_at         timestamptz NOT NULL DEFAULT now(),
    updated_at         timestamptz NOT NULL DEFAULT now(),
    deleted_at         timestamptz
);
CREATE UNIQUE INDEX tenants_slug_live_idx ON tenants (slug) WHERE deleted_at IS NULL;
CREATE UNIQUE INDEX tenants_owner_live_idx ON tenants (owner_id) WHERE deleted_at IS NULL;

-- tenant_members: who is in a tenant with which role (owner|admin|member|viewer).
CREATE TABLE tenant_members (
    tenant_id    uuid        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    user_id      uuid        NOT NULL REFERENCES profiles (id) ON DELETE CASCADE,
    role         text        NOT NULL,
    joined_at    timestamptz NOT NULL DEFAULT now(),
    last_seen_at timestamptz,
    PRIMARY KEY (tenant_id, user_id)
);
CREATE INDEX tenant_members_user_idx ON tenant_members (user_id);

-- tenant_invites: by email, 7-day TTL. An invite for an email that has no
-- account yet stays pending and is applied on that email's first login.
CREATE TABLE tenant_invites (
    id          uuid        PRIMARY KEY,
    tenant_id   uuid        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    email       text        NOT NULL,
    role        text        NOT NULL,
    status      text        NOT NULL DEFAULT 'pending',
    invited_by  uuid        REFERENCES profiles (id) ON DELETE SET NULL,
    message     text        NOT NULL DEFAULT '',
    created_at  timestamptz NOT NULL DEFAULT now(),
    expires_at  timestamptz NOT NULL,
    resolved_at timestamptz
);
-- email is stored lowercased by the service, so plain column indexes do.
CREATE UNIQUE INDEX tenant_invites_pending_idx ON tenant_invites (tenant_id, email) WHERE status = 'pending';
CREATE INDEX tenant_invites_email_idx ON tenant_invites (email) WHERE status = 'pending';

-- api_tokens: personal (owned by a person, confined to one tenant, rights =
-- min(token role, owner's current role)) and service (tenant-owned, role
-- member|viewer). Only the sha256 of the secret is stored; the prefix is
-- what people see in lists.
CREATE TABLE api_tokens (
    id           uuid        PRIMARY KEY,
    kind         text        NOT NULL,
    name         text        NOT NULL,
    prefix       text        NOT NULL,
    secret_hash  bytea       NOT NULL,
    -- tenant_id is NULL for a CI token (shared package scope only).
    tenant_id    uuid        REFERENCES tenants (id) ON DELETE CASCADE,
    role         text        NOT NULL,
    owner_id     uuid        REFERENCES profiles (id) ON DELETE CASCADE,
    expires_at   timestamptz,
    last_used_at timestamptz,
    created_at   timestamptz NOT NULL DEFAULT now(),
    revoked_at   timestamptz,
    -- A CI token never carries a tenant; a tenant token never lacks one.
    CONSTRAINT api_tokens_kind_tenant_check CHECK ((kind = 'ci') = (tenant_id IS NULL))
);
CREATE UNIQUE INDEX api_tokens_prefix_idx ON api_tokens (prefix);
CREATE INDEX api_tokens_owner_idx ON api_tokens (owner_id) WHERE revoked_at IS NULL;
CREATE INDEX api_tokens_tenant_idx ON api_tokens (tenant_id) WHERE revoked_at IS NULL;

-- audit_log: who did what to which target. Tenant slice is what tenants
-- see; platform admins see everything.
CREATE TABLE audit_log (
    id          bigserial   PRIMARY KEY,
    at          timestamptz NOT NULL DEFAULT now(),
    tenant_id   uuid,
    actor_kind  text        NOT NULL,
    actor_id    text        NOT NULL DEFAULT '',
    actor_name  text        NOT NULL DEFAULT '',
    action      text        NOT NULL,
    target_kind text        NOT NULL DEFAULT '',
    target_id   text        NOT NULL DEFAULT '',
    target_name text        NOT NULL DEFAULT '',
    details     jsonb       NOT NULL DEFAULT '{}'::jsonb,
    request_id  text        NOT NULL DEFAULT ''
);
CREATE INDEX audit_log_tenant_idx ON audit_log (tenant_id, id DESC);

-- tenant_settings: defaults of a tenant (one row, created lazily).
CREATE TABLE tenant_settings (
    tenant_id           uuid        PRIMARY KEY REFERENCES tenants (id) ON DELETE CASCADE,
    run_retention_days  int         NOT NULL DEFAULT 90,
    rating_tenant       boolean     NOT NULL DEFAULT true,
    rating_global       boolean     NOT NULL DEFAULT false,
    default_keep        text        NOT NULL DEFAULT '0s',
    notification_emails jsonb       NOT NULL DEFAULT '[]'::jsonb,
    updated_at          timestamptz NOT NULL DEFAULT now()
);

-- provider_profiles: a named cloud account of the tenant. settings is the
-- baked provider.<kind>.settings value; credentials never land here — they
-- go to the Graphene secret named in secret_names. status follows the
-- verification pipeline; quotas is the cache filled by the quota pipeline.
CREATE TABLE provider_profiles (
    id                 uuid        PRIMARY KEY,
    tenant_id          uuid        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    name               text        NOT NULL,
    kind               text        NOT NULL,
    settings           jsonb       NOT NULL DEFAULT '{}'::jsonb,
    secret_names       jsonb       NOT NULL DEFAULT '[]'::jsonb,
    status             text        NOT NULL DEFAULT 'verifying',
    status_reason      text        NOT NULL DEFAULT '',
    verified_at        timestamptz,
    verify_run_id      text        NOT NULL DEFAULT '',
    quotas             jsonb,
    quotas_observed_at timestamptz,
    quotas_unavailable_reason text NOT NULL DEFAULT '',
    quotas_scope text NOT NULL DEFAULT '',
    -- cloud_machines: the account's machines the platform made, as the quota
    -- pipeline last listed them; the server finds those no run holds.
    -- cloud_machines_unavailable: permission_denied when they could not be listed.
    cloud_machines jsonb,
    cloud_machines_unavailable text NOT NULL DEFAULT '',
    -- config_revision: the provider-config revision the last successful
    -- ensure applied (1 = the profile network of a Yandex profile); the
    -- server re-ensures ready profiles below its own revision.
    config_revision integer NOT NULL DEFAULT 0,
    -- upgrade_after: a failed server upgrade (config_revision) is tried
    -- again after it; NULL = at once.
    upgrade_after timestamptz,
    created_by         uuid        REFERENCES profiles (id) ON DELETE SET NULL,
    created_at         timestamptz NOT NULL DEFAULT now(),
    updated_at         timestamptz NOT NULL DEFAULT now(),
    deleted_at         timestamptz
);
CREATE UNIQUE INDEX provider_profiles_name_idx ON provider_profiles (tenant_id, name) WHERE deleted_at IS NULL;
CREATE INDEX provider_profiles_tenant_idx ON provider_profiles (tenant_id) WHERE deleted_at IS NULL;

-- webhooks: outbound Standard Webhooks. The signing secret must be readable
-- to sign, so it is stored as-is; prev_secret keeps the 24h overlap after a
-- rotation.
CREATE TABLE webhooks (
    id               uuid        PRIMARY KEY,
    tenant_id        uuid        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    url              text        NOT NULL,
    events           jsonb       NOT NULL DEFAULT '[]'::jsonb,
    enabled          boolean     NOT NULL DEFAULT true,
    description      text        NOT NULL DEFAULT '',
    secret           text        NOT NULL,
    prev_secret      text        NOT NULL DEFAULT '',
    prev_expires_at  timestamptz,
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX webhooks_tenant_idx ON webhooks (tenant_id);

-- webhook_deliveries: one row per event per webhook; the dispatcher
-- retries pending rows with backoff until success or the attempt cap.
CREATE TABLE webhook_deliveries (
    id              uuid        PRIMARY KEY,
    webhook_id      uuid        NOT NULL REFERENCES webhooks (id) ON DELETE CASCADE,
    event           text        NOT NULL,
    status          text        NOT NULL DEFAULT 'pending',
    attempts        int         NOT NULL DEFAULT 0,
    next_attempt_at timestamptz NOT NULL DEFAULT now(),
    last_attempt_at timestamptz,
    response_status int,
    error           text        NOT NULL DEFAULT '',
    payload         jsonb       NOT NULL,
    created_at      timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX webhook_deliveries_webhook_idx ON webhook_deliveries (webhook_id, created_at);
CREATE INDEX webhook_deliveries_due_idx ON webhook_deliveries (next_attempt_at) WHERE status = 'pending';

-- Library: reusable definitions of a tenant. Specs are baked schemapb
-- values (jsonb); derived data (previews, requirements) is computed on
-- read, never stored. Soft delete keeps run snapshots' references valid.
CREATE TABLE databases (
    id          uuid        PRIMARY KEY,
    tenant_id   uuid        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    name        text        NOT NULL,
    description text        NOT NULL DEFAULT '',
    tags        jsonb       NOT NULL DEFAULT '{}'::jsonb,
    author_id   uuid        REFERENCES profiles (id) ON DELETE SET NULL,
    kind        text        NOT NULL,
    version     text        NOT NULL,
    image       text        NOT NULL DEFAULT '',
    params      jsonb       NOT NULL DEFAULT '{}'::jsonb,
    configs     jsonb       NOT NULL DEFAULT '{}'::jsonb,
    runtime     jsonb       NOT NULL DEFAULT '{}'::jsonb,
    external    jsonb       NOT NULL DEFAULT '{}'::jsonb,
    -- topology is the plan's shape (mode + nodes) dbkind derives from the
    -- params, stored so the list shows and sorts by it.
    topology       jsonb    NOT NULL DEFAULT '{}'::jsonb,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    deleted_at  timestamptz
);
CREATE UNIQUE INDEX databases_name_idx ON databases (tenant_id, name) WHERE deleted_at IS NULL;
CREATE INDEX databases_tenant_idx ON databases (tenant_id, updated_at DESC) WHERE deleted_at IS NULL;

CREATE TABLE workloads (
    id              uuid        PRIMARY KEY,
    tenant_id       uuid        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    name            text        NOT NULL,
    description     text        NOT NULL DEFAULT '',
    tags            jsonb       NOT NULL DEFAULT '{}'::jsonb,
    author_id       uuid        REFERENCES profiles (id) ON DELETE SET NULL,
    stroppy_version text        NOT NULL,
    protocol        text        NOT NULL,
    spec            jsonb       NOT NULL,
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),
    deleted_at      timestamptz
);
CREATE UNIQUE INDEX workloads_name_idx ON workloads (tenant_id, name) WHERE deleted_at IS NULL;
CREATE INDEX workloads_tenant_idx ON workloads (tenant_id, updated_at DESC) WHERE deleted_at IS NULL;

-- tests: database/workload by reference (uuid) or inline (jsonb spec);
-- exactly one of each pair is set once the draft is complete.
CREATE TABLE tests (
    id                  uuid        PRIMARY KEY,
    tenant_id           uuid        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    name                text        NOT NULL,
    description         text        NOT NULL DEFAULT '',
    tags                jsonb       NOT NULL DEFAULT '{}'::jsonb,
    author_id           uuid        REFERENCES profiles (id) ON DELETE SET NULL,
    database_id         uuid        REFERENCES databases (id),
    database_inline     jsonb,
    workload_id         uuid        REFERENCES workloads (id),
    workload_inline     jsonb,
    sizes               jsonb       NOT NULL DEFAULT '{}'::jsonb,
    execution           jsonb       NOT NULL DEFAULT '{}'::jsonb,
    provider_profile_id uuid        REFERENCES provider_profiles (id),
    keep                text        NOT NULL DEFAULT '',
    rating_tenant       boolean     NOT NULL DEFAULT true,
    rating_global       boolean     NOT NULL DEFAULT false,
    status              text        NOT NULL DEFAULT 'draft',
    validated_at        timestamptz,
    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now(),
    deleted_at          timestamptz
);
CREATE UNIQUE INDEX tests_name_idx ON tests (tenant_id, name) WHERE deleted_at IS NULL;
CREATE INDEX tests_tenant_idx ON tests (tenant_id, updated_at DESC) WHERE deleted_at IS NULL;
CREATE INDEX tests_database_idx ON tests (database_id) WHERE deleted_at IS NULL;
CREATE INDEX tests_workload_idx ON tests (workload_id) WHERE deleted_at IS NULL;

-- runs: one launched RunSpec. The snapshot (database/workload/sizes/
-- provider) and the baked run_spec are frozen at launch; runtime_state is
-- the projection of Graphene events the UI reads; result is spec.result.run.
CREATE TABLE runs (
    id                  uuid        PRIMARY KEY,
    tenant_id           uuid        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    status              text        NOT NULL DEFAULT 'pending',
    phase               text        NOT NULL DEFAULT 'queued',
    status_reason       text        NOT NULL DEFAULT '',
    trigger             text        NOT NULL DEFAULT 'manual',
    suite_run_id        uuid,
    cell_id             text        NOT NULL DEFAULT '',
    schedule_id         uuid,
    parent_run_id       uuid,
    test_id             uuid        REFERENCES tests (id),
    -- test_name is the test the run ran (owner/name) without its version;
    -- '' for a stand operation that runs none.
    test_name           text        NOT NULL DEFAULT '',
    author_id           uuid        REFERENCES profiles (id) ON DELETE SET NULL,
    snapshot            jsonb       NOT NULL,
    run_spec            jsonb       NOT NULL,
    summary             jsonb       NOT NULL DEFAULT '{}'::jsonb,
    result              jsonb,
    runtime_state       jsonb       NOT NULL DEFAULT '{}'::jsonb,
    last_event_id       bigint      NOT NULL DEFAULT 0,
    rating_tenant       boolean     NOT NULL DEFAULT true,
    rating_global       boolean     NOT NULL DEFAULT false,
    keep                text        NOT NULL DEFAULT '',
    keep_until          timestamptz,
    stand_kept          boolean     NOT NULL DEFAULT false,
    notes               text        NOT NULL DEFAULT '',
    labels              jsonb       NOT NULL DEFAULT '{}'::jsonb,
    graphene_namespace  text        NOT NULL,
    -- graphene_run_id is the run id on the Graphene side; '' means the
    -- row id. Suite cells get "<suite_run_id>-<cell_id>" (SDK RunAll).
    graphene_run_id     text        NOT NULL DEFAULT '',
    pipeline_revision   text        NOT NULL DEFAULT '',
    tps                 double precision,
    duration_seconds    double precision,
    idempotency_key     text        NOT NULL DEFAULT '',
    -- admitted_at is when the queue let the run start; NULL = still queued
    -- (pending, never handed to Graphene). queue says what it waits for.
    admitted_at         timestamptz,
    queue               jsonb       NOT NULL DEFAULT '{}'::jsonb,
    -- quota_refusals is how many times the cloud refused the run's machines
    -- for a quota without room and the queue took the run back.
    quota_refusals      integer     NOT NULL DEFAULT 0,
    -- cleanup_pending is a deleted run whose cloud resources Graphene has
    -- not confirmed gone: the server asks until it does.
    cleanup_pending     boolean     NOT NULL DEFAULT false,
    created_at          timestamptz NOT NULL DEFAULT now(),
    started_at          timestamptz,
    finished_at         timestamptz,
    updated_at          timestamptz NOT NULL DEFAULT now(),
    deleted_at          timestamptz
);
CREATE INDEX runs_tenant_idx ON runs (tenant_id, created_at DESC) WHERE deleted_at IS NULL;
CREATE INDEX runs_test_name_idx ON runs (tenant_id, test_name, created_at DESC) WHERE deleted_at IS NULL;
CREATE INDEX runs_test_idx ON runs (test_id, created_at DESC) WHERE deleted_at IS NULL;
CREATE INDEX runs_live_idx ON runs (status) WHERE deleted_at IS NULL AND status IN ('pending', 'running', 'cancelling');
CREATE INDEX runs_queue_idx ON runs (tenant_id, created_at) WHERE deleted_at IS NULL AND status = 'pending' AND admitted_at IS NULL;
CREATE UNIQUE INDEX runs_idempotency_idx ON runs (tenant_id, idempotency_key) WHERE idempotency_key <> '';

-- run_events: the timeline the server keeps (milestones from the pipeline
-- and status transitions), keyed by the Graphene event id for resume.
CREATE TABLE run_events (
    id          bigserial   PRIMARY KEY,
    run_id      uuid        NOT NULL REFERENCES runs (id) ON DELETE CASCADE,
    graphene_id bigint      NOT NULL DEFAULT 0,
    at          timestamptz NOT NULL,
    kind        text        NOT NULL,
    title       text        NOT NULL,
    subject     text        NOT NULL DEFAULT '',
    status      text        NOT NULL DEFAULT '',
    error       text        NOT NULL DEFAULT '',
    attempt     int         NOT NULL DEFAULT 0,
    payload     jsonb       NOT NULL DEFAULT '{}'::jsonb
);
CREATE INDEX run_events_run_idx ON run_events (run_id, id);
CREATE UNIQUE INDEX run_events_graphene_idx ON run_events (run_id, graphene_id) WHERE graphene_id <> 0;

-- favorites: per user, per kind of thing.
CREATE TABLE favorites (
    user_id    uuid        NOT NULL REFERENCES profiles (id) ON DELETE CASCADE,
    tenant_id  uuid        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    kind       text        NOT NULL,
    target_id  uuid        NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, kind, target_id)
);
CREATE INDEX favorites_tenant_idx ON favorites (tenant_id, user_id, kind);

-- suites: a matrix of tests × axes with the materialised cells (§16.7).
CREATE TABLE suites (
    id          uuid        PRIMARY KEY,
    tenant_id   uuid        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    name        text        NOT NULL,
    description text        NOT NULL DEFAULT '',
    tags        jsonb       NOT NULL DEFAULT '{}'::jsonb,
    author_id   uuid        REFERENCES profiles (id) ON DELETE SET NULL,
    tests       jsonb       NOT NULL DEFAULT '[]'::jsonb,
    axes        jsonb       NOT NULL DEFAULT '{}'::jsonb,
    cells       jsonb       NOT NULL DEFAULT '[]'::jsonb,
    concurrency int         NOT NULL DEFAULT 1,
    defaults    jsonb       NOT NULL DEFAULT '{}'::jsonb,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    deleted_at  timestamptz
);
CREATE UNIQUE INDEX suites_name_idx ON suites (tenant_id, name) WHERE deleted_at IS NULL;

-- suite_runs: one execution of a suite; the child runs are rows of `runs`
-- with suite_run_id / cell_id.
CREATE TABLE suite_runs (
    id                 uuid        PRIMARY KEY,
    tenant_id          uuid        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    suite_id           uuid        REFERENCES suites (id),
    suite_name         text        NOT NULL DEFAULT '',
    name               text        NOT NULL,
    status             text        NOT NULL DEFAULT 'pending',
    status_reason      text        NOT NULL DEFAULT '',
    trigger            text        NOT NULL DEFAULT 'manual',
    schedule_id        uuid,
    retry_of           uuid,
    concurrency        int         NOT NULL DEFAULT 1,
    cells              jsonb       NOT NULL DEFAULT '[]'::jsonb,
    labels             jsonb       NOT NULL DEFAULT '{}'::jsonb,
    author_id          uuid        REFERENCES profiles (id) ON DELETE SET NULL,
    graphene_namespace text        NOT NULL,
    last_event_id      bigint      NOT NULL DEFAULT 0,
    idempotency_key    text        NOT NULL DEFAULT '',
    created_at         timestamptz NOT NULL DEFAULT now(),
    started_at         timestamptz,
    finished_at        timestamptz,
    duration_seconds   double precision,
    updated_at         timestamptz NOT NULL DEFAULT now(),
    deleted_at         timestamptz
);
CREATE INDEX suite_runs_tenant_idx ON suite_runs (tenant_id, created_at DESC) WHERE deleted_at IS NULL;
CREATE INDEX suite_runs_suite_idx ON suite_runs (suite_id, created_at DESC) WHERE deleted_at IS NULL;
CREATE UNIQUE INDEX suite_runs_idempotency_idx ON suite_runs (tenant_id, idempotency_key) WHERE idempotency_key <> '';

-- schedules: cron on a test or a suite, executed by the server (§16.7).
CREATE TABLE schedules (
    id          uuid        PRIMARY KEY,
    tenant_id   uuid        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    name        text        NOT NULL,
    target_kind text        NOT NULL,
    target_id   uuid        NOT NULL,
    target_name text        NOT NULL DEFAULT '',
    cron        text        NOT NULL,
    timezone    text        NOT NULL DEFAULT 'UTC',
    enabled     boolean     NOT NULL DEFAULT true,
    overrides   jsonb       NOT NULL DEFAULT '{}'::jsonb,
    next_run_at timestamptz,
    last_run    jsonb,
    author_id   uuid        REFERENCES profiles (id) ON DELETE SET NULL,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    deleted_at  timestamptz
);
CREATE INDEX schedules_tenant_idx ON schedules (tenant_id, created_at DESC) WHERE deleted_at IS NULL;
CREATE INDEX schedules_due_idx ON schedules (next_run_at) WHERE deleted_at IS NULL AND enabled;

-- schedule_history: what every firing launched.
CREATE TABLE schedule_history (
    id          bigserial   PRIMARY KEY,
    schedule_id uuid        NOT NULL REFERENCES schedules (id) ON DELETE CASCADE,
    kind        text        NOT NULL,
    ref_id      uuid,
    name        text        NOT NULL DEFAULT '',
    status      text        NOT NULL DEFAULT '',
    error       text        NOT NULL DEFAULT '',
    at          timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX schedule_history_idx ON schedule_history (schedule_id, at DESC);

-- shares: public snapshots of a run, a suite run or a comparison (§16.8).
-- The snapshot is an allowlisted projection captured at share time
-- (secret fields masked); rebuild re-captures it.
CREATE TABLE shares (
    id          uuid        PRIMARY KEY,
    tenant_id   uuid        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    token       text        NOT NULL,
    target_kind text        NOT NULL,
    target_id   uuid,
    target_name text        NOT NULL DEFAULT '',
    run_ids     jsonb       NOT NULL DEFAULT '[]'::jsonb,
    scope       text        NOT NULL DEFAULT 'overview',
    title       text        NOT NULL DEFAULT '',
    snapshot    jsonb       NOT NULL,
    captured_at timestamptz NOT NULL DEFAULT now(),
    expires_at  timestamptz,
    revoked_at  timestamptz,
    view_count  int         NOT NULL DEFAULT 0,
    created_by  uuid        REFERENCES profiles (id) ON DELETE SET NULL,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    -- The link the global rating opens for the run: made by the server on
    -- the author's behalf, one per run; the author's own links never are.
    for_rating  boolean     NOT NULL DEFAULT false
);
CREATE UNIQUE INDEX shares_token_idx ON shares (token);
CREATE UNIQUE INDEX shares_rating_idx ON shares (target_id) WHERE for_rating;
CREATE INDEX shares_tenant_idx ON shares (tenant_id, created_at DESC);
CREATE INDEX shares_target_idx ON shares (target_kind, target_id);

-- system_settings: the platform's single row (§16.9): tenant creation
-- policy, public rating, examples, the stroppy catalog override.
CREATE TABLE system_settings (
    id                     int         PRIMARY KEY DEFAULT 1 CHECK (id = 1),
    tenant_creation        text        NOT NULL DEFAULT 'anyone',
    public_rating_enabled  boolean     NOT NULL DEFAULT true,
    examples_enabled       boolean     NOT NULL DEFAULT true,
    stroppy_catalog        jsonb,
    updated_at             timestamptz NOT NULL DEFAULT now(),
    updated_by             uuid        REFERENCES profiles (id) ON DELETE SET NULL
);

-- pipeline_pushes: the push state of the pipeline binaries per Graphene
-- namespace (§7): one server build = one revision; a tenant is behind
-- until its namespace carries the running server's revision.
CREATE TABLE pipeline_pushes (
    namespace  text        PRIMARY KEY,
    revision   text        NOT NULL DEFAULT '',
    status     text        NOT NULL DEFAULT 'pending',
    error      text        NOT NULL DEFAULT '',
    pushed_at  timestamptz,
    updated_at timestamptz NOT NULL DEFAULT now()
);

-- pack_packages: a package of the registry in one of the two areas (§5):
-- the shared stroppy/* (tenant_id NULL, published by our CI) or a tenant's
-- own (tenant_id set, owner = the tenant's slug). Versions are immutable
-- rows of pack_releases; the content lives in the blob store by sha256.
CREATE TABLE pack_packages (
    owner       text        NOT NULL,
    name        text        NOT NULL,
    -- kind says what it is: a package is a part tests are assembled from, a
    -- test is what a run runs. Both are published the same way and share one
    -- space of names.
    kind        text        NOT NULL DEFAULT 'package',
    tenant_id   uuid        REFERENCES tenants (id) ON DELETE CASCADE,
    created_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (owner, name)
);
CREATE INDEX pack_packages_tenant_idx ON pack_packages (tenant_id) WHERE tenant_id IS NOT NULL;

-- pack_releases: an immutable version: the manifest as declared, what the
-- test declares (NULL for a package), its title and what it says about itself
-- by language, the files by sha256 and size, the pinned closure of
-- dependencies, and the yank (a yanked version is not resolved any more;
-- pinned runs keep working).
CREATE TABLE pack_releases (
    id          uuid        PRIMARY KEY,
    owner       text        NOT NULL,
    name        text        NOT NULL,
    version     text        NOT NULL,
    prerelease  boolean     NOT NULL DEFAULT false,
    abi         int         NOT NULL,
    manifest    jsonb       NOT NULL,
    test        jsonb,
    title       jsonb       NOT NULL DEFAULT '{}'::jsonb,
    about       jsonb       NOT NULL DEFAULT '{}'::jsonb,
    files       jsonb       NOT NULL,
    closure     jsonb       NOT NULL DEFAULT '{}'::jsonb,
    -- closure_sha256 is the digest of the release's closure document: what a
    -- run pins and what the closures door serves it by. A release stored
    -- before the digest existed keeps '' and cannot run until republished.
    closure_sha256 text    NOT NULL DEFAULT '',
    created_by  uuid        REFERENCES profiles (id) ON DELETE SET NULL,
    created_at  timestamptz NOT NULL DEFAULT now(),
    yanked_at   timestamptz,
    yank_reason text        NOT NULL DEFAULT '',
    FOREIGN KEY (owner, name) REFERENCES pack_packages (owner, name) ON DELETE CASCADE
);
CREATE UNIQUE INDEX pack_releases_version_idx ON pack_releases (owner, name, version);
CREATE INDEX pack_releases_package_idx ON pack_releases (owner, name, created_at DESC);
CREATE UNIQUE INDEX pack_releases_closure_idx ON pack_releases (closure_sha256) WHERE closure_sha256 <> '';

-- run_results: the results of measures (§12.2): one row per (run, measure,
-- labels), idempotent on that key, written in batches by ctx.record and
-- stands: a tenant's named stand (design §9) — Graphene owns what it holds
-- (the machines' agent records, the service containers), the row owns the
-- lease, the dirt and the origin. state: free | busy | dirty.
CREATE TABLE stands (
    id          uuid        PRIMARY KEY,
    tenant_id   uuid        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    name        text        NOT NULL,
    origin      text        NOT NULL,
    state       text        NOT NULL DEFAULT 'free',
    labels      jsonb       NOT NULL DEFAULT '{}'::jsonb,
    from_run    uuid,
    leased_to   uuid,
    dirty_by    uuid,
    keep_until  timestamptz,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, name)
);
CREATE INDEX stands_tenant_idx ON stands (tenant_id, created_at DESC);

-- stand_calibs: a stand machine's measurement, by the method's version: a
-- run on the stand does not measure what the stand already knows (§10.2).
CREATE TABLE stand_calibs (
    stand_id    uuid        NOT NULL REFERENCES stands (id) ON DELETE CASCADE,
    machine     text        NOT NULL,
    version     text        NOT NULL,
    calib       jsonb       NOT NULL,
    measured_at timestamptz NOT NULL,
    PRIMARY KEY (stand_id, machine)
);

-- platform.collect. The platform labels ride on every row: class (the
-- effective class of the loaded roles), hardware (the fingerprint), calib,
-- origin (provisioned | brought), provider, region, pack, test.
CREATE TABLE run_results (
    run_id      uuid        NOT NULL REFERENCES runs (id) ON DELETE CASCADE,
    measure     text        NOT NULL,
    value       double precision NOT NULL,
    unit        text        NOT NULL DEFAULT '',
    better      text        NOT NULL DEFAULT '',
    labels      jsonb       NOT NULL DEFAULT '{}'::jsonb,
    class       text        NOT NULL DEFAULT '',
    hardware    text        NOT NULL DEFAULT '',
    calib       jsonb,
    origin      text        NOT NULL DEFAULT '',
    provider    text        NOT NULL DEFAULT '',
    region      text        NOT NULL DEFAULT '',
    -- test is the test the run ran (owner/name), version its release.
    test        text        NOT NULL DEFAULT '',
    version     text        NOT NULL DEFAULT '',
    recorded_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (run_id, measure, labels)
);
CREATE INDEX run_results_measure_idx ON run_results (measure);
CREATE INDEX run_results_labels_gin ON run_results USING gin (labels jsonb_path_ops);
CREATE INDEX run_results_test_idx ON run_results (test, measure);

CREATE TABLE presets (
    id uuid PRIMARY KEY,
    tenant_id uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    name text NOT NULL,
    description text NOT NULL,
    definition jsonb NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, name)
);
CREATE INDEX presets_page_idx ON presets (tenant_id, created_at DESC, id DESC);

CREATE TABLE matrices (
    id uuid PRIMARY KEY,
    tenant_id uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    name text NOT NULL,
    description text NOT NULL,
    definition jsonb NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, name)
);
CREATE INDEX matrices_page_idx ON matrices (tenant_id, created_at DESC, id DESC);

CREATE TABLE matrix_runs (
    id uuid PRIMARY KEY,
    tenant_id uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    matrix_id uuid NOT NULL,
    name text NOT NULL,
    idempotency_key text NOT NULL,
    snapshot jsonb NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, matrix_id, idempotency_key)
);
CREATE INDEX matrix_runs_page_idx ON matrix_runs (tenant_id, created_at DESC, id DESC);

CREATE TABLE matrix_run_cells (
    matrix_run_id uuid NOT NULL REFERENCES matrix_runs (id) ON DELETE CASCADE,
    cell_index integer NOT NULL,
    run_id uuid REFERENCES runs (id) ON DELETE SET NULL,
    refusal text NOT NULL DEFAULT '',
    PRIMARY KEY (matrix_run_id, cell_index)
);
CREATE INDEX matrix_run_cells_run_idx ON matrix_run_cells (run_id) WHERE run_id IS NOT NULL;

CREATE TABLE tenant_queries (
    id uuid PRIMARY KEY,
    tenant_id uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    name text NOT NULL,
    description text NOT NULL DEFAULT '',
    spec jsonb NOT NULL,
    created_by uuid,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, name)
);
CREATE INDEX tenant_queries_page_idx ON tenant_queries (tenant_id, created_at DESC, id DESC);
