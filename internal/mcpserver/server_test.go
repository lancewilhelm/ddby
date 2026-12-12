package mcpserver

import (
	"net/http/httptest"
	"strings"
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
	token := strings.Repeat("x", 32)
	h := HTTP(s, token)
	for _, auth := range []string{"", "Bearer wrong", "Bearer " + token} {
		req := httptest.NewRequest("POST", "http://localhost/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		req.Header.Set("Authorization", auth)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if auth == "Bearer "+token {
			if rec.Code != 200 || !strings.Contains(rec.Body.String(), "transactions") {
				t.Fatal(rec.Code, rec.Body)
			}
		} else if rec.Code != 401 {
			t.Fatal(rec.Code)
		}
	}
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
	if err != nil || len(tools.Tools) != 6 {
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
