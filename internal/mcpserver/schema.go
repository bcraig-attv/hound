package mcpserver

import (
	"fmt"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// addTool registers a typed MCP tool with a portable flat input schema.
// Output schemas are intentionally omitted from tools/list to keep tool
// definitions compact while handlers still return both TextContent and
// StructuredContent.
func addTool[In any](
	srv *mcp.Server,
	tool *mcp.Tool,
	customize func(*jsonschema.Schema),
	handler mcp.ToolHandlerFor[In, any],
) error {
	input, err := toolSchema[In]()
	if err != nil {
		return fmt.Errorf("tool %q input schema: %w", tool.Name, err)
	}
	if input.Type != "object" {
		return fmt.Errorf("tool %q input schema: must have type object", tool.Name)
	}
	if customize != nil {
		customize(input)
		if _, err := input.Resolve(&jsonschema.ResolveOptions{ValidateDefaults: true}); err != nil {
			return fmt.Errorf("tool %q input schema: resolving customized schema: %w", tool.Name, err)
		}
	}
	tool.InputSchema = input
	tool.OutputSchema = nil
	mcp.AddTool(srv, tool, handler)
	return nil
}

func toolSchema[T any]() (*jsonschema.Schema, error) {
	schema, err := jsonschema.For[T](nil)
	if err != nil {
		return nil, fmt.Errorf("inferring schema: %w", err)
	}
	normalizeSchemaTypes(schema)
	if _, err := schema.Resolve(&jsonschema.ResolveOptions{ValidateDefaults: true}); err != nil {
		return nil, fmt.Errorf("resolving schema: %w", err)
	}
	return schema, nil
}

// normalizeSchemaTypes flattens Go-inferred nullable type arrays (such as
// ["null", "array"] for slices or ["null", "integer"] for *int) into plain
// single-type schemas and guarantees no anyOf node carries a sibling items.
// Optionality is already expressed by omitting fields from required.
func normalizeSchemaTypes(s *jsonschema.Schema) {
	if s == nil {
		return
	}
	for _, children := range []map[string]*jsonschema.Schema{
		s.Defs, s.Definitions, s.Properties, s.PatternProperties,
		s.DependencySchemas, s.DependentSchemas,
	} {
		for _, child := range children {
			normalizeSchemaTypes(child)
		}
	}
	for _, children := range [][]*jsonschema.Schema{
		s.AllOf, s.AnyOf, s.OneOf, s.PrefixItems, s.ItemsArray,
	} {
		for _, child := range children {
			normalizeSchemaTypes(child)
		}
	}
	for _, child := range []*jsonschema.Schema{
		s.Items, s.AdditionalItems, s.Contains, s.UnevaluatedItems,
		s.AdditionalProperties, s.PropertyNames, s.UnevaluatedProperties,
		s.Not, s.If, s.Then, s.Else, s.ContentSchema,
	} {
		normalizeSchemaTypes(child)
	}

	if len(s.Types) > 0 {
		nonNull := make([]string, 0, len(s.Types))
		for _, typ := range s.Types {
			if typ != "null" {
				nonNull = append(nonNull, typ)
			}
		}
		s.Types = nil
		switch len(nonNull) {
		case 0:
			s.Type = "null"
		case 1:
			s.Type = nonNull[0]
		default:
			branches := make([]*jsonschema.Schema, 0, len(nonNull))
			for _, typ := range nonNull {
				branch := &jsonschema.Schema{Type: typ}
				if typ == "array" && s.Items != nil {
					branch.Items = s.Items
				}
				branches = append(branches, branch)
			}
			s.Items = nil
			if s.AnyOf != nil {
				s.AllOf = append(s.AllOf, &jsonschema.Schema{AnyOf: branches})
			} else {
				s.AnyOf = branches
			}
		}
	}

	// Never leave an anyOf node with a sibling items keyword; move items into
	// any array branch instead.
	if len(s.AnyOf) > 0 && s.Items != nil {
		for _, branch := range s.AnyOf {
			if branch != nil && branch.Type == "array" && branch.Items == nil {
				branch.Items = s.Items
			}
		}
		s.Items = nil
	}
}
