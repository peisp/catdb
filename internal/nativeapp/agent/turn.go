package agent

import (
	"strings"
	"time"

	s "github.com/egoist/mygo/style"

	"github.com/egoist/mygo/ui"

	"catdb/internal/nativeapp/widgets"
)

// One reply can span several assistant messages interleaved with tool
// results. Keep the header and copy action above the entire reply.
type messageGroup struct {
	messages []AgentMsgView
	reply    bool
}

func (w *AgentPanel) messageGroups() []messageGroup {
	msgs := w.Messages.Get()
	var groups []messageGroup
	for i := 0; i < len(msgs); {
		start := i
		reply := msgs[i].Role == "assistant" || msgs[i].Role == "tool"
		i++
		if reply {
			for i < len(msgs) && (msgs[i].Role == "assistant" || msgs[i].Role == "tool") {
				i++
			}
		}
		groups = append(groups, messageGroup{messages: msgs[start:i], reply: reply})
	}
	return groups
}

func (w *AgentPanel) renderGroup(group messageGroup) {
	if !group.reply {
		w.messageRow(group.messages[0])
		return
	}
	ui.Column().Style(agentAssistant).Children(func() {
		var parts []string
		for _, msg := range group.messages {
			if msg.Role == "assistant" && msg.Text != "" {
				parts = append(parts, msg.Text)
			}
		}
		w.replyLabel(strings.Join(parts, "\n\n"))
		for _, msg := range group.messages {
			w.messageRow(msg)
		}
	})
}

func (w *AgentPanel) hasLiveReply() bool {
	return w.Running.Get() || w.live.Get() != "" || w.thinking.Get() != "" || len(w.ToolSteps.Get()) > 0 || len(w.Results.Get()) > 0 || w.awaitingDecision()
}

func (w *AgentPanel) liveReply() {
	ui.Show(w.hasLiveReply, func() {
		ui.Column().Style(agentAssistant).Children(func() {
			w.replyLabel("")
			ui.Show(func() bool { return len(w.ToolSteps.Get()) > 0 || len(w.Results.Get()) > 0 }, func() {
				ui.Column().Style(widgets.Gap(6)).Children(func() {
					ui.For(w.liveTools, func(st AgentToolStep) string { return st.Id }, w.toolStepRow)
				})
			}, func() {})
			w.liveRow()
		})
	}, func() {})
}

// The divider can move every frame. Keep the transcript at a stable wrapping
// width during a burst so old replies are measured once at the final width.
func transcriptViewport(scroll *ui.ScrollState, body func()) {
	ctx := ui.Current()
	frame := ui.Box().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.Overflow(s.Clip), s.Background(widgets.ColorContent))
	size := frame.Size()
	width := ui.NewSignal(float32(0))
	var cancel func()
	ui.Watch(func() float32 { return size.Get().Width }, func(next, previous float32) {
		if next <= 0 || previous == 0 {
			return
		}
		if cancel == nil {
			width.Set(next)
		} else {
			cancel()
		}
		cancel = ctx.After(90*time.Millisecond, func() {
			width.Set(0)
			cancel = nil
		})
	})
	ui.OnCleanup(func() {
		if cancel != nil {
			cancel()
		}
	})
	frame.Children(func() {
		ui.ScrollView().ScrollbarStyle(agentScrollStyle).FollowEnd().TrackScroll(scroll).
			Style(s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Left(0), s.Width(width),
				s.When(func() bool { return width.Get() == 0 }, s.Width(s.Fill))).Children(body)
	})
}
