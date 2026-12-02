-- sqld:up
ALTER TABLE "public"."api_tokens" ALTER COLUMN "tenant_id" DROP NOT NULL;
-- A CI token never carries a tenant; a tenant token never lacks one.
ALTER TABLE "public"."api_tokens" ADD CONSTRAINT api_tokens_kind_tenant_check
  CHECK ((kind = 'ci') = (tenant_id IS NULL));

-- sqld:down
ALTER TABLE "public"."api_tokens" DROP CONSTRAINT api_tokens_kind_tenant_check;
ALTER TABLE "public"."api_tokens" ALTER COLUMN "tenant_id" SET NOT NULL;
