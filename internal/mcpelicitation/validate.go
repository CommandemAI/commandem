package mcpelicitation

import (
	"bytes"
	"encoding/json"
	"math"
	"math/big"
	"net/mail"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// ValidateResponse rejects coercion, extra keys and unsupported schemas. Decline
// and cancel carry null; URL acceptance acknowledges the URL flow with null.
// This function does not open the URL or imply that the external flow completed.
func ValidateResponse(request Request, action string, content json.RawMessage) error {
	if len(content) == 0 {
		content = json.RawMessage("null")
	}
	value, ok := decode(content, MaxContentBytes)
	if !ok {
		return ErrInvalidResponse
	}
	switch action {
	case "decline", "cancel":
		if value == nil {
			return nil
		}
		return ErrInvalidResponse
	case "accept":
	default:
		return ErrInvalidResponse
	}
	if request.UnsupportedReason != "" {
		return ErrInvalidResponse
	}
	if request.Mode == "url" {
		if value == nil && validURL(request.URL) && identifier(request.ElicitationID) {
			return nil
		}
		return ErrInvalidResponse
	}
	if request.Mode != "form" && request.Mode != "openai/form" {
		return ErrInvalidResponse
	}
	object, ok := value.(map[string]any)
	if !ok || len(request.Fields) > MaxFields || len(object) > len(request.Fields) {
		return ErrInvalidResponse
	}
	known := make(map[string]bool)
	for _, field := range request.Fields {
		if known[field.Name] || !identifier(field.Name) {
			return ErrInvalidResponse
		}
		known[field.Name] = true
		answer, exists := object[field.Name]
		if (!exists && field.Required) || (exists && !validField(field, answer)) {
			return ErrInvalidResponse
		}
	}
	for name := range object {
		if !known[name] {
			return ErrInvalidResponse
		}
	}
	return nil
}

func validField(field Field, value any) bool {
	switch field.Type {
	case "string":
		text, ok := value.(string)
		if !ok || (len(field.Options) != 0 && !contains(field.Options, text)) {
			return false
		}
		length := utf8.RuneCountInString(text)
		return within(length, field.MinLength, field.MaxLength) && validFormat(field.Format, text)
	case "boolean":
		_, ok := value.(bool)
		return ok
	case "number", "integer":
		number, ok := value.(json.Number)
		if !ok {
			return false
		}
		exact, ok := exactNumber(number)
		if !ok || (field.Type == "integer" && !exact.IsInt()) {
			return false
		}
		for _, bound := range []struct {
			value   *float64
			minimum bool
		}{{field.Minimum, true}, {field.Maximum, false}} {
			if bound.value == nil {
				continue
			}
			limit, ok := exactNumber(json.Number(strconv.FormatFloat(*bound.value, 'g', -1, 64)))
			if !ok || (bound.minimum && exact.Cmp(limit) < 0) || (!bound.minimum && exact.Cmp(limit) > 0) {
				return false
			}
		}
		return true
	case "array":
		array, ok := value.([]any)
		if !ok || len(field.Options) == 0 || len(array) > MaxChoices || !within(len(array), field.MinItems, field.MaxItems) {
			return false
		}
		seen := make(map[string]bool)
		for _, raw := range array {
			value, ok := raw.(string)
			if !ok || seen[value] || !contains(field.Options, value) {
				return false
			}
			seen[value] = true
		}
		return true
	default:
		return false
	}
}

func exactNumber(value json.Number) (*big.Rat, bool) {
	text := string(value)
	if len(text) > 128 {
		return nil, false
	}
	if index := strings.IndexAny(text, "eE"); index >= 0 {
		exponent, err := strconv.ParseInt(text[index+1:], 10, 16)
		if err != nil || exponent < -1024 || exponent > 1024 {
			return nil, false
		}
	}
	number, err := strconv.ParseFloat(text, 64)
	if err != nil || math.IsInf(number, 0) || math.IsNaN(number) {
		return nil, false
	}
	rational, ok := new(big.Rat).SetString(text)
	return rational, ok
}

func within(value int, minimum, maximum *int) bool {
	return (minimum == nil || value >= *minimum) && (maximum == nil || value <= *maximum)
}

func supportedFormat(format string) bool {
	return contains([]string{"", "email", "uri", "date", "date-time"}, format)
}

func validFormat(format, value string) bool {
	switch format {
	case "":
		return true
	case "email":
		address, err := mail.ParseAddress(value)
		return err == nil && address.Address == value && address.Name == ""
	case "uri":
		u, err := url.Parse(value)
		return err == nil && u.IsAbs() && !bytes.ContainsAny([]byte(value), "\r\n\t ")
	case "date":
		_, err := time.Parse("2006-01-02", value)
		return err == nil
	case "date-time":
		_, err := time.Parse(time.RFC3339, value)
		return err == nil
	default:
		return false
	}
}
