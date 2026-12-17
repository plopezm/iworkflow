package models_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	domainerrors "iworkflow/internal/modules/preferences/domain/errors"
	"iworkflow/internal/modules/preferences/domain/models"
)

func TestParseListenAddress(t *testing.T) {
	tests := map[string]struct {
		raw     string
		want    string
		invalid bool
	}{
		"all interfaces": {raw: "0.0.0.0", want: "0.0.0.0"},
		"interface":      {raw: " 192.168.1.59 ", want: "192.168.1.59"},
		"loopback":       {raw: "127.0.0.1", invalid: true},
		"ipv6":           {raw: "::1", invalid: true},
		"not an address": {raw: "eth0", invalid: true},
		"empty":          {raw: "", invalid: true},
		"multicast":      {raw: "224.0.0.1", invalid: true},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			got, err := models.ParseListenAddress(tc.raw)
			if tc.invalid {
				var invalid *domainerrors.InvalidAddressError
				require.ErrorAs(t, err, &invalid)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.want, got.String())
		})
	}
}

func TestZeroListenAddressIsEveryInterface(t *testing.T) {
	require.Equal(t, "0.0.0.0", models.ListenAddress{}.String())
	require.True(t, models.ListenAddress{}.Addr().IsUnspecified())
}
