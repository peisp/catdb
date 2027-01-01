package agent

import (
	"strings"
	"testing"

	"catdb/locales"
)

func TestTraceEvents(t *testing.T) {
	events := parseTrace(`{"kind":"request","data":{"req":{"Model":"m","Messages":[{"Role":"tool","ToolResult":{"Content":"one\ntwo"}}]}}}
{"kind":"response","data":{"usage":{"InputTokens":5,"CacheReadTokens":8,"CacheWriteTokens":2,"OutputTokens":4},"durationMs":25}}
{"kind":"approval","data":{"verb":"DROP","approved":false}}
{"kind":"tool","data":{"args":"{\"id\":9007199254740993}","isError":true}}
{"kind":`)
	if len(events) != 5 {
		t.Fatalf("events: %v", events)
	}
	if !strings.Contains(events[0].summary, locales.AgentTraceMessages("1")) || !strings.Contains(traceSections(events[0])[0].body, "one\ntwo") {
		t.Errorf("request: %+v", events[0])
	}
	if events[1].summary != locales.AgentUsage("15", "4")+" · 25 ms" {
		t.Errorf("response: %+v", events[1])
	}
	if !events[2].failed || !strings.Contains(events[2].summary, locales.AgentRejected()) {
		t.Errorf("approval: %+v", events[2])
	}
	if !events[3].failed || !strings.Contains(traceSections(events[3])[0].body, `"id": 9007199254740993`) {
		t.Errorf("tool: %+v", events[3])
	}
	if traceSections(events[4])[0].body != `{"kind":` {
		t.Errorf("partial line: %+v", events[4])
	}
}
