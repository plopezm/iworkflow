package models_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	cerrors "iworkflow/internal/modules/cloud_accounts/domain/errors"
	"iworkflow/internal/modules/cloud_accounts/domain/models"
)

func TestNewOutgoingMail(t *testing.T) {
	cases := []struct {
		name    string
		to      []string
		subject string
		ok      bool
	}{
		{"valid", []string{"a@example.com"}, "hi", true},
		{"no recipient", nil, "hi", false},
		{"display name", []string{"A <a@example.com>"}, "hi", false},
		{"header injection in address", []string{"a@example.com\r\nBcc: x@y.z"}, "hi", false},
		{"header injection in subject", []string{"a@example.com"}, "hi\nBcc: x@y.z", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := models.NewOutgoingMail(c.to, nil, nil, c.subject, "body")
			if c.ok {
				assert.NoError(t, err)
			} else {
				assert.ErrorIs(t, err, cerrors.ErrInvalidMail)
			}
		})
	}
}

func TestNewTextFile(t *testing.T) {
	_, err := models.NewTextFile("notes.txt", "x")
	assert.NoError(t, err)
	for _, name := range []string{"", " ", "..", "a/b", "a\\b", "a:b"} {
		_, err := models.NewTextFile(name, "x")
		assert.ErrorIs(t, err, cerrors.ErrInvalidFile, name)
	}
}
