package models

import "strings"

// EditableProject is one repository of a multi-project task as the launch prompt describes it: the folder its
// worktree has inside the task container, and the branch and base branch that worktree uses.
type EditableProject struct {
	Label      string
	Path       string
	Branch     string
	BaseBranch string
}

// EditableProjectsPrompt renders the launch section that tells the agent about the projects of a multi-project task.
// It returns an empty string when there are no projects, so the caller appends nothing.
func EditableProjectsPrompt(projects []EditableProject) string {
	if len(projects) == 0 {
		return ""
	}
	var builder strings.Builder
	builder.WriteString("## Projects\n\n")
	builder.WriteString("This task edits several projects at once. The current directory is the task folder, and each project ")
	builder.WriteString("is its own git repository with its own worktree on the task branch, inside that folder.\n\n")
	for _, project := range projects {
		builder.WriteString("- `" + project.Label + "` -> `" + project.Path + "` (branch `" + project.Branch + "`, base `" + project.BaseBranch + "`)\n")
	}
	builder.WriteString("\nMake each change in the folder of the project it belongs to.\n")
	return builder.String()
}
