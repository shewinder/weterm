package main

import (
	"fmt"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// addTool keeps the SDK's inferred parameter types and required fields while
// allowing clients to attach generic fields that this tool does not use.
func addTool[In, Out any](s *mcp.Server, tool *mcp.Tool, handler mcp.ToolHandlerFor[In, Out]) {
	schema, err := jsonschema.For[In](nil)
	if err != nil {
		panic(fmt.Sprintf("infer input schema for %q: %v", tool.Name, err))
	}
	schema.AdditionalProperties = nil
	tool.InputSchema = schema
	mcp.AddTool(s, tool, handler)
}
