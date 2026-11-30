// Package validator adapts go-playground/validator errors into API-friendly
// field messages.
package validator

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"unicode"

	playground "github.com/go-playground/validator/v10"
)

// Fields maps validation errors to field/message pairs. Field names are
// normalized to snake_case so they match Koala's JSON contract even though
// Gin does not register JSON tag names on its validator.
func Fields(err error) map[string]string {
	var validationErrs playground.ValidationErrors
	if !errors.As(err, &validationErrs) {
		return nil
	}
	fields := make(map[string]string, len(validationErrs))
	for _, fieldErr := range validationErrs {
		field := fieldName(fieldErr.Field())
		fields[field] = message(field, fieldErr)
	}
	return fields
}

// FirstMessage returns a deterministic message for a validation error.
func FirstMessage(fields map[string]string) string {
	if len(fields) == 0 {
		return "invalid request"
	}
	keys := make([]string, 0, len(fields))
	for key := range fields {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return fields[keys[0]]
}

func message(field string, fieldErr playground.FieldError) string {
	switch fieldErr.Tag() {
	case "required":
		return fmt.Sprintf("%s is required", field)
	case "email":
		return fmt.Sprintf("%s must be a valid email", field)
	case "min":
		return fmt.Sprintf("%s must be at least %s characters", field, fieldErr.Param())
	case "max":
		return fmt.Sprintf("%s must be at most %s characters", field, fieldErr.Param())
	case "oneof":
		return fmt.Sprintf("%s must be one of: %s", field, fieldErr.Param())
	case "url":
		return fmt.Sprintf("%s must be a valid URL", field)
	default:
		return fmt.Sprintf("%s is invalid", field)
	}
}

func fieldName(field string) string {
	var out strings.Builder
	for i, r := range field {
		if unicode.IsUpper(r) {
			if i > 0 {
				out.WriteByte('_')
			}
			out.WriteRune(unicode.ToLower(r))
			continue
		}
		out.WriteRune(r)
	}
	return out.String()
}
