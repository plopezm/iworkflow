package dto

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"

	"iworkflow/internal/modules/preferences/domain/models"
)

// AppearanceBodyBytes caps the save body. A look is seven short fields, so 4 KiB is far above any valid body.
const AppearanceBodyBytes = 4 << 10

// ErrBodyTooLarge reports a save body over AppearanceBodyBytes. The handler answers it with 413.
var ErrBodyTooLarge = errors.New("request body too large")

// AppearanceBody is the whole look: the browser sends all of it on every save and gets the stored one back.
type AppearanceBody struct {
	Theme   string `json:"theme"`
	Palette string `json:"palette"`
	Panel   int    `json:"panel"`
	Blur    int    `json:"blur"`
	Window  int    `json:"window"`
	Bubbles string `json:"bubbles"`
	Glow    string `json:"glow"`
	// AgentFont is optional on the wire: a body without it keeps the default size.
	AgentFont string `json:"agentFont"`
}

// DecodeAppearance reads the JSON body of a save. The body is capped at AppearanceBodyBytes; oversized bodies wrap
// ErrBodyTooLarge. Malformed JSON, unknown fields and data after the first JSON value wrap ErrInvalidField. Value
// checks belong to the domain.
func DecodeAppearance(w http.ResponseWriter, r *http.Request) (models.AppearanceInput, error) {
	r.Body = http.MaxBytesReader(w, r.Body, AppearanceBodyBytes)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	var body AppearanceBody
	if err := decoder.Decode(&body); err != nil {
		return models.AppearanceInput{}, decodeError(err)
	}
	// Exactly one JSON value: anything after it is a malformed request. io.EOF means nothing follows.
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		if err == nil {
			return models.AppearanceInput{}, fmt.Errorf("%w: data after the JSON value", ErrInvalidField)
		}
		return models.AppearanceInput{}, decodeError(err)
	}
	return body.ToInput(), nil
}

func decodeError(err error) error {
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		return fmt.Errorf("%w: %w", ErrBodyTooLarge, err)
	}
	return fmt.Errorf("%w: %w", ErrInvalidField, err)
}

// ToInput maps the body to the domain input.
func (b AppearanceBody) ToInput() models.AppearanceInput {
	return models.AppearanceInput{
		Theme:     b.Theme,
		Palette:   b.Palette,
		Panel:     b.Panel,
		Blur:      b.Blur,
		Window:    b.Window,
		Bubbles:   b.Bubbles,
		Glow:      b.Glow,
		AgentFont: b.AgentFont,
	}
}

// FromAppearance maps the stored look to the body.
func FromAppearance(look models.Appearance) AppearanceBody {
	input := look.Input()
	return AppearanceBody{
		Theme:     input.Theme,
		Palette:   input.Palette,
		Panel:     input.Panel,
		Blur:      input.Blur,
		Window:    input.Window,
		Bubbles:   input.Bubbles,
		Glow:      input.Glow,
		AgentFont: input.AgentFont,
	}
}
