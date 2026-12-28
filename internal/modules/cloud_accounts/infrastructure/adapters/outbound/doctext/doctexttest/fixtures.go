// Package doctexttest builds small DOCX and PDF documents for the tests of the adapters that read them. It is only
// imported by tests.
package doctexttest

import (
	"archive/zip"
	"bytes"
	"compress/zlib"
	"fmt"
	"io"
	"testing"

	"github.com/stretchr/testify/require"
)

// WordNS is the WordprocessingML namespace of a DOCX body.
const WordNS = "http://schemas.openxmlformats.org/wordprocessingml/2006/main"

// ZIP returns a zip archive holding the given files, each stored deflated.
func ZIP(t testing.TB, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range files {
		w, err := zw.Create(name)
		require.NoError(t, err)
		_, err = io.WriteString(w, content)
		require.NoError(t, err)
	}
	require.NoError(t, zw.Close())
	return buf.Bytes()
}

// DOCX returns a .docx archive whose body holds the given raw WordprocessingML.
func DOCX(t testing.TB, body string) []byte {
	t.Helper()
	doc := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><w:document xmlns:w="` + WordNS + `"><w:body>` +
		body + `</w:body></w:document>`
	return ZIP(t, map[string]string{"[Content_Types].xml": "<Types/>", "word/document.xml": doc})
}

// Para returns one WordprocessingML paragraph holding text. The text must not contain XML markup.
func Para(text string) string {
	return `<w:p><w:r><w:t>` + text + `</w:t></w:r></w:p>`
}

// PDF returns a one-page PDF whose page content is the given raw content stream, uncompressed, with Helvetica as F1.
func PDF(t testing.TB, content string) []byte {
	t.Helper()
	return pdfFile("", []byte(content))
}

// FlatePDF returns a one-page PDF whose page content is read from content and deflated.
func FlatePDF(t testing.TB, content io.Reader) []byte {
	var z bytes.Buffer
	zw := zlib.NewWriter(&z)
	_, err := io.Copy(zw, content)
	require.NoError(t, err)
	require.NoError(t, zw.Close())
	return pdfFile("/Filter /FlateDecode ", z.Bytes())
}

// pdfFile builds a one-page PDF whose content stream dictionary gets the given entries.
func pdfFile(entries string, stream []byte) []byte {
	objects := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Contents 4 0 R /Resources << /Font << /F1 5 0 R >> >> >>",
		fmt.Sprintf("<< %s/Length %d >>\nstream\n%s\nendstream", entries, len(stream), stream),
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
	}
	var b bytes.Buffer
	b.WriteString("%PDF-1.4\n")
	offsets := make([]int, len(objects))
	for i, object := range objects {
		offsets[i] = b.Len()
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, object)
	}
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(objects)+1)
	for _, offset := range offsets {
		fmt.Fprintf(&b, "%010d 00000 n \n", offset)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objects)+1, xref)
	return b.Bytes()
}
