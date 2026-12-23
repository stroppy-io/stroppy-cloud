-- name: InsertProviderProfile :exec
INSERT INTO provider_profiles (id, tenant_id, name, kind, settings, secret_names, status, created_by, verify_run_id)
VALUES (@id, @tenant_id, @name, @kind, @settings, @secret_names, @status, @created_by, @verify_run_id);

-- name: ProviderProfileByID :one
SELECT id, tenant_id, name, kind, settings, secret_names, status, status_reason, verified_at, verify_run_id,
       quotas, quotas_observed_at, quotas_unavailable_reason, quotas_scope, config_revision, created_by, created_at, updated_at
FROM provider_profiles
WHERE id = @id AND deleted_at IS NULL;

-- name: ProviderProfilesOfTenant :many
SELECT id, tenant_id, name, kind, settings, secret_names, status, status_reason, verified_at, verify_run_id,
       quotas, quotas_observed_at, quotas_unavailable_reason, quotas_scope, config_revision, created_by, created_at, updated_at
FROM provider_profiles
WHERE tenant_id = @tenant_id AND deleted_at IS NULL
ORDER BY created_at;

-- name: ReadyProviderProfiles :many
-- Every ready profile of every live tenant — the periodic quota refresh.
SELECT p.id, p.tenant_id, p.name, p.kind, p.settings, p.secret_names, p.status, p.status_reason, p.verified_at, p.verify_run_id,
       p.quotas, p.quotas_observed_at, p.quotas_unavailable_reason, p.quotas_scope, p.config_revision, p.created_by, p.created_at, p.updated_at
FROM provider_profiles p
JOIN tenants t ON t.id = p.tenant_id AND t.deleted_at IS NULL
WHERE p.status = 'ready' AND p.deleted_at IS NULL
ORDER BY p.quotas_observed_at NULLS FIRST;

-- name: UpdateProviderProfile :one
-- The profile's runs show its name: they take the new one with it.
WITH updated AS (
    UPDATE provider_profiles
    SET name       = COALESCE(@name::text, name),
        settings   = COALESCE(@settings::jsonb, settings),
        updated_at = now()
    WHERE id = @id AND deleted_at IS NULL
    RETURNING id, tenant_id, name
), renamed AS (
    UPDATE runs r
    SET summary = jsonb_set(r.summary, '{provider_profile,name}', to_jsonb(u.name))
    FROM updated u
    WHERE r.tenant_id = u.tenant_id AND r.summary->'provider_profile'->>'id' = u.id::text
      AND r.summary->'provider_profile'->>'name' IS DISTINCT FROM u.name
    RETURNING r.id
)
SELECT count(*)::int AS updated FROM updated;

-- name: SetProviderStatus :execrows
UPDATE provider_profiles
SET status = @status, status_reason = @status_reason, verify_run_id = @verify_run_id,
    verified_at = CASE WHEN @status = 'ready' THEN now() ELSE verified_at END,
    updated_at = now()
WHERE id = @id AND deleted_at IS NULL;

-- name: SetProviderQuotas :execrows
UPDATE provider_profiles SET quotas = @quotas, quotas_observed_at = @observed_at,
    quotas_unavailable_reason = @unavailable_reason, quotas_scope = @scope,
    cloud_machines = @cloud_machines, cloud_machines_unavailable = @cloud_machines_unavailable,
    updated_at = now()
WHERE id = @id AND deleted_at IS NULL;

-- name: ProviderCloudMachines :many
SELECT p.id, p.tenant_id, t.slug, p.cloud_machines, p.cloud_machines_unavailable, p.quotas_observed_at
FROM provider_profiles p JOIN tenants t ON t.id = p.tenant_id
WHERE p.deleted_at IS NULL AND p.cloud_machines IS NOT NULL
ORDER BY p.tenant_id, p.id;

-- name: SoftDeleteProviderProfile :execrows
UPDATE provider_profiles SET deleted_at = now(), updated_at = now() WHERE id = @id AND deleted_at IS NULL;

-- name: BeginProviderOperation :execrows
UPDATE provider_profiles p
SET status = @status, status_reason = '', verify_run_id = @run_id, updated_at = now()
WHERE p.id = @id AND p.deleted_at IS NULL AND p.status IN ('ready', 'failed', 'delete_failed')
 AND (@status::text = 'deleting' OR p.status <> 'delete_failed')
 AND NOT EXISTS (
  SELECT 1 FROM runs r WHERE r.tenant_id = p.tenant_id
   AND r.snapshot->'provider_profile'->>'id' = p.id::text
   AND (r.status IN ('pending','running','cancelling') OR r.stand_kept)
 );

-- name: FinishProviderOperation :execrows
UPDATE provider_profiles SET status = @status, status_reason = @reason,
 verified_at = CASE WHEN @status::text = 'ready' THEN now() ELSE verified_at END,
 config_revision = CASE WHEN @status::text = 'ready' THEN @revision::int ELSE config_revision END,
 updated_at=now()
WHERE id=@id AND verify_run_id=@run_id AND deleted_at IS NULL;

-- name: StaleProviderConfigs :many
-- Ready profiles of a kind whose configuration is older than the server's
-- revision (a Yandex profile from before the profile network).
SELECT p.id, p.tenant_id, p.name, p.kind, p.settings, p.secret_names, p.status, p.status_reason, p.verified_at, p.verify_run_id,
       p.quotas, p.quotas_observed_at, p.quotas_unavailable_reason, p.quotas_scope, p.config_revision, p.created_by, p.created_at, p.updated_at
FROM provider_profiles p
JOIN tenants t ON t.id = p.tenant_id AND t.deleted_at IS NULL AND NOT t.retiring
WHERE p.status = 'ready' AND p.deleted_at IS NULL AND p.kind = @kind AND p.config_revision < @revision::int
  -- a failed upgrade is tried again after a pause
  AND (p.upgrade_after IS NULL OR p.upgrade_after < now())
ORDER BY p.created_at;

-- name: RetryProviderUpgrade :execrows
-- A failed upgrade leaves the profile ready on its old configuration (its
-- runs keep their own networks) with the reason, to be tried again.
UPDATE provider_profiles SET status = 'ready', status_reason = @reason,
  upgrade_after = now() + interval '2 minutes', updated_at = now()
WHERE id = @id AND verify_run_id = @run_id AND deleted_at IS NULL;

-- name: BeginProviderUpgrade :execrows
-- A ready profile re-applies its configuration while queued runs wait for
-- it (they are not started on an old configuration). Runs already handed
-- to Graphene and kept stands finish in their own networks: the unchanged
-- ProviderConfig is left alone and only the profile network is added.
UPDATE provider_profiles p
SET status = 'verifying', status_reason = @reason, verify_run_id = @run_id, updated_at = now()
WHERE p.id = @id AND p.deleted_at IS NULL AND p.status = 'ready' AND p.config_revision < @revision::int;

-- name: PendingProviderOperations :many
SELECT id, tenant_id, name, kind, settings, secret_names, status, status_reason, verified_at, verify_run_id,
 quotas, quotas_observed_at, quotas_unavailable_reason, quotas_scope, config_revision, created_by, created_at, updated_at
FROM provider_profiles WHERE deleted_at IS NULL AND status='verifying' AND verify_run_id<>'';

-- name: LockProviderLifecycle :one
SELECT status FROM provider_profiles WHERE id=@id AND deleted_at IS NULL FOR UPDATE;

-- name: LockTenantLifecycle :one
SELECT retiring FROM tenants WHERE id=@id AND deleted_at IS NULL FOR UPDATE;

-- name: BeginTenantRetirement :execrows
UPDATE tenants SET retiring=true, updated_at=now()
WHERE id=@id AND deleted_at IS NULL
 AND NOT EXISTS (SELECT 1 FROM runs WHERE tenant_id=@id AND (status IN ('pending','running','cancelling') OR stand_kept))
 AND NOT EXISTS (SELECT 1 FROM provider_profiles WHERE tenant_id=@id AND deleted_at IS NULL AND status='verifying');

-- name: SetProviderSecretNames :exec
UPDATE provider_profiles SET secret_names=@secret_names WHERE id=@id AND deleted_at IS NULL;
