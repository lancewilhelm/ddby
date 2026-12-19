package mcpserver

import (
	"testing"

	"github.com/lancewilhelm/ddby/internal/db"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestReadOnlyTools(t *testing.T) {
	ctx := t.Context()
	d, _, err := db.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	s := New(d, "test")
	a, b := mcp.NewInMemoryTransports()
	session, err := s.Connect(ctx, a, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	c := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	cs, err := c.Connect(ctx, b, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	tools, err := cs.ListTools(ctx, nil)
	if err != nil || len(tools.Tools) != 7 {
		t.Fatal(tools, err)
	}
	for _, tool := range tools.Tools {
		if !tool.Annotations.ReadOnlyHint {
			t.Fatal(tool.Name)
		}
		if tool.Name == "net_worth_changes" {
			continue
		}
		result, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: tool.Name, Arguments: map[string]any{}})
		if err != nil || result.IsError || len(result.Content) == 0 {
			t.Fatal(tool.Name, err, result)
		}
	}
}
