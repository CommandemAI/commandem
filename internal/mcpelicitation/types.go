// Package mcpelicitation projects a bounded MCP elicitation into display fields
// and validates only the response to that request. It grants no permissions,
// opens no URLs, and stores no request or answer content.
package mcpelicitation

import (
	"encoding/json"
	"errors"
)

const (
	MaxParamsBytes    = 64 * 1024
	MaxSchemaBytes    = 32 * 1024
	MaxContentBytes   = 32 * 1024
	MaxFields         = 16
	MaxChoices        = 64
	UnsupportedSchema = "This form uses a schema this client cannot safely display."
	UnsupportedMode   = "This request uses an elicitation mode this client cannot safely display."
	UnsupportedURL    = "This request does not contain a supported HTTP or HTTPS URL."
)

// Errors deliberately contain no schema, message, answer, URL, or field values.
var (
	ErrInvalidParams   = errors.New("invalid MCP elicitation parameters")
	ErrInvalidResponse = errors.New("invalid MCP elicitation response")
)

type Request struct {
	ServerName        string  `json:"server_name"`
	Mode              string  `json:"mode"`
	Message           string  `json:"message"`
	URL               string  `json:"url,omitempty"`
	ElicitationID     string  `json:"elicitation_id,omitempty"`
	Fields            []Field `json:"fields,omitempty"`
	UnsupportedReason string  `json:"unsupported_reason,omitempty"`
}

type Field struct {
	Name         string   `json:"name"`
	Title        string   `json:"title,omitempty"`
	Description  string   `json:"description,omitempty"`
	Type         string   `json:"type"`
	Required     bool     `json:"required"`
	Options      []string `json:"options,omitempty"`
	OptionLabels []string `json:"option_labels,omitempty"`
	DefaultText  *string  `json:"default_text,omitempty"`
	DefaultBool  *bool    `json:"default_bool,omitempty"`
	MinLength    *int     `json:"min_length,omitempty"`
	MaxLength    *int     `json:"max_length,omitempty"`
	MinItems     *int     `json:"min_items,omitempty"`
	MaxItems     *int     `json:"max_items,omitempty"`
	Minimum      *float64 `json:"minimum,omitempty"`
	Maximum      *float64 `json:"maximum,omitempty"`
	Format       string   `json:"format,omitempty"`
}

// Parsed keeps app-server routing outside the display request. The raw schema
// is not retained or serialized: every accepted constraint has a typed field.
type Parsed struct {
	ThreadID string
	TurnID   string
	Request  Request
}

// ValidateResponse uses the original parsed request, never a client-supplied
// replacement schema. Nil content is treated as JSON null.
func (p Parsed) ValidateResponse(action string, content json.RawMessage) error {
	return ValidateResponse(p.Request, action, content)
}
