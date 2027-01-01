package agent

import (
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"catdb/internal/nativeapp/core"
	"catdb/locales"
)

func TestLiveThinkingAcrossToolCall(t *testing.T) {
	w := NewAgentPanel(&core.App{}, "", "")
	w.Running.Set(true)
	tt := ui.NewTester(w.liveReply, 400, 400)
	w.onThinkingDelta(map[string]any{"text": "first thought"})
	tt.Frame()
	if !tt.HasText("first thought") {
		t.Fatal("active thinking should expand")
	}
	w.onToolStep(map[string]any{"phase": "start", "callId": "tool1", "name": "lookup"})
	tt.Frame()
	if tt.HasText("first thought") || !tt.HasText("lookup") {
		t.Fatal("starting a tool should collapse the preceding thought")
	}
	if err := tt.Click(locales.AgentThoughts()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	thought, ok := tt.Find("first thought")
	tool, found := tt.Find("lookup")
	if !ok || !found || thought.Y >= tool.Y {
		t.Fatal("preceding thought should open above its tool")
	}
	w.onToolStep(map[string]any{"phase": "end", "callId": "tool1"})
	w.onThinkingDelta(map[string]any{"text": "next thought"})
	tt.Frame()
	next, ok := tt.Find("next thought")
	if !ok || next.Y <= tool.Y {
		t.Fatal("next thought should expand below the tool")
	}
	w.onTextDelta(map[string]any{"text": "answer"})
	tt.Frame()
	if tt.HasText("next thought") || !tt.HasText("answer") || !tt.HasText("first thought") {
		t.Fatalf("answer should collapse only the active thought: %v", tt.Texts())
	}
}

func TestTranscriptResizeCoalescesWrapping(t *testing.T) {
	var content ui.Element
	tt := ui.NewTester(func() {
		transcriptViewport(ui.NewScrollState(), func() {
			content = ui.Column().Style(s.Width(s.Fill)).Children(func() {
				for range 80 {
					ui.Text(strings.Repeat("conversation ", 20))
				}
			})
		})
	}, 320, 400)
	tt.Resize(340, 400)
	tt.Frame()
	first := content.LayoutBounds().W
	for width := float32(350); width <= 410; width += 10 {
		tt.Resize(width, 400)
		if got := content.LayoutBounds().W; got != first {
			t.Fatalf("transcript reflowed during drag: %v -> %v", first, got)
		}
	}
	tt.Advance(150 * time.Millisecond)
	if got := content.LayoutBounds().W; got != first+70 {
		t.Fatalf("final transcript width = %v, want %v", got, first+70)
	}
}
