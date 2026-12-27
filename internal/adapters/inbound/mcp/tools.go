package mcp

import (
	"context"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/claudioed/equipment-management/internal/application/usecases"
	"github.com/claudioed/equipment-management/internal/application/views"
)

// Reads is the read side the tools need: exactly the six queries of usecases.Reader (the fitness test pins the method
// set). Nothing here can write.
type Reads interface {
	GetUnit(ctx context.Context, site, code string) (views.UnitView, error)
	ListUnits(ctx context.Context, q usecases.ListUnitsQuery) (views.Page[views.UnitView], error)
	GetSession(ctx context.Context, id string) (views.SessionView, error)
	ListSessions(ctx context.Context, q usecases.ListSessionsQuery) (views.Page[views.SessionView], error)
	GetSitePolicy(ctx context.Context, site string) (views.PolicyView, error)
	GetTemplate(ctx context.Context, id string, version int) (views.TemplateView, error)
}

// Deps are the adapter's dependencies.
type Deps struct {
	Reads Reads
}

type listUnitsInput struct {
	Site     string `json:"site" jsonschema:"the site code, e.g. WH1"`
	Status   string `json:"status,omitempty" jsonschema:"optional filter: one unit status (AVAILABLE, IN_USE, AWAITING_INSPECTION, OUT_OF_SERVICE or CHARGING); left out lists every status"`
	TypeCode string `json:"type_code,omitempty" jsonschema:"optional filter: the equipment type code, e.g. reach-truck"`
	Limit    int    `json:"limit,omitempty" jsonschema:"optional page size, 1 to 500 (default 100)"`
	Cursor   string `json:"cursor,omitempty" jsonschema:"optional: the next_cursor of the previous page"`
}

type unitInput struct {
	Site     string `json:"site" jsonschema:"the site code, e.g. WH1"`
	UnitCode string `json:"unit_code" jsonschema:"the unit code within the site, e.g. RT-01"`
}

type listSessionsInput struct {
	Site   string `json:"site" jsonschema:"the site code, e.g. WH1"`
	Limit  int    `json:"limit,omitempty" jsonschema:"optional page size, 1 to 500 (default 100)"`
	Cursor string `json:"cursor,omitempty" jsonschema:"optional: the next_cursor of the previous page"`
}

type sessionInput struct {
	SessionID string `json:"session_id" jsonschema:"the session id (a UUID), as list_active_equipment_sessions returns it"`
}

type siteInput struct {
	Site string `json:"site" jsonschema:"the site code, e.g. WH1"`
}

type templateInput struct {
	TemplateID string `json:"template_id" jsonschema:"the checklist template id, e.g. pre-use"`
	Version    int    `json:"version" jsonschema:"the published version, 1 or more"`
}

// listUnitsSchema is the input schema the SDK infers from listUnitsInput with the closed enum of the unit status
// published in it, so a model that invents a status is refused before the handler and told the five there are.
func listUnitsSchema() *jsonschema.Schema {
	s, err := jsonschema.For[listUnitsInput](nil)
	if err != nil {
		panic(err) // a programming error: the struct above is a fixed shape
	}
	for _, status := range unitStatuses() {
		s.Properties["status"].Enum = append(s.Properties["status"].Enum, status)
	}
	return s
}

// registerTools declares every tool as a literal (the mcp_authority fitness test reads the Annotations and the Meta
// statically: ReadOnlyHint must be the literal true, the level a constant).
func (d Deps) registerTools(server *mcp.Server) {
	closedWorld := false
	addTool(server, &mcp.Tool{Name: "list_equipment_units", Meta: authorityMeta(authorityL1), InputSchema: listUnitsSchema(),
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true, OpenWorldHint: &closedWorld},
		Description: "List the equipment units of a site by unit code, a page at a time: each with its type, its status (AVAILABLE, IN_USE, " +
			"AWAITING_INSPECTION, OUT_OF_SERVICE, CHARGING), the out-of-service reason and since when, and the last pre-use pass with the " +
			"instant it stops covering a sign-on. Optionally only one status or one type. Read-only; a site is not registered here, so a " +
			"site with no units answers an empty list; a malformed filter or cursor fails with invalid-query."}, d.listEquipmentUnits)
	addTool(server, &mcp.Tool{Name: "get_equipment_unit", Meta: authorityMeta(authorityL1),
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true, OpenWorldHint: &closedWorld},
		Description: "Read one equipment unit by its site and unit code: its type, status, the out-of-service reason (FAILED_INSPECTION, " +
			"DEFECT_REPORTED, REPAIR, DAMAGE, MAINTENANCE, OTHER) and since when while it is out of service, the last pre-use pass and the " +
			"instant that pass stops covering a sign-on (inspection due). Read-only; an unknown unit fails with not-found, a malformed " +
			"site or unit code with invalid-unit."}, d.getEquipmentUnit)
	addTool(server, &mcp.Tool{Name: "list_active_equipment_sessions", Meta: authorityMeta(authorityL1),
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true, OpenWorldHint: &closedWorld},
		Description: "List the sessions of a site that are ACTIVE now (an associate signed on to a unit), newest first, a page at a time: " +
			"the unit, the associate and the station by opaque id, the grants and limits the session holds and when it started. " +
			"Read-only; a site with no active session answers an empty list; a malformed cursor fails with invalid-query."}, d.listActiveSessions)
	addTool(server, &mcp.Tool{Name: "get_equipment_session", Meta: authorityMeta(authorityL1),
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true, OpenWorldHint: &closedWorld},
		Description: "Read one equipment session by its id, active or ended: the unit, the associate and the station by opaque id, the " +
			"capabilities it grants, the limits it carries, when it started and, once ended, when and why (OPERATOR, SUPERVISOR, " +
			"SESSION_EXPIRED, LICENCE_REVOKED, LICENCE_EXPIRED, UNIT_OUT_OF_SERVICE). Read-only; an unknown or malformed id fails with " +
			"not-found."}, d.getEquipmentSession)
	d.registerReferenceTools(server)
}

// registerReferenceTools declares the two reads of what a site and a type are configured with.
func (d Deps) registerReferenceTools(server *mcp.Server) {
	closedWorld := false
	addTool(server, &mcp.Tool{Name: "get_site_equipment_policy", Meta: authorityMeta(authorityL1),
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true, OpenWorldHint: &closedWorld},
		Description: "Read the policy of a site: whether it checks licences (licence_check), whether a pre-use inspection gates a sign-on " +
			"(pre_use_gate), for how many hours a pass covers a sign-on and the cap of a session in hours. A site that stored no policy " +
			"answers the defaults (both switches off, 8 hours, 12 hours) at version 0. Read-only; a malformed site fails with " +
			"invalid-unit."}, d.getSitePolicy)
	addTool(server, &mcp.Tool{Name: "get_checklist_template", Meta: authorityMeta(authorityL1),
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true, OpenWorldHint: &closedWorld},
		Description: "Read one published version of a pre-use checklist template: its title and its items in the author's order, each with " +
			"its code, wording, whether it is required and whether it may be answered not applicable. A published version never changes. " +
			"Read-only; an unpublished version fails with not-found, a malformed template id with invalid-template, a version below 1 " +
			"with invalid-query."}, d.getChecklistTemplate)
}

// addTool registers handle under tool and puts the tool's declared authority on the call's span (traceToolCalls).
func addTool[In, Out any](server *mcp.Server, tool *mcp.Tool, handle func(context.Context, In) (Out, error)) {
	level, _ := tool.Meta[authorityMetaKey].(string)
	mcp.AddTool(server, tool, func(ctx context.Context, _ *mcp.CallToolRequest, in In) (*mcp.CallToolResult, Out, error) {
		trace.SpanFromContext(ctx).SetAttributes(attribute.String("warehouse.authority", level))
		out, err := handle(ctx, in)
		if err != nil {
			var zero Out
			return nil, zero, err
		}
		return nil, out, nil
	})
}
