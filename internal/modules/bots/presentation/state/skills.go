package state

import "net/url"

// BotSkillsURL is the skills tab of one bot.
func BotSkillsURL(id string) string { return botURL(id, "/skills") }

// BotSkillsScreenURL is the skills screen of one bot without its editor.
func BotSkillsScreenURL(id string) string { return botURL(id, "/skills/screen") }

// BotSkillEditorURL is the editor of one markdown skill of a bot, or of a new one when name is empty.
func BotSkillEditorURL(id string, name string) string {
	editor := botURL(id, "/skills/editor")
	if name == "" {
		return editor
	}
	return editor + "?name=" + url.QueryEscape(name)
}

// BotSkillSaveURL saves a skill: a new one, or the stored one the form names.
func BotSkillSaveURL(id string) string { return botURL(id, "/skills/save") }

// BotSkillDeleteURL deletes one skill of a bot.
func BotSkillDeleteURL(id string, name string) string {
	return botURL(id, "/skills/"+url.PathEscape(name)+"/delete")
}

// SkillsScreen is the skills tab of one bot: its skills, or the editor of a markdown one, with the outcome of the last
// action.
type SkillsScreen struct {
	BotID   string
	BotName string
	Rows    []SkillRow
	// Unavailable names the stored skills that no longer read, so they are left out of Rows.
	Unavailable []string
	// Editor is the form of a markdown skill; nil shows the list.
	Editor *SkillForm
	// ScriptRefused says the screen does not edit a script skill.
	ScriptRefused bool
	Notice        Notice
	Failure       string
}

// SkillRow is one skill of the list. Kind is "markdown" or "script"; Command is the script's command, joined for display.
type SkillRow struct {
	Name         string
	Description  string
	Kind         string
	Instructions string
	Command      string
}

// SkillForm is the editor of a markdown skill. Original is the name of the stored skill, empty for a new one: the name of
// a stored skill cannot change.
type SkillForm struct {
	Original     string
	Name         string
	Description  string
	Instructions string
}
