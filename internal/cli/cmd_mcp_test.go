package cli

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"svc/internal/sdk"
)

// mcpSession drives `svc mcp` over a canned stdin transcript and returns the
// decoded response lines, in order. Every response is newline-delimited JSON:
// a second document on one line, or a blank line between messages, would break
// the framing a client depends on.
func mcpSession(t *testing.T, lines ...string) []map[string]any {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := Execute(ExecuteInput{
		Args:     []string{"--lang", "en", "mcp"},
		Catalogs: shippedCatalogs(t),
		Stdin:    strings.NewReader(strings.Join(lines, "\n") + "\n"),
		Stdout:   &stdout,
		Stderr:   &stderr,
		OpenHome: tempHome(t, nil),
		Env:      &Environment{},
	})
	if code != ExitOK {
		t.Fatalf("svc mcp = exit %d, want %d; stderr:\n%s", code, ExitOK, stderr.String())
	}
	var out []map[string]any
	for _, line := range strings.Split(stdout.String(), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var msg map[string]any
		if err := json.Unmarshal([]byte(line), &msg); err != nil {
			t.Fatalf("response line is not one JSON document: %v\n%s", err, line)
		}
		if msg["jsonrpc"] != "2.0" {
			t.Errorf("response is not JSON-RPC 2.0: %v", msg)
		}
		out = append(out, msg)
	}
	return out
}

func TestMCPServerAnswersTheHandshakeAndListsTools(t *testing.T) {
	got := mcpSession(t,
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"ping"}`,
	)
	// The notification takes no id and must not be answered: three requests,
	// three responses.
	if len(got) != 3 {
		t.Fatalf("got %d responses, want 3 (the notification must not be answered):\n%v", len(got), got)
	}
	init := got[0]["result"].(map[string]any)
	if init["protocolVersion"] != "2025-06-18" {
		t.Errorf("protocolVersion = %v, want the client's own version echoed back", init["protocolVersion"])
	}
	info, _ := init["serverInfo"].(map[string]any)
	if info["name"] != "svc" {
		t.Errorf("serverInfo.name = %v, want svc", info["name"])
	}
	if _, ok := init["capabilities"].(map[string]any)["tools"]; !ok {
		t.Errorf("capabilities must advertise tools: %v", init["capabilities"])
	}

	tools, _ := got[1]["result"].(map[string]any)["tools"].([]any)
	if len(tools) == 0 {
		t.Fatalf("tools/list returned no tools: %v", got[1])
	}
	names := map[string]bool{}
	for _, raw := range tools {
		tool := raw.(map[string]any)
		names[tool["name"].(string)] = true
		if tool["description"] == "" {
			t.Errorf("tool %v has no description; an assistant picks by what it says", tool["name"])
		}
		if tool["inputSchema"] == nil {
			t.Errorf("tool %v has no inputSchema", tool["name"])
		}
	}
	// The read-only promise is the whole safety argument for shipping this:
	// nothing here may install, switch, uninstall or delete.
	for _, want := range []string{"svc_list", "svc_status", "svc_current", "svc_versions", "svc_doctor", "svc_about"} {
		if !names[want] {
			t.Errorf("tools/list is missing %s: %v", want, names)
		}
	}
	if len(names) != 6 {
		t.Errorf("tools/list has %d tools, want exactly the six read-only ones: %v", len(names), names)
	}
	if got[2]["id"].(float64) != 3 {
		t.Errorf("the ping response carries id %v, want 3", got[2]["id"])
	}
}

func TestMCPToolCallForwardsToTheCLI(t *testing.T) {
	call := func(name, args string) map[string]any {
		t.Helper()
		resp := mcpSession(t, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"`+name+`","arguments":`+args+`}}`)
		if len(resp) != 1 {
			t.Fatalf("%s: got %d responses, want 1", name, len(resp))
		}
		if e, ok := resp[0]["error"]; ok {
			t.Fatalf("%s came back as a protocol error, want a tool result: %v", name, e)
		}
		return resp[0]["result"].(map[string]any)
	}
	textOf := func(result map[string]any) string {
		t.Helper()
		content := result["content"].([]any)
		if len(content) != 1 {
			t.Fatalf("a tool result carries %d content blocks, want 1: %v", len(content), content)
		}
		block := content[0].(map[string]any)
		if block["type"] != "text" {
			t.Fatalf("content block type = %v, want text", block["type"])
		}
		return block["text"].(string)
	}

	if result := call("svc_about", `{}`); result["isError"] == true {
		t.Fatalf("svc_about reported an error: %v", result)
	} else {
		var doc map[string]any
		if err := json.Unmarshal([]byte(textOf(result)), &doc); err != nil {
			t.Fatalf("svc_about text is not JSON: %v\n%s", err, textOf(result))
		}
		if doc["license"] == nil {
			t.Errorf("svc_about JSON has no license field: %v", doc)
		}
	}

	if result := call("svc_list", `{}`); result["isError"] == true {
		t.Fatalf("svc_list reported an error: %v", result)
	} else {
		var rows []map[string]any
		if err := json.Unmarshal([]byte(textOf(result)), &rows); err != nil {
			t.Fatalf("svc_list text is not a JSON array: %v\n%s", err, textOf(result))
		}
		if want := len(sdk.AllSdkTypes()); len(rows) != want {
			t.Errorf("svc_list returned %d SDKs, want %d", len(rows), want)
		}
	}

	if result := call("svc_status", `{"sdk":"nodejs"}`); result["isError"] == true {
		t.Fatalf("svc_status nodejs reported an error: %v", result)
	} else {
		var doc map[string]any
		if err := json.Unmarshal([]byte(textOf(result)), &doc); err != nil {
			t.Fatalf("svc_status text is not JSON: %v\n%s", err, textOf(result))
		}
		for _, want := range []string{"status", "conflicts", "installDir"} {
			if _, ok := doc[want]; !ok {
				t.Errorf("svc_status JSON has no %q field: %v", want, doc)
			}
		}
	}

	// A command that fails is a tool result with isError, not a protocol
	// error: the assistant is supposed to read the reason and try something
	// else. --offline with an empty cache is the deterministic way to get one.
	if result := call("svc_versions", `{"sdk":"nodejs","offline":true}`); result["isError"] != true {
		t.Errorf("svc_versions --offline on an empty cache is not isError: %v", result)
	} else if textOf(result) == "" {
		t.Error("a failed tool call carries no text; the assistant has nothing to read")
	}
}

func TestMCPErrorsAreProtocolErrors(t *testing.T) {
	got := mcpSession(t,
		`{"jsonrpc":"2.0","id":1,"method":"no/such/method"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"svc_nope","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"svc_status","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"svc_versions","arguments":{"sdk":"nodejs","limit":"many"}}}`,
	)
	if len(got) != 4 {
		t.Fatalf("got %d responses, want 4:\n%v", len(got), got)
	}
	for i, want := range []float64{-32601, -32602, -32602, -32602} {
		e, ok := got[i]["error"].(map[string]any)
		if !ok {
			t.Errorf("response %d has no error: %v", i+1, got[i])
			continue
		}
		if e["code"].(float64) != want {
			t.Errorf("response %d error code = %v, want %v (%v)", i+1, e["code"], want, e["message"])
		}
	}

	// A line that is not JSON at all still gets an answer: a client that
	// receives silence for a malformed request waits forever.
	bad := mcpSession(t, `not json at all`)
	if len(bad) != 1 {
		t.Fatalf("a malformed line produced %d responses, want 1", len(bad))
	}
	if e, _ := bad[0]["error"].(map[string]any); e["code"].(float64) != -32700 {
		t.Errorf("parse error code = %v, want -32700", bad[0]["error"])
	}
}
