package state

import (
	"context"

	corecomponents "iworkflow/internal/core/components"
	"iworkflow/internal/core/web"
	"iworkflow/internal/modules/preferences/domain/models"
)

// NewAppearanceValues maps the saved look to the values the settings cards and the document render.
func NewAppearanceValues(look models.Appearance) corecomponents.Appearance {
	return corecomponents.Appearance{
		Theme:     string(look.Theme()),
		Palette:   string(look.Palette()),
		Panel:     look.Panel(),
		Blur:      look.Blur(),
		Window:    look.Window(),
		Bubbles:   string(look.Bubbles()),
		Glow:      string(look.Glow()),
		AgentFont: string(look.AgentFont()),
	}
}

// SavedAppearance is the look the appearance cards render: the look of the request when a source is installed, and
// the domain default otherwise. A zero Appearance would render no chip selected and a 0 px blur.
func SavedAppearance(ctx context.Context) corecomponents.Appearance {
	state, ok := web.AppearanceFrom(ctx)
	if !ok {
		return NewAppearanceValues(models.DefaultAppearance())
	}
	return state.Appearance
}

// NewAppearanceState maps the saved look to the state the document carries: the values, the slider ranges and the
// defaults the browser checks a stored state against. Both ranges and defaults come from the domain.
func NewAppearanceState(look models.Appearance) corecomponents.AppearanceState {
	return corecomponents.AppearanceState{
		Appearance: NewAppearanceValues(look),
		Limits:     AppearanceLimits(),
		Defaults:   NewAppearanceValues(models.DefaultAppearance()),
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
