package components

import (
	"context"

	"iworkflow/internal/modules/workspaces/presentation/state"
)

// baseBranchLabel is the label of the field: the registration form explains the empty value, the edit tab does not have one.
func baseBranchLabel(ctx context.Context, edit bool) string {
	if edit {
		return msgBaseBranchPlain.T(ctx)
	}
	return msgBaseBranch.T(ctx)
}

// baseBranchTriggers lists what makes the slot ask for its content: the form being shown, and the path changing. The
// folder picker puts the chosen path into the form out of band, which raises no change event, so the registration form also
// listens for that swap.
func baseBranchTriggers(field state.BaseBranchField) string {
	const onPathChange = "change[target.name=='path'] from:closest form delay:400ms"
	if field.Edit {
		return "load, " + onPathChange
	}
	return "load, " + onPathChange + ", htmx:oobAfterSwap[target.id=='workspace-path'] from:closest form delay:100ms"
}
