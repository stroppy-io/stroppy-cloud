-- sqld:up
CREATE TABLE "public"."run_archives" (
  "run_id" uuid NOT NULL,
  "attempts" int4 NOT NULL DEFAULT 0,
  "archived_at" timestamptz,
  "retry_at" timestamptz,
  "error" text NOT NULL DEFAULT ''::text,
  "spans_dropped" int8 NOT NULL DEFAULT 0,
  PRIMARY KEY ("run_id")
);
ALTER TABLE "public"."run_archives" ADD CONSTRAINT "run_archives_run_id_fkey" FOREIGN KEY ("run_id") REFERENCES "public"."runs" ("id") ON DELETE CASCADE;

-- sqld:down
ALTER TABLE "public"."run_archives" DROP CONSTRAINT "run_archives_run_id_fkey";
DROP TABLE "public"."run_archives";
