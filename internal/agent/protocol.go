// Package agent is the tool layer shared by mobium's CLI, its daemon and its
// MCP server. One set of tools, one dispatch, three front doors — so the CLI
// and an agent driving MCP can never drift apart.
//
// The JSON-RPC types here are adapted from Vibium's (Apache-2.0); see
// THIRD_PARTY_NOTICES.md.
package agent

import "encoding/json"

// Request is a JSON-RPC 2.0 request.
type Request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      interface{}     `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

// Response is a JSON-RPC 2.0 response.
type Response struct {
	JSONRPC string      `json:"jsonrpc"`
	ID      interface{} `json:"id,omitempty"`
	Result  interface{} `json:"result,omitempty"`
	Error   *Error      `json:"error,omitempty"`
}

// Error is a JSON-RPC 2.0 error object.
type Error struct {
	Code    int         `json:"code"`
	Message string      `json:"message"`
	Data    interface{} `json:"data,omitempty"`
}

// Standard JSON-RPC error codes.
const (
	ParseError     = -32700
	InvalidRequest = -32600
	MethodNotFound = -32601
	InvalidParams  = -32602
	InternalError  = -32603
)

// ProtocolVersion is the MCP revision this server implements.
const ProtocolVersion = "2024-11-05"

type InitializeParams struct {
	ProtocolVersion string             `json:"protocolVersion"`
	Capabilities    ClientCapabilities `json:"capabilities"`
	ClientInfo      ClientInfo         `json:"clientInfo"`
}

type ClientCapabilities struct {
	Roots    *RootsCapability `json:"roots,omitempty"`
	Sampling *struct{}        `json:"sampling,omitempty"`
}

type RootsCapability struct {
	ListChanged bool `json:"listChanged,omitempty"`
}

type ClientInfo struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

type InitializeResult struct {
	ProtocolVersion string             `json:"protocolVersion"`
	Capabilities    ServerCapabilities `json:"capabilities"`
	ServerInfo      ServerInfo         `json:"serverInfo"`
	Instructions    string             `json:"instructions,omitempty"`
}

type ServerCapabilities struct {
	Tools *ToolsCapability `json:"tools,omitempty"`
}

type ToolsCapability struct {
	ListChanged bool `json:"listChanged,omitempty"`
}

type ServerInfo struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

type ToolsListResult struct {
	Tools []Tool `json:"tools"`
}

// Tool is one entry of tools/list.
type Tool struct {
	Name        string                 `json:"name"`
	Description string                 `json:"description,omitempty"`
	InputSchema map[string]interface{} `json:"inputSchema"`
	// Annotations are MCP's hints about the tool; readOnlyHint is set on
	// every tool, from readonly.go.
	Annotations map[string]interface{} `json:"annotations,omitempty"`
	// OutputSchema is the shape of the structuredContent every successful
	// call returns, generated from the code (outputschema_gen.go), and
	// absent for a tool that does not always return one shape.
	OutputSchema map[string]interface{} `json:"outputSchema,omitempty"`
}

type ToolsCallParams struct {
	Name      string                 `json:"name"`
	Arguments map[string]interface{} `json:"arguments,omitempty"`
	// Meta is MCP's _meta: what the caller says about the call rather than
	// to the tool, so no tool's schema carries it. Mobium reads two keys,
	// MetaUntraced and MetaExpect.
	Meta map[string]interface{} `json:"_meta,omitempty"`
}

// MetaUntraced is the _meta key that, true, keeps a call out of a trace
// running on its device. mobium test sets it on the screenshot and maps it
// takes after each step for its own report: they are the runner looking,
// not the test acting, and a trace of the test should hold the test.
const MetaUntraced = "dev.mobium/untraced"

// MetaExpect is the _meta key mobium test sets on each read an expect makes:
// what it asserts — field, equals, and not, soft, timeout_ms when set — and
// attempt, from 1, since an expect reads until it holds. A trace keeps it
// on the call as "assertion"; without it an expect was traced as a bare
// read, and a test made from the trace asserted nothing.
const MetaExpect = "dev.mobium/expect"

// MetaPolicy is the _meta key the CLI and mobium pipe set from their own
// environment (MOBIUM_READ_ONLY, MOBIUM_APPS), so a daemon another command
// started without them still holds the call to them. It only ever narrows
// the daemon's own policy: {"read_only": true, "apps": ["…"]}.
const MetaPolicy = "dev.mobium/policy"

// ToolsCallResult is what a tool returns to an MCP client.
//
// Content is the human- and agent-readable rendering. StructuredContent is the
// same answer as data, for callers that should not be parsing prose: the CLI's
// --json, and the language clients.
//
// It is an additive field. MCP clients that predate it ignore unknown members,
// and the text remains the primary channel, so nothing is lost by a client
// that only reads Content.
type ToolsCallResult struct {
	Content           []Content   `json:"content"`
	StructuredContent interface{} `json:"structuredContent,omitempty"`
	IsError           bool        `json:"isError,omitempty"`
}

// Content is one block of a tool result: text, or a base64 image.
type Content struct {
	Type     string `json:"type"`
	Text     string `json:"text,omitempty"`
	Data     string `json:"data,omitempty"`     // base64, for images
	MimeType string `json:"mimeType,omitempty"` // for images
	// Meta is MCP's _meta: for the program that asked, not for a model.
	Meta *ContentMeta `json:"_meta,omitempty"`
}

// ContentMeta is what a block says of itself to a program.
type ContentMeta struct {
	// WindowAt is a desktop screenshot's place (ScreenshotView.WindowAt).
	WindowAt *PointView `json:"window_at,omitempty"`
}

// MarshalJSON emits exactly the fields the MCP content union requires for the
// block's type.
//
// Carried over from vibium, where `omitempty` on Text dropped the field for an
// empty string and produced a bare {"type":"text"} that clients reject as an
// invalid union. An empty result is common here too — the text of an element
// with no label, a screen with nothing readable — so a text block must always
// carry a text field, even an empty one.
func (c Content) MarshalJSON() ([]byte, error) {
	switch c.Type {
	case "image":
		return json.Marshal(struct {
			Type     string       `json:"type"`
			Data     string       `json:"data"`
			MimeType string       `json:"mimeType"`
			Meta     *ContentMeta `json:"_meta,omitempty"`
		}{c.Type, c.Data, c.MimeType, c.Meta})
	default:
		return json.Marshal(struct {
			Type string `json:"type"`
			Text string `json:"text"`
		}{c.Type, c.Text})
	}
}

// TextResult is the common single-text-block result.
func TextResult(s string) *ToolsCallResult {
	return &ToolsCallResult{Content: []Content{{Type: "text", Text: s}}}
}

// Result pairs the readable rendering with the same answer as data.
//
// Every tool that returns something a caller might want to act on should use
// this rather than TextResult. Handing back only prose is what made the
// clients parse "@e1 Label (role)" with a regular expression.
func Result(text string, structured interface{}) *ToolsCallResult {
	return &ToolsCallResult{
		Content:           []Content{{Type: "text", Text: text}},
		StructuredContent: structured,
	}
}
