-- Site policy, equipment sessions, the local copy of the licences, the licence feed and the processed events.

CREATE TABLE site_policies (
    site                      text COLLATE "C" NOT NULL,
    licence_check             boolean NOT NULL,
    pre_use_gate              boolean NOT NULL,
    inspection_validity_hours integer NOT NULL,
    session_max_hours         integer NOT NULL,
    version                   bigint NOT NULL,
    CONSTRAINT site_policies_pkey PRIMARY KEY (site),
    CONSTRAINT site_policies_version CHECK (version >= 1),
    CONSTRAINT site_policies_validity CHECK (inspection_validity_hours BETWEEN 1 AND 24),
    CONSTRAINT site_policies_cap CHECK (session_max_hours BETWEEN 1 AND 24)
);

CREATE TABLE equipment_sessions (
    id           text COLLATE "C" NOT NULL,
    unit_id      text COLLATE "C" NOT NULL,
    site         text COLLATE "C" NOT NULL,
    unit_code    text COLLATE "C" NOT NULL,
    type_code    text COLLATE "C" NOT NULL,
    associate_id text COLLATE "C" NOT NULL,
    station_id   text COLLATE "C" NOT NULL DEFAULT '',
    -- The grants of the type at sign-on, equip:<type> included.
    capabilities text[] COLLATE "C" NOT NULL,
    positions    integer NOT NULL DEFAULT 0,
    max_load_kg  integer NOT NULL DEFAULT 0,
    status       text NOT NULL,
    started_at   timestamptz NOT NULL,
    ended_at     timestamptz,
    ended_reason text NOT NULL DEFAULT '',
    version      bigint NOT NULL,
    CONSTRAINT equipment_sessions_pkey PRIMARY KEY (id),
    CONSTRAINT equipment_sessions_status CHECK (status IN ('ACTIVE', 'ENDED')),
    CONSTRAINT equipment_sessions_version CHECK (version >= 1),
    CONSTRAINT equipment_sessions_limits CHECK (positions >= 0 AND max_load_kg >= 0),
    -- The end is present exactly when the session ended, and never before it started.
    CONSTRAINT equipment_sessions_ended CHECK (
        (status = 'ENDED') = (ended_at IS NOT NULL AND ended_reason <> '')
        AND (status = 'ENDED' OR (ended_at IS NULL AND ended_reason = ''))
        AND (ended_at IS NULL OR ended_at >= started_at)
    ),
    CONSTRAINT equipment_sessions_reason CHECK (ended_reason IN ('', 'OPERATOR', 'SUPERVISOR', 'SESSION_EXPIRED', 'LICENCE_REVOKED', 'LICENCE_EXPIRED', 'UNIT_OUT_OF_SERVICE'))
);

-- The two backstops of the sign-on: one associate on a unit, one unit for an associate.
CREATE UNIQUE INDEX equipment_sessions_one_active_per_unit ON equipment_sessions (unit_id) WHERE status = 'ACTIVE';
CREATE UNIQUE INDEX equipment_sessions_one_active_per_associate ON equipment_sessions (associate_id) WHERE status = 'ACTIVE';
-- The sweep: the oldest active sessions of a site first; ActiveSites reads the same index.
CREATE INDEX equipment_sessions_sweep ON equipment_sessions (site, started_at, id) WHERE status = 'ACTIVE';
-- List: a site's sessions, newest first, keyset on (started_at, id).
CREATE INDEX equipment_sessions_by_site ON equipment_sessions (site, started_at DESC, id DESC);

CREATE TABLE licence_standings (
    associate_id  text COLLATE "C" NOT NULL,
    qualification text COLLATE "C" NOT NULL,
    -- A revoked standing holds no window.
    valid_from    timestamptz,
    valid_until   timestamptz,
    revoked       boolean NOT NULL,
    revoked_at    timestamptz,
    -- The version is the producer's own counter, not one this store keeps.
    version       bigint NOT NULL,
    CONSTRAINT licence_standings_pkey PRIMARY KEY (associate_id, qualification),
    CONSTRAINT licence_standings_version CHECK (version >= 1),
    CONSTRAINT licence_standings_revoked CHECK (
        (revoked AND revoked_at IS NOT NULL AND valid_from IS NULL AND valid_until IS NULL)
        OR (NOT revoked AND revoked_at IS NULL AND valid_from IS NOT NULL AND (valid_until IS NULL OR valid_until > valid_from))
    )
);

-- One row, written by the first applied licence event and moved forward after: its absence is "the feed never
-- delivered", which keeps the policy's licence check off.
CREATE TABLE licence_feed_state (
    id              smallint NOT NULL DEFAULT 1,
    last_applied_at timestamptz NOT NULL,
    CONSTRAINT licence_feed_state_pkey PRIMARY KEY (id),
    CONSTRAINT licence_feed_state_single CHECK (id = 1)
);

CREATE TABLE processed_events (
    event_id     text COLLATE "C" NOT NULL,
    processed_at timestamptz NOT NULL,
    CONSTRAINT processed_events_pkey PRIMARY KEY (event_id)
);

-- Retention deletes by age.
CREATE INDEX processed_events_processed_at ON processed_events (processed_at);
