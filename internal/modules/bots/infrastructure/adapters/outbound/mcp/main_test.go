package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// fakeServerEnv selects the fake server in the test binary: a local server is started with it declared as FAKE_MCP_SERVER=stdio,
// so the test binary runs fakeStdioServer instead of the tests.
const fakeServerEnv string = "FAKE_MCP_SERVER"

func TestMain(m *testing.M) {
	if os.Getenv(fakeServerEnv) == "stdio" {
		if err := fakeServer().Run(context.Background(), &sdk.StdioTransport{}); err != nil {
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// fakeServer is the MCP server the tests reach: an echo, an environment dump, a working-directory probe, an argument dump, a
// process spawner, a slow tool, a huge result and a tool that reports an error.
func fakeServer() *sdk.Server {
	server := sdk.NewServer(&sdk.Implementation{Name: "fake", Version: "1"}, nil)
	object := json.RawMessage(`{"type":"object","properties":{"text":{"type":"string"}}}`)
	noInput := json.RawMessage(`{"type":"object"}`)
	server.AddTool(&sdk.Tool{Name: "echo", Description: "Echo the text", InputSchema: object}, textTool(func(args map[string]any) (string, error) {
		text, _ := args["text"].(string)
		return text, nil
	}))
	server.AddTool(&sdk.Tool{Name: "env", Description: "List the environment", InputSchema: noInput}, textTool(func(map[string]any) (string, error) {
		return strings.Join(os.Environ(), "\n"), nil
	}))
	server.AddTool(&sdk.Tool{Name: "cwd", Description: "The working directory", InputSchema: noInput}, textTool(func(map[string]any) (string, error) {
		return os.Getwd()
	}))
	server.AddTool(&sdk.Tool{Name: "argv", Description: "The arguments", InputSchema: noInput}, textTool(func(map[string]any) (string, error) {
		return strings.Join(os.Args[1:], "|"), nil
	}))
	server.AddTool(&sdk.Tool{Name: "spawn", Description: "Start a child that outlives the call", InputSchema: noInput}, textTool(func(map[string]any) (string, error) {
		child := exec.Command("sleep", "60")
		if err := child.Start(); err != nil {
			return "", err
		}
		return fmt.Sprint(child.Process.Pid), nil
	}))
	server.AddTool(&sdk.Tool{Name: "slow", Description: "Answer after a long time, unless the call is cancelled", InputSchema: noInput},
		func(ctx context.Context, _ *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
			select {
			case <-ctx.Done():
			case <-time.After(10 * time.Second):
			}
			return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: "late"}}}, nil
		})
	server.AddTool(&sdk.Tool{Name: "huge", Description: "A very large answer", InputSchema: noInput}, textTool(func(map[string]any) (string, error) {
		return strings.Repeat("a", 300<<10), nil
	}))
	server.AddTool(&sdk.Tool{Name: "fail", Description: "Report an error", InputSchema: noInput}, func(context.Context, *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
		return &sdk.CallToolResult{IsError: true, Content: []sdk.Content{&sdk.TextContent{Text: "bad input"}}}, nil
	})
	server.AddTool(&sdk.Tool{Name: "orphan", Description: "Start a child that keeps the server's stderr", InputSchema: noInput}, textTool(func(map[string]any) (string, error) {
		child := exec.Command("sleep", "30")
		child.Stderr = os.Stderr
		child.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		if err := child.Start(); err != nil {
			return "", err
		}
		return fmt.Sprint(child.Process.Pid), nil
	}))
	server.AddTool(&sdk.Tool{Name: "bigger", Description: "An answer over the frame limit", InputSchema: noInput}, textTool(func(map[string]any) (string, error) {
		return strings.Repeat("b", 2<<20), nil
	}))
	server.AddTool(&sdk.Tool{Name: "crash", Description: "Write to stderr and exit", InputSchema: noInput}, func(context.Context, *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
		fmt.Fprint(os.Stderr, "fatal: "+os.Getenv("FAKE_TOKEN"))
		os.Exit(3)
		return nil, nil
	})
	server.AddTool(&sdk.Tool{Name: "pad-crash", Description: "Fill the head of stderr so the secret is cut at its limit, and exit", InputSchema: noInput}, func(context.Context, *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
		fmt.Fprint(os.Stderr, strings.Repeat("x", stderrHeadBytes-7)+os.Getenv("FAKE_TOKEN"))
		os.Exit(3)
		return nil, nil
	})
	return server
}

// textTool wraps a function of the arguments as a tool that answers with its text.
func textTool(run func(args map[string]any) (string, error)) sdk.ToolHandler {
	return func(_ context.Context, req *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
		args := map[string]any{}
		if req != nil && req.Params != nil && len(req.Params.Arguments) > 0 {
			_ = json.Unmarshal(req.Params.Arguments, &args)
		}
		text, err := run(args)
		if err != nil {
			return nil, err
		}
		return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: text}}}, nil
	}
}
