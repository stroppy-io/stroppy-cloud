-- sqld:up
ALTER TABLE "public"."tenant_settings" ADD COLUMN "queue_creating_at_once" int4 NOT NULL DEFAULT 0;

-- sqld:down
ALTER TABLE "public"."tenant_settings" DROP COLUMN "queue_creating_at_once";
