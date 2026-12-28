package doctext_test

import (
	"context"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	cerrors "iworkflow/internal/modules/cloud_accounts/domain/errors"
	"iworkflow/internal/modules/cloud_accounts/infrastructure/adapters/outbound/doctext"
	"iworkflow/internal/modules/cloud_accounts/infrastructure/adapters/outbound/doctext/doctexttest"
)

const (
	docxMIME = "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
	pdfMIME  = "application/pdf"
)

func TestSupportedDocumentTypes(t *testing.T) {
	assert.True(t, doctext.Supported(docxMIME))
	assert.True(t, doctext.Supported("Application/PDF"), "the type is compared without case")
	assert.False(t, doctext.Supported("text/plain"))
	assert.False(t, doctext.Supported("application/msword"), "the legacy binary .doc format is not read")
	assert.False(t, doctext.Supported("application/vnd.google-apps.document"), "Google documents are exported, not parsed")
	assert.False(t, doctext.Supported(""))
}

func TestExtractDocxReadsParagraphsTabsAndBreaks(t *testing.T) {
	body := doctexttest.Para("Primera") + doctexttest.Para("Segunda") +
		`<w:p><w:r><w:t>b</w:t><w:tab/><w:t>c</w:t><w:br/><w:t>d</w:t></w:r></w:p>`
	text, err := doctext.Extract(context.Background(), docxMIME, doctexttest.DOCX(t, body))
	require.NoError(t, err)
	assert.Equal(t, "Primera\nSegunda\nb\tc\nd", text)
}

func TestExtractDocxIgnoresTextOutsideWordTextElements(t *testing.T) {
	body := `<w:p><w:r><w:delText>borrado</w:delText></w:r><w:r><w:instrText>PAGE</w:instrText></w:r></w:p>` +
		doctexttest.Para("visible")
	text, err := doctext.Extract(context.Background(), docxMIME, doctexttest.DOCX(t, body))
	require.NoError(t, err)
	assert.Equal(t, "visible", text)
}

func TestExtractDocxEmitsNoTabForTabStopDefinitions(t *testing.T) {
	stops := `<w:p><w:pPr><w:tabs><w:tab w:val="left" w:pos="720"/><w:tab w:val="left" w:pos="1440"/></w:tabs></w:pPr>` +
		`<w:r><w:t>Tabulado</w:t></w:r></w:p>`
	body := doctexttest.Para("Primera") + stops + doctexttest.Para("Segunda")
	text, err := doctext.Extract(context.Background(), docxMIME, doctexttest.DOCX(t, body))
	require.NoError(t, err)
	assert.Equal(t, "Primera\nTabulado\nSegunda", text)
}

func TestExtractDocxEmitsTabsOnlyInsideRuns(t *testing.T) {
	body := `<w:p><w:r><w:t>a</w:t></w:r><w:tab/><w:r><w:t>b</w:t></w:r></w:p>`
	text, err := doctext.Extract(context.Background(), docxMIME, doctexttest.DOCX(t, body))
	require.NoError(t, err)
	assert.Equal(t, "ab", text, "a tab outside a run is not text")
}

func TestExtractPDFReadsPageText(t *testing.T) {
	data := doctexttest.PDF(t, "BT /F1 12 Tf 72 712 Td (Hola PDF) Tj ET BT /F1 12 Tf 72 698 Td (Segunda) Tj ET")
	text, err := doctext.Extract(context.Background(), pdfMIME, data)
	require.NoError(t, err)
	assert.Equal(t, []string{"Hola", "PDF", "Segunda"}, strings.Fields(text))
}

func TestExtractWithoutExtractableTextIsNotText(t *testing.T) {
	cases := []struct {
		name string
		mime string
		data []byte
	}{
		{"docx without a body part", docxMIME, doctexttest.ZIP(t, map[string]string{"word/styles.xml": "<x/>"})},
		{"docx that is not a zip", docxMIME, []byte("plain text")},
		{"docx with broken xml", docxMIME, doctexttest.DOCX(t, "<w:p><w:r><w:t>x</w:p>")},
		{"docx with only empty paragraphs", docxMIME, doctexttest.DOCX(t, "<w:p/>")},
		{"pdf that is not a pdf", pdfMIME, []byte("hola")},
		{"pdf without text operators", pdfMIME, doctexttest.PDF(t, "0 0 m")},
		{"unsupported type", "image/png", []byte("\x89PNG")},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := doctext.Extract(context.Background(), c.mime, c.data)
			assert.ErrorIs(t, err, cerrors.ErrNotText)
		})
	}
}

func TestExtractRefusesTextOverTheCap(t *testing.T) {
	chunk := strings.Repeat("a", 512<<10)
	t.Run("docx", func(t *testing.T) {
		body := doctexttest.Para(chunk) + doctexttest.Para(chunk) + doctexttest.Para(chunk) // 1.5 MiB of text
		_, err := doctext.Extract(context.Background(), docxMIME, doctexttest.DOCX(t, body))
		assert.ErrorIs(t, err, cerrors.ErrTooLarge)
	})
	t.Run("pdf", func(t *testing.T) {
		var content strings.Builder
		content.WriteString("BT ")
		for range 1200 {
			content.WriteString("(" + strings.Repeat("a", 1000) + ") Tj ") // 1.2 MB of text
		}
		_, err := doctext.Extract(context.Background(), pdfMIME, doctexttest.PDF(t, content.String()))
		assert.ErrorIs(t, err, cerrors.ErrTooLarge)
	})
}

func TestExtractRefusesArchiveThatInflatesPastTheBudget(t *testing.T) {
	// 33 MiB of comment compresses to a few tens of KiB, so the archive passes the download cap and only the
	// decompression budget can refuse it.
	padding := strings.Repeat("a", 33<<20)
	document := `<?xml version="1.0"?><w:document xmlns:w="` + doctexttest.WordNS + `"><!--` + padding +
		`--><w:body>` + doctexttest.Para("x") + `</w:body></w:document>`
	data := doctexttest.ZIP(t, map[string]string{"word/document.xml": document})
	require.Less(t, len(data), doctext.MaxFileBytes)

	_, err := doctext.Extract(context.Background(), docxMIME, data)
	assert.ErrorIs(t, err, cerrors.ErrTooLarge)
}

func TestExtractRefusesStructureBeyondTheLimits(t *testing.T) {
	t.Run("deep nesting", func(t *testing.T) {
		body := strings.Repeat("<x>", 600) + strings.Repeat("</x>", 600)
		_, err := doctext.Extract(context.Background(), docxMIME, doctexttest.DOCX(t, body))
		assert.ErrorIs(t, err, cerrors.ErrNotText)
	})
	t.Run("too many archive entries", func(t *testing.T) {
		files := map[string]string{"word/document.xml": "<x/>"}
		for i := range 4097 {
			files[fmt.Sprintf("extra/%d.xml", i)] = "<x/>"
		}
		_, err := doctext.Extract(context.Background(), docxMIME, doctexttest.ZIP(t, files))
		assert.ErrorIs(t, err, cerrors.ErrNotText)
	})
}

func TestExtractRefusesFilesOverTheDownloadCapBeforeParsing(t *testing.T) {
	_, err := doctext.Extract(context.Background(), pdfMIME, make([]byte, doctext.MaxFileBytes+1))
	assert.ErrorIs(t, err, cerrors.ErrTooLarge)
	assert.NotErrorIs(t, err, cerrors.ErrNotText, "the size is refused before the bytes are parsed")
}

func TestExtractStopsWhenTheContextIsCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := doctext.Extract(ctx, docxMIME, doctexttest.DOCX(t, doctexttest.Para("x")))
	assert.ErrorIs(t, err, context.Canceled)
	assert.NotErrorIs(t, err, cerrors.ErrNotText)
}

func TestExtractRefusesPDFWithTooManyOperators(t *testing.T) {
	content := strings.Repeat("q ", 4<<20+1) // one operator per pair of bytes, above the operator budget
	_, err := doctext.Extract(context.Background(), pdfMIME, doctexttest.PDF(t, content))
	assert.ErrorIs(t, err, cerrors.ErrNotText)
}

func TestExtractPDFWithHugeInflatedStringFailsWithoutKillingTheCaller(t *testing.T) {
	// 600 MiB of text in one string deflates to about 600 KiB, so it passes the download cap and must fail in the child.
	content := io.MultiReader(strings.NewReader("BT ("), strings.NewReader(strings.Repeat("a", 600<<20)), strings.NewReader(") Tj ET"))
	_, err := doctext.Extract(context.Background(), pdfMIME, doctexttest.FlatePDF(t, content))
	assert.ErrorIs(t, err, cerrors.ErrNotText)
}

func TestExtractPDFWithDeeplyNestedObjectsIsNotText(t *testing.T) {
	content := strings.Repeat("[", 100_000) + strings.Repeat("]", 100_000)
	_, err := doctext.Extract(context.Background(), pdfMIME, doctexttest.PDF(t, content))
	assert.ErrorIs(t, err, cerrors.ErrNotText)
}
