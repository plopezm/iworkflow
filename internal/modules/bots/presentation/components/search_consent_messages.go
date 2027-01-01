package components

import (
	"context"

	"iworkflow/internal/core/i18n"
)

// Texts of the first-run dialog that asks whether the managed search instance may be installed. The other languages repeat
// the English text until they are translated.
var (
	msgSearchConsentTitle   = i18n.Msg{En: "Install the local web search?", Es: "¿Instalar la búsqueda web local?", Zh: "Install the local web search?", De: "Install the local web search?", Fr: "Install the local web search?"}
	msgSearchConsentIntro   = i18n.Msg{En: "The bots can search the web with a SearXNG that iWorkflow runs for them. Nothing is installed until you say yes.", Es: "Los bots pueden buscar en la web con una SearXNG que iWorkflow ejecuta para ellos. No se instala nada hasta que digas que sí.", Zh: "The bots can search the web with a SearXNG that iWorkflow runs for them. Nothing is installed until you say yes.", De: "The bots can search the web with a SearXNG that iWorkflow runs for them. Nothing is installed until you say yes.", Fr: "The bots can search the web with a SearXNG that iWorkflow runs for them. Nothing is installed until you say yes."}
	msgSearchConsentDetails = i18n.Msg{En: "Installing downloads SearXNG and its Python packages with pip: about 170 MB of disk, and about 95 MB of RAM while it runs. If this machine has no usable Python 3.10 or newer with venv, Python is downloaded too: about 32 MB, about 97 MB on disk. It needs a network connection. It is installed the first time a bot with web access needs it.", Es: "Instalar descarga SearXNG y sus paquetes de Python con pip: unos 170 MB de disco y unos 95 MB de RAM mientras corre. Si la máquina no tiene Python 3.10 o más nuevo con venv, también se descarga Python: unos 32 MB, unos 97 MB en disco. Necesita conexión de red. Se instala la primera vez que un bot con acceso web la necesite.", Zh: "Installing downloads SearXNG and its Python packages with pip: about 170 MB of disk, and about 95 MB of RAM while it runs. If this machine has no usable Python 3.10 or newer with venv, Python is downloaded too: about 32 MB, about 97 MB on disk. It needs a network connection. It is installed the first time a bot with web access needs it.", De: "Installing downloads SearXNG and its Python packages with pip: about 170 MB of disk, and about 95 MB of RAM while it runs. If this machine has no usable Python 3.10 or newer with venv, Python is downloaded too: about 32 MB, about 97 MB on disk. It needs a network connection. It is installed the first time a bot with web access needs it.", Fr: "Installing downloads SearXNG and its Python packages with pip: about 170 MB of disk, and about 95 MB of RAM while it runs. If this machine has no usable Python 3.10 or newer with venv, Python is downloaded too: about 32 MB, about 97 MB on disk. It needs a network connection. It is installed the first time a bot with web access needs it."}
	msgSearchConsentFooter  = i18n.Msg{En: "You can change this later in Bots > Web search.", Es: "Puedes cambiarlo más tarde en Bots > Búsqueda web.", Zh: "You can change this later in Bots > Web search.", De: "You can change this later in Bots > Web search.", Fr: "You can change this later in Bots > Web search."}
	msgSearchConsentYes     = i18n.Msg{En: "Install", Es: "Instalar", Zh: "Install", De: "Install", Fr: "Install"}
	msgSearchConsentNo      = i18n.Msg{En: "Not now", Es: "Ahora no", Zh: "Not now", De: "Not now", Fr: "Not now"}
)

// SearchConsentTitle is the title of the first-run dialog, for the tests that check its texts.
func SearchConsentTitle(ctx context.Context) string { return msgSearchConsentTitle.T(ctx) }
