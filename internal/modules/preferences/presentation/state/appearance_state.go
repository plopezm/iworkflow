package state

import (
	corecomponents "iworkflow/internal/core/components"
	"iworkflow/internal/modules/preferences/domain/models"
)

// NewAppearanceValues maps the saved look to the values the settings cards and the document render.
func NewAppearanceValues(look models.Appearance) corecomponents.Appearance {
	return corecomponents.Appearance{
		Theme:   string(look.Theme()),
		Palette: string(look.Palette()),
		Panel:   look.Panel(),
		Blur:    look.Blur(),
		Window:  look.Window(),
		Bubbles: string(look.Bubbles()),
		Glow:    string(look.Glow()),
	}
}

// AppearanceLimits maps the slider ranges of the domain to the settings card. The card never invents a range.
func AppearanceLimits() corecomponents.AppearanceLimits {
	return corecomponents.AppearanceLimits{
		Panel:  sliderLimits(models.PanelBounds()),
		Blur:   sliderLimits(models.BlurBounds()),
		Window: sliderLimits(models.WindowBounds()),
	}
}

func sliderLimits(bounds models.Bounds) corecomponents.SliderLimits {
	return corecomponents.SliderLimits{Min: bounds.Min, Max: bounds.Max}
}
