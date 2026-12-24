package sidechannel

import _ "embed" // the pi extension ships inside the binaries that load it

// PiEventsEnv names the events file the pi extension appends its lines to.
const PiEventsEnv = "IWF_SIDE_CHANNEL"

// InteractiveHostEnv turns on the dialogs and the activity widgets of gentle-shell, as in chat mode.
const InteractiveHostEnv = "GENTLE_SHELL_INTERACTIVE_HOST"

//go:embed pi_side_channel.mjs
var piExtension []byte

// PiExtension returns the pi extension that reports the lifecycle of a pi or gentle-shell run as one JSON line per event in
// the events file named by PiEventsEnv. The master writes it into the private folder of a task, and an irelay node writes
// it under its cache, so both load the same bytes. The result is a copy: a caller cannot change the extension.
func PiExtension() []byte {
	return append([]byte(nil), piExtension...)
}
