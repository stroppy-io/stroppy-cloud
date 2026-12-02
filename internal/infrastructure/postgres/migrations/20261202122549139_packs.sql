-- sqld:up
CREATE TABLE "public"."pack_packages" (
  "owner" text NOT NULL,
  "name" text NOT NULL,
  "tenant_id" uuid,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY ("owner", "name")
);
CREATE TABLE "public"."pack_releases" (
  "id" uuid NOT NULL,
  "owner" text NOT NULL,
  "name" text NOT NULL,
  "version" text NOT NULL,
  "prerelease" bool NOT NULL DEFAULT false,
  "abi" int4 NOT NULL,
  "manifest" jsonb NOT NULL,
  "tests" jsonb NOT NULL DEFAULT '[]'::jsonb,
  "files" jsonb NOT NULL,
  "closure" jsonb NOT NULL DEFAULT '{}'::jsonb,
  "created_by" uuid,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "yanked_at" timestamptz,
  "yank_reason" text NOT NULL DEFAULT ''::text,
  PRIMARY KEY ("id")
);
CREATE TABLE "public"."run_results" (
  "run_id" uuid NOT NULL,
  "measure" text NOT NULL,
  "value" float8 NOT NULL,
  "unit" text NOT NULL DEFAULT ''::text,
  "better" text NOT NULL DEFAULT ''::text,
  "labels" jsonb NOT NULL DEFAULT '{}'::jsonb,
  "class" text NOT NULL DEFAULT ''::text,
  "hardware" text NOT NULL DEFAULT ''::text,
  "calib" jsonb,
  "origin" text NOT NULL DEFAULT ''::text,
  "provider" text NOT NULL DEFAULT ''::text,
  "region" text NOT NULL DEFAULT ''::text,
  "pack" text NOT NULL DEFAULT ''::text,
  "test" text NOT NULL DEFAULT ''::text,
  "recorded_at" timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY ("run_id", "measure", "labels")
);
CREATE INDEX "pack_packages_tenant_idx" ON "public"."pack_packages" ("tenant_id") WHERE (tenant_id IS NOT NULL);
CREATE INDEX "pack_releases_package_idx" ON "public"."pack_releases" ("owner", "name", "created_at" DESC);
CREATE UNIQUE INDEX "pack_releases_version_idx" ON "public"."pack_releases" ("owner", "name", "version");
CREATE INDEX "run_results_labels_gin" ON "public"."run_results" USING gin ("labels" jsonb_path_ops);
CREATE INDEX "run_results_measure_idx" ON "public"."run_results" ("measure");
CREATE INDEX "run_results_pack_idx" ON "public"."run_results" ("pack", "test", "measure");
ALTER TABLE "public"."pack_packages" ADD CONSTRAINT "pack_packages_tenant_id_fkey" FOREIGN KEY ("tenant_id") REFERENCES "public"."tenants" ("id") ON DELETE CASCADE;
ALTER TABLE "public"."pack_releases" ADD CONSTRAINT "pack_releases_created_by_fkey" FOREIGN KEY ("created_by") REFERENCES "public"."profiles" ("id") ON DELETE SET NULL;
ALTER TABLE "public"."pack_releases" ADD CONSTRAINT "pack_releases_owner_name_fkey" FOREIGN KEY ("owner", "name") REFERENCES "public"."pack_packages" ("owner", "name") ON DELETE CASCADE;
ALTER TABLE "public"."run_results" ADD CONSTRAINT "run_results_run_id_fkey" FOREIGN KEY ("run_id") REFERENCES "public"."runs" ("id") ON DELETE CASCADE;

-- sqld:down
ALTER TABLE "public"."run_results" DROP CONSTRAINT "run_results_run_id_fkey";
ALTER TABLE "public"."pack_releases" DROP CONSTRAINT "pack_releases_owner_name_fkey";
ALTER TABLE "public"."pack_releases" DROP CONSTRAINT "pack_releases_created_by_fkey";
ALTER TABLE "public"."pack_packages" DROP CONSTRAINT "pack_packages_tenant_id_fkey";
DROP INDEX "public"."run_results_pack_idx";
DROP INDEX "public"."run_results_measure_idx";
DROP INDEX "public"."run_results_labels_gin";
DROP INDEX "public"."pack_releases_version_idx";
DROP INDEX "public"."pack_releases_package_idx";
DROP INDEX "public"."pack_packages_tenant_idx";
DROP TABLE "public"."run_results";
DROP TABLE "public"."pack_releases";
DROP TABLE "public"."pack_packages";
