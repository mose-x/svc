package cli

import (
	"os"

	"svc/internal/cli/i18n"
)

// ShimUnknownCommandMessage renders the pre-dispatch refusal for an argv0
// that names no registered shim command. It runs before any SVC home is
// opened, so the language comes from SVC_LANG and the saved settings only.
func ShimUnknownCommandMessage(catalogs map[string][]byte, command, settingsLang string) string {
	lang := i18n.ResolveLang("", os.Getenv(EnvLang), settingsLang)
	catalog, err := i18n.New(catalogs, lang)
	if err != nil {
		return "svc: unknown shim command " + command
	}
	return "svc: " + catalog.T("cli.err.unknownShim", map[string]string{"command": command})
}
