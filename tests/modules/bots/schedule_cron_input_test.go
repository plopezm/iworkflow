package bots_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/cronparser"
)

// S5: an expression the library cannot read is refused, never a crash.
func TestACronWithAZonePrefixIsRefused(t *testing.T) {
	for _, expression := range []string{"TZ=UTC\t*\t*\t*\t*", "CRON_TZ=UTC\n*\n*\n*\n*", "TZ=UTC * * * *"} {
		assert.NotPanics(t, func() {
			_, err := cronparser.New().Parse(expression, time.UTC)
			assert.Error(t, err, "%q", expression)
		}, "%q", expression)
	}
}
