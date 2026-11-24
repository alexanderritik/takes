package cli

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"slices"
	"strings"
)

// The commands as tools for an AI agent, over the Model Context Protocol:
// JSON-RPC messages, one per line, on stdin and stdout. A tool runs the
// command of the same name with --json and answers with exactly the
// document the command prints, so the shapes are the ones in CLI.md.
//
// An agent gets the tools to do its own work: check out, submit, update
// and look. Approving into main and closing a request are the owner's
// decisions; they are offered only with -owner, because takes cannot yet
// tell an agent from the owner.

// runCommand is Main, for the tools. It is set in init because the
// command table, which holds runMCP, is itself read by Main.
var runCommand func(args []string, stdin io.Reader, stdout, stderr io.Writer) int

func init() { runCommand = Main }

// mcpVersions are the protocol versions this server speaks, newest first.
var mcpVersions = []string{"2025-06-18", "2025-03-26", "2024-11-05"}

// tool is one command offered over MCP.
type tool struct {
	name, description string
	args              []string // the properties passed as arguments, in order
	required          []string
	owner             bool // offered only with -owner
}

var tools = []tool{
	{"checkout", "Get a cut's timeline to edit (default: main). Times are whole frames at its rate. Edit the clips, keep base and every clip's id, and pass the whole document to submit. " + startTimes, []string{"cut"}, nil, false},
	{"submit", "Send an edited timeline back as the edit request for a cut (usually your own name). " + startTimes + " Errors: stale_base means check out again; invalid means the timeline was refused, and the message says why.", []string{"cut", "title"}, []string{"cut", "title", "timeline"}, false},
	{"requests", "List the edit requests and whether each can be combined into main.", nil, nil, false},
	{"review", "What a request changes, and any conflict with main. A conflict is reported with can_merge false, not as an error.", []string{"cut"}, []string{"cut"}, false},
	{"update", "Bring a request up to date with main. On a conflict nothing changes: check out main, redo the edit on top of it, and submit to the same cut.", []string{"cut"}, []string{"cut"}, false},
	{"show", "A cut's timeline, with its tracks and length (default: main).", []string{"cut"}, nil, false},
	{"diff", "What changed between two cuts.", []string{"from", "to"}, []string{"from", "to"}, false},
	{"history", "Every change to one clip, newest first, and the request that brought it in.", []string{"clip", "cut"}, []string{"clip"}, false},
	{"log", "Every version, newest first.", nil, nil, false},
	{"approve", "Combine a request into main. Fails with conflict, changing nothing, if it cannot be combined.", []string{"cut"}, []string{"cut"}, true},
	{"close", "Drop a request without combining it.", []string{"cut"}, []string{"cut"}, true},
}

// startTimes is what an agent must know about start: it is easy to get
// wrong, and the result is a gap nobody asked for.
const startTimes = "Each clip's start is the frame it plays at, and it stays there: trimming a clip does not move the clips after it, so a gap opens. " +
	"To close it up (ripple), lower the starts of the clips after it, or remove start from every clip of that track and they will follow each other in the order listed, each keeping the gap it had."

// schema is a tool's input as JSON Schema: every argument is a string, and
// submit's timeline is the object checkout gave.
func (t tool) schema() map[string]any {
	props := map[string]any{}
	for _, a := range t.args {
		props[a] = map[string]any{"type": "string"}
	}
	if t.name == "submit" {
		props["timeline"] = map[string]any{"type": "object", "description": "the document checkout returned, edited"}
	}
	return map[string]any{"type": "object", "properties": props, "required": nonNil(t.required)}
}

func runMCP(c *call) (any, error) {
	if c.json {
		return nil, &failure{code: codeUsage, message: "mcp runs until stdin closes and prints no JSON of its own"}
	}
	fs := flag.NewFlagSet("mcp", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	owner := fs.Bool("owner", false, "also offer approve and close")
	if err := fs.Parse(c.args); err != nil {
		return nil, &failure{code: codeUsage, message: err.Error()}
	}
	var offered []tool
	for _, t := range tools {
		if !t.owner || *owner {
			offered = append(offered, t)
		}
	}
	m := mcpServer{root: c.s.Root, tools: offered, out: c.out}
	in := bufio.NewReader(c.in)
	for {
		line, err := in.ReadBytes('\n')
		if len(bytes.TrimSpace(line)) > 0 {
			m.handle(line)
		}
		if errors.Is(err, io.EOF) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
	}
}

type mcpServer struct {
	root  string
	tools []tool
	out   io.Writer
}

type rpcMessage struct {
	ID     json.RawMessage `json:"id,omitempty"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (m mcpServer) send(id json.RawMessage, result any, rerr *rpcError) {
	msg := map[string]any{"jsonrpc": "2.0", "id": id}
	if rerr != nil {
		msg["error"] = rerr
	} else {
		msg["result"] = result
	}
	data, _ := json.Marshal(msg)
	m.out.Write(append(data, '\n'))
}

func (m mcpServer) handle(line []byte) {
	var msg rpcMessage
	if err := json.Unmarshal(line, &msg); err != nil {
		m.send(json.RawMessage("null"), nil, &rpcError{-32700, "not JSON: " + err.Error()})
		return
	}
	if msg.ID == nil { // a notification, such as notifications/initialized: no answer
		return
	}
	switch msg.Method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		json.Unmarshal(msg.Params, &p)
		version := mcpVersions[0]
		if slices.Contains(mcpVersions, p.ProtocolVersion) {
			version = p.ProtocolVersion
		}
		m.send(msg.ID, map[string]any{
			"protocolVersion": version,
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": "takes", "version": Version},
			"instructions": "Takes keeps the history of a video timeline and lets a person approve edits. " +
				"Check out a timeline, edit it, and submit it to a cut named after you. " +
				"Keep every clip's id, and base as checkout gave it. Times (start, in, out) are whole frames at the timeline's rate. " +
				startTimes + " src must name a file inside the project folder, or be your tool's media ID or URL.",
		}, nil)
	case "ping":
		m.send(msg.ID, map[string]any{}, nil)
	case "tools/list":
		list := []map[string]any{}
		for _, t := range m.tools {
			list = append(list, map[string]any{"name": t.name, "description": t.description, "inputSchema": t.schema()})
		}
		m.send(msg.ID, map[string]any{"tools": list}, nil)
	case "tools/call":
		var p struct {
			Name      string                     `json:"name"`
			Arguments map[string]json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(msg.Params, &p); err != nil {
			m.send(msg.ID, nil, &rpcError{-32602, "bad arguments: " + err.Error()})
			return
		}
		i := slices.IndexFunc(m.tools, func(t tool) bool { return t.name == p.Name })
		if i < 0 {
			m.send(msg.ID, nil, &rpcError{-32602, "no tool " + p.Name})
			return
		}
		m.send(msg.ID, m.call(m.tools[i], p.Arguments), nil)
	default:
		m.send(msg.ID, nil, &rpcError{-32601, "no method " + msg.Method})
	}
}

// call runs the tool's command and answers with what it printed. A command
// that fails answers with its error document and isError.
func (m mcpServer) call(t tool, given map[string]json.RawMessage) map[string]any {
	args := []string{"-C", m.root, "--json", t.name, "--"}
	for _, a := range t.args {
		var v string
		if raw, ok := given[a]; ok && json.Unmarshal(raw, &v) == nil && v != "" {
			args = append(args, v)
		} else if slices.Contains(t.required, a) {
			return toolError("usage", a+" is required")
		} else {
			break // the rest are optional too
		}
	}
	var stdin io.Reader = strings.NewReader("")
	if t.name == "submit" {
		stdin = bytes.NewReader(given["timeline"])
	}
	var out, errs bytes.Buffer
	exit := runCommand(args, stdin, &out, &errs)
	var doc map[string]any
	json.Unmarshal(out.Bytes(), &doc)
	return map[string]any{
		"content":           []map[string]any{{"type": "text", "text": out.String()}},
		"structuredContent": doc,
		"isError":           exit != exitOK,
	}
}

func toolError(code, message string) map[string]any {
	doc := errorDoc{errorBody{Code: code, Message: message}}
	data, _ := json.Marshal(doc)
	return map[string]any{
		"content":           []map[string]any{{"type": "text", "text": string(data)}},
		"structuredContent": doc,
		"isError":           true,
	}
}
