//nolint:wrapcheck // Domain errors are returned unwrapped: their text is user-visible.
package application

import (
	"context"

	"iworkflow/internal/modules/project_tree/domain/models"
)

// FindReferences lists the uses of a name: a whole-word, case-sensitive content search of the project, run on demand. The
// references are not indexed, so the search is the bounded content search of the project, on this PC or on its node.
type FindReferences struct {
	search *SearchProjectContent
}

// NewFindReferences builds the use case over the content search of the project.
func NewFindReferences(search *SearchProjectContent) *FindReferences {
	return &FindReferences{search: search}
}

// Execute checks the name and returns its references, at most models.MaxReferenceResults of them.
func (u *FindReferences) Execute(ctx context.Context, scope models.ProjectScope, name string) (models.ReferenceResult, error) {
	clean, err := models.NavigationName(name)
	if err != nil {
		return models.ReferenceResult{}, err
	}
	query, err := models.NewContentQuery(clean, false, true, true)
	if err != nil {
		return models.ReferenceResult{}, err
	}
	found, err := u.search.Execute(ctx, scope, query)
	if err != nil {
		return models.ReferenceResult{}, err
	}
	return models.FlattenReferences(found.Files, found.Truncated, models.MaxReferenceResults), nil
}
