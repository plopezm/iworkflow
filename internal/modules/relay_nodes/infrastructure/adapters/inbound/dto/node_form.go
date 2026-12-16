// Package dto decodes the forms of the relay nodes card into the inputs of the use cases.
package dto

import (
	"errors"
	"fmt"
	"net/http"

	"iworkflow/internal/modules/relay_nodes/application"
)

// ErrInvalidEnabled is the answer to an enabled flag that is neither "true" nor "false".
var ErrInvalidEnabled error = errors.New("enabled must be true or false")

// AddNodeForm is the add form of the card.
type AddNodeForm struct {
	Name        string
	Address     string
	Fingerprint string
}

// DecodeAddNode reads the add form of the request.
func DecodeAddNode(r *http.Request) (AddNodeForm, error) {
	if err := r.ParseForm(); err != nil {
		return AddNodeForm{}, fmt.Errorf("read the relay node form: %w", err)
	}
	return AddNodeForm{
		Name:        r.PostFormValue("name"),
		Address:     r.PostFormValue("address"),
		Fingerprint: r.PostFormValue("fingerprint"),
	}, nil
}

// ToInput is the input of the add use case.
func (f AddNodeForm) ToInput() application.AddNodeInput {
	return application.AddNodeInput{Name: f.Name, Address: f.Address, Fingerprint: f.Fingerprint}
}

// DecodeEnabled reads the enabled flag of a revoke or restore action. Only "true" and "false" are accepted.
func DecodeEnabled(r *http.Request) (bool, error) {
	if err := r.ParseForm(); err != nil {
		return false, fmt.Errorf("read the relay node flag: %w", err)
	}
	switch r.PostFormValue("enabled") {
	case "true":
		return true, nil
	case "false":
		return false, nil
	default:
		return false, ErrInvalidEnabled
	}
}
