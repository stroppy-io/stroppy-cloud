-- sqld:up
ALTER TABLE "public"."shares" ADD COLUMN "for_rating" bool NOT NULL DEFAULT false;
CREATE UNIQUE INDEX "shares_rating_idx" ON "public"."shares" ("target_id") WHERE for_rating;

-- sqld:down
DROP INDEX "public"."shares_rating_idx";
ALTER TABLE "public"."shares" DROP COLUMN "for_rating";
