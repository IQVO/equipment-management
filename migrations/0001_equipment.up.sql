-- Equipment types and units. Ids and codes are opaque tokens and sort bytewise (collation "C"), the order of the
-- in-memory twin and of the keyset listings. No table holds a person's name or a free-text note.
-- There are no foreign keys: each aggregate is saved on its own, the order of the locks is a documented rule (ADR
-- 0008), and a foreign key would add a hidden share lock on the parent row that rule does not list.

CREATE TABLE equipment_types (
    code                   text COLLATE "C" NOT NULL,
    name                   text NOT NULL,
    class                  text NOT NULL,
    capabilities           text[] COLLATE "C" NOT NULL,
    max_load_kg            integer NOT NULL DEFAULT 0,
    max_lift_height_dm     integer NOT NULL DEFAULT 0,
    positions              integer NOT NULL DEFAULT 0,
    licence_qualification  text COLLATE "C" NOT NULL DEFAULT '',
    requires_pre_use_check boolean NOT NULL,
    template_id            text COLLATE "C" NOT NULL DEFAULT '',
    template_version       integer NOT NULL DEFAULT 0,
    version                bigint NOT NULL,
    CONSTRAINT equipment_types_pkey PRIMARY KEY (code),
    CONSTRAINT equipment_types_class CHECK (class IN ('POWERED_TRUCK', 'MOBILE_AID', 'DEVICE')),
    CONSTRAINT equipment_types_version CHECK (version >= 1),
    CONSTRAINT equipment_types_limits CHECK (max_load_kg >= 0 AND max_lift_height_dm >= 0 AND positions >= 0),
    CONSTRAINT equipment_types_template_pair CHECK ((template_id = '') = (template_version = 0) AND template_version >= 0),
    CONSTRAINT equipment_types_powered_truck CHECK (class <> 'POWERED_TRUCK' OR (requires_pre_use_check AND licence_qualification <> ''))
);

CREATE TABLE equipment_units (
    id                    text COLLATE "C" NOT NULL,
    site                  text COLLATE "C" NOT NULL,
    code                  text COLLATE "C" NOT NULL,
    type_code             text COLLATE "C" NOT NULL,
    status                text NOT NULL,
    out_of_service_reason text NOT NULL DEFAULT '',
    out_of_service_since  timestamptz,
    version               bigint NOT NULL,
    CONSTRAINT equipment_units_pkey PRIMARY KEY (id),
    -- The natural key is held for ever: units are never deleted.
    CONSTRAINT equipment_units_natural_key UNIQUE (site, code),
    CONSTRAINT equipment_units_status CHECK (status IN ('AVAILABLE', 'IN_USE', 'AWAITING_INSPECTION', 'CHARGING', 'OUT_OF_SERVICE')),
    CONSTRAINT equipment_units_version CHECK (version >= 1),
    -- The reason and the instant are present exactly while the unit is out of service.
    CONSTRAINT equipment_units_out_of_service CHECK (
        (status = 'OUT_OF_SERVICE') = (out_of_service_reason <> '' AND out_of_service_since IS NOT NULL)
        AND (status = 'OUT_OF_SERVICE' OR (out_of_service_reason = '' AND out_of_service_since IS NULL))
    ),
    CONSTRAINT equipment_units_reason CHECK (out_of_service_reason IN ('', 'FAILED_INSPECTION', 'DEFECT_REPORTED', 'REPAIR', 'DAMAGE', 'MAINTENANCE', 'OTHER'))
);

-- AnyOfType: does a unit of the type exist, at any site.
CREATE INDEX equipment_units_type ON equipment_units (type_code);
