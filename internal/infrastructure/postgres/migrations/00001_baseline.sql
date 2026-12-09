-- +goose Up
-- The schema as GORM AutoMigrate and the hand-written SQL of Migrate left it
-- in the last release before goose. Every statement is idempotent, so a
-- database that release migrated accepts this migration unchanged, and an
-- empty one gets the same schema.

-- ll_to_earth serves the nearest-neighbour queries. Both extensions are
-- trusted, so a database owner without superuser rights can create them.
CREATE EXTENSION IF NOT EXISTS cube;
CREATE EXTENSION IF NOT EXISTS earthdistance;

CREATE TABLE IF NOT EXISTS collectors (
    id text PRIMARY KEY,
    path text NOT NULL,
    status text NOT NULL,
    error text,
    name text NOT NULL DEFAULT '',
    version text NOT NULL DEFAULT '',
    description jsonb,
    settings_schema jsonb NOT NULL DEFAULT '[]',
    settings jsonb NOT NULL DEFAULT '{}',
    schedule text NOT NULL DEFAULT '',
    scheduled_until timestamp with time zone,
    discovered_at timestamp with time zone NOT NULL,
    updated_at timestamp with time zone NOT NULL
);

CREATE TABLE IF NOT EXISTS collector_runs (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    collector_id text NOT NULL,
    status text NOT NULL,
    phase text,
    triggered_by text NOT NULL,
    started_at timestamp with time zone NOT NULL,
    finished_at timestamp with time zone,
    exit_code bigint,
    error text,
    stats jsonb,
    issues jsonb,
    log text NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS streets (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    city text NOT NULL,
    district text NOT NULL,
    name text NOT NULL,
    country text NOT NULL,
    latitude double precision NOT NULL,
    longitude double precision NOT NULL,
    collector_id text,
    external_id text
);

CREATE TABLE IF NOT EXISTS house_numbers (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    street_id uuid NOT NULL,
    number integer NOT NULL,
    number_addition text,
    postcode text NOT NULL,
    latitude double precision NOT NULL,
    longitude double precision NOT NULL,
    collector_id text,
    external_id text
);

-- group_name, as GROUP is an SQL keyword.
CREATE TABLE IF NOT EXISTS geo_objects (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name text NOT NULL,
    group_name text NOT NULL,
    street_id uuid NOT NULL,
    house_number_id uuid,
    latitude double precision NOT NULL,
    longitude double precision NOT NULL,
    external_id text,
    collector_id text
);

CREATE TABLE IF NOT EXISTS api_tokens (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name text NOT NULL,
    owner_sub text NOT NULL,
    owner_name text NOT NULL,
    token_hash bytea NOT NULL,
    prefix text NOT NULL,
    created_at timestamp with time zone NOT NULL,
    expires_at timestamp with time zone,
    last_used_at timestamp with time zone
);

-- announced_at NULL marks a logout still to announce: the table is also the
-- outbox of the logout bus.
CREATE TABLE IF NOT EXISTS provider_logouts (
    id text PRIMARY KEY,
    issuer text NOT NULL,
    subject text NOT NULL DEFAULT '',
    sid text NOT NULL DEFAULT '',
    issued_at timestamp with time zone NOT NULL,
    origin text NOT NULL,
    received_at timestamp with time zone NOT NULL,
    announced_at timestamp with time zone
);

-- At most one running run per collector, even across instances.
CREATE UNIQUE INDEX IF NOT EXISTS collector_runs_active_key ON collector_runs (collector_id) WHERE status = 'running';
-- Serves run history and its pruning.
CREATE INDEX IF NOT EXISTS collector_runs_collector_started_idx ON collector_runs (collector_id, started_at DESC);

CREATE UNIQUE INDEX IF NOT EXISTS streets_name_district_city_country_key ON streets (name, district, city, country);
-- Collectors match their rows by the IDs of their source, so renames
-- upstream update rows in place.
CREATE UNIQUE INDEX IF NOT EXISTS streets_external_id_key ON streets (external_id) WHERE external_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_streets_collector_id ON streets (collector_id);

CREATE UNIQUE INDEX IF NOT EXISTS house_numbers_street_number_key
    ON house_numbers (street_id, number, coalesce(number_addition, ''));
CREATE UNIQUE INDEX IF NOT EXISTS house_numbers_external_id_key ON house_numbers (external_id) WHERE external_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_house_numbers_street_id ON house_numbers (street_id);
CREATE INDEX IF NOT EXISTS idx_house_numbers_collector_id ON house_numbers (collector_id);
CREATE INDEX IF NOT EXISTS house_numbers_earth_idx ON house_numbers USING gist (ll_to_earth(latitude, longitude));

-- Leads with group_name, so it also serves lookups by group.
CREATE UNIQUE INDEX IF NOT EXISTS geo_objects_group_name_name_key ON geo_objects (group_name, name);
-- Lets other systems address their geo objects by external ID.
CREATE UNIQUE INDEX IF NOT EXISTS geo_objects_external_id_key ON geo_objects (external_id) WHERE external_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_geo_objects_group ON geo_objects (group_name);
CREATE INDEX IF NOT EXISTS idx_geo_objects_street_id ON geo_objects (street_id);
CREATE INDEX IF NOT EXISTS idx_geo_objects_house_number_id ON geo_objects (house_number_id);
CREATE INDEX IF NOT EXISTS idx_geo_objects_collector_id ON geo_objects (collector_id);
CREATE INDEX IF NOT EXISTS geo_objects_earth_idx ON geo_objects USING gist (ll_to_earth(latitude, longitude));

CREATE UNIQUE INDEX IF NOT EXISTS idx_api_tokens_token_hash ON api_tokens (token_hash);
CREATE INDEX IF NOT EXISTS idx_api_tokens_owner_sub ON api_tokens (owner_sub);

CREATE INDEX IF NOT EXISTS idx_provider_logouts_issued_at ON provider_logouts (issued_at);

-- PostgreSQL has no ADD CONSTRAINT IF NOT EXISTS, so each foreign key is
-- looked up by name first. The names are the ones GORM gave them.
-- +goose StatementBegin
DO $$
DECLARE
    fk record;
BEGIN
    FOR fk IN SELECT * FROM (VALUES
        ('fk_collectors_runs', 'collector_runs', 'FOREIGN KEY (collector_id) REFERENCES collectors (id) ON DELETE CASCADE'),
        ('fk_collectors_streets', 'streets', 'FOREIGN KEY (collector_id) REFERENCES collectors (id) ON DELETE SET NULL'),
        ('fk_collectors_house_numbers', 'house_numbers', 'FOREIGN KEY (collector_id) REFERENCES collectors (id) ON DELETE SET NULL'),
        ('fk_collectors_geo_objects', 'geo_objects', 'FOREIGN KEY (collector_id) REFERENCES collectors (id) ON DELETE SET NULL'),
        ('fk_streets_house_numbers', 'house_numbers', 'FOREIGN KEY (street_id) REFERENCES streets (id) ON DELETE CASCADE'),
        ('fk_streets_geo_objects', 'geo_objects', 'FOREIGN KEY (street_id) REFERENCES streets (id) ON DELETE CASCADE'),
        ('fk_house_numbers_geo_objects', 'geo_objects', 'FOREIGN KEY (house_number_id) REFERENCES house_numbers (id) ON DELETE SET NULL')
    ) AS t (name, tbl, def)
    LOOP
        IF NOT EXISTS (
            SELECT 1 FROM pg_constraint
            WHERE conname = fk.name AND connamespace = current_schema()::regnamespace
        ) THEN
            EXECUTE format('ALTER TABLE %I ADD CONSTRAINT %I %s', fk.tbl, fk.name, fk.def);
        END IF;
    END LOOP;
END
$$;
-- +goose StatementEnd
