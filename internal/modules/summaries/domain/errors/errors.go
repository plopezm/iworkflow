// Package errors holds the business errors of the summaries module.
package errors

import "errors"

// ErrInvalidName is returned for a name that is not a plain Markdown file name.
var ErrInvalidName = errors.New("invalid summary file name")
