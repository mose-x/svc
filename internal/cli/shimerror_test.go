package cli

import (
	"strings"
	"testing"
)

func TestShimUnknownCommandMessageIsLocalized(t *testing.T) {
	t.Setenv(EnvLang, "zh")
	msg := ShimUnknownCommandMessage(shippedCatalogs(t), "ruff", "")
	if !strings.Contains(msg, "未登记的 shim 命令") || !strings.Contains(msg, "ruff") || !strings.Contains(msg, "svc doctor") {
		t.Errorf("zh message = %q", msg)
	}
	t.Setenv(EnvLang, "en")
	msg = ShimUnknownCommandMessage(shippedCatalogs(t), "ruff", "")
	if !strings.Contains(msg, `unknown shim command "ruff"`) || !strings.Contains(msg, "svc doctor") {
		t.Errorf("en message = %q", msg)
	}
}
