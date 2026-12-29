package control

// Parent migration 5 incorporates this fragment; no implicit runtime migration.
const featureManagerSchemaSQL = `
CREATE TABLE IF NOT EXISTS feature_lists (
 id text PRIMARY KEY,
 name text NOT NULL UNIQUE CHECK(octet_length(name) BETWEEN 1 AND 100 AND name=btrim(name)),
 features jsonb NOT NULL CHECK(jsonb_typeof(features)='object'
  AND features ?& ARRAY['file_manager','databases','database_backups','domains','mail','sftp']
  AND features - ARRAY['file_manager','databases','database_backups','domains','mail','sftp']='{}'::jsonb
  AND jsonb_typeof(features->'file_manager')='boolean' AND jsonb_typeof(features->'databases')='boolean'
  AND jsonb_typeof(features->'database_backups')='boolean' AND jsonb_typeof(features->'domains')='boolean'
  AND jsonb_typeof(features->'mail')='boolean' AND jsonb_typeof(features->'sftp')='boolean'),
 revision bigint NOT NULL DEFAULT 1 CHECK(revision BETWEEN 1 AND 9007199254740991),
 created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE IF NOT EXISTS plan_feature_lists (
 plan_name text PRIMARY KEY REFERENCES plans(name) ON DELETE CASCADE,
 feature_list_id text REFERENCES feature_lists(id) ON DELETE RESTRICT,
 revision bigint NOT NULL DEFAULT 1 CHECK(revision BETWEEN 1 AND 9007199254740991)
);
CREATE INDEX IF NOT EXISTS plan_feature_lists_list ON plan_feature_lists(feature_list_id);
`
