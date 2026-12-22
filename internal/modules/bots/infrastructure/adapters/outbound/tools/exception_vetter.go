package tools

import (
	"context"
	"fmt"

	"iworkflow/internal/core/netguard"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

// ExceptionVetter checks the host of a network exception before it is stored, with the rules the dial applies (see
// netguard.CheckException): the machine itself, its loopback, unspecified and link-local addresses, and any name that
// resolves to one of them are refused.
type ExceptionVetter struct {
	opts []netguard.Option
}

var _ outbound.ExceptionVetter = ExceptionVetter{}

// NewExceptionVetter builds the vetter. The options reach the network guard; the zero value uses the system resolver.
func NewExceptionVetter(opts ...netguard.Option) ExceptionVetter {
	return ExceptionVetter{opts: opts}
}

// VetException implements outbound.ExceptionVetter.
func (v ExceptionVetter) VetException(ctx context.Context, host string) error {
	if err := netguard.CheckException(ctx, host, v.opts...); err != nil {
		return fmt.Errorf("vet exception host: %w", err)
	}
	return nil
}
