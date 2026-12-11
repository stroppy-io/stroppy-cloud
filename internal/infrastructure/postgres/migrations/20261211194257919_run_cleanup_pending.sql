-- sqld:up
ALTER TABLE "public"."runs" ADD COLUMN "cleanup_pending" bool NOT NULL DEFAULT false;

-- sqld:down
ALTER TABLE "public"."runs" DROP COLUMN "cleanup_pending";
