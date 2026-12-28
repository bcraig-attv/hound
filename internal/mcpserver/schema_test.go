package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestAddToolSchemaErrors(t *testing.T) {
	srv := mcp.NewServer(&mcp.Implementation{Name: "test", Version: "0"}, nil)
	tests := []struct {
		name string
		err  error
	}{
		{"bad_chan", addTool(srv, &mcp.Tool{Name: "bad_chan"}, nil,
			func(context.Context, *mcp.CallToolRequest, struct{ Value chan int }) (*mcp.CallToolResult, any, error) {
				return nil, nil, nil
			})},
		{"bad_non_object", addTool(srv, &mcp.Tool{Name: "bad_non_object"}, nil,
			func(context.Context, *mcp.CallToolRequest, string) (*mcp.CallToolResult, any, error) {
				return nil, nil, nil
			})},
	}
	for _, tc := range tests {
		if tc.err == nil || !strings.Contains(tc.err.Error(), `tool "`+tc.name+`" input schema:`) {
			t.Errorf("%s: expected contextual schema error, got %v", tc.name, tc.err)
		}
	}
}

func TestToolSchemasPortableFlatAndBounded(t *testing.T) {
	f := setup(t)
	tools, err := f.sess.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}

	rawAll, err := json.Marshal(tools.Tools)
	if err != nil {
		t.Fatal(err)
	}
	approxTokens := len(rawAll) / 4
	if approxTokens >= 2500 {
		t.Fatalf("tools/list schema too large: %d bytes (~%d tokens), want < 2500 tokens", len(rawAll), approxTokens)
	}

	var check func(any, string)
	check = func(value any, path string) {
		switch v := value.(type) {
		case map[string]any:
			if _, ok := v["type"].([]any); ok {
				t.Errorf("%s.type is an array (non-portable)", path)
			}
			if _, hasAnyOf := v["anyOf"]; hasAnyOf {
				if _, hasItems := v["items"]; hasItems {
					t.Errorf("%s has both anyOf and sibling items (non-portable)", path)
				}
			}
			for key, child := range v {
				check(child, path+"."+key)
			}
		case []any:
			for i, child := range v {
				check(child, fmt.Sprintf("%s[%d]", path, i))
			}
		}
	}

	for _, tool := range tools.Tools {
		raw, err := json.Marshal(tool.InputSchema)
		if err != nil {
			t.Fatal(err)
		}
		var value map[string]any
		if err := json.Unmarshal(raw, &value); err != nil {
			t.Fatal(err)
		}
		check(value, tool.Name+".inputSchema")

		if tool.Name == "search" {
			props, _ := value["properties"].(map[string]any)
			reposProp, _ := props["repos"].(map[string]any)
			if reposProp["type"] != "array" {
				t.Fatalf("search.repos.type = %v, want array", reposProp["type"])
			}
			if _, hasAnyOf := reposProp["anyOf"]; hasAnyOf {
				t.Fatalf("search.repos unexpectedly has anyOf: %v", reposProp)
			}
			items, _ := reposProp["items"].(map[string]any)
			if items["type"] != "string" {
				t.Fatalf("search.repos.items.type = %v, want string", items["type"])
			}
			// Optional fields must not appear in required.
			if req, ok := value["required"].([]any); ok {
				for _, r := range req {
					if r == "repos" || r == "files" || r == "context" {
						t.Errorf("optional field %v unexpectedly in search.required", r)
					}
				}
			}
		}
	}
}

func TestNormalizeTypesFlattensNullableAndMovesItems(t *testing.T) {
	// Nullable slice -> flat array with items.
	sliceSchema := &jsonschema.Schema{
		Types: []string{"null", "array"},
		Items: &jsonschema.Schema{Type: "string"},
	}
	normalizeSchemaTypes(sliceSchema)
	if sliceSchema.Type != "array" || len(sliceSchema.Types) != 0 || len(sliceSchema.AnyOf) != 0 {
		t.Fatalf("expected flat array schema, got %+v", sliceSchema)
	}
	if sliceSchema.Items == nil || sliceSchema.Items.Type != "string" {
		t.Fatalf("lost items constraint: %+v", sliceSchema)
	}

	// Multi-type union with items -> items moved inside array branch, no sibling items.
	unionSchema := &jsonschema.Schema{
		Types: []string{"string", "array"},
		Items: &jsonschema.Schema{Type: "string"},
	}
	normalizeSchemaTypes(unionSchema)
	if unionSchema.Items != nil {
		t.Fatalf("union schema still has sibling items: %+v", unionSchema)
	}
	if len(unionSchema.AnyOf) != 2 || unionSchema.AnyOf[1].Items == nil || unionSchema.AnyOf[1].Items.Type != "string" {
		t.Fatalf("array branch missing items: %+v", unionSchema.AnyOf)
	}
}
