-- Checklist templates, pre-use inspections and the unit's last pass. A template version and an inspection are
-- records: nothing changes them once written, and a trigger refuses it as the database's own backstop.

CREATE FUNCTION forbid_row_change() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION '% is append-only: a row is never % ', TG_TABLE_NAME, lower(TG_OP) USING ERRCODE = 'restrict_violation';
END;
$$;

CREATE TABLE checklist_templates (
    template_id  text COLLATE "C" NOT NULL,
    version      integer NOT NULL,
    title        text NOT NULL,
    -- An array of {code, text, required, allow_not_applicable}, in the author's order.
    items        jsonb NOT NULL,
    published_at timestamptz NOT NULL,
    CONSTRAINT checklist_templates_pkey PRIMARY KEY (template_id, version),
    CONSTRAINT checklist_templates_version CHECK (version >= 1),
    CONSTRAINT checklist_templates_items CHECK (jsonb_typeof(items) = 'array' AND jsonb_array_length(items) >= 1)
);

CREATE TRIGGER checklist_templates_immutable BEFORE UPDATE OR DELETE ON checklist_templates
    FOR EACH ROW EXECUTE FUNCTION forbid_row_change();

CREATE TABLE inspections (
    id                  text COLLATE "C" NOT NULL,
    unit_id             text COLLATE "C" NOT NULL,
    site                text COLLATE "C" NOT NULL,
    template_id         text COLLATE "C" NOT NULL,
    template_version    integer NOT NULL,
    associate_id        text COLLATE "C" NOT NULL,
    -- An object of item code to answer code (OK, DEFECT, NOT_APPLICABLE): codes only, no note, no photo.
    answers             jsonb NOT NULL,
    result              text NOT NULL,
    failed_item_codes   text[] COLLATE "C" NOT NULL DEFAULT '{}',
    advisory_item_codes text[] COLLATE "C" NOT NULL DEFAULT '{}',
    recorded_at         timestamptz NOT NULL,
    CONSTRAINT inspections_pkey PRIMARY KEY (id),
    CONSTRAINT inspections_result CHECK (result IN ('PASS', 'FAIL')),
    CONSTRAINT inspections_answers CHECK (jsonb_typeof(answers) = 'object'),
    CONSTRAINT inspections_template_version CHECK (template_version >= 1),
    -- A failed required item exists exactly when the inspection failed.
    CONSTRAINT inspections_failed_items CHECK ((result = 'FAIL') = (cardinality(failed_item_codes) > 0))
);

CREATE TRIGGER inspections_immutable BEFORE UPDATE OR DELETE ON inspections
    FOR EACH ROW EXECUTE FUNCTION forbid_row_change();

-- ListByUnit: newest first, keyset on (recorded_at, id), served with no sort.
CREATE INDEX inspections_by_unit ON inspections (unit_id, recorded_at DESC, id DESC);

ALTER TABLE equipment_units ADD COLUMN last_pass_at timestamptz;
-- A pass is cleared when the unit leaves service and has not been earned again while it awaits one.
ALTER TABLE equipment_units ADD CONSTRAINT equipment_units_pass CHECK (
    last_pass_at IS NULL OR status NOT IN ('OUT_OF_SERVICE', 'AWAITING_INSPECTION')
);
