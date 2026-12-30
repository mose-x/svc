package cli

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"svc/internal/sdk"
	"svc/internal/update"
)

// svc mcp is the Model Context Protocol server: an AI assistant starts it as a
// child process and speaks newline-delimited JSON-RPC 2.0 over stdin/stdout.
//
// The tools are deliberately read-only. Everything svc can do to a machine
// (install, switch, uninstall, delete versions) needs the user's consent, and a
// protocol an assistant can call without a prompt is the wrong place to hand
// that out -- an agent asking "which versions are installed" is useful, an
// agent uninstalling a version because it misread a sentence is not. Each tool
// is a thin forwarder to the CLI command that already answers the question in
// JSON, so the wording, the fields and the exit codes stay the CLI's, and the
// server can never drift from it.
//
// stdio framing is one JSON object per line, as the MCP stdio transport
// specifies: no Content-Length headers, no blank lines between messages.

// mcpProtocolVersion is what the server answers when the client names no
// version. The client's own version is echoed back when it sends one, which is
// what the specification asks a server to do for a version it speaks.
const mcpProtocolVersion = "2025-06-18"

// mcpRequest is one JSON-RPC message. ID is raw so a number, a string and an
// explicit null all survive the round trip unchanged -- the client matches
// responses to requests by that value.
type mcpRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type mcpResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *mcpError       `json:"error,omitempty"`
}

type mcpError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type mcpTool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

type mcpContent struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type mcpToolResult struct {
	Content []mcpContent `json:"content"`
	IsError bool         `json:"isError,omitempty"`
}

type mcpCallParams struct {
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
}

func (r *runner) newMCPCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "mcp",
		Short: r.T("cli.mcp.mcp.short", nil),
		Long:  r.T("cli.mcp.mcp.long", nil),
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return r.runMCP()
		},
	}
}

// runMCP reads messages until stdin closes. A message without an id is a
// notification and gets no reply -- replying to one is a protocol error that
// some clients treat as fatal.
func (r *runner) runMCP() error {
	in := bufio.NewScanner(r.in.Stdin)
	// 4 MB: a versions list for a long-lived SDK is a few hundred KB of JSON
	// once the client asks for it, and the default 64 KB line limit would cut
	// it in half with a "token too long" that says nothing about the cause.
	in.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	out := bufio.NewWriter(r.in.Stdout)
	defer out.Flush()

	for in.Scan() {
		line := strings.TrimSpace(in.Text())
		if line == "" {
			continue
		}
		var req mcpRequest
		if err := json.Unmarshal([]byte(line), &req); err != nil {
			r.writeMCP(out, mcpResponse{
				JSONRPC: "2.0",
				ID:      json.RawMessage("null"),
				Error:   &mcpError{Code: -32700, Message: "parse error: " + err.Error()},
			})
			continue
		}
		resp, reply := r.handleMCP(req)
		if reply {
			r.writeMCP(out, resp)
		}
	}
	return in.Err()
}

func (r *runner) writeMCP(out *bufio.Writer, resp mcpResponse) {
	blob, err := json.Marshal(resp)
	if err != nil {
		// Marshalling our own structs cannot fail unless a Result value is
		// unmarshalable, which would be a bug in a tool; say so instead of
		// dropping the response and leaving the client waiting forever.
		blob, _ = json.Marshal(mcpResponse{
			JSONRPC: "2.0",
			ID:      resp.ID,
			Error:   &mcpError{Code: -32603, Message: "internal error: " + err.Error()},
		})
	}
	out.Write(blob)
	out.WriteByte('\n')
	out.Flush()
}

// handleMCP answers one message. reply is false for notifications, which have
// no id and must not be answered.
func (r *runner) handleMCP(req mcpRequest) (mcpResponse, bool) {
	notification := len(req.ID) == 0
	if notification {
		// notifications/initialized and notifications/cancelled are the two a
		// client sends; there is nothing to do about either, and the loop is
		// already idle, so a notification is simply consumed.
		return mcpResponse{}, false
	}
	resp := mcpResponse{JSONRPC: "2.0", ID: req.ID}
	switch req.Method {
	case "initialize":
		resp.Result = map[string]any{
			"protocolVersion": r.mcpEchoProtocolVersion(req.Params),
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": "svc", "version": r.mcpVersion()},
		}
	case "ping":
		resp.Result = map[string]any{}
	case "tools/list":
		resp.Result = map[string]any{"tools": r.mcpTools()}
	case "tools/call":
		result, perr := r.mcpToolCall(req.Params)
		if perr != nil {
			resp.Error = perr
		} else {
			resp.Result = result
		}
	default:
		resp.Error = &mcpError{Code: -32601, Message: fmt.Sprintf("method not found: %s", req.Method)}
	}
	return resp, true
}

// mcpEchoProtocolVersion answers with the client's version when it named one,
// so a client that speaks a newer revision than this server knows is not
// refused over a field the server does not read.
func (r *runner) mcpEchoProtocolVersion(params json.RawMessage) string {
	var p struct {
		ProtocolVersion string `json:"protocolVersion"`
	}
	if len(params) > 0 && json.Unmarshal(params, &p) == nil && p.ProtocolVersion != "" {
		return p.ProtocolVersion
	}
	return mcpProtocolVersion
}

func (r *runner) mcpVersion() string {
	if info := update.ParseAppInfo(r.in.AboutJSON); info.Version != "" {
		return info.Version
	}
	return "0.0.0-dev"
}

// mcpTools is the tool list an assistant sees. Every description says what the
// tool answers rather than which command it wraps: an assistant picks by what
// it needs to know.
func (r *runner) mcpTools() []mcpTool {
	sdks := make([]string, 0, len(sdk.AllSdkTypes()))
	for _, t := range sdk.AllSdkTypes() {
		sdks = append(sdks, string(t))
	}
	sdkProp := map[string]any{
		"type":        "string",
		"enum":        sdks,
		"description": "SDK type, e.g. nodejs, jdk, go, python, rust",
	}
	return []mcpTool{
		{
			Name:        "svc_list",
			Description: "Every SDK svc knows about: its active version, how many versions are installed, whether its command is on PATH, and any conflicts. Start here.",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{}},
		},
		{
			Name:        "svc_status",
			Description: "One SDK in full: the active version, every installed version, the install directory, and what the copy on PATH reports itself as.",
			InputSchema: map[string]any{
				"type":       "object",
				"properties": map[string]any{"sdk": sdkProp},
				"required":   []string{"sdk"},
			},
		},
		{
			Name:        "svc_current",
			Description: "The active version of one SDK, or of every SDK when no sdk is given. An SDK with no active version comes back empty, not as an error.",
			InputSchema: map[string]any{
				"type":       "object",
				"properties": map[string]any{"sdk": sdkProp},
			},
		},
		{
			Name:        "svc_versions",
			Description: "The versions of one SDK that can be installed, newest first, marking the newest, the installed, the active and the LTS releases. Reads the cached list unless refresh is set, so it is fast and offline-safe by default.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"sdk":     sdkProp,
					"lts":     map[string]any{"type": "boolean", "description": "only long-term-support versions"},
					"limit":   map[string]any{"type": "integer", "description": "print at most N versions (0 prints all)"},
					"offline": map[string]any{"type": "boolean", "description": "never touch the network; use the cached list only"},
					"refresh": map[string]any{"type": "boolean", "description": "fetch the list now instead of using the cache"},
				},
				"required": []string{"sdk"},
			},
		},
		{
			Name:        "svc_doctor",
			Description: "svc's self-check: the shim binary, the shims directory on PATH, the active version directories, the shim config and system-level conflicts. Reports what is broken and what was repaired.",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{}},
		},
		{
			Name:        "svc_about",
			Description: "svc's own version, the Go version it was built with, its license and its repository.",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{}},
		},
	}
}

func (r *runner) mcpToolCall(params json.RawMessage) (any, *mcpError) {
	var call mcpCallParams
	if len(params) > 0 {
		if err := json.Unmarshal(params, &call); err != nil {
			return nil, &mcpError{Code: -32602, Message: "invalid params: " + err.Error()}
		}
	}
	args, err := r.mcpToolArgs(call.Name, call.Arguments)
	if err != nil {
		return nil, &mcpError{Code: -32602, Message: err.Error()}
	}
	if args == nil {
		return nil, &mcpError{Code: -32602, Message: "unknown tool: " + call.Name}
	}
	stdout, stderr, code := r.execInner(args)
	if code != ExitOK {
		text := strings.TrimSpace(stdout + stderr)
		if text == "" {
			text = "svc exited " + strconv.Itoa(code)
		}
		return mcpToolResult{Content: []mcpContent{{Type: "text", Text: text}}, IsError: true}, nil
	}
	return mcpToolResult{Content: []mcpContent{{Type: "text", Text: strings.TrimSpace(stdout)}}}, nil
}

// mcpToolArgs turns a tool call into the CLI arguments that answer it. A nil
// slice with a nil error means "no such tool", which the caller reports as a
// protocol error rather than as a failed tool result.
func (r *runner) mcpToolArgs(name string, raw json.RawMessage) ([]string, error) {
	switch name {
	case "svc_list":
		return []string{"list", "--json"}, nil
	case "svc_about":
		return []string{"about", "--json"}, nil
	case "svc_doctor":
		return []string{"doctor", "--json"}, nil
	case "svc_current":
		var a struct {
			SDK string `json:"sdk"`
		}
		if err := decodeMCPArgs(raw, &a); err != nil {
			return nil, err
		}
		args := []string{"current"}
		if a.SDK != "" {
			args = append(args, a.SDK)
		}
		return append(args, "--json"), nil
	case "svc_status":
		var a struct {
			SDK string `json:"sdk"`
		}
		if err := decodeMCPArgs(raw, &a); err != nil {
			return nil, err
		}
		if a.SDK == "" {
			return nil, fmt.Errorf("svc_status needs an sdk argument")
		}
		return []string{"status", a.SDK, "--json"}, nil
	case "svc_versions":
		var a struct {
			SDK     string `json:"sdk"`
			LTS     bool   `json:"lts"`
			Limit   int    `json:"limit"`
			Offline bool   `json:"offline"`
			Refresh bool   `json:"refresh"`
		}
		if err := decodeMCPArgs(raw, &a); err != nil {
			return nil, err
		}
		if a.SDK == "" {
			return nil, fmt.Errorf("svc_versions needs an sdk argument")
		}
		args := []string{"versions", a.SDK, "--json"}
		if a.LTS {
			args = append(args, "--lts")
		}
		if a.Offline {
			args = append(args, "--offline")
		}
		if a.Refresh {
			args = append(args, "--refresh")
		}
		if a.Limit > 0 {
			args = append(args, "--limit", strconv.Itoa(a.Limit))
		}
		return args, nil
	}
	return nil, nil
}

// decodeMCPArgs unmarshals a tool's arguments object. An absent arguments field
// is an empty object, not an error: many clients omit it for tools that take
// nothing.
func decodeMCPArgs(raw json.RawMessage, out any) error {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("invalid arguments: %w", err)
	}
	return nil
}

// execInner runs one CLI command in-process and returns what it printed. In
// process on purpose: spawning the binary would flash a console window on
// Windows, which this project treats as a defect no matter who started it.
func (r *runner) execInner(args []string) (string, string, int) {
	in := r.in
	in.Args = args
	in.Stdin = strings.NewReader("")
	var stdout, stderr bytes.Buffer
	in.Stdout, in.Stderr = &stdout, &stderr
	code := Execute(in)
	return stdout.String(), stderr.String(), code
}
