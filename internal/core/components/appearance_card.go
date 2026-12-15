package components

import (
	"strconv"

	"iworkflow/internal/core/i18n"
)

// Appearance is the look the settings cards and the document show. The owning module validates the values before
// they reach here, so the fields hold valid stored forms. It is also the JSON the browser reads.
type Appearance struct {
	Theme     string `json:"theme"`
	Palette   string `json:"palette"`
	Panel     int    `json:"panel"`
	Blur      int    `json:"blur"`
	Window    int    `json:"window"`
	Bubbles   string `json:"bubbles"`
	Glow      string `json:"glow"`
	AgentFont string `json:"agentFont"`
}

// SliderLimits is the range one slider accepts.
type SliderLimits struct {
	Min int `json:"min"`
	Max int `json:"max"`
}

// AppearanceLimits holds the ranges of the three sliders. The owning module supplies them.
type AppearanceLimits struct {
	Panel  SliderLimits `json:"panel"`
	Blur   SliderLimits `json:"blur"`
	Window SliderLimits `json:"window"`
}

// AppearanceState is what the document carries about the look: the saved values, the slider ranges and the defaults.
// The browser checks a stored state against the ranges and defaults in it, so it needs no copy of either. It is the
// JSON of the appearance-state block; the owning module supplies it.
type AppearanceState struct {
	Appearance
	Limits   AppearanceLimits `json:"limits"`
	Defaults Appearance       `json:"defaults"`
}

// AppearanceRange is one slider of the appearance card.
type AppearanceRange struct {
	Name   string
	Label  i18n.Msg
	Help   i18n.Msg
	Unit   string
	Limits SliderLimits
	Value  int
}

// AppearanceRanges lists the sliders in the order the card shows them, at the saved values.
func AppearanceRanges(values Appearance, limits AppearanceLimits) []AppearanceRange {
	return []AppearanceRange{
		{Name: "panel", Label: msgAppearancePanel, Help: msgAppearancePanelHelp, Unit: "%", Limits: limits.Panel, Value: values.Panel},
		{Name: "blur", Label: msgAppearanceBlur, Help: msgAppearanceBlurHelp, Unit: "px", Limits: limits.Blur, Value: values.Blur},
		{Name: "window", Label: msgAppearanceWindow, Help: msgAppearanceWindowHelp, Unit: "%", Limits: limits.Window, Value: values.Window},
	}
}

// AppearanceChoice is one option of a choice row (chat bubbles, accent glow).
type AppearanceChoice struct {
	Value string
	Label i18n.Msg
}

// AppearanceChoiceGroup is a row of mutually exclusive chips. Selected is the saved value of the row.
type AppearanceChoiceGroup struct {
	Name     string
	Label    i18n.Msg
	Selected string
	Choices  []AppearanceChoice
}

// AppearanceChoiceGroups lists the choice rows in the order the card shows them, at the saved values.
func AppearanceChoiceGroups(values Appearance) []AppearanceChoiceGroup {
	return []AppearanceChoiceGroup{
		{Name: "bubbles", Label: msgAppearanceBubbles, Selected: values.Bubbles, Choices: []AppearanceChoice{
			{Value: "rounded", Label: msgAppearanceRounded},
			{Value: "classic", Label: msgAppearanceClassic},
		}},
		{Name: "agentFont", Label: msgAppearanceAgentFont, Selected: values.AgentFont, Choices: []AppearanceChoice{
			{Value: "small", Label: msgAppearanceFontSmall},
			{Value: "normal", Label: msgAppearanceFontNormal},
			{Value: "large", Label: msgAppearanceFontLarge},
			{Value: "xlarge", Label: msgAppearanceFontXLarge},
		}},
		{Name: "glow", Label: msgAppearanceGlow, Selected: values.Glow, Choices: []AppearanceChoice{
			{Value: "on", Label: msgAppearanceOn},
			{Value: "off", Label: msgAppearanceOff},
		}},
	}
}

// chipClass is the class of a chip; the selected one is highlighted.
func chipClass(selected bool) string {
	if selected {
		return "chip chip-selected"
	}
	return "chip"
}

// sliderOutput is the value shown next to a slider label, such as "28 %".
func sliderOutput(slider AppearanceRange) string {
	return strconv.Itoa(slider.Value) + " " + slider.Unit
}

var (
	msgAppearanceTitle = i18n.Msg{En: "Transparency and style", Es: "Transparencia y estilo", Zh: "透明度与样式", De: "Transparenz und Stil", Fr: "Transparence et style"}
	msgAppearanceHelp  = i18n.Msg{
		En: "Glass look of the interface. Changes apply at once and are saved in the app, so every device shows them.",
		Es: "Aspecto de cristal de la interfaz. Los cambios se aplican al instante y se guardan en la aplicación, así que se ven igual en todos los dispositivos.",
		Zh: "界面的玻璃效果。更改会立即生效，并保存在应用中，所有设备显示相同。",
		De: "Glasoptik der Oberfläche. Änderungen gelten sofort und werden in der App gespeichert, daher auf allen Geräten gleich.",
		Fr: "Aspect verre de l'interface. Les changements s'appliquent immédiatement et sont enregistrés dans l'application, donc identiques sur tous les appareils.",
	}
	msgAppearancePanel     = i18n.Msg{En: "Panel transparency", Es: "Transparencia de paneles", Zh: "面板透明度", De: "Panel-Transparenz", Fr: "Transparence des panneaux"}
	msgAppearancePanelHelp = i18n.Msg{
		En: "Sidebar, cards, tabs and composer.",
		Es: "Barra lateral, tarjetas, pestañas y compositor.",
		Zh: "侧边栏、卡片、标签页和输入框。",
		De: "Seitenleiste, Karten, Tabs und Eingabefeld.",
		Fr: "Barre latérale, cartes, onglets et zone de saisie.",
	}
	msgAppearanceBlur     = i18n.Msg{En: "Blur", Es: "Desenfoque", Zh: "模糊", De: "Unschärfe", Fr: "Flou"}
	msgAppearanceBlurHelp = i18n.Msg{
		En: "How much the content behind a panel is blurred.",
		Es: "Cuánto se desenfoca el contenido que queda detrás de un panel.",
		Zh: "面板后方内容的模糊程度。",
		De: "Wie stark der Inhalt hinter einem Panel verwischt wird.",
		Fr: "Degré de flou du contenu situé derrière un panneau.",
	}
	msgAppearanceWindow     = i18n.Msg{En: "Window transparency", Es: "Transparencia de la ventana", Zh: "窗口透明度", De: "Fenster-Transparenz", Fr: "Transparence de la fenêtre"}
	msgAppearanceWindowHelp = i18n.Msg{
		En: "Desktop app only: how much of your desktop shows through the window.",
		Es: "Solo en la app de escritorio: cuánto se ve tu escritorio a través de la ventana.",
		Zh: "仅桌面应用：窗口透出多少桌面内容。",
		De: "Nur Desktop-App: wie viel vom Desktop durch das Fenster scheint.",
		Fr: "Application de bureau uniquement : part du bureau visible à travers la fenêtre.",
	}
	msgAppearanceBubbles    = i18n.Msg{En: "Chat messages", Es: "Mensajes del chat", Zh: "聊天消息", De: "Chat-Nachrichten", Fr: "Messages du chat"}
	msgAppearanceRounded    = i18n.Msg{En: "Rounded bubbles", Es: "Burbujas redondeadas", Zh: "圆角气泡", De: "Runde Blasen", Fr: "Bulles arrondies"}
	msgAppearanceClassic    = i18n.Msg{En: "Classic", Es: "Clásico", Zh: "经典", De: "Klassisch", Fr: "Classique"}
	msgAppearanceAgentFont  = i18n.Msg{En: "Agent text size", Es: "Tamaño del texto del agente", Zh: "智能体文字大小", De: "Textgröße des Agenten", Fr: "Taille du texte de l'agent"}
	msgAppearanceFontSmall  = i18n.Msg{En: "Small", Es: "Pequeño", Zh: "小", De: "Klein", Fr: "Petit"}
	msgAppearanceFontNormal = i18n.Msg{En: "Normal", Es: "Normal", Zh: "正常", De: "Normal", Fr: "Normal"}
	msgAppearanceFontLarge  = i18n.Msg{En: "Large", Es: "Grande", Zh: "大", De: "Groß", Fr: "Grand"}
	msgAppearanceFontXLarge = i18n.Msg{En: "Extra large", Es: "Muy grande", Zh: "特大", De: "Sehr groß", Fr: "Très grand"}
	msgAppearanceGlow       = i18n.Msg{En: "Accent glow", Es: "Resplandor de acento", Zh: "强调色光晕", De: "Akzent-Glühen", Fr: "Halo d'accent"}
	msgAppearanceOn         = i18n.Msg{En: "On", Es: "Activado", Zh: "开", De: "An", Fr: "Activé"}
	msgAppearanceOff        = i18n.Msg{En: "Off", Es: "Desactivado", Zh: "关", De: "Aus", Fr: "Désactivé"}
	msgAppearanceReset      = i18n.Msg{En: "Restore defaults", Es: "Restablecer valores", Zh: "恢复默认", De: "Standard wiederherstellen", Fr: "Rétablir les valeurs par défaut"}
	// msgAppearanceSaveFailed is shown while the last save or reset was refused; the client clears it on the next success.
	msgAppearanceSaveFailed = i18n.Msg{
		En: "The look could not be saved. It is sent again with your next change.",
		Es: "No se pudo guardar el aspecto. Se volverá a enviar con tu próximo cambio.",
		Zh: "无法保存外观。下次更改时会重新发送。",
		De: "Die Darstellung konnte nicht gespeichert werden. Sie wird mit deiner nächsten Änderung erneut gesendet.",
		Fr: "L'apparence n'a pas pu être enregistrée. Elle sera renvoyée avec votre prochain changement.",
	}
)
