-- name: PutPackPackage :exec
INSERT INTO pack_packages (owner, name, kind, tenant_id)
VALUES (@owner, @name, @kind, @tenant_id)
ON CONFLICT (owner, name) DO NOTHING;

-- name: PackPackage :one
SELECT owner, name, kind, tenant_id, created_at FROM pack_packages WHERE owner = @owner AND name = @name;

-- name: PackPackagesOfTenant :many
-- The shared area and the tenant's own; nothing of other tenants.
SELECT owner, name, kind, tenant_id, created_at FROM pack_packages
WHERE tenant_id IS NULL OR tenant_id = @tenant_id::uuid
ORDER BY owner, name;

-- name: AllPackPackages :many
SELECT owner, name, kind, tenant_id, created_at FROM pack_packages ORDER BY owner, name;

-- name: PutPackRelease :exec
INSERT INTO pack_releases (id, owner, name, version, prerelease, abi, manifest, test, title, about, files, closure, closure_sha256, created_by)
VALUES (@id, @owner, @name, @version, @prerelease, @abi, @manifest, @test, @title, @about, @files, @closure, @closure_sha256, @created_by);

-- name: PackRelease :one
SELECT id, owner, name, version, prerelease, abi, manifest, test, title, about, files, closure, closure_sha256, created_by, created_at, yanked_at, yank_reason
FROM pack_releases WHERE owner = @owner AND name = @name AND version = @version;

-- name: PackReleaseByClosure :one
-- The release whose closure document has this digest. The package's area is
-- read beside it and the viewer's rule applied in Go.
SELECT id, owner, name, version, prerelease, abi, manifest, test, title, about, files, closure, closure_sha256, created_by, created_at, yanked_at, yank_reason
FROM pack_releases WHERE closure_sha256 = @closure_sha256;

-- name: PackReleases :many
SELECT id, owner, name, version, prerelease, abi, manifest, test, title, about, files, closure, closure_sha256, created_by, created_at, yanked_at, yank_reason
FROM pack_releases WHERE owner = @owner AND name = @name ORDER BY created_at DESC;

-- name: PackReleaseVersions :many
-- The versions of a package without their documents: a line is resolved to
-- a version on every launch and every read of the run list.
SELECT version, yanked_at FROM pack_releases WHERE owner = @owner AND name = @name ORDER BY created_at DESC;

-- name: YankPackRelease :execrows
UPDATE pack_releases SET yanked_at = now(), yank_reason = @reason WHERE owner = @owner AND name = @name AND version = @version AND yanked_at IS NULL;

-- name: PackReleaseSummaries :many
-- Every release of every package, newest first: one query for the listings, with
-- what each release is called and says about itself.
SELECT owner, name, version, prerelease, created_at, yanked_at, yank_reason, title, about
FROM pack_releases ORDER BY owner, name, created_at DESC;
