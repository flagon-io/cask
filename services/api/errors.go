package api

import "github.com/danielgtaylor/huma/v2"

// Huma validation defaults echo rejected values. Never echo request values:
// they may contain webhook URLs, metadata tokens, or other credentials.
// Preserve the standard problem response, field locations and safe rule text.
func init() {
	original := huma.NewError
	huma.NewError = func(status int, message string, errs ...error) huma.StatusError {
		safe := make([]error, 0, len(errs))
		for _, err := range errs {
			if err == nil {
				continue
			}
			if d, ok := err.(huma.ErrorDetailer); ok {
				if detail := d.ErrorDetail(); detail != nil {
					safe = append(safe, &huma.ErrorDetail{Message: detail.Message, Location: detail.Location})
					continue
				}
			}
			safe = append(safe, &huma.ErrorDetail{Message: "Invalid request value"})
		}
		return original(status, message, safe...)
	}
}
