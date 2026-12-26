package api

import (
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"
)

// Document intentionally streaming chi handlers without wrapping their bodies in
// Huma's JSON decoder. Their runtime handlers remain authoritative.
func (s *Server) registerStreamingContract() {
	str := &huma.Schema{Type: "string"}
	integer := &huma.Schema{Type: "integer", Format: "int64"}
	obj := func(p map[string]*huma.Schema, required ...string) *huma.Schema {
		return &huma.Schema{Type: "object", Properties: p, Required: required}
	}
	anyObject := &huma.Schema{Type: "object", AdditionalProperties: true}
	bin := &huma.Schema{Type: "string", Format: "binary"}
	arr := &huma.Schema{Type: "array", Items: anyObject}
	rows := []struct {
		method, path, id, summary, inputType, code string
		in, out                                    *huma.Schema
	}{
		{"PUT", "/api/v1/rules/{id}/upload/{filename}", "upload-rule-file", "Stream a file into an enabled rule", "application/octet-stream", "200", bin, obj(map[string]*huma.Schema{"rule_id": str, "deliveries": arr, "deliveries_created": integer})},
		{"POST", "/api/v1/uploads", "uploads-create", "Reserve an owned resumable upload (24h idle expiry)", "application/json", "201", obj(map[string]*huma.Schema{"rule_id": str, "quick_share": {Type: "boolean"}, "filename": str, "size": integer, "sha256": str}, "filename", "size"), obj(map[string]*huma.Schema{"upload_id": str, "offset": integer, "chunk_size": integer, "expires_at": str})},
		{"HEAD", "/api/v1/uploads/{upload_id}", "uploads-offset", "Read the committed offset and size", "", "204", nil, nil},
		{"PATCH", "/api/v1/uploads/{upload_id}", "uploads-append", "Append one bounded chunk at the committed offset", "application/offset+octet-stream", "204", bin, nil},
		{"POST", "/api/v1/uploads/{upload_id}/complete", "uploads-complete", "Verify integrity and enqueue or issue exactly one result", "application/json", "200", obj(map[string]*huma.Schema{"ttl_seconds": integer, "max_downloads": integer, "password": {Type: "string", WriteOnly: true}, "label": str, "notify_on_first_download": {Type: "boolean"}, "apply": {Type: "boolean"}}), anyObject},
	}
	for _, r := range rows {
		o := &huma.Operation{Method: r.method, Path: r.path, OperationID: r.id, Summary: r.summary, Tags: []string{"Transfers"}, Responses: map[string]*huma.Response{r.code: {Description: r.summary}}}
		for _, k := range []string{"id", "filename", "upload_id"} {
			if strings.Contains(r.path, "{"+k+"}") {
				o.Parameters = append(o.Parameters, &huma.Param{Name: k, In: "path", Required: true, Schema: str})
			}
		}
		if r.in != nil {
			o.RequestBody = &huma.RequestBody{Required: r.id != "uploads-complete", Content: map[string]*huma.MediaType{r.inputType: {Schema: r.in}}}
		}
		if r.out != nil {
			o.Responses[r.code].Content = map[string]*huma.MediaType{"application/json": {Schema: r.out}}
		}
		if r.method == http.MethodPatch {
			o.Parameters = append(o.Parameters, &huma.Param{Name: "Upload-Offset", In: "header", Required: true, Schema: integer})
		}
		if r.method == http.MethodHead || r.method == http.MethodPatch {
			o.Responses[r.code].Headers = map[string]*huma.Header{"Upload-Offset": {Schema: integer}, "Upload-Length": {Schema: integer}, "Upload-Expires": {Schema: str}}
		}
		s.huma.OpenAPI().AddOperation(o)
	}
}
