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

func (r *PackRepo) EnsurePackage(
	ctx context.Context, owner, name string, kind packages.Kind, tenantID *uuid.UUID,
) error {
	params := db.PutPackPackageParams{Owner: owner, Name: name, Kind: string(kind), TenantID: tenantID}
	if err := r.q.PutPackPackage(ctx, params); err != nil {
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

	facts := make([]releaseFacts, 0, len(vers))
	for i := range vers {
		facts = append(facts, releaseFacts{
			Prerelease: vers[i].Prerelease, Yanked: vers[i].YankedAt != nil, Title: vers[i].Title, About: vers[i].About,
		})
	}

	found := packageRow{Owner: row.Owner, Name: row.Name, Kind: row.Kind, TenantID: row.TenantID}

	return packageOf(found, releaseSummaries(vers), facts), true, nil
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
		rows0 = append(rows0, packageRow{Owner: r.Owner, Name: r.Name, Kind: r.Kind, TenantID: r.TenantID})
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
		all = append(all, packageRow{Owner: r.Owner, Name: r.Name, Kind: r.Kind, TenantID: r.TenantID})
	}

	return r.assemble(ctx, all)
}

// packageRow is one package row whichever query produced it.
type packageRow struct {
	Owner    string
	Name     string
	Kind     string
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
		releases := byPkg[row.Owner+"/"+row.Name]

		facts := make([]releaseFacts, 0, len(releases))
		for i := range releases {
			facts = append(facts, releaseFacts{
				Prerelease: releases[i].Prerelease, Yanked: releases[i].YankedAt != nil,
				Title: releases[i].Title, About: releases[i].About,
			})
		}

		out = append(out, packageOf(row, summaries(releases), facts))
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

	title, about, err := facesJSON(&release)
	if err != nil {
		return infraf("packs: texts: %v", err)
	}

	// A package declares no test: its column stays NULL.
	var test json.RawMessage
	if release.Test != nil {
		if test, err = json.Marshal(release.Test); err != nil {
			return infraf("packs: test: %v", err)
		}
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
		Manifest: manifest, Test: test, Title: title, About: about, Files: files, Closure: closure,
		ClosureSha256: release.ClosureSHA256, CreatedBy: release.CreatedBy,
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

	out, err := releaseOf((*db.PackReleasesRow)(&row))

	return out, err == nil, err
}

func (r *PackRepo) ReleaseByClosure(
	ctx context.Context, tenantID *uuid.UUID, sha string,
) (packages.Release, bool, error) {
	row, err := r.q.PackReleaseByClosure(ctx, sha)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return packages.Release{}, false, nil
		}

		return packages.Release{}, false, infraf("packs: release by closure: %v", err)
	}

	pkg, err := r.q.PackPackage(ctx, db.PackPackageParams{Owner: row.Owner, Name: row.Name})
	if err != nil {
		return packages.Release{}, false, infraf("packs: package of a closure: %v", err)
	}

	if !visible(pkg.TenantID, tenantID) {
		return packages.Release{}, false, nil
	}

	out, err := releaseOf((*db.PackReleasesRow)(&row))

	return out, err == nil, err
}

// Versions are the package's versions without their documents.
func (r *PackRepo) Versions(ctx context.Context, owner, name string) ([]packages.VersionSummary, error) {
	rows, err := r.q.PackReleaseVersions(ctx, db.PackReleaseVersionsParams{Owner: owner, Name: name})
	if err != nil {
		return nil, infraf("packs: versions: %v", err)
	}

	out := make([]packages.VersionSummary, 0, len(rows))
	for _, row := range rows {
		out = append(out, packages.VersionSummary{Version: row.Version, Yanked: row.YankedAt != nil})
	}

	return out, nil
}

// Visible reports whether the viewer may read the package.
func (r *PackRepo) Visible(ctx context.Context, tenantID *uuid.UUID, owner, name string) (bool, error) {
	row, err := r.q.PackPackage(ctx, db.PackPackageParams{Owner: owner, Name: name})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}

	if err != nil {
		return false, infraf("packs: package: %v", err)
	}

	return visible(row.TenantID, tenantID), nil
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
func releaseOf(row *db.PackReleasesRow) (packages.Release, error) {
	var manifest packages.Manifest
	if err := json.Unmarshal(row.Manifest, &manifest); err != nil {
		return packages.Release{}, infraf("packs: release %s: manifest: %v", row.Version, err)
	}

	var test *abi.TestManifest
	if len(row.Test) > 0 {
		if err := json.Unmarshal(row.Test, &test); err != nil {
			return packages.Release{}, infraf("packs: release %s: test: %v", row.Version, err)
		}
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
		Manifest: &manifest, Test: test, Title: labelsOf(row.Title), About: labelsOf(row.About),
		Files: files, Closure: closure, ClosureSHA256: row.ClosureSha256,
		CreatedBy: row.CreatedBy, CreatedAt: row.CreatedAt,
		YankedAt: row.YankedAt, YankReason: row.YankReason,
	}, nil
}

// facesJSON are a release's title and what it says about itself as stored.
func facesJSON(release *packages.Release) (json.RawMessage, json.RawMessage, error) {
	title, err := json.Marshal(orNone(release.Title))
	if err != nil {
		return nil, nil, infraf("packs: title: %v", err)
	}

	about, err := json.Marshal(orNone(release.About))
	if err != nil {
		return nil, nil, infraf("packs: about: %v", err)
	}

	return title, about, nil
}

func orNone(texts map[string]string) map[string]string {
	if texts == nil {
		return map[string]string{}
	}

	return texts
}

// releaseFacts is what the choice of a package's texts needs of a release
// row, whichever query produced it.
type releaseFacts struct {
	Prerelease bool
	Yanked     bool
	Title      json.RawMessage
	About      json.RawMessage
}

// shownOf is the release whose texts the package shows: its latest one (the
// same choice as Latest: a release that is not yanked), else the newest.
func shownOf(rows []releaseFacts) releaseFacts {
	for _, row := range rows {
		if !row.Prerelease && !row.Yanked {
			return row
		}
	}

	if len(rows) == 0 {
		return releaseFacts{}
	}

	return rows[0]
}

func packageOf(row packageRow, vers []packages.VersionSummary, facts []releaseFacts) packages.Package {
	scope := packages.ScopeTenant
	if row.TenantID == nil {
		scope = packages.ScopeShared
	}

	shown := shownOf(facts)

	pkg := packages.Package{
		Owner: row.Owner, Name: row.Name, Kind: packages.Kind(row.Kind), Scope: scope,
		Title: labelsOf(shown.Title), About: labelsOf(shown.About), Versions: vers,
	}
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
