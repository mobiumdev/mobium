package agent

import "encoding/json"

// failureSchema is what mobiumerr.Payload, a failed call's structuredContent,
// always has. Names only: every tool repeats it in the tools list.
var failureSchema = map[string]interface{}{
	"required": []interface{}{"code", "message", "retryable"},
}

// OutputSchema is the tool's MCP outputSchema, or nil for a tool without
// one (outputschema_gen.go says which have one; make api regenerates it).
//
// It requires an answer's fields or a failure's: a client may hold a failed
// call's structuredContent to the schema as well (CHALLENGES 508).
func OutputSchema(name string) map[string]interface{} {
	raw, ok := outputSchemas[name]
	if !ok {
		return nil
	}
	var s map[string]interface{}
	if json.Unmarshal([]byte(raw), &s) != nil {
		return nil
	}
	if required, ok := s["required"]; ok {
		delete(s, "required")
		s["anyOf"] = []interface{}{map[string]interface{}{"required": required}, failureSchema}
	}
	return s
}
