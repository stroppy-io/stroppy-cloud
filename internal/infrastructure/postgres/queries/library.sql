-- name: InsertDatabase :exec
INSERT INTO databases (id, tenant_id, name, description, tags, author_id, kind, version, image, params, configs, runtime, external, topology)
VALUES (@id, @tenant_id, @name, @description, @tags, @author_id, @kind, @version, @image, @params, @configs, @runtime, @external, @topology);

-- name: DatabaseByID :one
SELECT id, tenant_id, name, description, tags, author_id, kind, version, image, params, configs, runtime, external, created_at, updated_at
FROM databases WHERE id = @id AND deleted_at IS NULL;

-- name: InsertWorkload :exec
INSERT INTO workloads (id, tenant_id, name, description, tags, author_id, stroppy_version, protocol, spec)
VALUES (@id, @tenant_id, @name, @description, @tags, @author_id, @stroppy_version, @protocol, @spec);

-- name: WorkloadByID :one
SELECT id, tenant_id, name, description, tags, author_id, stroppy_version, protocol, spec, created_at, updated_at
FROM workloads WHERE id = @id AND deleted_at IS NULL;

-- name: InsertTest :exec
INSERT INTO tests (id, tenant_id, name, description, tags, author_id, database_id, database_inline, workload_id, workload_inline,
                   sizes, execution, provider_profile_id, keep, rating_tenant, rating_global, status, validated_at)
VALUES (@id, @tenant_id, @name, @description, @tags, @author_id, @database_id, @database_inline, @workload_id, @workload_inline,
        @sizes, @execution, @provider_profile_id, @keep, @rating_tenant, @rating_global, @status, @validated_at);

-- name: TestByID :one
SELECT id, tenant_id, name, description, tags, author_id, database_id, database_inline, workload_id, workload_inline,
       sizes, execution, provider_profile_id, keep, rating_tenant, rating_global, status, validated_at, created_at, updated_at
FROM tests WHERE id = @id AND deleted_at IS NULL;

-- name: UpdateTest :execrows
-- Reference vs inline of a pair switches together: clearing one sets the other.
UPDATE tests
SET name                = COALESCE(@name::text, name),
    description         = COALESCE(@description::text, description),
    tags                = COALESCE(@tags::jsonb, tags),
    database_id         = CASE WHEN @set_database::boolean THEN @database_id::uuid ELSE database_id END,
    database_inline     = CASE WHEN @set_database::boolean THEN @database_inline::jsonb ELSE database_inline END,
    workload_id         = CASE WHEN @set_workload::boolean THEN @workload_id::uuid ELSE workload_id END,
    workload_inline     = CASE WHEN @set_workload::boolean THEN @workload_inline::jsonb ELSE workload_inline END,
    sizes               = COALESCE(@sizes::jsonb, sizes),
    execution           = COALESCE(@execution::jsonb, execution),
    provider_profile_id = CASE WHEN @set_provider::boolean THEN @provider_profile_id::uuid ELSE provider_profile_id END,
    keep                = COALESCE(@keep::text, keep),
    rating_tenant       = COALESCE(@rating_tenant::boolean, rating_tenant),
    rating_global       = COALESCE(@rating_global::boolean, rating_global),
    status              = @status,
    validated_at        = @validated_at,
    updated_at          = now()
WHERE id = @id AND deleted_at IS NULL;

-- name: SetTestStatus :exec
UPDATE tests SET status = @status, validated_at = @validated_at WHERE id = @id AND deleted_at IS NULL;
