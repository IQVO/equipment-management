ALTER TABLE equipment_units DROP CONSTRAINT equipment_units_pass;
ALTER TABLE equipment_units DROP COLUMN last_pass_at;
DROP TABLE inspections;
DROP TABLE checklist_templates;
DROP FUNCTION forbid_row_change();
