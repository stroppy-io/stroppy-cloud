-- name: TenantQueries :many
-- A tenant's saved queries, newest first.
SELECT id, tenant_id, name, description, spec, created_by, created_at, updated_at
FROM tenant_queries WHERE tenant_id = @tenant_id
ORDER BY created_at DESC, id DESC LIMIT @page_size;

-- name: TenantQuery :one
SELECT id, tenant_id, name, description, spec, created_by, created_at, updated_at
FROM tenant_queries WHERE tenant_id = @tenant_id AND id = @id;

-- name: PutTenantQuery :exec
INSERT INTO tenant_queries (id, tenant_id, name, description, spec, created_by, created_at, updated_at)
VALUES (@id, @tenant_id, @name, @description, @spec, @created_by, @created_at, @updated_at)
ON CONFLICT (id) DO UPDATE SET
    name = EXCLUDED.name, description = EXCLUDED.description, spec = EXCLUDED.spec, updated_at = EXCLUDED.updated_at;

-- name: DeleteTenantQuery :execrows
DELETE FROM tenant_queries WHERE tenant_id = @tenant_id AND id = @id;
