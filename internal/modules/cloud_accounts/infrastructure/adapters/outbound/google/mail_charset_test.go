package google_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/cloud_accounts/infrastructure/adapters/outbound/google"
)

func TestMailReadDecodesCommonCharsets(t *testing.T) {
	cases := []struct {
		name    string
		charset string
		raw     string
		want    string
	}{
		{"windows-1252 euro sign", "windows-1252", "caf\xe9 \x80", "café €"},
		{"iso-8859-15 euro sign", "ISO-8859-15", "\xa4 caf\xe9", "€ café"},
		{"iso-8859-1 latin letters", "ISO-8859-1", "caf\xe9", "café"},
		{"iso-8859-1 label decodes as windows-1252 like browsers", "iso-8859-1", "\x80", "€"},
		{"utf-8 is kept", "UTF-8", "ñandú", "ñandú"},
		{"unknown charset keeps valid text", "x-unknown", "ok", "ok"},
		{"unknown charset replaces invalid bytes", "x-unknown", "a\xffb", "a�b"},
		{"us-ascii label keeps valid UTF-8 text", "us-ascii", "ñandú", "ñandú"},
		{"us-ascii label decodes bytes that are not UTF-8 as windows-1252", "us-ascii", "caf\xe9", "café"},
		{"windows-1252 still decodes UTF-8 bytes as windows-1252", "windows-1252", "ñ", "Ã±"},
		{"iso-2022-kr label keeps the raw bytes as UTF-8", "iso-2022-kr", "ñandú", "ñandú"},
		{"iso-2022-kr label replaces only the invalid bytes", "iso-2022-kr", "a\xffb", "a�b"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			srv, _ := newServer(t, func(w http.ResponseWriter, r *http.Request) {
				reply(w, http.StatusOK, fullMessage(t, "m1", withCharset(leaf("text/plain", c.raw), c.charset)))
			})
			got, err := google.NewMail(srv.Client(), srv.URL).Read(context.Background(), "m1")
			require.NoError(t, err)
			assert.Equal(t, c.want, got.Body)
		})
	}
}
