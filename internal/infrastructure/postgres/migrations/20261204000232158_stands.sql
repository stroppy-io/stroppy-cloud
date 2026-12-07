-- sqld:up
CREATE TABLE "public"."stand_calibs" (
  "stand_id" uuid NOT NULL,
  "machine" text NOT NULL,
  "version" text NOT NULL,
  "calib" jsonb NOT NULL,
  "measured_at" timestamptz NOT NULL,
  PRIMARY KEY ("stand_id", "machine")
);
CREATE TABLE "public"."stands" (
  "id" uuid NOT NULL,
  "tenant_id" uuid NOT NULL,
  "name" text NOT NULL,
  "origin" text NOT NULL,
  "state" text NOT NULL DEFAULT 'free'::text,
  "labels" jsonb NOT NULL DEFAULT '{}'::jsonb,
  "from_run" uuid,
  "leased_to" uuid,
  "dirty_by" uuid,
  "keep_until" timestamptz,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "updated_at" timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY ("id")
);
ALTER TABLE "public"."stands" ADD CONSTRAINT "stands_tenant_id_name_key" UNIQUE ("tenant_id", "name");
CREATE INDEX "stands_tenant_idx" ON "public"."stands" ("tenant_id", "created_at" DESC);
ALTER TABLE "public"."stand_calibs" ADD CONSTRAINT "stand_calibs_stand_id_fkey" FOREIGN KEY ("stand_id") REFERENCES "public"."stands" ("id") ON DELETE CASCADE;
ALTER TABLE "public"."stands" ADD CONSTRAINT "stands_tenant_id_fkey" FOREIGN KEY ("tenant_id") REFERENCES "public"."tenants" ("id") ON DELETE CASCADE;

-- sqld:down
ALTER TABLE "public"."stands" DROP CONSTRAINT "stands_tenant_id_fkey";
ALTER TABLE "public"."stand_calibs" DROP CONSTRAINT "stand_calibs_stand_id_fkey";
DROP INDEX "public"."stands_tenant_idx";
ALTER TABLE "public"."stands" DROP CONSTRAINT "stands_tenant_id_name_key";
DROP TABLE "public"."stands";
DROP TABLE "public"."stand_calibs";
