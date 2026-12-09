-- The schema the last GORM release (AutoMigrate plus its raw-SQL indexes)
-- left behind, as pg_dump --schema-only wrote it. TestMigrate_AdoptsGormSchema
-- loads it into an isolated schema: table names are unqualified so they land
-- on the search_path, and the extensions are left to public.
CREATE TABLE api_tokens (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    name text NOT NULL,
    owner_sub text NOT NULL,
    owner_name text NOT NULL,
    token_hash bytea NOT NULL,
    prefix text NOT NULL,
    created_at timestamp with time zone NOT NULL,
    expires_at timestamp with time zone,
    last_used_at timestamp with time zone
);
CREATE TABLE collector_runs (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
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
    log text DEFAULT ''::text NOT NULL
);
CREATE TABLE collectors (
    id text NOT NULL,
    path text NOT NULL,
    status text NOT NULL,
    error text,
    name text DEFAULT ''::text NOT NULL,
    version text DEFAULT ''::text NOT NULL,
    description jsonb,
    settings_schema jsonb DEFAULT '[]'::jsonb NOT NULL,
    settings jsonb DEFAULT '{}'::jsonb NOT NULL,
    schedule text DEFAULT ''::text NOT NULL,
    scheduled_until timestamp with time zone,
    discovered_at timestamp with time zone NOT NULL,
    updated_at timestamp with time zone NOT NULL
);
CREATE TABLE geo_objects (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    name text NOT NULL,
    group_name text NOT NULL,
    street_id uuid NOT NULL,
    house_number_id uuid,
    latitude double precision NOT NULL,
    longitude double precision NOT NULL,
    external_id text,
    collector_id text
);
CREATE TABLE house_numbers (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    street_id uuid NOT NULL,
    number integer NOT NULL,
    number_addition text,
    postcode text NOT NULL,
    latitude double precision NOT NULL,
    longitude double precision NOT NULL,
    collector_id text,
    external_id text
);
CREATE TABLE provider_logouts (
    id text NOT NULL,
    issuer text NOT NULL,
    subject text DEFAULT ''::text NOT NULL,
    sid text DEFAULT ''::text NOT NULL,
    issued_at timestamp with time zone NOT NULL,
    origin text NOT NULL,
    received_at timestamp with time zone NOT NULL,
    announced_at timestamp with time zone
);
CREATE TABLE streets (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    city text NOT NULL,
    district text NOT NULL,
    name text NOT NULL,
    country text NOT NULL,
    latitude double precision NOT NULL,
    longitude double precision NOT NULL,
    collector_id text,
    external_id text
);
ALTER TABLE ONLY api_tokens
    ADD CONSTRAINT api_tokens_pkey PRIMARY KEY (id);
ALTER TABLE ONLY collector_runs
    ADD CONSTRAINT collector_runs_pkey PRIMARY KEY (id);
ALTER TABLE ONLY collectors
    ADD CONSTRAINT collectors_pkey PRIMARY KEY (id);
ALTER TABLE ONLY geo_objects
    ADD CONSTRAINT geo_objects_pkey PRIMARY KEY (id);
ALTER TABLE ONLY house_numbers
    ADD CONSTRAINT house_numbers_pkey PRIMARY KEY (id);
ALTER TABLE ONLY provider_logouts
    ADD CONSTRAINT provider_logouts_pkey PRIMARY KEY (id);
ALTER TABLE ONLY streets
    ADD CONSTRAINT streets_pkey PRIMARY KEY (id);
CREATE UNIQUE INDEX collector_runs_active_key ON collector_runs USING btree (collector_id) WHERE (status = 'running'::text);
CREATE INDEX collector_runs_collector_started_idx ON collector_runs USING btree (collector_id, started_at DESC);
CREATE INDEX geo_objects_earth_idx ON geo_objects USING gist (public.ll_to_earth(latitude, longitude));
CREATE UNIQUE INDEX geo_objects_external_id_key ON geo_objects USING btree (external_id) WHERE (external_id IS NOT NULL);
CREATE UNIQUE INDEX geo_objects_group_name_name_key ON geo_objects USING btree (group_name, name);
CREATE INDEX house_numbers_earth_idx ON house_numbers USING gist (public.ll_to_earth(latitude, longitude));
CREATE UNIQUE INDEX house_numbers_external_id_key ON house_numbers USING btree (external_id) WHERE (external_id IS NOT NULL);
CREATE UNIQUE INDEX house_numbers_street_number_key ON house_numbers USING btree (street_id, number, COALESCE(number_addition, ''::text));
CREATE INDEX idx_api_tokens_owner_sub ON api_tokens USING btree (owner_sub);
CREATE UNIQUE INDEX idx_api_tokens_token_hash ON api_tokens USING btree (token_hash);
CREATE INDEX idx_geo_objects_collector_id ON geo_objects USING btree (collector_id);
CREATE INDEX idx_geo_objects_group ON geo_objects USING btree (group_name);
CREATE INDEX idx_geo_objects_house_number_id ON geo_objects USING btree (house_number_id);
CREATE INDEX idx_geo_objects_street_id ON geo_objects USING btree (street_id);
CREATE INDEX idx_house_numbers_collector_id ON house_numbers USING btree (collector_id);
CREATE INDEX idx_house_numbers_street_id ON house_numbers USING btree (street_id);
CREATE INDEX idx_provider_logouts_issued_at ON provider_logouts USING btree (issued_at);
CREATE INDEX idx_streets_collector_id ON streets USING btree (collector_id);
CREATE UNIQUE INDEX streets_external_id_key ON streets USING btree (external_id) WHERE (external_id IS NOT NULL);
CREATE UNIQUE INDEX streets_name_district_city_country_key ON streets USING btree (name, district, city, country);
ALTER TABLE ONLY geo_objects
    ADD CONSTRAINT fk_collectors_geo_objects FOREIGN KEY (collector_id) REFERENCES collectors(id) ON DELETE SET NULL;
ALTER TABLE ONLY house_numbers
    ADD CONSTRAINT fk_collectors_house_numbers FOREIGN KEY (collector_id) REFERENCES collectors(id) ON DELETE SET NULL;
ALTER TABLE ONLY collector_runs
    ADD CONSTRAINT fk_collectors_runs FOREIGN KEY (collector_id) REFERENCES collectors(id) ON DELETE CASCADE;
ALTER TABLE ONLY streets
    ADD CONSTRAINT fk_collectors_streets FOREIGN KEY (collector_id) REFERENCES collectors(id) ON DELETE SET NULL;
ALTER TABLE ONLY geo_objects
    ADD CONSTRAINT fk_house_numbers_geo_objects FOREIGN KEY (house_number_id) REFERENCES house_numbers(id) ON DELETE SET NULL;
ALTER TABLE ONLY geo_objects
    ADD CONSTRAINT fk_streets_geo_objects FOREIGN KEY (street_id) REFERENCES streets(id) ON DELETE CASCADE;
ALTER TABLE ONLY house_numbers
    ADD CONSTRAINT fk_streets_house_numbers FOREIGN KEY (street_id) REFERENCES streets(id) ON DELETE CASCADE;
