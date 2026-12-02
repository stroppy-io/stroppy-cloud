package repositories

import (
	"context"
	"encoding/json"
	"errors"
	"math"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/gopherex/pgtx/pkg/tx"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/packages"
	"github.com/stroppy-io/stroppy-cloud/internal/infrastructure/postgres/gen/db"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
)

// PackRepo stores the registry: packages, their releases, closures and
// yanks. Content lives in the blob store; rows keep hashes.
type PackRepo struct{ q *db.Queries }

var _ packages.Repository = (*PackRepo)(nil)

// NewPackRepo builds the repository.
func NewPackRepo(database tx.DB) *PackRepo { return &PackRepo{q: db.New(database)} }

func (r *PackRepo) EnsurePackage(ctx context.Context, owner, name string, tenantID *uuid.UUID) error {
	if err := r.q.PutPackPackage(ctx, db.PutPackPackageParams{Owner: owner, Name: name, TenantID: tenantID}); err != nil {
		return infraf("packs: put package: %v", err)
	}

	return nil
}

func (r *PackRepo) Package(
	ctx context.Context, tenantID *uuid.UUID, owner, name string,
) (packages.Package, bool, error) {
	row, err := r.q.PackPackage(ctx, db.PackPackageParams{Owner: owner, Name: name})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return packages.Package{}, false, nil
		}

		return packages.Package{}, false, infraf("packs: package: %v", err)
	}

	if !visible(row.TenantID, tenantID) {
		return packages.Package{}, false, nil
	}

	vers, err := r.q.PackReleases(ctx, db.PackReleasesParams{Owner: owner, Name: name})
	if err != nil {
		return packages.Package{}, false, infraf("packs: releases: %v", err)
	}

	return packageOf(row.Owner, row.Name, row.TenantID, releaseSummaries(vers)), true, nil
}

// visible is the area rule for reads: the shared area is everyone's; a
// tenant package is its tenant's alone.
func visible(owner, viewer *uuid.UUID) bool {
	return owner == nil || (viewer != nil && *owner == *viewer)
}

func (r *PackRepo) Packages(ctx context.Context, tenantID *uuid.UUID) ([]packages.Package, error) {
	rows, err := r.q.PackPackagesOfTenant(ctx, tenantID)
	if err != nil {
		return nil, infraf("packs: packages: %v", err)
	}

	rows0 := make([]packageRow, 0, len(rows))
	for _, r := range rows {
		rows0 = append(rows0, packageRow{Owner: r.Owner, Name: r.Name, TenantID: r.TenantID})
	}

	return r.assemble(ctx, rows0)
}

// AllPackages lists every area.
func (r *PackRepo) AllPackages(ctx context.Context) ([]packages.Package, error) {
	rows, err := r.q.AllPackPackages(ctx)
	if err != nil {
		return nil, infraf("packs: all packages: %v", err)
	}

	all := make([]packageRow, 0, len(rows))
	for _, r := range rows {
		all = append(all, packageRow{Owner: r.Owner, Name: r.Name, TenantID: r.TenantID})
	}

	return r.assemble(ctx, all)
}

// packageRow is one package row whichever query produced it.
type packageRow struct {
	Owner    string
	Name     string
	TenantID *uuid.UUID
}

// assemble joins packages with their release summaries: one query.
func (r *PackRepo) assemble(ctx context.Context, rows []packageRow) ([]packages.Package, error) {
	summary, err := r.q.PackReleaseSummaries(ctx)
	if err != nil {
		return nil, infraf("packs: summaries: %v", err)
	}

	byPkg := map[string][]db.PackReleaseSummariesRow{}

	for i := range summary {
		entry := summary[i]
		byPkg[entry.Owner+"/"+entry.Name] = append(byPkg[entry.Owner+"/"+entry.Name], entry)
	}

	out := make([]packages.Package, 0, len(rows))
	for _, row := range rows {
		out = append(out, packageOf(row.Owner, row.Name, row.TenantID, summaries(byPkg[row.Owner+"/"+row.Name])))
	}

	return out, nil
}

func (r *PackRepo) PutRelease(ctx context.Context, release packages.Release) error {
	if release.ABI > math.MaxInt32 || release.ABI < math.MinInt32 {
		return infraf("packs: abi %d out of range", release.ABI)
	}

	manifest, err := json.Marshal(release.Manifest)
	if err != nil {
		return infraf("packs: manifest: %v", err)
	}

	tests, err := json.Marshal(release.Tests)
	if err != nil {
		return infraf("packs: tests: %v", err)
	}

	files, err := json.Marshal(release.Files)
	if err != nil {
		return infraf("packs: files: %v", err)
	}

	closure, err := json.Marshal(release.Closure)
	if err != nil {
		return infraf("packs: closure: %v", err)
	}

	err = r.q.PutPackRelease(ctx, db.PutPackReleaseParams{
		ID: release.ID, Owner: release.Owner, Name: release.Name, Version: release.Version,
		Prerelease: release.Prerelease, Abi: int32(release.ABI),
		Manifest: manifest, Tests: tests, Files: files, Closure: closure, CreatedBy: release.CreatedBy,
	})
	if isUnique(err) {
		return packages.ErrPublished
	}

	if err != nil {
		return infraf("packs: put release: %v", err)
	}

	return nil
}

func (r *PackRepo) Release(ctx context.Context, owner, name, ver string) (packages.Release, bool, error) {
	row, err := r.q.PackRelease(ctx, db.PackReleaseParams{Owner: owner, Name: name, Version: ver})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return packages.Release{}, false, nil
		}

		return packages.Release{}, false, infraf("packs: release: %v", err)
	}

	out, err := releaseOf(db.PackReleasesRow(row))

	return out, err == nil, err
}

func (r *PackRepo) Releases(ctx context.Context, owner, name string) ([]packages.Release, error) {
	rows, err := r.q.PackReleases(ctx, db.PackReleasesParams{Owner: owner, Name: name})
	if err != nil {
		return nil, infraf("packs: releases: %v", err)
	}

	out := make([]packages.Release, 0, len(rows))
	for i := range rows {
		rel, err := releaseOf(rows[i])
		if err != nil {
			return nil, err
		}

		out = append(out, rel)
	}

	return out, nil
}

func (r *PackRepo) Yank(ctx context.Context, owner, name, ver, reason string) (bool, error) {
	rows, err := r.q.YankPackRelease(ctx, db.YankPackReleaseParams{Owner: owner, Name: name, Version: ver, Reason: reason})
	if err != nil {
		return false, infraf("packs: yank: %v", err)
	}

	return rows == 1, nil
}

// releaseOf decodes one release row (the list and the single-row shapes
// are the same type after the generation).
func releaseOf(row db.PackReleasesRow) (packages.Release, error) {
	var manifest packages.Manifest
	if err := json.Unmarshal(row.Manifest, &manifest); err != nil {
		return packages.Release{}, infraf("packs: release %s: manifest: %v", row.Version, err)
	}

	var tests []*abi.TestManifest
	if err := json.Unmarshal(row.Tests, &tests); err != nil {
		return packages.Release{}, infraf("packs: release %s: tests: %v", row.Version, err)
	}

	var files map[string]packages.FileInfo
	if err := json.Unmarshal(row.Files, &files); err != nil {
		return packages.Release{}, infraf("packs: release %s: files: %v", row.Version, err)
	}

	var closure map[string]packages.PinnedModule
	if err := json.Unmarshal(row.Closure, &closure); err != nil {
		return packages.Release{}, infraf("packs: release %s: closure: %v", row.Version, err)
	}

	return packages.Release{
		ID: row.ID, Owner: row.Owner, Name: row.Name, Version: row.Version, Prerelease: row.Prerelease, ABI: int(row.Abi),
		Manifest: &manifest, Tests: tests, Files: files, Closure: closure, CreatedBy: row.CreatedBy, CreatedAt: row.CreatedAt,
		YankedAt: row.YankedAt, YankReason: row.YankReason,
	}, nil
}

func packageOf(owner, name string, tenantID *uuid.UUID, vers []packages.VersionSummary) packages.Package {
	scope := packages.ScopeTenant
	if tenantID == nil {
		scope = packages.ScopeShared
	}

	pkg := packages.Package{Owner: owner, Name: name, Scope: scope, Versions: vers}
	for _, v := range vers {
		if !v.Prerelease && !v.Yanked {
			pkg.Latest = v.Version

			break
		}
	}

	return pkg
}

func summaries(rows []db.PackReleaseSummariesRow) []packages.VersionSummary {
	out := make([]packages.VersionSummary, 0, len(rows))
	for i := range rows {
		entry := rows[i]
		out = append(out, packages.VersionSummary{
			Version: entry.Version, Prerelease: entry.Prerelease, Yanked: entry.YankedAt != nil, CreatedAt: entry.CreatedAt,
		})
	}

	return out
}

func releaseSummaries(rows []db.PackReleasesRow) []packages.VersionSummary {
	out := make([]packages.VersionSummary, 0, len(rows))
	for i := range rows {
		entry := rows[i]
		out = append(out, packages.VersionSummary{
			Version: entry.Version, Prerelease: entry.Prerelease, Yanked: entry.YankedAt != nil, CreatedAt: entry.CreatedAt,
		})
	}

	return out
}
