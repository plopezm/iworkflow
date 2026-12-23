package inbound

import "iworkflow/internal/modules/tasks/domain/models"

// btwPublisherDouble is the task event publisher of the btw handler tests: the btw use case announces its questions on it.
type btwPublisherDouble struct{}

func (btwPublisherDouble) Publish(models.TaskEvent) {}
