package markdown

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// An image in a bot's answer must not load by itself: the page would send the request, and its URL, to the host the model
// chose. The answer shows the image as a link the reader can follow, and nothing is fetched.
func TestHTMLNoImagesTurnsAnImageIntoALinkThatLoadsNothing(t *testing.T) {
	out := HTMLNoImages("Mira ![x](http://host/?q=secret) y ![](https://h.example/a.png) y ![n](javascript:alert(1))")

	assert.NotContains(t, out, "<img", "no image element is rendered")
	assert.Contains(t, out, `href="http://host/?q=secret"`, "the link keeps the destination the reader may follow")
	assert.Contains(t, out, ">x</a>", "the alternative text is the link's text")
	assert.Contains(t, out, `href="https://h.example/a.png"`, "an image without alternative text links to its destination")
	assert.Contains(t, out, ">https://h.example/a.png</a>", "and shows the destination as its text")
	assert.NotContains(t, out, "javascript:", "an unsafe destination is neutralized as for links")
	assert.Contains(t, out, `href="#"`)
}

// The other screens keep rendering their images: only the bot's answers change.
func TestHTMLStillRendersImagesOutsideTheBotsAnswers(t *testing.T) {
	assert.Contains(t, HTML("![x](http://host/a.png)"), "<img")
}
