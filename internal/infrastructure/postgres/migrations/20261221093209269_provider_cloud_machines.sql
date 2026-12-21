-- sqld:up
ALTER TABLE "public"."provider_profiles" ADD COLUMN "cloud_machines" jsonb;
ALTER TABLE "public"."provider_profiles" ADD COLUMN "cloud_machines_unavailable" text NOT NULL DEFAULT ''::text;

-- sqld:down
ALTER TABLE "public"."provider_profiles" DROP COLUMN "cloud_machines_unavailable";
ALTER TABLE "public"."provider_profiles" DROP COLUMN "cloud_machines";
