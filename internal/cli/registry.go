package cli

import (
	"encoding/json"

	"github.com/spf13/cobra"
)

// Schema describes the HTTP request a command makes, for `tpfn schema`.
type Schema struct {
	// API is "publisher" (/api/publisher/v1, publisher token), "web" (/api/v1,
	// the app's Bearer token), "local" (no request), or "external".
	API    string  `json:"api"`
	Method string  `json:"method,omitempty"`
	Path   string  `json:"path,omitempty"`
	Auth   string  `json:"auth,omitempty"`
	Query  []Param `json:"query,omitempty"`
	Body   []Param `json:"body,omitempty"`
	// BodyType is "json", "form" or "multipart".
	BodyType string   `json:"bodyType,omitempty"`
	Notes    []string `json:"notes,omitempty"`
	Docs     string   `json:"docs,omitempty"`
}

// Param is one request parameter.
type Param struct {
	Name     string `json:"name"`
	Type     string `json:"type"`
	Required bool   `json:"required,omitempty"`
	Flag     string `json:"flag,omitempty"` // the tpfn flag or argument that sets it
	Desc     string `json:"desc,omitempty"`
}

const (
	annSchema   = "tpfn.schema"
	annKeywords = "tpfn.keywords"
)

// with attaches a schema and search keywords to a command.
func with(c *cobra.Command, s *Schema, keywords string) *cobra.Command {
	if c.Annotations == nil {
		c.Annotations = map[string]string{}
	}
	if s != nil {
		b, _ := json.Marshal(s)
		c.Annotations[annSchema] = string(b)
	}
	if keywords != "" {
		c.Annotations[annKeywords] = keywords
	}
	return c
}

func schemaOf(c *cobra.Command) *Schema {
	raw, ok := c.Annotations[annSchema]
	if !ok {
		return nil
	}
	s := &Schema{}
	if json.Unmarshal([]byte(raw), s) != nil {
		return nil
	}
	return s
}

func publisherAuth() string {
	return "Authorization: Bearer <publisher token> (tpfn auth login or TAPFUN_PUBLISHER_TOKEN)"
}

func webAuth() string {
	return "Authorization: Bearer <AppID>_<apiKey> (TAPFUN_BEARER_TOKEN or tpfn apps credentials <app> --save)"
}
