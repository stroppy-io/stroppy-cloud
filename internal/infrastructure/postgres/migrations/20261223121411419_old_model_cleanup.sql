-- sqld:up
-- A test is its own entity now, and versions start again at 1.0.0: nothing
-- made of the old packages can be opened or launched, and their names are
-- needed for the new ones. Runs go through the API first, so that Graphene
-- takes their resources down; what is confirmed gone leaves the table here.
DELETE FROM "public"."shares";
DELETE FROM "public"."favorites";
DELETE FROM "public"."schedules";
DELETE FROM "public"."matrix_runs";
DELETE FROM "public"."matrices";
DELETE FROM "public"."presets";
DELETE FROM "public"."runs" WHERE "deleted_at" IS NOT NULL AND NOT "cleanup_pending";
DELETE FROM "public"."pack_packages";
ALTER TABLE "public"."runs" DROP CONSTRAINT "runs_test_id_fkey";
DROP INDEX "public"."runs_test_idx";
ALTER TABLE "public"."runs" DROP COLUMN "test_id";
ALTER TABLE "public"."runs" DROP COLUMN "suite_run_id";
ALTER TABLE "public"."runs" DROP COLUMN "cell_id";
DROP TABLE "public"."suite_runs";
DROP TABLE "public"."suites";
DROP TABLE "public"."tests";
DROP TABLE "public"."workloads";
DROP TABLE "public"."databases";

-- sqld:down
-- WARNING: data loss on rollback
CREATE TABLE "public"."databases" (
  "id" uuid NOT NULL,
  "tenant_id" uuid NOT NULL,
  "name" text NOT NULL,
  "description" text NOT NULL DEFAULT ''::text,
  "tags" jsonb NOT NULL DEFAULT '{}'::jsonb,
  "author_id" uuid,
  "kind" text NOT NULL,
  "version" text NOT NULL,
  "image" text NOT NULL DEFAULT ''::text,
  "params" jsonb NOT NULL DEFAULT '{}'::jsonb,
  "configs" jsonb NOT NULL DEFAULT '{}'::jsonb,
  "runtime" jsonb NOT NULL DEFAULT '{}'::jsonb,
  "external" jsonb NOT NULL DEFAULT '{}'::jsonb,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "updated_at" timestamptz NOT NULL DEFAULT now(),
  "deleted_at" timestamptz,
  "topology" jsonb NOT NULL DEFAULT '{}'::jsonb,
  PRIMARY KEY ("id")
);
CREATE TABLE "public"."suite_runs" (
  "id" uuid NOT NULL,
  "tenant_id" uuid NOT NULL,
  "suite_id" uuid,
  "suite_name" text NOT NULL DEFAULT ''::text,
  "name" text NOT NULL,
  "status" text NOT NULL DEFAULT 'pending'::text,
  "status_reason" text NOT NULL DEFAULT ''::text,
  "trigger" text NOT NULL DEFAULT 'manual'::text,
  "schedule_id" uuid,
  "retry_of" uuid,
  "concurrency" int4 NOT NULL DEFAULT 1,
  "cells" jsonb NOT NULL DEFAULT '[]'::jsonb,
  "labels" jsonb NOT NULL DEFAULT '{}'::jsonb,
  "author_id" uuid,
  "graphene_namespace" text NOT NULL,
  "last_event_id" int8 NOT NULL DEFAULT 0,
  "idempotency_key" text NOT NULL DEFAULT ''::text,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "started_at" timestamptz,
  "finished_at" timestamptz,
  "duration_seconds" float8,
  "updated_at" timestamptz NOT NULL DEFAULT now(),
  "deleted_at" timestamptz,
  PRIMARY KEY ("id")
);
CREATE TABLE "public"."suites" (
  "id" uuid NOT NULL,
  "tenant_id" uuid NOT NULL,
  "name" text NOT NULL,
  "description" text NOT NULL DEFAULT ''::text,
  "tags" jsonb NOT NULL DEFAULT '{}'::jsonb,
  "author_id" uuid,
  "tests" jsonb NOT NULL DEFAULT '[]'::jsonb,
  "axes" jsonb NOT NULL DEFAULT '{}'::jsonb,
  "cells" jsonb NOT NULL DEFAULT '[]'::jsonb,
  "concurrency" int4 NOT NULL DEFAULT 1,
  "defaults" jsonb NOT NULL DEFAULT '{}'::jsonb,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "updated_at" timestamptz NOT NULL DEFAULT now(),
  "deleted_at" timestamptz,
  PRIMARY KEY ("id")
);
CREATE TABLE "public"."tests" (
  "id" uuid NOT NULL,
  "tenant_id" uuid NOT NULL,
  "name" text NOT NULL,
  "description" text NOT NULL DEFAULT ''::text,
  "tags" jsonb NOT NULL DEFAULT '{}'::jsonb,
  "author_id" uuid,
  "database_id" uuid,
  "database_inline" jsonb,
  "workload_id" uuid,
  "workload_inline" jsonb,
  "sizes" jsonb NOT NULL DEFAULT '{}'::jsonb,
  "execution" jsonb NOT NULL DEFAULT '{}'::jsonb,
  "provider_profile_id" uuid,
  "keep" text NOT NULL DEFAULT ''::text,
  "rating_tenant" bool NOT NULL DEFAULT true,
  "rating_global" bool NOT NULL DEFAULT false,
  "status" text NOT NULL DEFAULT 'draft'::text,
  "validated_at" timestamptz,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "updated_at" timestamptz NOT NULL DEFAULT now(),
  "deleted_at" timestamptz,
  PRIMARY KEY ("id")
);
CREATE TABLE "public"."workloads" (
  "id" uuid NOT NULL,
  "tenant_id" uuid NOT NULL,
  "name" text NOT NULL,
  "description" text NOT NULL DEFAULT ''::text,
  "tags" jsonb NOT NULL DEFAULT '{}'::jsonb,
  "author_id" uuid,
  "stroppy_version" text NOT NULL,
  "protocol" text NOT NULL,
  "spec" jsonb NOT NULL,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "updated_at" timestamptz NOT NULL DEFAULT now(),
  "deleted_at" timestamptz,
  PRIMARY KEY ("id")
);
ALTER TABLE "public"."runs" ADD COLUMN "test_id" uuid;
ALTER TABLE "public"."runs" ADD COLUMN "suite_run_id" uuid;
ALTER TABLE "public"."runs" ADD COLUMN "cell_id" text NOT NULL DEFAULT ''::text;
CREATE INDEX "runs_test_idx" ON "public"."runs" ("test_id", "created_at" DESC) WHERE (deleted_at IS NULL);
ALTER TABLE "public"."runs" ADD CONSTRAINT "runs_test_id_fkey" FOREIGN KEY ("test_id") REFERENCES "public"."tests" ("id");
