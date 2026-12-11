-- sqld:up
ALTER TABLE "public"."runs" ADD COLUMN "cleanup_pending" bool NOT NULL DEFAULT false;
-- A run deleted before this column existed was never confirmed gone.
UPDATE "public"."runs" SET "cleanup_pending" = true WHERE "deleted_at" IS NOT NULL;

-- sqld:down
ALTER TABLE "public"."runs" DROP COLUMN "cleanup_pending";
