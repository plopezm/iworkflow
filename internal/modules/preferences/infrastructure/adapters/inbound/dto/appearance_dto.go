package dto

import (
	"encoding/json"
	"fmt"
	"net/http"

	"iworkflow/internal/modules/preferences/domain/models"
)

// AppearanceBody is the whole look: the browser sends all of it on every save and gets the stored one back.
type AppearanceBody struct {
	Theme   string `json:"theme"`
	Palette string `json:"palette"`
	Panel   int    `json:"panel"`
	Blur    int    `json:"blur"`
	Window  int    `json:"window"`
	Bubbles string `json:"bubbles"`
	Glow    string `json:"glow"`
}

// DecodeAppearance reads the JSON body of a save. Malformed JSON and unknown fields are request errors (HTTP 400);
// value checks belong to the domain.
func DecodeAppearance(r *http.Request) (models.AppearanceInput, error) {
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	var body AppearanceBody
	if err := decoder.Decode(&body); err != nil {
		return models.AppearanceInput{}, fmt.Errorf("%w: %w", ErrInvalidField, err)
	}
	return body.ToInput(), nil
}

// ToInput maps the body to the domain input.
func (b AppearanceBody) ToInput() models.AppearanceInput {
	return models.AppearanceInput{
		Theme:   b.Theme,
		Palette: b.Palette,
		Panel:   b.Panel,
		Blur:    b.Blur,
		Window:  b.Window,
		Bubbles: b.Bubbles,
		Glow:    b.Glow,
	}
}

// FromAppearance maps the stored look to the body.
func FromAppearance(look models.Appearance) AppearanceBody {
	return AppearanceBody{
		Theme:   string(look.Theme()),
		Palette: string(look.Palette()),
		Panel:   look.Panel(),
		Blur:    look.Blur(),
		Window:  look.Window(),
		Bubbles: string(look.Bubbles()),
		Glow:    string(look.Glow()),
	}
}
