package serving_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"testing"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/subsystems"
	"ofam.dev/matomeru/subsystems/serving"
	"ofam.dev/matomeru/subsystems/values"
)

type response struct {
	ID     json.RawMessage `json:"id"`
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func testServer(t *testing.T) (*subsystems.Prototype, *httptest.Server) {
	t.Helper()
	store, err := data.Open(filepath.Join(t.TempDir(), "mtm.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	proto := subsystems.NewPrototype(store, nil)
	server := httptest.NewServer(proto.Serving().Handler())
	t.Cleanup(server.Close)
	return proto, server
}

func rpc(t *testing.T, server *httptest.Server, payload any) response {
	t.Helper()
	body, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	httpResponse, err := server.Client().Post(server.URL+"/mcp", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer httpResponse.Body.Close()
	if httpResponse.StatusCode != http.StatusOK {
		t.Fatalf("HTTP status %s", httpResponse.Status)
	}
	var res response
	if err := json.NewDecoder(httpResponse.Body).Decode(&res); err != nil {
		t.Fatal(err)
	}
	return res
}

func rpcRequest(method string, params values.Map) values.Map {
	return values.Map{"jsonrpc": "2.0", "id": "integration", "method": method, "params": params}
}

func tools(t *testing.T, server *httptest.Server) map[string]values.Map {
	t.Helper()
	reply := rpc(t, server, rpcRequest("tools/list", nil))
	var result struct {
		Tools []struct {
			Name        string     `json:"name"`
			InputSchema values.Map `json:"inputSchema"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(reply.Result, &result); err != nil || reply.Error != nil {
		t.Fatalf("tools/list: %s, %v, %+v", reply.Result, err, reply.Error)
	}
	out := make(map[string]values.Map, len(result.Tools))
	for _, tool := range result.Tools {
		out[tool.Name] = tool.InputSchema
	}
	if len(out) != len(result.Tools) {
		t.Error("tools/list contains duplicate tool names")
	}
	return out
}

func invoke(t *testing.T, server *httptest.Server, name string, args values.Map) values.Map {
	t.Helper()
	return invokeWithContext(t, server, name, args, nil)
}

func invokeWithContext(t *testing.T, server *httptest.Server, name string, args values.Map, context any) values.Map {
	t.Helper()
	reply := rpc(t, server, rpcRequest("tools/call", values.Map{"name": name, "arguments": args, "context": context}))
	if string(reply.ID) != `"integration"` || reply.Error != nil {
		t.Fatalf("tools/call %s response: %+v", name, reply)
	}
	var result struct {
		Structured values.Map `json:"structuredContent"`
		IsError    bool       `json:"isError"`
	}
	if err := json.Unmarshal(reply.Result, &result); err != nil || result.IsError {
		t.Fatalf("tools/call %s: %s (%v)", name, reply.Result, err)
	}
	return result.Structured
}

func TestToolsShareLiveCatalogAndActions(t *testing.T) {
	proto, server := testServer(t)
	const name = "task.testRename"
	spec := values.VerbSpec{
		ID: name, Params: []values.ParamSpec{
			{Name: "value", Type: "string", Required: true},
			{Name: "contextRef", Type: "string", Description: "An ordinary verb parameter"},
		},
		ComposedOf: []values.StepSpec{{Verb: "record.set", Args: values.Args{"field": "title"}}},
	}
	if _, err := proto.Catalog().Open().RegisterVerb(spec); err != nil {
		t.Fatal(err)
	}
	listed := tools(t, server)
	want := proto.Catalog().Open().AllVerbs()
	if len(listed) != len(want) {
		t.Errorf("tools/list exposes %d names, catalog has %d verbs", len(listed), len(want))
	}
	for _, verb := range want {
		if _, ok := listed[verb.ID]; !ok {
			t.Errorf("catalog verb %q was omitted", verb.ID)
		}
	}
	if required := listed[name]["required"]; !slices.Equal(required.([]any), []any{"value"}) {
		t.Errorf("runtime verb schema did not preserve required parameters: %v", required)
	}
	created := invoke(t, server, "records.create", values.Map{"kind": "task", "fields": values.Map{"title": "Before MCP"}})
	rec := resultRecord(t, created)
	args := values.Map{"contextRef": "ordinary input", "value": "Renamed through MCP"}
	invokeWithContext(t, server, name, args, rec["ref"])
	invoke(t, server, "record.star", values.Map{"contextRef": rec["ref"]})
	checkSQLiteRecord(t, proto, rec)
}

func resultRecord(t *testing.T, result values.Map) values.Map {
	t.Helper()
	record, ok := result["result"].(values.Map)
	if !ok || record["ref"] == nil {
		t.Fatalf("missing returned record: %+v", result)
	}
	return record
}

func checkSQLiteRecord(t *testing.T, proto *subsystems.Prototype, record values.Map) {
	t.Helper()
	ref, ok := values.Args(record).Ref("ref")
	if !ok {
		t.Fatalf("returned record has invalid ref: %+v", record)
	}
	stored, err := proto.Records().Load(ref)
	if err != nil || stored.Title() != "Renamed through MCP" || stored.Field("starStatus").DisplayText() != "starred" {
		t.Fatalf("catalog action did not update SQLite: %q %q %v", stored.Title(), stored.Field("starStatus").DisplayText(), err)
	}
}

func TestToolsProjectRecordsAndRegistry(t *testing.T) {
	proto, server := testServer(t)
	record, err := proto.Records().Create("task", values.Map{"title": "Inspect me"})
	if err != nil {
		t.Fatal(err)
	}
	loaded := resultRecord(t, invoke(t, server, "records.load", values.Map{"ref": record.Ref().String()}))
	if loaded["title"] != record.Title() {
		t.Errorf("records.load result = %+v", loaded)
	}
	query := values.Map{"kind": "task", "page": values.Map{"number": 1, "maxSize": 2}}
	assertToolPage(t, invoke(t, server, "records.query", query), record.Title())
	assertToolPage(t, invoke(t, server, "registry.page", values.Map{"kind": "task", "size": 2}), record.Title())

	result := invoke(t, server, "registry.kinds", nil)["result"].([]any)
	if !slices.Contains(result, any("task")) || !slices.Contains(result, any("ui.page")) {
		t.Errorf("registry.kinds omitted a live noun: %v", result)
	}
}

func assertToolPage(t *testing.T, result values.Map, title string) {
	t.Helper()
	page, ok := result["result"].(values.Map)
	if !ok || page["size"] != float64(2) || page["total"] != float64(1) {
		t.Fatalf("unexpected projected page: %+v", result)
	}
	items := page["items"].([]any)
	if len(items) != 1 || items[0].(values.Map)["title"] != title {
		t.Errorf("paged result items = %v, want only %q", items, title)
	}
}

func TestJSONRPCMessagesAndNotifications(t *testing.T) {
	proto, server := testServer(t)
	unknown := rpc(t, server, rpcRequest("absent", nil))
	if unknown.Error == nil || unknown.Error.Code != -32601 {
		t.Errorf("unknown method response: %+v", unknown)
	}
	method := rpc(t, server, rpcRequest("tools/call", values.Map{"name": "absent.tool"}))
	if method.Error == nil || method.Error.Code != -32602 {
		t.Errorf("unknown tool response: %+v", method)
	}
	body := proto.Serving().HandleJSON([]byte(`[{"jsonrpc":"2.0","method":"notifications/initialized"},!`))
	var malformed response
	if err := json.Unmarshal(body, &malformed); err != nil || malformed.Error == nil || malformed.Error.Code != -32700 {
		t.Errorf("invalid JSON response: %s", body)
	}
	body = proto.Serving().HandleJSON([]byte(`{"jsonrpc":"2.0","method":"notifications/initialized"}`))
	if len(body) != 0 {
		t.Errorf("notification generated a JSON-RPC reply: %s", body)
	}
}

// TestNamedServing registers a prototype's Serving under DefaultKey and reads
// it back through the package shorthand; before that the shorthand reports
// the missing instance instead of serving nothing.
func TestNamedServing(t *testing.T) {
	ping := []byte(`{"jsonrpc":"2.0","id":1,"method":"ping"}`)
	if _, err := serving.HandleJSON(ping); err == nil {
		t.Fatal("HandleJSON with no default instance: want an error")
	}
	proto, _ := testServer(t)
	serving.Register(serving.DefaultKey, proto.Serving())
	t.Cleanup(func() { serving.Remove(serving.DefaultKey) })

	if got, ok := serving.Get(""); !ok || got != proto.Serving() || !slices.Contains(serving.Keys(), serving.DefaultKey) {
		t.Fatalf("Get/Keys do not answer the registered instance: keys=%v", serving.Keys())
	}
	body, err := serving.HandleJSON(ping)
	if err != nil || !bytes.Equal(body, proto.Serving().HandleJSON(ping)) {
		t.Fatalf("shorthand HandleJSON = %s, %v", body, err)
	}
	if handler, err := serving.Handler(); err != nil || handler == nil {
		t.Fatalf("shorthand Handler = %v, %v", handler, err)
	}
	if !serving.Remove(serving.DefaultKey) || serving.Remove(serving.DefaultKey) {
		t.Fatal("Remove did not drop the default instance exactly once")
	}
}
