package http

import (
	"net/http"
	"net/url"
	"strconv"

	"github.com/claudioed/equipment-management/internal/application/usecases"
)

func templateLocation(id string, version int) string {
	return templatesPath + "/" + url.PathEscape(id) + "/versions/" + strconv.Itoa(version)
}

// handlePublishTemplate is PUT /equipment-checklist-templates/{template_id}/versions/{version} (PublishTemplate): 201
// for a version that is new, 200 with the stored version for the same content again.
func (s *Server) handlePublishTemplate(w http.ResponseWriter, r *http.Request) {
	id, err := pathTemplateID(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	version, err := pathTemplateVersion(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	var req publishTemplateRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	out, err := s.Service.PublishTemplate(r.Context(), req.input(id, version))
	if err != nil {
		writeError(w, r, err)
		return
	}
	if out.Created {
		created(w, templateLocation(id, version), toTemplateBody(out.Template))
		return
	}
	writeJSON(w, http.StatusOK, toTemplateBody(out.Template))
}

// handleGetLatestTemplate is GET /equipment-checklist-templates/{template_id} (GetLatestTemplate).
func (s *Server) handleGetLatestTemplate(w http.ResponseWriter, r *http.Request) {
	id, err := pathTemplateID(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	v, err := s.Service.GetLatestTemplate(r.Context(), id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toTemplateBody(v))
}

// handleGetTemplateVersion is GET /equipment-checklist-templates/{template_id}/versions/{version} (GetTemplate).
func (s *Server) handleGetTemplateVersion(w http.ResponseWriter, r *http.Request) {
	id, err := pathTemplateID(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	version, err := pathTemplateVersion(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	v, err := s.Service.GetTemplate(r.Context(), id, version)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toTemplateBody(v))
}

// handleListTemplates is GET /equipment-checklist-templates (ListTemplates): a page by template id, the latest version
// of each.
func (s *Server) handleListTemplates(w http.ResponseWriter, r *http.Request) {
	cursor, limit, err := pageQuery(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	page, err := s.Service.ListTemplates(r.Context(), usecases.ListTemplatesQuery{Limit: limit, Cursor: cursor})
	if err != nil {
		writeError(w, r, err)
		return
	}
	out := templateListBody{Items: make([]templateSummaryBody, 0, len(page.Items)), NextCursor: page.NextCursor}
	for _, v := range page.Items {
		out.Items = append(out.Items, templateSummaryBody{TemplateID: v.ID, LatestVersion: v.LatestVersion, Title: v.Title, ItemCount: v.ItemCount, PublishedAt: v.PublishedAt})
	}
	writeJSON(w, http.StatusOK, out)
}
