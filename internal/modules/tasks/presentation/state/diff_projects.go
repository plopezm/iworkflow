package state

// DiffProject is one repository of a multi-project task as the diff view lists it: its workspace ID, which the tab
// addresses, and the folder of the repository, which the tab is labelled with.
type DiffProject struct {
	WorkspaceID string
	Label       string
}

// DiffProjectTab is one tab of the repositories of a diff view: the address that reloads the view with its project,
// and whether it is the repository the view shows.
type DiffProjectTab struct {
	WorkspaceID string
	Label       string
	Path        string
	Active      bool
}

// DiffProjectTabs returns the tabs of the repositories of the view. A view of a single-project task has none. The
// primary repository is the active one when the layout names no project.
func DiffProjectTabs(view DiffView) []DiffProjectTab {
	if len(view.Projects) < 2 {
		return nil
	}
	active := view.Layout.Project
	if active == "" {
		active = view.Projects[0].WorkspaceID
	}
	tabs := make([]DiffProjectTab, 0, len(view.Projects))
	for _, project := range view.Projects {
		tabs = append(tabs, DiffProjectTab{
			WorkspaceID: project.WorkspaceID,
			Label:       project.Label,
			Path:        DiffViewPath(view, view.Layout.WithProject(project.WorkspaceID)),
			Active:      project.WorkspaceID == active,
		})
	}
	return tabs
}

// EditPath is the path that the editor of a file of the diff addresses. In a container the folder of the repository
// goes in front, so the editor and the save reach the repository the file lives in.
func (v DiffView) EditPath(file FileDiff) string {
	if v.Folder == "" {
		return file.Path
	}
	return v.Folder + "/" + file.Path
}
