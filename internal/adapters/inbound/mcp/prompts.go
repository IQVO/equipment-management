package mcp

import (
	"context"
	"errors"
	"strings"
	"unicode"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// signOnRefusalSOP is the procedure for a unit nobody can sign on to. <SITE> and <UNIT> are the only placeholders and
// are substituted in one pass; no other upper-case word of the text may be one of them.
const signOnRefusalSOP = `You are explaining why one equipment unit cannot be signed on to. Use only the MCP tools of equipment-management; never assume state, read it.
Procedure:
1. Call get_equipment_unit(site = <SITE>, unit_code = <UNIT>). It gives the status, the type, the out-of-service reason and since when, the last pre-use pass and until when it covers a sign-on.
2. Call get_site_equipment_policy(site = <SITE>): licence_check, pre_use_gate, inspection_validity_hours and session_max_hours. Version 0 means the site stored no policy and runs on the defaults.
3. When the unit is IN_USE, call list_active_equipment_sessions(site = <SITE>) and find the session of the unit, then get_equipment_session with its id: the associate and the station by opaque id, when it started.
Interpretation. A sign-on is refused for the first of these conditions that holds:
- the unit does not exist: not-found.
- OUT_OF_SERVICE: unit-out-of-service; the reason code says why (FAILED_INSPECTION and DEFECT_REPORTED are set by the system, REPAIR, DAMAGE, MAINTENANCE and OTHER by a person).
- IN_USE by another associate: unit-in-use; the same associate asking again is not refused, the session already exists.
- CHARGING: unit-not-available until the charge ends.
- AWAITING_INSPECTION with pre_use_gate on, or a unit whose type requires a check and whose last pass is missing or older than inspection_validity_hours (inspection_valid_until is in the past): inspection-required.
- the associate is already signed on to another unit: associate-already-signed-on; list_active_equipment_sessions shows where.
- licence_check on and the type names a licence the associate does not hold: licence-missing, licence-expired or licence-not-yet-valid. This context keeps a copy of licences it is fed; it never calls the licence owner.
A session older than session_max_hours is ended by the service's own sweep, and a unit taken out of service ends its session first.
Escalate to the shift supervisor when a unit stays OUT_OF_SERVICE for DEFECT_REPORTED or FAILED_INSPECTION, or when a session outlives session_max_hours. Signing on and off, recording an inspection, reporting a defect and changing a policy are REST operations with a person present: nothing in this server can perform them, so do not promise them.
Done means: you have reported the unit's status, the refusal that applies in the order above and what would clear it, as read.`

func (d Deps) registerPrompts(server *mcp.Server) {
	server.AddPrompt(&mcp.Prompt{Name: "explain_sign_on_refusal",
		Description: "Standard operating procedure for a unit that cannot be signed on to: read the unit, the site policy and the active sessions, find which refusal applies in the fixed order, and know when to escalate to the supervisor.",
		Arguments: []*mcp.PromptArgument{
			{Name: "site", Description: "the site code, e.g. WH1", Required: true},
			{Name: "unit_code", Description: "the unit code to explain, e.g. RT-01", Required: true}}},
		func(_ context.Context, req *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
			site, unit := strings.TrimSpace(req.Params.Arguments["site"]), strings.TrimSpace(req.Params.Arguments["unit_code"])
			if strings.IndexFunc(site+unit, unicode.IsControl) >= 0 {
				// A control character (a newline forging SOP lines) is refused, never spliced into the prompt.
				return nil, errors.New("invalid-unit: site and unit_code must not contain control characters")
			}
			if site == "" {
				site = "<site>"
			}
			if unit == "" {
				unit = "<unit_code>"
			}
			// One pass, so a unit code holding a placeholder word stays the caller's text.
			text := strings.NewReplacer("<SITE>", site, "<UNIT>", unit).Replace(signOnRefusalSOP)
			return &mcp.GetPromptResult{Description: "How to explain a sign-on refusal for one equipment unit.",
				Messages: []*mcp.PromptMessage{{Role: "user", Content: &mcp.TextContent{Text: text}}}}, nil
		})
}
