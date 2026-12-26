// Package mcp is equipment-management's read-only MCP surface (agentic standard; ADR 0014): six L1 tools, one resource
// template and one prompt over the same queries as the REST adapter, through the use cases' Reader. It offers no
// sign-on, no inspection and no defect report: those are floor actions with a person present.
package mcp

import (
	"net/http"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	serverName    = "equipment-management-mcp"
	serverVersion = "1.0.0"
)

const instructions = "Equipment Management of the warehouse WMS tier (read-only): which operator-handled equipment (powered trucks, " +
	"mobile aids, devices) exists at a site, whether each unit is fit to use and who is using it. List the units of a site " +
	"with list_equipment_units (optionally by status AVAILABLE, IN_USE, AWAITING_INSPECTION, OUT_OF_SERVICE or CHARGING, or by " +
	"type) and read one with get_equipment_unit (status, type, the out-of-service reason and since when, the last pre-use pass " +
	"and until when it covers a sign-on). The sessions of a site that are active now are list_active_equipment_sessions and one " +
	"session is get_equipment_session (the associate and station by opaque id, the grants and limits it holds, why it ended). " +
	"get_site_equipment_policy reads a site's switches (licence check, pre-use gate, inspection validity, session cap) and " +
	"get_checklist_template one published version of a pre-use checklist. The site policy resource " +
	"(warehouse://equipment-management/sites/{site}/policy) loads a policy without a tool call, and the explain_sign_on_refusal " +
	"prompt is the operator procedure for a unit that cannot be signed on to. Nothing here changes data: signing on and off, " +
	"inspections and defect reports are REST operations."

// NewServer builds the MCP server.
func NewServer(deps Deps) *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{Name: serverName, Version: serverVersion}, &mcp.ServerOptions{Instructions: instructions})
	server.AddReceivingMiddleware(traceToolCalls)
	deps.registerTools(server)
	deps.registerResources(server)
	deps.registerPrompts(server)
	return server
}

// Handler serves the server over Streamable HTTP, stateless (no session affinity across pods, no Mcp-Session-Id).
func Handler(server *mcp.Server) http.Handler {
	return mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{Stateless: true})
}
