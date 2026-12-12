package components

import "iworkflow/internal/core/i18n"

// AppearanceRange is one slider of the appearance card. Min, Max and Default mirror APPEARANCE_LIMITS and
// APPEARANCE_DEFAULTS in web/static/js/appearance.js, which stores and applies the value.
type AppearanceRange struct {
	Name    string
	Label   i18n.Msg
	Help    i18n.Msg
	Min     int
	Max     int
	Default int
}

// AppearanceChoice is one option of a choice row (chat bubbles, accent glow).
type AppearanceChoice struct {
	Value string
	Label i18n.Msg
}

// AppearanceChoiceGroup is a row of mutually exclusive chips.
type AppearanceChoiceGroup struct {
	Name    string
	Label   i18n.Msg
	Choices []AppearanceChoice
}

// AppearanceRanges lists the sliders in the order the card shows them.
func AppearanceRanges() []AppearanceRange {
	return []AppearanceRange{
		{Name: "panel", Label: msgAppearancePanel, Help: msgAppearancePanelHelp, Min: 0, Max: 80, Default: 28},
		{Name: "blur", Label: msgAppearanceBlur, Help: msgAppearanceBlurHelp, Min: 0, Max: 30, Default: 14},
		{Name: "window", Label: msgAppearanceWindow, Help: msgAppearanceWindowHelp, Min: 0, Max: 90, Default: 42},
	}
}

// AppearanceChoiceGroups lists the choice rows in the order the card shows them.
func AppearanceChoiceGroups() []AppearanceChoiceGroup {
	return []AppearanceChoiceGroup{
		{Name: "bubbles", Label: msgAppearanceBubbles, Choices: []AppearanceChoice{
			{Value: "rounded", Label: msgAppearanceRounded},
			{Value: "classic", Label: msgAppearanceClassic},
		}},
		{Name: "glow", Label: msgAppearanceGlow, Choices: []AppearanceChoice{
			{Value: "on", Label: msgAppearanceOn},
			{Value: "off", Label: msgAppearanceOff},
		}},
	}
}

var (
	msgAppearanceTitle = i18n.Msg{En: "Transparency and style", Es: "Transparencia y estilo", Zh: "透明度与样式", De: "Transparenz und Stil", Fr: "Transparence et style"}
	msgAppearanceHelp  = i18n.Msg{
		En: "Glass look of the interface. Changes apply at once and are kept on this device.",
		Es: "Aspecto de cristal de la interfaz. Los cambios se aplican al instante y se guardan en este dispositivo.",
		Zh: "界面的玻璃效果。更改会立即生效，并保存在此设备上。",
		De: "Glasoptik der Oberfläche. Änderungen gelten sofort und werden auf diesem Gerät gespeichert.",
		Fr: "Aspect verre de l'interface. Les changements s'appliquent immédiatement et restent sur cet appareil.",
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
	msgAppearanceBubbles = i18n.Msg{En: "Chat messages", Es: "Mensajes del chat", Zh: "聊天消息", De: "Chat-Nachrichten", Fr: "Messages du chat"}
	msgAppearanceRounded = i18n.Msg{En: "Rounded bubbles", Es: "Burbujas redondeadas", Zh: "圆角气泡", De: "Runde Blasen", Fr: "Bulles arrondies"}
	msgAppearanceClassic = i18n.Msg{En: "Classic", Es: "Clásico", Zh: "经典", De: "Klassisch", Fr: "Classique"}
	msgAppearanceGlow    = i18n.Msg{En: "Accent glow", Es: "Resplandor de acento", Zh: "强调色光晕", De: "Akzent-Glühen", Fr: "Halo d'accent"}
	msgAppearanceOn      = i18n.Msg{En: "On", Es: "Activado", Zh: "开", De: "An", Fr: "Activé"}
	msgAppearanceOff     = i18n.Msg{En: "Off", Es: "Desactivado", Zh: "关", De: "Aus", Fr: "Désactivé"}
	msgAppearanceReset   = i18n.Msg{En: "Restore defaults", Es: "Restablecer valores", Zh: "恢复默认", De: "Standard wiederherstellen", Fr: "Rétablir les valeurs par défaut"}
)
