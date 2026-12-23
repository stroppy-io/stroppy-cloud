-- sqld:up
ALTER TABLE "public"."pack_packages" ADD COLUMN "kind" text NOT NULL DEFAULT 'package'::text;
ALTER TABLE "public"."pack_releases" ADD COLUMN "about" jsonb NOT NULL DEFAULT '{}'::jsonb;
ALTER TABLE "public"."pack_releases" ADD COLUMN "test" jsonb;
ALTER TABLE "public"."pack_releases" ADD COLUMN "title" jsonb NOT NULL DEFAULT '{}'::jsonb;
ALTER TABLE "public"."pack_releases" DROP COLUMN "tests";
DROP INDEX "public"."run_results_pack_idx";
ALTER TABLE "public"."run_results" ADD COLUMN "version" text NOT NULL DEFAULT ''::text;
-- A result named a package's release and the key of a test inside it; it now
-- names the test's release, and those of the old packages stay under theirs.
UPDATE "public"."run_results" SET "version" = split_part("pack", '@', 2), "test" = split_part("pack", '@', 1);
ALTER TABLE "public"."run_results" DROP COLUMN "pack";
ALTER TABLE "public"."runs" DROP COLUMN "name";
CREATE INDEX "run_results_test_idx" ON "public"."run_results" ("test", "measure");
CREATE INDEX "runs_test_name_idx" ON "public"."runs" ("tenant_id", "test_name", "created_at" DESC) WHERE (deleted_at IS NULL);

-- sqld:down
DROP INDEX "public"."runs_test_name_idx";
DROP INDEX "public"."run_results_test_idx";
-- WARNING: data loss on rollback
ALTER TABLE "public"."runs" ADD COLUMN "name" text NOT NULL DEFAULT ''::text;
ALTER TABLE "public"."runs" ALTER COLUMN "name" DROP DEFAULT;
ALTER TABLE "public"."run_results" ADD COLUMN "pack" text NOT NULL DEFAULT ''::text;
UPDATE "public"."run_results" SET "pack" = "test" || '@' || "version";
ALTER TABLE "public"."run_results" DROP COLUMN "version";
CREATE INDEX "run_results_pack_idx" ON "public"."run_results" ("pack", "test", "measure");
-- WARNING: data loss on rollback
ALTER TABLE "public"."pack_releases" ADD COLUMN "tests" jsonb NOT NULL DEFAULT '[]'::jsonb;
ALTER TABLE "public"."pack_releases" DROP COLUMN "title";
ALTER TABLE "public"."pack_releases" DROP COLUMN "test";
ALTER TABLE "public"."pack_releases" DROP COLUMN "about";
ALTER TABLE "public"."pack_packages" DROP COLUMN "kind";
