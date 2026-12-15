// Package application holds the use cases of the work summaries.
package application

import (
	"context"
	"fmt"
	"sort"

	"iworkflow/internal/modules/summaries/domain/models"
	"iworkflow/internal/modules/summaries/domain/ports/outbound"
)

// Candidates are the tasks a summary of a range would cover, grouped in its two sections and oldest first.
type Candidates struct {
	Done       []outbound.TaskInfo
	InProgress []outbound.TaskInfo
}

// ListCandidates finds the tasks last updated within a range of days.
type ListCandidates struct {
	tasks outbound.TaskSource
}

// NewListCandidates builds the use case.
func NewListCandidates(tasks outbound.TaskSource) *ListCandidates {
	return &ListCandidates{tasks: tasks}
}

// Execute returns the merged tasks as done and the started, not finished ones as in progress.
func (u *ListCandidates) Execute(ctx context.Context, rng models.Range) (Candidates, error) {
	all, err := u.tasks.List(ctx)
	if err != nil {
		return Candidates{}, fmt.Errorf("list tasks: %w", err)
	}
	var found Candidates
	for _, task := range all {
		if !rng.Contains(task.UpdatedAt) {
			continue
		}
		section, ok := models.SectionOf(task.Status)
		if !ok {
			continue
		}
		if section == models.SectionDone {
			found.Done = append(found.Done, task)
		} else {
			found.InProgress = append(found.InProgress, task)
		}
	}
	sortOldestFirst(found.Done)
	sortOldestFirst(found.InProgress)
	return found, nil
}

func sortOldestFirst(tasks []outbound.TaskInfo) {
	sort.SliceStable(tasks, func(i int, j int) bool { return tasks[i].UpdatedAt.Before(tasks[j].UpdatedAt) })
}
