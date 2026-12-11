-- sqld:up
ALTER TABLE "public"."runs" ADD COLUMN "quota_refusals" int4 NOT NULL DEFAULT 0;

-- sqld:down
ALTER TABLE "public"."runs" DROP COLUMN "quota_refusals";
