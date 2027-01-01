package outbound

// ProjectChanges is told when the files of a local project root changed through this module, so whatever indexes the root
// keeps can refresh. It never fails and never blocks: a listener that is slow refreshes later.
type ProjectChanges interface {
	// Changed reports that files under root, an absolute local project root, changed.
	Changed(root string)
}
