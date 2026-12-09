package spec

// secretNamePattern is a Graphene secret name.
// doc: STROPPY.MD §4 — pipeline.Secret(ctx, "yc-sa-key").
const secretNamePattern = `^[a-z0-9][a-z0-9._-]{0,62}$` //nolint:gosec // a NAME pattern, not a credential
