-- sqld:up
ALTER TABLE "public"."pack_releases" ADD COLUMN "closure_sha256" text NOT NULL DEFAULT ''::text;
CREATE UNIQUE INDEX "pack_releases_closure_idx" ON "public"."pack_releases" ("closure_sha256") WHERE (closure_sha256 <> ''::text);

-- sqld:down
DROP INDEX "public"."pack_releases_closure_idx";
ALTER TABLE "public"."pack_releases" DROP COLUMN "closure_sha256";
