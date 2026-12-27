package mcp

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"
	"unicode"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	policyURITemplate = "warehouse://equipment-management/sites/{site}/policy"
	// policyURIPrefix and policyURISuffix are policyURITemplate around its one variable.
	policyURIPrefix = "warehouse://equipment-management/sites/"
	policyURISuffix = "/policy"
)

// registerResources offers the policy of one site as a scoped read model, loaded without a tool call. It is not a dump
// of the context: a site's units and sessions are read through the paged tools.
func (d Deps) registerResources(server *mcp.Server) {
	server.AddResourceTemplate(&mcp.ResourceTemplate{URITemplate: policyURITemplate, Name: "site_policy", MIMEType: "application/json",
		Description: "The policy of one site: the licence-check and pre-use-gate switches, the inspection validity and the session cap, at the version it is stored at (0 for a site that stored none)."},
		func(ctx context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
			// An unreadable URI is the protocol's resource-not-found naming the URI, never a tool-style slug in a generic error.
			site, ok := parsePolicyURI(req.Params.URI)
			if !ok {
				return nil, mcp.ResourceNotFoundError(req.Params.URI)
			}
			v, err := d.Reads.GetSitePolicy(ctx, site)
			if err != nil {
				return nil, mapError(ctx, err)
			}
			b, err := json.Marshal(policyBody(v))
			if err != nil {
				return nil, mapError(ctx, err)
			}
			return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{URI: req.Params.URI, MIMEType: "application/json", Text: string(b)}}}, nil
		})
}

// parsePolicyURI reads <site> off warehouse://equipment-management/sites/<site>/policy: exactly one non-empty segment,
// percent-decoded; a segment that does not decode or that holds a control character is refused.
func parsePolicyURI(uri string) (site string, ok bool) {
	rest, found := strings.CutPrefix(uri, policyURIPrefix)
	if !found {
		return "", false
	}
	segment, found := strings.CutSuffix(rest, policyURISuffix)
	if !found || segment == "" || strings.Contains(segment, "/") {
		return "", false
	}
	site, err := url.PathUnescape(segment)
	if err != nil || site == "" || strings.IndexFunc(site, unicode.IsControl) >= 0 {
		return "", false
	}
	return site, true
}
