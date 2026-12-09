package nativeapp

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"catdb/bridge"
	"catdb/internal/llm"
	"catdb/internal/llmconfig"
	"catdb/internal/services"
	"catdb/internal/storage"
)

var (
	agentHeader = s.Of(s.Height(52), s.NoShrink(true), s.Padding(0, 16), s.Gap(10), s.Align(s.Center),
		s.Background(colorChrome), s.BorderWidth(0, 0, 1, 0), s.BorderColor(colorSeparator))
	agentBar = s.Of(s.Height(38), s.NoShrink(true), s.Padding(0, 16), s.Gap(8), s.Align(s.Center),
		s.Background(colorContent), s.BorderWidth(0, 0, 1, 0), s.BorderColor(colorSeparator))
	agentBody      = s.Of(s.Grow(1), s.MinHeight(0), s.Padding(16), s.Gap(10), s.Background(colorContent))
	agentRole      = s.Of(s.FontSize(10), s.FontWeight(s.Semibold), s.TextColor(colorTextSecondary))
	agentText      = s.Of(s.FontSize(13), s.TextColor(colorTextPrimary), s.LineHeight(1.45))
	agentMono      = s.Of(s.FontSize(11), s.Font("monospace"), s.TextColor(colorTextSecondary), s.LineHeight(1.4))
	agentCardStyle = s.Of(s.Gap(8), s.Padding(12), s.Radius(8), s.BorderWidth(1), s.BorderColor(colorSeparator),
		s.Background(colorChrome))
	agentCardTitle = s.Of(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(colorTextPrimary))
	agentComposer  = s.Of(s.NoShrink(true), s.Padding(12, 16), s.Gap(8), s.Align(s.End),
		s.Background(colorChrome), s.BorderWidth(1, 0, 0, 0), s.BorderColor(colorSeparator))
	agentStatusBar = s.Of(s.Height(24), s.NoShrink(true), s.Padding(0, 16), s.Gap(8), s.Align(s.Center),
		s.Background(colorChrome), s.BorderWidth(1, 0, 0, 0), s.BorderColor(colorSeparator))
	agentMsgBody = s.Of(s.Gap(4), s.Padding(10, 12), s.Radius(8), s.Width(s.Fill))
)

// agentMsgView is one message parsed from storage.AgentMessage.Content.
type agentMsgView struct {
	id       string
	role     string
	text     string
	thinking string
	tools    []string
	result   string
	notice   string
	count    int
}

type agentCard struct {
	id         string
	kind       string // approval | plan
	sql        string
	class      string
	verb       string
	warning    string
	explain    string
	goal       string
	statements []string
	impact     string
}

type agentResult struct {
	id        string
	callID    string
	columns   []string
	rows      [][]any
	truncated bool
}

type agentRow struct {
	index int
	cells []any
}

type agentContent struct {
	Text      string `json:"text"`
	Thinking  string `json:"thinking"`
	ToolCalls []struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"toolCalls"`
	Result *struct {
		CallID  string `json:"callId"`
		Content string `json:"content"`
		IsError bool   `json:"isError"`
	} `json:"result"`
	Notice string `json:"notice"`
	Count  int    `json:"count"`
}

// agentWindow is the native AI assistant: sessions, messages, streaming
// deltas, approvals, plans and the task transaction bar.
type agentWindow struct {
	app      *App
	win      *mygo.Window
	ctx      *ui.Context
	connID   string
	connName string

	sessions    *ui.Signal[[]storage.AgentSession]
	names       *ui.Signal[[]string]
	sessionName *ui.Signal[string]
	currentID   *ui.Signal[string]
	mode        *ui.Signal[int]
	messages    *ui.Signal[[]agentMsgView]
	cards       *ui.Signal[[]agentCard]
	txStmts     *ui.Signal[[]string]
	results     *ui.Signal[[]agentResult]
	live        *ui.Signal[string]
	thinking    *ui.Signal[string]
	composer    *ui.Signal[string]
	running     *ui.Signal[bool]
	status      *ui.Signal[string]
	tokens      *ui.Signal[string]

	setupOpen     *ui.Signal[bool]
	ready         *ui.Signal[bool]
	providers     []llmconfig.ProviderConfig
	providerID    string
	providerModel string
	hasKey        bool
	hasSaved      bool

	provType  *ui.Signal[int]
	provName  *ui.Signal[string]
	provBase  *ui.Signal[string]
	provModel *ui.Signal[string]
	provKey   *ui.Signal[string]

	rename    *ui.Signal[*storage.AgentSession]
	remove    *ui.Signal[*storage.AgentSession]
	modelEdit *ui.Signal[*storage.AgentSession]
	modelName *ui.Signal[string]
	bottom    ui.Element

	unsub []func()
}

func (a *App) openAgent() {
	conn, ok := a.m.selected()
	if !ok {
		a.toast(bridge.Tr("agent.needConn"))
		return
	}
	if a.agent != nil {
		a.agent.win.Show()
		a.agent.win.Focus()
		return
	}
	w := newAgentWindow(a, conn.ID, conn.Name)
	a.agent = w
	w.open()
}

func newAgentWindow(a *App, connID, connName string) *agentWindow {
	w := &agentWindow{
		app: a, connID: connID, connName: connName,
		sessions: ui.NewSignalFunc[[]storage.AgentSession](nil, func(a, b []storage.AgentSession) bool {
			return len(a) == len(b)
		}),
		names: ui.NewSignalFunc[[]string](nil, func(a, b []string) bool {
			return len(a) == len(b)
		}),
		sessionName: ui.NewSignal(""),
		currentID:   ui.NewSignal(""),
		mode:        ui.NewSignal(0),
		messages: ui.NewSignalFunc[[]agentMsgView](nil, func(a, b []agentMsgView) bool {
			return len(a) == len(b)
		}),
		cards: ui.NewSignalFunc[[]agentCard](nil, func(a, b []agentCard) bool {
			return len(a) == len(b)
		}),
		txStmts: ui.NewSignalFunc[[]string](nil, func(a, b []string) bool {
			return reflect.DeepEqual(a, b)
		}),
		results: ui.NewSignalFunc[[]agentResult](nil, func(a, b []agentResult) bool {
			return len(a) == len(b)
		}),
		live:      ui.NewSignal(""),
		thinking:  ui.NewSignal(""),
		composer:  ui.NewSignal(""),
		running:   ui.NewSignal(false),
		status:    ui.NewSignal(""),
		tokens:    ui.NewSignal(""),
		setupOpen: ui.NewSignal(false),
		ready:     ui.NewSignal(false),
		provType:  ui.NewSignal(0),
		provName:  ui.NewSignal(""),
		provBase:  ui.NewSignal(""),
		provModel: ui.NewSignal(""),
		provKey:   ui.NewSignal(""),
		rename:    ui.NewSignal[*storage.AgentSession](nil),
		remove:    ui.NewSignal[*storage.AgentSession](nil),
		modelEdit: ui.NewSignal[*storage.AgentSession](nil),
		modelName: ui.NewSignal(""),
	}
	w.loadProviders()
	w.loadSessions("")
	w.loadMessages()
	return w
}

func (w *agentWindow) open() {
	w.win = mygo.NewWindow(mygo.WindowOptions{
		Title:     bridge.Tr("agent.title"),
		Width:     920,
		Height:    740,
		MinWidth:  720,
		MinHeight: 520,
		Parent:    bridge.MainWindow(),
		StateKey:  "agent-panel",
		Content:   ui.View(w.view),
	})
	w.win.OnClosed(func() {
		w.unsubscribe()
		w.app.agent = nil
		w.app.agentCtx = nil
	})
}

func (w *agentWindow) view() {
	c := ui.Current()
	w.ctx = c
	w.app.agentCtx = c
	w.app.paintThemeOn(c, bridge.CurrentTheme())
	c.Root().Style(s.Background(colorContent))
	w.subscribe()

	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Direction(s.Vertical)).Children(func() {
		w.header()
		w.setupCard()
		w.sessionBar()
		ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill), s.Background(colorContent)).Children(func() {
			ui.Column().Style(agentBody).Children(func() {
				ui.For(w.messages, func(m agentMsgView) string { return m.id }, w.messageRow)
				ui.For(w.results, func(r agentResult) string { return r.id }, w.resultRow)
				w.liveRow()
				w.bottom = ui.Box()
				ui.Show(func() bool {
					return len(w.messages.Get()) == 0 && !w.running.Get()
				}, func() {
					ui.Text(bridge.Tr("agent.noMessages")).Style(welcomeHint)
				}, func() {})
			})
		})
		w.cardsArea()
		w.txBar()
		w.composerBar()
		w.statusBar()
	})
	ui.Shortcut(ui.Cmd, ui.KeyEnter, w.send)
	w.sessionDialogs()
}

var agentMarkdown markdown.Options

func (w *agentWindow) header() {
	ui.Row().Style(agentHeader).Children(func() {
		ui.Column().Style(s.Gap(1)).Children(func() {
			ui.Text(bridge.Tr("agent.title")).Style(s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(colorTextPrimary))
			ui.Text(w.connName).Style(s.FontSize(11), s.TextColor(colorTextSecondary), s.NoWrap(true))
		})
		ui.Box().Style(s.Grow(1))
		seg := ui.Segmented(w.mode, bridge.Tr("agent.mode.ask"), bridge.Tr("agent.mode.agent"))
		seg.Style(s.Background(colorHoverFill), s.BorderColor(colorSeparator))
		for i := 0; i < 2; i++ {
			seg.Choice(i).Style(s.Checked(s.Background(colorContent), s.TextColor(colorTextPrimary),
				s.BorderWidth(1), s.BorderColor(colorSeparator)))
		}
		seg.OnChange(func() {
			id := w.currentID.Peek()
			if id == "" || w.app.deps.Agent == nil {
				return
			}
			mode := "ask"
			if w.mode.Peek() == 1 {
				mode = "agent"
			}
			if err := w.app.deps.Agent.SetMode(context.Background(), id, mode); err != nil {
				w.status.Set(err.Error())
			}
		})
		ui.Box().Style(iconButton).Role(ui.RoleButton).Focusable().Label(bridge.Tr("agent.provider")).
			Tooltip(bridge.Tr("agent.provider")).OnClick(func() { w.setupOpen.Set(!w.setupOpen.Peek()) }).Children(func() {
			ui.Icon(icons.settings).Style(s.Width(14), s.Height(14))
		})
		ui.Button(bridge.Tr("agent.newChat")).Style(s.Height(26), s.FontSize(12)).OnClick(w.newSession)
	})
}

func (w *agentWindow) setupCard() {
	ui.Show(func() bool { return w.setupOpen.Get() }, func() {
		ui.Column().Style(s.Padding(12, 16), s.Gap(8), s.Background(colorChrome),
			s.BorderWidth(0, 0, 1, 0), s.BorderColor(colorSeparator)).Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text(bridge.Tr("agent.provider")).Style(agentCardTitle)
				ui.Box().Style(s.Grow(1))
				ui.Show(func() bool { return w.hasSaved }, func() {
					ui.Text(bridge.Tr("agent.providerSavedKey")).Style(agentKeyHint)
				}, func() {})
			})
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text(bridge.Tr("agent.providerType")).Style(agentFormLabel)
				seg := ui.Segmented(w.provType, "Anthropic", "OpenAI-compatible")
				seg.Style(s.Background(colorHoverFill), s.BorderColor(colorSeparator))
				for i := 0; i < 2; i++ {
					seg.Choice(i).Style(s.Checked(s.Background(colorContent), s.TextColor(colorTextPrimary),
						s.BorderWidth(1), s.BorderColor(colorSeparator)))
				}
				ui.Text(bridge.Tr("agent.providerName")).Style(agentFormLabel)
				ui.TextInput(w.provName).Style(s.Width(160))
			})
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text(bridge.Tr("agent.providerBase")).Style(agentFormLabel)
				ui.TextInput(w.provBase).Placeholder("https://api.openai.com/v1").Style(s.Grow(1))
			})
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text(bridge.Tr("agent.providerModel")).Style(agentFormLabel)
				ui.TextInput(w.provModel).Placeholder("gpt-4o-mini / claude-3-5-sonnet-latest").Style(s.Width(280))
				ui.Text(bridge.Tr("agent.providerKey")).Style(agentFormLabel)
				ui.TextInput(w.provKey).Password(true).Placeholder(bridge.Tr("agent.providerKeyHint")).Style(s.Grow(1))
			})
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text(bridge.Tr("agent.providerHint")).Style(agentKeyHint)
				ui.Box().Style(s.Grow(1))
				ui.Button(bridge.Tr("agent.test")).OnClick(w.testProvider)
				ui.PrimaryButton(bridge.Tr("agent.save")).OnClick(w.saveProvider)
			})
		})
	}, func() {})
}

func agentFormRow(label string, input ui.Element) {
	_ = label
	_ = input
}

func (w *agentWindow) sessionBar() {
	ui.Row().Style(agentBar).Children(func() {
		ui.Show(func() bool { return len(w.sessions.Get()) == 0 }, func() {
			ui.Text(bridge.Tr("agent.noSessions")).Style(welcomeHint)
			ui.Box().Style(s.Grow(1))
			ui.Button(bridge.Tr("agent.newChat")).OnClick(w.newSession)
		}, func() {
			ui.Select(w.sessionName, w.names).Style(s.Width(240)).OnChange(w.selectSession)
			ui.Box().Style(iconButton).Role(ui.RoleButton).Focusable().Label(bridge.Tr("agent.rename")).
				Tooltip(bridge.Tr("agent.rename")).Disabled(func() bool { return w.currentID.Get() == "" }).
				OnClick(func() {
					if sess := w.currentSession(); sess != nil {
						w.rename.Set(sess)
					}
				}).Children(func() { ui.Icon(icons.pencil).Style(s.Width(13), s.Height(13)) })
			ui.Box().Style(iconButton).Role(ui.RoleButton).Focusable().Label(bridge.Tr("agent.deleteSession")).
				Tooltip(bridge.Tr("agent.deleteSession")).Disabled(func() bool { return w.currentID.Get() == "" }).
				OnClick(func() {
					if sess := w.currentSession(); sess != nil {
						w.remove.Set(sess)
					}
				}).Children(func() { ui.Icon(icons.trash).Style(s.Width(13), s.Height(13)) })
			ui.Box().Style(s.Grow(1))
			ui.Box().Style(viewBtn).Disabled(func() bool { return w.currentID.Get() == "" }).
				OnClick(func() {
					if sess := w.currentSession(); sess != nil {
						w.modelEdit.Set(sess)
					}
				}).Children(func() {
				ui.Text(func() string {
					if name := w.modelName.Get(); name != "" {
						return name
					}
					return bridge.Tr("agent.model")
				}).Style(s.NoWrap(true), s.MaxWidth(200))
			})
			ui.Button(bridge.Tr("agent.newChat")).OnClick(w.newSession)
		})
	})
}

func (w *agentWindow) messageRow(m agentMsgView) {
	bg := colorChrome
	role := bridge.Tr("agent.role")
	switch m.role {
	case "user":
		bg, role = colorAccentSoft, bridge.Tr("agent.you")
	case "assistant":
		role = bridge.Tr("agent.assistant")
	case "tool":
		role = bridge.Tr("agent.tool")
	case "notice":
		role = bridge.Tr("agent.notice")
	}
	ui.Column().Style(agentMsgBody, s.Background(bg)).Children(func() {
		ui.Text(role).Style(agentRole)
		if m.thinking != "" {
			ui.Text(m.thinking).Style(s.FontSize(11), s.TextColor(colorTextTertiary), s.LineHeight(1.4))
		}
		if m.text != "" {
			if m.role == "assistant" {
				markdown.View(m.text, &agentMarkdown)
			} else {
				ui.Text(m.text).Style(agentText).Selectable()
			}
		}
		for _, name := range m.tools {
			ui.Text("→ " + name).Style(agentMono)
		}
		if m.result != "" {
			ui.Text(truncateText(m.result, 6000)).Style(agentMono).Selectable()
		}
		if m.notice != "" {
			ui.Text(tr(m.notice, "n", fmt.Sprint(m.count))).Style(s.FontSize(11), s.TextColor(colorTextSecondary))
		}
	})
}

func (w *agentWindow) liveRow() {
	ui.Show(func() bool { return w.running.Get() || w.live.Get() != "" }, func() {
		ui.Column().Style(agentMsgBody, s.Background(colorChrome)).Children(func() {
			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				ui.Text(bridge.Tr("agent.assistant")).Style(agentRole)
				ui.Show(func() bool { return w.running.Get() }, func() {
					ui.Spinner().Style(s.Width(10), s.Height(10))
				}, func() {})
			})
			ui.Show(func() bool { return w.thinking.Get() != "" }, func() {
				ui.Text(func() string { return w.thinking.Get() }).Style(s.FontSize(11), s.TextColor(colorTextTertiary))
			}, func() {})
			ui.Show(func() bool { return w.live.Get() == "" }, func() {
				ui.Text(bridge.Tr("agent.thinking")).Style(agentText)
			}, func() {
				markdown.Stream(w.live, func() bool { return !w.running.Get() }, &agentMarkdown)
			})
		})
	}, func() {})
}

func (w *agentWindow) cardsArea() {
	ui.Show(func() bool { return len(w.cards.Get()) > 0 }, func() {
		ui.ScrollView().Style(s.MaxHeight(240), s.NoShrink(true), s.Padding(8, 16), s.Background(colorContent)).Children(func() {
			ui.Column().Style(s.Gap(8)).Children(func() {
				ui.For(w.cards, func(c agentCard) string { return c.id }, w.cardRow)
			})
		})
	}, func() {})
}

func (w *agentWindow) cardRow(c agentCard) {
	ui.Column().Style(agentCardStyle).Children(func() {
		if c.kind == "plan" {
			ui.Text(bridge.Tr("agent.plan")).Style(agentCardTitle)
			ui.Text(c.goal).Style(agentText).Selectable()
			for _, stmt := range c.statements {
				ui.Text(stmt).Style(agentMono).Selectable()
			}
			if c.impact != "" {
				ui.Text(c.impact).Style(s.FontSize(11), s.TextColor(colorTextSecondary))
			}
			ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
				ui.Button(bridge.Tr("agent.reject")).OnClick(func() { w.decide(c, false, "") })
				ui.PrimaryButton(bridge.Tr("agent.approvePlan")).OnClick(func() { w.decide(c, true, "once") })
			})
			return
		}
		ui.Text(bridge.Tr("agent.approval")).Style(agentCardTitle)
		ui.Text(c.sql).Style(agentMono, s.TextColor(colorTextPrimary)).Selectable()
		ui.Text(c.class+" · "+c.verb).Style(s.FontSize(11), s.TextColor(colorTextSecondary))
		if c.warning != "" {
			ui.Text(c.warning).Style(s.FontSize(11), s.TextColor(colorDanger), s.LineHeight(1.35))
		}
		if c.explain != "" {
			ui.Text(c.explain).Style(agentMono).Selectable()
		}
		ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
			ui.Button(bridge.Tr("agent.reject")).OnClick(func() { w.decide(c, false, "") })
			if c.verb != "" {
				ui.Button(tr("agent.approveVerb", "verb", c.verb)).OnClick(func() { w.decide(c, true, "task-verb") })
			}
			ui.PrimaryButton(bridge.Tr("agent.approveOnce")).OnClick(func() { w.decide(c, true, "once") })
		})
	})
}

func (w *agentWindow) txBar() {
	ui.Show(func() bool { return len(w.txStmts.Get()) > 0 }, func() {
		ui.Row().Style(s.Padding(8, 16), s.Gap(8), s.Align(s.Center), s.Background(colorAccentSoft)).Children(func() {
			ui.Text(func() string { return tr("agent.txPending", "n", fmt.Sprint(len(w.txStmts.Get()))) }).Style(agentText)
			ui.Box().Style(s.Grow(1))
			ui.Button(bridge.Tr("agent.rollback")).OnClick(func() { w.tx(false) })
			ui.PrimaryButton(bridge.Tr("agent.commit")).OnClick(func() { w.tx(true) })
		})
	}, func() {})
}

func (w *agentWindow) composerBar() {
	ui.Row().Style(agentComposer).Children(func() {
		ui.TextArea(w.composer).Lines(2, 5).Style(s.Grow(1), s.MinHeight(56))
		ui.Column().Style(s.Gap(6), s.Justify(s.End)).Children(func() {
			ui.PrimaryButton(bridge.Tr("agent.send")).Disabled(func() bool {
				return w.running.Get() || strings.TrimSpace(w.composer.Get()) == "" || !w.ready.Get()
			}).OnClick(w.send)
			ui.Show(func() bool { return w.running.Get() }, func() {
				ui.Button(bridge.Tr("agent.cancel")).OnClick(w.cancel)
			}, func() {})
		})
	})
}

func (w *agentWindow) statusBar() {
	ui.Row().Style(agentStatusBar).Children(func() {
		ui.Text(func() string { return w.status.Get() }).Style(s.FontSize(11), s.TextColor(colorTextSecondary), s.NoWrap(true))
		ui.Box().Style(s.Grow(1))
		ui.Text(func() string { return w.tokens.Get() }).Style(s.FontSize(11), s.TextColor(colorTextTertiary), s.NoWrap(true))
	})
}

var (
	agentFormLabel = s.Of(s.Width(78), s.FontSize(12), s.TextColor(colorTextSecondary), s.NoWrap(true))
	agentKeyHint   = s.Of(s.FontSize(11), s.TextColor(colorTextTertiary), s.NoWrap(true))
)

// --- data -------------------------------------------------------------------

func (w *agentWindow) loadProviders() {
	if w.app.deps.AgentSettings == nil {
		w.setupOpen.Set(true)
		return
	}
	ctx := context.Background()
	providers, err := w.app.deps.AgentSettings.ListProviders(ctx)
	if err != nil {
		w.status.Set(err.Error())
	}
	w.providers = providers
	def, _ := w.app.deps.AgentSettings.GetDefaults(ctx)
	w.providerID, w.providerModel = def.ProviderID, def.Model
	if w.providerID == "" && len(providers) > 0 {
		w.providerID, w.providerModel = providers[0].ID, providers[0].DefaultModel
	}
	var cur *llmconfig.ProviderConfig
	for i := range w.providers {
		if w.providers[i].ID == w.providerID {
			cur = &w.providers[i]
			break
		}
	}
	if cur != nil {
		w.hasSaved = true
		w.provName.Set(cur.Name)
		w.provBase.Set(cur.BaseURL)
		w.provModel.Set(w.providerModel)
		if cur.Type == llmconfig.TypeOpenAICompat {
			w.provType.Set(1)
		}
		if key, err := w.app.deps.AgentSettings.HasProviderKey(ctx, cur.ID); err == nil {
			w.hasKey = key
		}
	}
	w.ready.Set(w.providerID != "" && w.providerModel != "" && w.hasKey)
	w.setupOpen.Set(!w.ready.Peek())
}

func (w *agentWindow) loadSessions(selectID string) {
	if w.app.deps.Agent == nil {
		return
	}
	sessions, err := w.app.deps.Agent.ListSessions(context.Background(), w.connID)
	if err != nil {
		w.status.Set(err.Error())
		return
	}
	w.sessions.Set(sessions)
	labels := w.buildLabels(sessions)
	w.names.Set(labels)
	target := selectID
	if target == "" && len(sessions) > 0 {
		target = sessions[0].ID
	}
	w.currentID.Set(target)
	if target != "" {
		w.sessionName.Set(w.labelOf(target))
		for _, sess := range sessions {
			if sess.ID == target {
				if sess.Mode == "agent" {
					w.mode.Set(1)
				} else {
					w.mode.Set(0)
				}
				break
			}
		}
	} else {
		w.sessionName.Set("")
	}
	w.updateModelName()
}

func (w *agentWindow) updateModelName() {
	if sess := w.currentSession(); sess != nil {
		w.modelName.Set(sess.Model)
		return
	}
	w.modelName.Set("")
}

func (w *agentWindow) buildLabels(sessions []storage.AgentSession) []string {
	out := make([]string, 0, len(sessions))
	seen := map[string]bool{}
	for _, sess := range sessions {
		title := sess.Title
		if title == "" {
			title = bridge.Tr("agent.untitled")
		}
		if sess.Mode == "agent" {
			title += " · Agent"
		}
		label := title
		if seen[label] {
			label += " · " + shortID(sess.ID)
		}
		seen[label] = true
		out = append(out, label)
	}
	return out
}

func shortID(id string) string {
	if len(id) > 6 {
		return id[:6]
	}
	return id
}

func (w *agentWindow) labelOf(sessID string) string {
	for i, sess := range w.sessions.Peek() {
		if sess.ID == sessID {
			names := w.names.Peek()
			if i < len(names) {
				return names[i]
			}
		}
	}
	return ""
}

func (w *agentWindow) selectSession() {
	label := w.sessionName.Peek()
	for i, sess := range w.sessions.Peek() {
		names := w.names.Peek()
		if i < len(names) && names[i] == label {
			w.currentID.Set(sess.ID)
			w.live.Set("")
			w.thinking.Set("")
			w.cards.Set(nil)
			w.txStmts.Set(nil)
			w.results.Set(nil)
			w.updateModelName()
			w.loadMessages()
			if sess.Mode == "agent" {
				w.mode.Set(1)
			} else {
				w.mode.Set(0)
			}
			return
		}
	}
}

func (w *agentWindow) loadMessages() {
	id := w.currentID.Peek()
	if id == "" || w.app.deps.Agent == nil {
		w.messages.Set(nil)
		return
	}
	msgs, err := w.app.deps.Agent.GetMessages(context.Background(), id)
	if err != nil {
		w.status.Set(err.Error())
		return
	}
	views := make([]agentMsgView, 0, len(msgs))
	for _, m := range msgs {
		views = append(views, parseAgentMessage(m))
	}
	w.messages.Set(views)
	w.scrollBottom()
}

func parseAgentMessage(m storage.AgentMessage) agentMsgView {
	v := agentMsgView{id: m.ID, role: m.Role}
	var c agentContent
	if err := json.Unmarshal([]byte(m.Content), &c); err != nil {
		v.text = m.Content
		return v
	}
	v.text, v.thinking, v.notice, v.count = c.Text, c.Thinking, c.Notice, c.Count
	for _, call := range c.ToolCalls {
		v.tools = append(v.tools, call.Name)
	}
	if c.Result != nil {
		v.result = c.Result.Content
	}
	if v.id == "" {
		v.id = fmt.Sprintf("%s-%d", m.SessionID, m.Seq)
	}
	return v
}

func truncateText(text string, max int) string {
	if len(text) <= max {
		return text
	}
	return text[:max] + "\n…"
}

// --- actions ----------------------------------------------------------------

func (w *agentWindow) send() {
	if w.running.Peek() || w.app.deps.Agent == nil {
		return
	}
	text := strings.TrimSpace(w.composer.Peek())
	if text == "" {
		return
	}
	if !w.ready.Peek() {
		w.setupOpen.Set(true)
		w.status.Set(bridge.Tr("agent.needProvider"))
		return
	}
	if w.currentID.Peek() == "" {
		w.newSession()
		if w.currentID.Peek() == "" {
			return
		}
	}
	sess := w.currentID.Peek()
	w.composer.Set("")
	w.running.Set(true)
	w.live.Set("")
	w.thinking.Set("")
	w.status.Set(bridge.Tr("agent.thinking"))
	w.messages.Set(append(w.messages.Peek(), agentMsgView{
		id: fmt.Sprintf("local-%d", time.Now().UnixNano()), role: "user", text: text,
	}))
	w.scrollBottom()
	agent := w.app.deps.Agent
	go func() {
		err := agent.SendMessage(context.Background(), sess, text, nil)
		w.post(func() {
			w.running.Set(false)
			w.live.Set("")
			w.thinking.Set("")
			if err != nil {
				if strings.Contains(strings.ToLower(err.Error()), "cancel") {
					w.status.Set(bridge.Tr("agent.canceled"))
				} else {
					w.status.Set(tr("agent.failed", "error", err.Error()))
				}
			} else {
				w.status.Set(bridge.Tr("agent.ready"))
			}
			w.loadMessages()
		})
	}()
}

func (w *agentWindow) cancel() {
	if w.app.deps.Agent == nil || w.currentID.Peek() == "" {
		return
	}
	_ = w.app.deps.Agent.Cancel(context.Background(), w.currentID.Peek())
	w.status.Set(bridge.Tr("agent.canceled"))
}

func (w *agentWindow) decide(c agentCard, approve bool, scope string) {
	if w.app.deps.Agent == nil {
		return
	}
	var err error
	if approve {
		err = w.app.deps.Agent.Approve(context.Background(), c.id, scope)
	} else {
		err = w.app.deps.Agent.Reject(context.Background(), c.id, "")
	}
	if err != nil {
		w.status.Set(err.Error())
		return
	}
	w.removeCard(c.id)
	w.status.Set(bridge.Tr("agent.ready"))
}

func (w *agentWindow) removeCard(id string) {
	cards := w.cards.Peek()
	out := make([]agentCard, 0, len(cards))
	for _, c := range cards {
		if c.id != id {
			out = append(out, c)
		}
	}
	w.cards.Set(out)
}

func (w *agentWindow) newSession() {
	if w.app.deps.Agent == nil {
		return
	}
	mode := "ask"
	if w.mode.Peek() == 1 {
		mode = "agent"
	}
	sess, err := w.app.deps.Agent.CreateSession(context.Background(), w.connID, mode)
	if err != nil {
		w.status.Set(err.Error())
		return
	}
	w.loadSessions(sess.ID)
	w.sessionName.Set(w.labelOf(sess.ID))
	w.messages.Set(nil)
	w.live.Set("")
	w.thinking.Set("")
	w.cards.Set(nil)
	w.txStmts.Set(nil)
	w.results.Set(nil)
	w.updateModelName()
}

func (w *agentWindow) tx(commit bool) {
	if w.app.deps.Agent == nil || w.currentID.Peek() == "" {
		return
	}
	var err error
	if commit {
		err = w.app.deps.Agent.CommitTx(context.Background(), w.currentID.Peek())
	} else {
		err = w.app.deps.Agent.RollbackTx(context.Background(), w.currentID.Peek())
	}
	if err != nil {
		w.status.Set(err.Error())
		return
	}
	w.txStmts.Set(nil)
	w.status.Set(bridge.Tr("agent.ready"))
	w.loadMessages()
}

func (w *agentWindow) saveProvider() {
	if w.app.deps.AgentSettings == nil {
		return
	}
	model := strings.TrimSpace(w.provModel.Peek())
	if model == "" {
		w.status.Set(bridge.Tr("agent.needModel"))
		return
	}
	typ := llmconfig.TypeAnthropic
	if w.provType.Peek() == 1 {
		typ = llmconfig.TypeOpenAICompat
	}
	name := strings.TrimSpace(w.provName.Peek())
	if name == "" {
		name = typ
	}
	p := llmconfig.ProviderConfig{
		ID: w.providerID, Name: name, Type: typ,
		BaseURL: strings.TrimSpace(w.provBase.Peek()), DefaultModel: model,
		Models: []llm.ModelInfo{{ID: model, ContextWindow: 128000, SupportsTools: true}},
	}
	saved, err := w.app.deps.AgentSettings.SaveProvider(context.Background(), p)
	if err != nil {
		w.status.Set(err.Error())
		return
	}
	key := strings.TrimSpace(w.provKey.Peek())
	if key != "" {
		if err := w.app.deps.AgentSettings.SetProviderKey(context.Background(), saved.ID, key); err != nil {
			w.status.Set(err.Error())
			return
		}
		w.hasKey = true
	}
	if err := w.app.deps.AgentSettings.SetDefaults(context.Background(), saved.ID, model); err != nil {
		w.status.Set(err.Error())
		return
	}
	w.providerID, w.providerModel = saved.ID, model
	w.hasSaved = true
	w.provKey.Set("")
	w.ready.Set(w.hasKey)
	w.setupOpen.Set(!w.hasKey)
	w.status.Set(bridge.Tr("agent.providerSaved"))
}

func (w *agentWindow) testProvider() {
	if w.app.deps.AgentSettings == nil || w.providerID == "" {
		w.status.Set(bridge.Tr("agent.saveFirst"))
		return
	}
	model := strings.TrimSpace(w.provModel.Peek())
	settings := w.app.deps.AgentSettings
	w.status.Set(bridge.Tr("agent.testing"))
	go func() {
		err := settings.TestProvider(context.Background(), w.providerID, model)
		w.post(func() {
			if err != nil {
				w.status.Set(tr("agent.testFailed", "error", err.Error()))
			} else {
				w.status.Set(bridge.Tr("agent.testOK"))
			}
		})
	}()
}

// --- events -----------------------------------------------------------------

func (w *agentWindow) subscribe() {
	on := func(name string, fn func(map[string]any)) {
		w.unsub = append(w.unsub, bridge.Subscribe(name, func(data any) {
			m, ok := data.(map[string]any)
			if !ok {
				return
			}
			if sess := strOf(m["sessId"]); sess != "" && sess != w.currentID.Peek() {
				return
			}
			fn(m)
		}))
	}
	on("agent:delta", func(m map[string]any) {
		if w.running.Peek() {
			w.live.Set(w.live.Peek() + strOf(m["text"]))
		}
	})
	on("agent:thinking", func(m map[string]any) {
		if w.running.Peek() {
			w.thinking.Set(w.thinking.Peek() + strOf(m["text"]))
		}
	})
	on("agent:tool", func(m map[string]any) {
		if strOf(m["phase"]) == "start" {
			w.status.Set(tr("agent.runningTool", "name", strOf(m["name"])))
		}
	})
	on("agent:approval", func(m map[string]any) {
		w.cards.Set(append(w.cards.Peek(), agentCard{
			id: strOf(m["approvalID"]), kind: "approval",
			sql: strOf(m["sql"]), class: strOf(m["class"]), verb: strOf(m["verb"]),
			warning: strOf(m["warning"]), explain: strOf(m["explain"]),
		}))
		w.status.Set(bridge.Tr("agent.approval"))
	})
	on("agent:plan", func(m map[string]any) {
		w.cards.Set(append(w.cards.Peek(), agentCard{
			id: strOf(m["planID"]), kind: "plan", goal: strOf(m["goal"]),
			statements: stringsOf(m["statements"]), impact: strOf(m["impact"]),
		}))
		w.status.Set(bridge.Tr("agent.plan"))
	})
	on("agent:usage", func(m map[string]any) {
		w.tokens.Set(tr("agent.usage", "i", numOf(m["tokensIn"]), "o", numOf(m["tokensOut"])))
	})
	on("agent:done", func(m map[string]any) {
		w.running.Set(false)
		w.live.Set("")
		w.thinking.Set("")
		w.status.Set(bridge.Tr("agent.ready"))
		w.loadMessages()
	})
	on("agent:error", func(m map[string]any) {
		w.running.Set(false)
		detail := strOf(m["detail"])
		if detail == "" {
			detail = strOf(m["slug"])
		}
		w.status.Set(tr("agent.failed", "error", detail))
	})
	on("agent:result", func(m map[string]any) {
		call := strOf(m["callId"])
		if call == "" {
			call = fmt.Sprint(time.Now().UnixNano())
		}
		truncated, _ := m["truncated"].(bool)
		w.results.Set(append(w.results.Peek(), agentResult{
			id: "r-" + call, callID: call,
			columns: stringsOf(m["columns"]), rows: resultRowsOf(m["rows"]), truncated: truncated,
		}))
		w.scrollBottom()
	})
	on("agent:tx-pending", func(m map[string]any) {
		w.txStmts.Set(stringsOf(m["statements"]))
	})
	on("agent:compacted", func(m map[string]any) {
		w.status.Set(bridge.Tr("agent.compacted"))
	})
}

// post runs fn in the agent window's own UI context.
func (w *agentWindow) post(fn func()) {
	if w.ctx != nil {
		w.ctx.Post(fn)
		return
	}
	w.app.post(fn)
}

func (w *agentWindow) unsubscribe() {
	for _, off := range w.unsub {
		off()
	}
	w.unsub = nil
}

func strOf(v any) string {
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	return fmt.Sprint(v)
}

func numOf(v any) string {
	switch n := v.(type) {
	case int:
		return fmt.Sprint(n)
	case int64:
		return fmt.Sprint(n)
	case float64:
		return fmt.Sprint(int64(n))
	default:
		return strOf(v)
	}
}

func stringsOf(v any) []string {
	items, ok := v.([]any)
	if !ok {
		if ss, ok := v.([]string); ok {
			return ss
		}
		return nil
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		out = append(out, strOf(item))
	}
	return out
}

var _ = services.AgentDefaults{}

// currentSession is the selected session, or nil.
func (w *agentWindow) currentSession() *storage.AgentSession {
	id := w.currentID.Peek()
	for _, sess := range w.sessions.Peek() {
		if sess.ID == id {
			s := sess
			return &s
		}
	}
	return nil
}

func (w *agentWindow) scrollBottom() {
	w.bottom.ScrollIntoView(ui.ScrollIntoViewOptions{Align: s.End, Animation: &ui.Smooth})
}

func (w *agentWindow) resultRow(r agentResult) {
	cols := make([]ui.TableColumn, 0, len(r.columns)+1)
	cols = append(cols, ui.TableColumn{Title: "#", Width: 44, RowHeader: true, Align: s.End})
	for i, name := range r.columns {
		cols = append(cols, ui.TableColumn{Title: name, ID: "c" + fmt.Sprint(i), Width: 140, MinWidth: 70})
	}
	rows := make([]agentRow, len(r.rows))
	for i, cells := range r.rows {
		rows[i] = agentRow{index: i, cells: cells}
	}
	ui.Column().Style(agentCardStyle).Children(func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Text(tr("agent.resultRows", "n", fmt.Sprint(len(r.rows)))).Style(agentCardTitle)
			if r.truncated {
				ui.Text(bridge.Tr("agent.truncated")).Style(agentKeyHint)
			}
		})
		ui.Table(rows, func(x agentRow) int { return x.index }, cols, func(x agentRow, col int) {
			if col == 0 {
				ui.Text(fmt.Sprint(x.index + 1)).Style(gridRowNum)
				return
			}
			idx := col - 1
			if idx >= len(x.cells) {
				return
			}
			ui.Text(displayCell(x.cells[idx])).Style(gridCell)
		}).RowHeight(22).Style(s.Width(s.Fill), s.MaxHeight(260))
	})
}

func (w *agentWindow) sessionDialogs() {
	ui.DialogFor(w.rename, func(sess *storage.AgentSession, panel ui.Element) {
		panel.Style(s.Width(420))
		name := ui.NewSignal(sess.Title)
		close := func() { w.rename.Set(nil) }
		save := func() {
			title := strings.TrimSpace(name.Peek())
			if title == "" || w.app.deps.Agent == nil {
				return
			}
			if err := w.app.deps.Agent.RenameSession(context.Background(), sess.ID, title); err != nil {
				w.status.Set(err.Error())
				return
			}
			close()
			w.loadSessions(sess.ID)
			w.sessionName.Set(w.labelOf(sess.ID))
		}
		ui.Column().Style(s.Gap(10)).Children(func() {
			ui.Text(bridge.Tr("agent.renameTitle")).Style(s.FontSize(15), s.FontWeight(s.Semibold), s.TextColor(colorTextPrimary))
			ui.TextInput(name).Style(s.Width(s.Fill))
			ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
				ui.Button(bridge.Tr("common.cancel")).OnClick(close)
				ui.PrimaryButton(bridge.Tr("agent.save")).OnClick(save)
			})
		})
	})

	ui.DialogFor(w.remove, func(sess *storage.AgentSession, panel ui.Element) {
		panel.Style(s.Width(440))
		close := func() { w.remove.Set(nil) }
		del := func() {
			if w.app.deps.Agent == nil {
				return
			}
			if err := w.app.deps.Agent.DeleteSession(context.Background(), sess.ID); err != nil {
				w.status.Set(err.Error())
				return
			}
			close()
			if w.currentID.Peek() == sess.ID {
				w.currentID.Set("")
				w.messages.Set(nil)
				w.results.Set(nil)
				w.modelName.Set("")
			}
			w.loadSessions("")
			w.loadMessages()
		}
		ui.Column().Style(s.Gap(10)).Children(func() {
			ui.Text(bridge.Tr("agent.deleteTitle")).Style(s.FontSize(15), s.FontWeight(s.Semibold), s.TextColor(colorTextPrimary))
			ui.Text(tr("agent.deleteMessage", "name", displayTitle(sess.Title))).Style(welcomeHint)
			ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
				ui.Button(bridge.Tr("common.cancel")).OnClick(close)
				ui.Button(bridge.Tr("agent.delete")).Style(s.TextColor(colorDanger)).OnClick(del)
			})
		})
	})

	ui.DialogFor(w.modelEdit, func(sess *storage.AgentSession, panel ui.Element) {
		panel.Style(s.Width(460))
		model := ui.NewSignal(sess.Model)
		close := func() { w.modelEdit.Set(nil) }
		save := func() {
			name := strings.TrimSpace(model.Peek())
			if name == "" || w.app.deps.Agent == nil {
				return
			}
			provider := sess.ProviderID
			if provider == "" {
				provider = w.providerID
			}
			if err := w.app.deps.Agent.SetSessionModel(context.Background(), sess.ID, provider, name); err != nil {
				w.status.Set(err.Error())
				return
			}
			close()
			w.loadSessions(sess.ID)
			w.sessionName.Set(w.labelOf(sess.ID))
		}
		ui.Column().Style(s.Gap(10)).Children(func() {
			ui.Text(bridge.Tr("agent.modelTitle")).Style(s.FontSize(15), s.FontWeight(s.Semibold), s.TextColor(colorTextPrimary))
			ui.Text(bridge.Tr("agent.modelHint")).Style(welcomeHint)
			ui.TextInput(model).Style(s.Width(s.Fill))
			ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
				ui.Button(bridge.Tr("common.cancel")).OnClick(close)
				ui.PrimaryButton(bridge.Tr("agent.save")).OnClick(save)
			})
		})
	})
}

func displayTitle(title string) string {
	if title == "" {
		return bridge.Tr("agent.untitled")
	}
	return title
}

func resultRowsOf(v any) [][]any {
	switch rows := v.(type) {
	case [][]any:
		return rows
	case []any:
		out := make([][]any, 0, len(rows))
		for _, row := range rows {
			if cells, ok := row.([]any); ok {
				out = append(out, cells)
			}
		}
		return out
	}
	return nil
}
