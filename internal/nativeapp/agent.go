package nativeapp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown"

	"catdb/bridge"
	"catdb/internal/llm"
	"catdb/internal/llmconfig"
	"catdb/internal/nativeapp/core"
	wtab "catdb/internal/nativeapp/tab"
	"catdb/internal/nativeapp/widgets"
	"catdb/internal/services"
	"catdb/internal/storage"
	"catdb/locales"
)

var (
	agentHeader = s.Of(s.Height(48), s.NoShrink(true), widgets.Pad(0, 12), widgets.Gap(6), s.Align(s.Center),
		s.Background(widgets.ColorChrome), s.BorderWidth(0, 0, 1, 0), s.BorderColor(widgets.ColorSeparator))
	agentBar = s.Of(s.Height(36), s.NoShrink(true), widgets.Pad(0, 12), widgets.Gap(6), s.Align(s.Center),
		s.Background(widgets.ColorContent), s.BorderWidth(0, 0, 1, 0), s.BorderColor(widgets.ColorSeparator))
	agentBody      = s.Of(s.Grow(1), s.MinHeight(0), widgets.Pad(12), widgets.Gap(10), s.Background(widgets.ColorContent))
	agentRole      = s.Of(widgets.Fs(10), s.FontWeight(s.Semibold), s.TextColor(widgets.ColorTextSecondary))
	agentText      = s.Of(widgets.Fs(13), s.TextColor(widgets.ColorTextPrimary), s.LineHeight(1.45))
	agentMono      = s.Of(widgets.Fs(11), s.Font("monospace"), s.TextColor(widgets.ColorTextSecondary), s.LineHeight(1.4))
	agentCardStyle = s.Of(widgets.Gap(8), widgets.Pad(12), s.Radius(8), s.BorderWidth(1), s.BorderColor(widgets.ColorSeparator),
		s.Background(widgets.ColorChrome))
	agentCardTitle = s.Of(widgets.Fs(12), s.FontWeight(s.Semibold), s.TextColor(widgets.ColorTextPrimary))
	agentComposer  = s.Of(s.NoShrink(true), widgets.Pad(10, 12), widgets.Gap(8), s.Align(s.End),
		s.Background(widgets.ColorChrome), s.BorderWidth(1, 0, 0, 0), s.BorderColor(widgets.ColorSeparator))
	agentStatusBar = s.Of(s.Height(24), s.NoShrink(true), widgets.Pad(0, 12), widgets.Gap(8), s.Align(s.Center),
		s.Background(widgets.ColorChrome), s.BorderWidth(1, 0, 0, 0), s.BorderColor(widgets.ColorSeparator))
	agentMsgBody = s.Of(widgets.Gap(4), widgets.Pad(10, 12), s.Radius(8), s.Width(s.Fill))
)

// agentMsgView is one message parsed from storage.AgentMessage.Content.
type agentMsgView struct {
	id       string
	role     string
	text     string
	thinking string
	tools    []string
	args     string
	result   string
	isError  bool
	callID   string
	table    *agentResult
	notice   string
	count    int
	mentions []string
}

// agentToolStep is one tool call as it runs, and once it ends: its name,
// arguments, summary and result, so the transcript shows what the model did.
type agentToolStep struct {
	id      string
	name    string
	summary string
	args    string
	result  string
	isError bool
	running bool
	table   *agentResult
}

// agentEdit is the user message being rewritten; sending runs EditResend.
type agentEdit struct {
	msgID    string
	text     string
	mentions []string
}

type agentCard struct {
	id          string
	kind        string // approval | plan
	sql         string
	class       string
	verb        string
	warning     string
	explain     string
	goal        string
	statements  []string
	impact      string
	autoOffered bool
	status      string // "" pending, approved, rejected
	reason      string
}

// agentTxStmt is one statement awaiting commit, with the rows it touched.
type agentTxStmt struct {
	SQL  string `json:"sql"`
	Rows int64  `json:"rows"`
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
		ID   string          `json:"id"`
		Name string          `json:"name"`
		Args json.RawMessage `json:"args"`
	} `json:"toolCalls"`
	Result *struct {
		CallID  string `json:"callId"`
		Content string `json:"content"`
		IsError bool   `json:"isError"`
		Table   *struct {
			Columns   []string `json:"columns"`
			Rows      [][]any  `json:"rows"`
			Truncated bool     `json:"truncated"`
		} `json:"table"`
	} `json:"result"`
	Notice string          `json:"notice"`
	Count  int             `json:"count"`
	Extra  json.RawMessage `json:"extra"`
}

// agentPanel is the native AI assistant: sessions, messages, streaming
// deltas, approvals, plans and the task transaction bar.
type agentPanel struct {
	app      *core.App
	ctx      *ui.Context
	connID   string
	connName string

	sessions      *ui.Signal[[]storage.AgentSession]
	names         *ui.Signal[[]string]
	sessionName   *ui.Signal[string]
	currentID     *ui.Signal[string]
	draft         *ui.Signal[bool]
	mode          *ui.Signal[int]
	messages      *ui.Signal[[]agentMsgView]
	cards         *ui.Signal[[]agentCard]
	cardReasons   map[string]*ui.Signal[string]
	toolSteps     *ui.Signal[[]agentToolStep]
	toolOpen      map[string]*ui.Signal[bool]
	txStmts       *ui.Signal[[]agentTxStmt]
	txOpen        *ui.Signal[bool]
	txBusy        *ui.Signal[bool]
	results       *ui.Signal[[]agentResult]
	live          *ui.Signal[string]
	thinking      *ui.Signal[string]
	composer      *ui.Signal[string]
	mentions      *ui.Signal[[]string]
	editMsg       *ui.Signal[*agentEdit]
	menuTables    *ui.Signal[[]string]
	atOpen        *ui.Signal[bool]
	atOptions     *ui.Signal[[]string]
	atIndex       *ui.Signal[int]
	atStart       int
	atEnd         int
	composerInput *ui.TextAreaElement
	dbNames       *ui.Signal[[]string]
	schemaNames   *ui.Signal[[]string]
	schemaDB      string
	scopeLabel    *ui.Signal[string]
	choicesOnce   bool
	running       *ui.Signal[bool]
	status        *ui.Signal[string]
	tokens        *ui.Signal[string]
	watermark     *ui.Signal[float64]
	watermarkOK   *ui.Signal[bool]
	turnHint      *ui.Signal[string]
	pricing       map[string]llmconfig.ModelPricing
	baseIn        int
	baseOut       int
	turnIn        int
	turnOut       int
	traceOn       bool
	traceOpen     *ui.Signal[bool]
	traceBody     *ui.Signal[string]
	traceBusy     *ui.Signal[bool]
	errBar        *ui.Signal[string]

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

	historyOpen  *ui.Signal[bool]
	historyQuery *ui.Signal[string]
	rename       *ui.Signal[*storage.AgentSession]
	remove       *ui.Signal[*storage.AgentSession]
	clearAll     *ui.Signal[bool]
	modelEdit    *ui.Signal[*storage.AgentSession]
	modelName    *ui.Signal[string]
	bottom       ui.Element

	unsub []func()
}

// toggleAgent shows or hides the right-side assistant panel. The panel is
// bound to the selected connection; switching connections closes it.
func toggleAgent(a *core.App) {
	if a.AgentOpen.Peek() {
		closeAgent(a)
		return
	}
	conn, ok := a.M.Selected()
	if !ok {
		toast(a, locales.AgentNeedConn())
		return
	}
	if panel(a) == nil || panel(a).connID != conn.ID {
		if panel(a) != nil {
			panel(a).unsubscribe()
		}
		a.Agent = newAgentPanel(a, conn.ID, conn.Name)
	}
	a.AgentOpen.Set(true)
	panel(a).ensureSubscribed()
}

func closeAgent(a *core.App) {
	a.AgentOpen.Set(false)
	if panel(a) != nil {
		panel(a).unsubscribe()
	}
}

// panel is the open Agent panel, or nil.
func panel(a *core.App) *agentPanel {
	p, _ := a.Agent.(*agentPanel)
	return p
}

// ConnID is the connection the panel is scoped to.
func (p *agentPanel) ConnID() string { return p.connID }

// agentPane is the embedded right-hand panel: it shares the main window's
// height and never opens a child window. The split's own 1px divider is
// its left edge.
func agentPane(a *core.App) {
	if panel(a) == nil {
		return
	}
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(widgets.ColorContent)).Children(func() {
		panel(a).view()
	})
}

func newAgentPanel(a *core.App, connID, connName string) *agentPanel {
	w := &agentPanel{
		app: a, connID: connID, connName: connName,
		traceOn: a.Deps.Traces != nil && a.Deps.Traces.TraceEnabled(context.Background()),
		sessions: ui.NewSignalFunc[[]storage.AgentSession](nil, func(a, b []storage.AgentSession) bool {
			return reflect.DeepEqual(a, b)
		}),
		names: ui.NewSignalFunc[[]string](nil, func(a, b []string) bool {
			return reflect.DeepEqual(a, b)
		}),
		sessionName: ui.NewSignal(""),
		currentID:   ui.NewSignal(""),
		draft:       ui.NewSignal(false),
		mode:        ui.NewSignal(0),
		messages: ui.NewSignalFunc[[]agentMsgView](nil, func(a, b []agentMsgView) bool {
			return reflect.DeepEqual(a, b)
		}),
		cards: ui.NewSignalFunc[[]agentCard](nil, func(a, b []agentCard) bool {
			return reflect.DeepEqual(a, b)
		}),
		toolSteps: ui.NewSignalFunc[[]agentToolStep](nil, func(a, b []agentToolStep) bool {
			return reflect.DeepEqual(a, b)
		}),
		txStmts: ui.NewSignalFunc[[]agentTxStmt](nil, func(a, b []agentTxStmt) bool {
			return reflect.DeepEqual(a, b)
		}),
		txOpen: ui.NewSignal(false),
		txBusy: ui.NewSignal(false),
		results: ui.NewSignalFunc[[]agentResult](nil, func(a, b []agentResult) bool {
			return reflect.DeepEqual(a, b)
		}),
		live:     ui.NewSignal(""),
		thinking: ui.NewSignal(""),
		composer: ui.NewSignal(""),
		mentions: ui.NewSignalFunc[[]string](nil, func(a, b []string) bool {
			return reflect.DeepEqual(a, b)
		}),
		editMsg: ui.NewSignal[*agentEdit](nil),
		menuTables: ui.NewSignalFunc[[]string](nil, func(a, b []string) bool {
			return reflect.DeepEqual(a, b)
		}),
		atOpen:    ui.NewSignal(false),
		atOptions: ui.NewSignalFunc[[]string](nil, func(a, b []string) bool { return reflect.DeepEqual(a, b) }),
		atIndex:   ui.NewSignal(0),
		dbNames: ui.NewSignalFunc[[]string](nil, func(a, b []string) bool {
			return reflect.DeepEqual(a, b)
		}),
		schemaNames: ui.NewSignalFunc[[]string](nil, func(a, b []string) bool {
			return reflect.DeepEqual(a, b)
		}),
		scopeLabel:   ui.NewSignal(locales.AgentScopeDefault()),
		running:      ui.NewSignal(false),
		status:       ui.NewSignal(""),
		tokens:       ui.NewSignal(""),
		watermark:    ui.NewSignal(0.0),
		watermarkOK:  ui.NewSignal(false),
		turnHint:     ui.NewSignal(""),
		traceOpen:    ui.NewSignal(false),
		traceBody:    ui.NewSignal(""),
		traceBusy:    ui.NewSignal(false),
		errBar:       ui.NewSignal(""),
		setupOpen:    ui.NewSignal(false),
		ready:        ui.NewSignal(false),
		provType:     ui.NewSignal(0),
		provName:     ui.NewSignal(""),
		provBase:     ui.NewSignal(""),
		provModel:    ui.NewSignal(""),
		provKey:      ui.NewSignal(""),
		historyOpen:  ui.NewSignal(false),
		historyQuery: ui.NewSignal(""),
		rename:       ui.NewSignal[*storage.AgentSession](nil),
		remove:       ui.NewSignal[*storage.AgentSession](nil),
		clearAll:     ui.NewSignal(false),
		modelEdit:    ui.NewSignal[*storage.AgentSession](nil),
		modelName:    ui.NewSignal(""),
	}
	// The app's markdown options are shared; the SQL block hook resolves the
	// panel showing now, so a closed panel is not kept alive by it.
	agentMarkdown.Code = map[string]func(*markdown.CodeBlockView){"sql": func(b *markdown.CodeBlockView) {
		if p := panel(a); p != nil {
			p.sqlBlock(b)
			return
		}
		markdown.DefaultCodeBlock(b)
	}}
	w.loadProviders()
	w.loadSessions("")
	w.loadMessages()
	return w
}

func (w *agentPanel) view() {
	w.ctx = ui.Current()
	w.ensureSubscribed()
	if !w.choicesOnce {
		w.choicesOnce = true
		w.loadAgentChoices()
	}

	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Direction(s.Vertical)).Children(func() {
		w.header()
		w.setupCard()
		w.sessionBar()
		w.readOnlyBanner()
		ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill), s.Background(widgets.ColorContent)).Children(func() {
			ui.Column().Style(agentBody).Children(func() {
				ui.For(w.messages, func(m agentMsgView) string { return m.id }, w.messageRow)
				ui.For(w.toolSteps, func(st agentToolStep) string { return st.id }, w.toolStepRow)
				ui.For(w.results, func(r agentResult) string { return r.id }, w.resultRow)
				w.liveRow()
				w.bottom = ui.Box()
				ui.Show(func() bool {
					return len(w.messages.Get()) == 0 && !w.running.Get()
				}, func() {
					ui.Text(locales.AgentNoMessages()).Style(welcomeHint)
				}, func() {})
			})
		})
		w.cardsArea()
		w.turnHintBar()
		w.errorBar()
		w.txBar()
		w.composerBar()
		w.statusBar()
	})
	w.sessionDialogs()
	w.traceDialog()
}

var agentMarkdown markdown.Options

func (w *agentPanel) header() {
	ui.Row().Style(agentHeader).Children(func() {
		ui.Column().Style(widgets.Gap(1), s.MinWidth(0), s.MaxWidth(150)).Children(func() {
			ui.Text(locales.AgentTitle()).Style(widgets.Fs(14), s.FontWeight(s.Semibold), s.TextColor(widgets.ColorTextPrimary), s.NoWrap(true))
			ui.Row().Style(widgets.Gap(4), s.Align(s.Center)).Children(func() {
				ui.Text(w.connName).Style(widgets.Fs(11), s.TextColor(widgets.ColorTextSecondary), s.NoWrap(true))
				ui.Text(func() string { return envLabel(w.connEnv()) }).Style(widgets.Fs(10),
					s.TextColor(func() s.Color {
						if w.prod() {
							return widgets.ColorDanger
						}
						return widgets.ColorTextTertiary
					}), s.NoWrap(true)).Tooltip(func() string {
					if w.prod() {
						return locales.AgentEnvProdTooltip()
					}
					return locales.AgentEnvUnmarkedTooltip()
				})
			})
		})
		ui.Box().Style(s.Grow(1))
		ui.Tabs(w.mode, locales.AgentModeAsk(), locales.AgentModeAgent()).
			Style(widgets.TabRow).
			OnChange(func() {
				id := w.currentID.Peek()
				if id == "" || w.app.Deps.Agent == nil {
					return
				}
				mode := "ask"
				if w.mode.Peek() == 1 {
					mode = "agent"
				}
				if err := w.app.Deps.Agent.SetMode(context.Background(), id, mode); err != nil {
					w.status.Set(err.Error())
				}
			})
		ui.Box().Style(iconButton).Role(ui.RoleButton).Focusable().Label(locales.AgentProvider()).
			Tooltip(locales.AgentProvider()).OnClick(func() { w.setupOpen.Set(!w.setupOpen.Peek()) }).Children(func() {
			ui.Icon(widgets.Icons.Settings).Style(s.Width(14), s.Height(14))
		})
		ui.Box().Style(iconButton).Role(ui.RoleButton).Focusable().Label(locales.CommonClose()).
			Tooltip(locales.CommonClose()).OnClick(func() { closeAgent(w.app) }).Children(func() {
			ui.Icon(widgets.Icons.Close).Style(s.Width(13), s.Height(13))
		})
	})
}

func (w *agentPanel) setupCard() {
	ui.Show(func() bool { return w.setupOpen.Get() }, func() {
		ui.Column().Style(widgets.Pad(10, 12), widgets.Gap(6), s.Background(widgets.ColorChrome),
			s.BorderWidth(0, 0, 1, 0), s.BorderColor(widgets.ColorSeparator)).Children(func() {
			ui.Row().Style(widgets.Gap(6), s.Align(s.Center)).Children(func() {
				ui.Text(locales.AgentProvider()).Style(agentCardTitle)
				ui.Box().Style(s.Grow(1))
				ui.Show(func() bool { return w.hasSaved }, func() {
					ui.Text(locales.AgentProviderSavedKey()).Style(agentKeyHint)
				}, func() {})
			})
			field := func(label string, build func() *ui.TextInputElement) {
				ui.Column().Style(widgets.Gap(2)).Children(func() {
					ui.Text(label).Style(s.NoWrap(true), widgets.Fs(11), s.TextColor(widgets.ColorTextSecondary))
					build().Style(s.Width(s.Fill), s.Height(24), widgets.Fs(12))
				})
			}
			ui.Row().Style(widgets.Gap(6), s.Align(s.Center)).Children(func() {
				ui.Text(locales.AgentProviderType()).Style(s.Width(58), s.NoWrap(true), widgets.Fs(11), s.TextColor(widgets.ColorTextSecondary))
				ui.Tabs(w.provType, "Anthropic", "OpenAI-compatible").Style(widgets.TabRow)
			})
			field(locales.AgentProviderName(), func() *ui.TextInputElement {
				return ui.TextInput(w.provName)
			})
			field(locales.AgentProviderBase(), func() *ui.TextInputElement {
				return ui.TextInput(w.provBase).Placeholder("https://api.openai.com/v1")
			})
			field(locales.AgentProviderModel(), func() *ui.TextInputElement {
				return ui.TextInput(w.provModel).Placeholder("gpt-4o-mini")
			})
			field(locales.AgentProviderKey(), func() *ui.TextInputElement {
				return ui.TextInput(w.provKey).Password(true).Placeholder(locales.AgentProviderKeyHint())
			})
			ui.Row().Style(widgets.Gap(6), s.Align(s.Center)).Children(func() {
				ui.Text(locales.AgentProviderHint()).Style(agentKeyHint)
				ui.Box().Style(s.Grow(1))
				ui.Button(locales.AgentTest()).Style(s.Height(24), widgets.Fs(11)).OnClick(w.testProvider)
				ui.PrimaryButton(locales.AgentSave()).Style(s.Height(24), widgets.Fs(11)).OnClick(w.saveProvider)
			})
			ui.Row().Style(s.Justify(s.End)).Children(func() {
				ui.Button(locales.AgentOpenSettings()).Style(s.Height(22), widgets.Fs(11)).
					OnClick(func() { openSettingsAt(w.app, 1) })
			})
		})
	}, func() {})
}

func (w *agentPanel) sessionBar() {
	ui.Row().Style(agentBar).Children(func() {
		ui.Show(func() bool { return w.draft.Get() }, func() {
			ui.Text(locales.AgentNewChat()).Style(widgets.Fs(12), s.TextColor(widgets.ColorTextPrimary), s.Grow(1))
			w.historyButton()
			ui.Button(locales.AgentNewChat()).Style(s.Height(24), widgets.Fs(11)).OnClick(w.newSession)
		}, func() {})
		ui.Show(func() bool { return !w.draft.Get() && len(w.sessions.Get()) == 0 }, func() {
			ui.Text(locales.AgentNoSessions()).Style(welcomeHint)
			ui.Box().Style(s.Grow(1))
			ui.Button(locales.AgentNewChat()).Style(s.Height(24), widgets.Fs(11)).OnClick(w.newSession)
		}, func() {})
		ui.Show(func() bool { return !w.draft.Get() && len(w.sessions.Get()) > 0 }, func() {
			ui.Select(w.sessionName, w.names).Style(s.Grow(1), s.MinWidth(80)).OnChange(w.selectSession)
			w.historyButton()
			ui.MenuButton("⋯", func(m *ui.Menu) {
				sess := w.currentSession()
				if sess == nil {
					return
				}
				m.Item(locales.AgentRename()).OnClick(func() { w.rename.Set(sess) })
				m.Item(locales.AgentModel()).Subtitle(sess.Model).OnClick(func() { w.modelEdit.Set(sess) })
				m.Item(locales.AgentCompact()).Disabled(w.running.Peek()).OnClick(func() { w.compactSession(sess) })
				m.Submenu(locales.AgentGrants(), func(sm *ui.Menu) {
					prod := w.prod()
					for _, g := range agentGrantKeys {
						g := g
						item := sm.Item(locales.Say("agent.grant."+g, nil)).Checked(w.hasGrant(g)).Disabled(prod)
						if prod {
							item.Tooltip(locales.AgentEnvProdTooltip())
						}
						item.OnClick(func() { w.toggleGrant(g) })
					}
				})
				if w.traceOn {
					m.Item(locales.AgentTrace()).OnClick(w.openTrace)
				}
				m.Separator()
				m.Item(locales.AgentDeleteSession()).Danger().OnClick(func() { w.remove.Set(sess) })
				m.Item(locales.AgentClearAll()).Danger().OnClick(func() { w.clearAll.Set(true) })
			}).Style(s.Width(26), s.Height(24), widgets.Fs(14))
			ui.Button(locales.AgentNewChat()).Style(s.Height(24), widgets.Fs(11)).OnClick(w.newSession)
		}, func() {})
	})
}

// historyButton opens the chat history sheet.
func (w *agentPanel) historyButton() {
	ui.Box().Style(iconButton).Role(ui.RoleButton).Focusable().
		Label(locales.AgentHistoryTitle()).Tooltip(locales.AgentHistoryTitle()).
		OnClick(func() {
			w.historyQuery.Set("")
			w.historyOpen.Set(true)
		}).Children(func() {
		ui.Icon(widgets.Icons.History).Style(s.Width(13), s.Height(13))
	})
}

// compactSession replaces the earlier turns with a summary so the context
// fits the model window (the engine posts agent:compacted when done).
func (w *agentPanel) compactSession(sess *storage.AgentSession) {
	if w.app.Deps.Agent == nil || w.running.Peek() || sess == nil {
		return
	}
	w.status.Set(locales.AgentCompacting())
	agent := w.app.Deps.Agent
	go func() {
		err := agent.Compact(context.Background(), sess.ID)
		w.post(func() {
			if err != nil {
				w.status.Set(err.Error())
				return
			}
			w.status.Set(locales.AgentCompactDone())
			w.loadMessages()
		})
	}()
}

func (w *agentPanel) messageRow(m agentMsgView) {
	bg := widgets.ColorChrome
	role := locales.AgentRole()
	switch m.role {
	case "user":
		bg, role = widgets.ColorAccentSoft, locales.AgentYou()
	case "assistant":
		role = locales.AgentAssistant()
	case "tool":
		role = locales.AgentTool()
	case "notice":
		role = locales.AgentNotice()
	}
	ui.Column().Style(agentMsgBody, s.Background(bg)).Children(func() {
		ui.Row().Style(widgets.Gap(6), s.Align(s.Center)).Children(func() {
			ui.Text(role).Style(agentRole)
			if m.role == "user" && !strings.HasPrefix(m.id, "local-") && m.id != "" {
				ui.Box().Style(iconButton, s.Width(16), s.Height(16), s.Radius(3)).Role(ui.RoleButton).Focusable().
					Label(locales.AgentEditMessage()).Tooltip(locales.AgentEditMessage()).
					Disabled(func() bool { return w.running.Get() }).
					OnClick(func() { w.beginEdit(m) }).Children(func() {
					ui.Icon(widgets.Icons.Pencil).Style(s.Width(10), s.Height(10))
				})
			}
		})
		if m.thinking != "" {
			ui.Text(m.thinking).Style(widgets.Fs(11), s.TextColor(widgets.ColorTextTertiary), s.LineHeight(1.4))
		}
		if m.text != "" {
			if m.role == "assistant" {
				markdown.View(agentMarkdownText(m.text), &agentMarkdown)
			} else {
				ui.Text(m.text).Style(agentText).Selectable()
			}
		}
		if m.role == "tool" && (m.result != "" || len(m.tools) > 0) {
			name := ""
			if len(m.tools) > 0 {
				name = m.tools[0]
			}
			w.toolCard("hist-"+m.id, name, wtab.FirstLine(m.result), m.args, m.result, m.isError, false, m.table)
		} else {
			for _, name := range m.tools {
				ui.Text("→ " + name).Style(agentMono)
			}
			if m.result != "" {
				ui.Text(truncateText(m.result, 6000)).Style(agentMono).Selectable()
			}
			if m.table != nil {
				w.resultTable(*m.table)
			}
		}
		if len(m.mentions) > 0 {
			ui.Row().Style(widgets.Gap(4), s.Wrap(true)).Children(func() {
				for _, name := range m.mentions {
					ui.Text("@" + name).Style(agentMentionTag)
				}
			})
		}
		if m.notice != "" {
			ui.Text(locales.Say(m.notice, map[string]any{"n": fmt.Sprint(m.count)})).Style(widgets.Fs(11), s.TextColor(widgets.ColorTextSecondary))
		}
	})
}

func (w *agentPanel) liveRow() {
	ui.Show(func() bool { return w.running.Get() || w.live.Get() != "" }, func() {
		ui.Column().Style(agentMsgBody, s.Background(widgets.ColorChrome)).Children(func() {
			ui.Row().Style(widgets.Gap(6), s.Align(s.Center)).Children(func() {
				ui.Text(locales.AgentAssistant()).Style(agentRole)
				ui.Show(func() bool { return w.running.Get() }, func() {
					ui.Spinner().Style(s.Width(10), s.Height(10))
				}, func() {})
			})
			ui.Show(func() bool { return w.thinking.Get() != "" }, func() {
				ui.Text(func() string { return w.thinking.Get() }).Style(widgets.Fs(11), s.TextColor(widgets.ColorTextTertiary))
			}, func() {})
			ui.Show(func() bool { return w.live.Get() == "" }, func() {
				ui.Text(locales.AgentThinking()).Style(agentText)
			}, func() {
				markdown.Stream(func() string { return agentMarkdownText(w.live.Get()) }, func() bool { return !w.running.Get() }, &agentMarkdown)
			})
		})
	}, func() {})
}

func (w *agentPanel) cardsArea() {
	ui.Show(func() bool { return len(w.cards.Get()) > 0 }, func() {
		ui.ScrollView().Style(s.MaxHeight(240), s.NoShrink(true), widgets.Pad(8, 16), s.Background(widgets.ColorContent)).Children(func() {
			ui.Column().Style(widgets.Gap(8)).Children(func() {
				ui.For(w.cards, func(c agentCard) string { return c.id }, w.cardRow)
			})
		})
	}, func() {})
}

func (w *agentPanel) cardRow(c agentCard) {
	cardStyle := agentCardStyle
	if c.warning != "" && c.status == "" {
		cardStyle = s.Of(agentCardStyle, s.BorderColor(widgets.ColorDanger))
	}
	ui.Column().Style(cardStyle).Children(func() {
		if c.kind == "plan" {
			ui.Text(locales.AgentPlan()).Style(agentCardTitle)
			ui.Text(c.goal).Style(agentText).Selectable()
			for _, stmt := range c.statements {
				ui.Text(stmt).Style(agentMono).Selectable()
			}
			if c.impact != "" {
				ui.Text(c.impact).Style(widgets.Fs(11), s.TextColor(widgets.ColorTextSecondary))
			}
			if c.status != "" {
				w.cardStatusLine(c)
				return
			}
			ui.Row().Style(widgets.Gap(8), s.Justify(s.End)).Children(func() {
				ui.Button(locales.AgentReject()).OnClick(func() { w.decide(c, false, "", "") })
				ui.PrimaryButton(locales.AgentApprovePlan()).OnClick(func() { w.decide(c, true, "once", "") })
			})
			return
		}
		ui.Text(locales.AgentApproval()).Style(agentCardTitle)
		ui.Text(c.sql).Style(agentMono, s.TextColor(widgets.ColorTextPrimary)).Selectable()
		ui.Text(c.class+" · "+c.verb).Style(widgets.Fs(11), s.TextColor(widgets.ColorTextSecondary))
		if c.warning != "" {
			text := c.warning
			if c.warning == "no-where-clause" {
				text = locales.AgentWarnNoWhere()
			}
			ui.Text(text).Style(widgets.Fs(11), s.TextColor(widgets.ColorDanger), s.LineHeight(1.35))
		}
		if c.explain != "" {
			ui.Text(c.explain).Style(agentMono).Selectable()
		}
		if c.status != "" {
			w.cardStatusLine(c)
			return
		}
		reason := w.reasonFor(c.id)
		ui.TextInput(reason).Placeholder(locales.AgentReasonPlaceholder()).
			Label(locales.AgentReasonPlaceholder()).
			Style(s.Width(s.Fill), s.Height(24), widgets.Fs(11))
		ui.Row().Style(widgets.Gap(8), s.Justify(s.End)).Children(func() {
			ui.Button(locales.AgentReject()).OnClick(func() {
				w.decide(c, false, "", strings.TrimSpace(reason.Peek()))
			})
			if c.verb != "" && c.autoOffered {
				ui.Button(locales.AgentApproveVerb(c.verb)).OnClick(func() { w.decide(c, true, "task-verb", "") })
			}
			ui.PrimaryButton(locales.AgentApproveOnce()).OnClick(func() { w.decide(c, true, "once", "") })
		})
	})
}

// cardStatusLine is the frozen result of a decision, kept in the timeline.
func (w *agentPanel) cardStatusLine(c agentCard) {
	text := locales.AgentApproved()
	if c.status == "rejected" {
		text = locales.AgentRejected()
		if c.reason != "" {
			text = locales.AgentRejectedReason(c.reason)
		}
	}
	ui.Text(text).Style(widgets.Fs(11), s.TextColor(func() s.Color {
		if c.status == "rejected" {
			return widgets.ColorDanger
		}
		return widgets.ColorTextSecondary
	}))
}

func (w *agentPanel) txBar() {
	ui.Show(func() bool { return len(w.txStmts.Get()) > 0 }, func() {
		ui.Column().Style(s.Background(widgets.ColorAccentSoft), s.BorderWidth(1, 0, 1, 0),
			s.BorderColor(widgets.ColorSeparator)).Children(func() {
			var rows int64
			for _, st := range w.txStmts.Peek() {
				rows += st.Rows
			}
			ui.Row().Style(widgets.Pad(8, 16), widgets.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Box().Style(iconButton, s.Width(18), s.Height(18), s.Radius(4)).Role(ui.RoleButton).Focusable().
					Label(locales.AgentTxDetails()).OnClick(func() { w.txOpen.Set(!w.txOpen.Peek()) }).
					Children(func() {
						ui.Icon(widgets.Icons.ChevronDown).Style(s.Width(10), s.Height(10), s.Dynamic(func() s.Attr {
							if w.txOpen.Get() {
								return s.Rotate(0)
							}
							return s.Rotate(-90)
						}))
					})
				ui.Text(func() string {
					return locales.AgentTxPending(fmt.Sprint(len(w.txStmts.Get())), fmt.Sprint(rows))
				}).Style(agentText)
				ui.Box().Style(s.Grow(1))
				ui.Show(func() bool { return w.txBusy.Get() }, func() {
					ui.Spinner().Style(s.Width(12), s.Height(12))
				}, func() {})
				ui.Button(locales.AgentRollback()).Disabled(func() bool { return w.txBusy.Get() }).
					OnClick(func() { w.tx(false) })
				ui.PrimaryButton(locales.AgentCommit()).Disabled(func() bool { return w.txBusy.Get() }).
					OnClick(func() { w.tx(true) })
			})
			ui.Text(locales.AgentTxBlockHint()).Style(widgets.Fs(10), s.TextColor(widgets.ColorTextSecondary), widgets.Pad(0, 16, 6, 16))
			ui.Show(func() bool { return w.txOpen.Get() }, func() {
				ui.ScrollView().Style(s.MaxHeight(150), widgets.Pad(0, 16, 8, 16)).Children(func() {
					ui.Column().Style(widgets.Gap(4)).Children(func() {
						ui.For(w.txStmts, func(st agentTxStmt) string { return st.SQL },
							func(st agentTxStmt) {
								ui.Row().Style(widgets.Gap(8), s.Align(s.Center)).Children(func() {
									ui.Text(st.SQL).Style(agentMono, s.Grow(1), s.MaxLines(2))
									ui.Text(locales.AgentTxRows(fmt.Sprint(st.Rows))).Style(widgets.Fs(10), s.TextColor(widgets.ColorTextTertiary))
								})
							})
					})
				})
			}, func() {})
		})
	}, func() {})
}

func (w *agentPanel) composerBar() {
	ui.Column().Style(widgets.Gap(6)).Children(func() {
		ui.Show(func() bool { return w.editMsg.Get() != nil }, func() {
			ui.Row().Style(widgets.Gap(6), s.Align(s.Center)).Children(func() {
				ui.Text(locales.AgentEditing()).Style(agentKeyHint)
				ui.Box().Style(s.Grow(1))
				ui.Button(locales.AgentEditCancel()).Style(s.Height(22), widgets.Fs(11)).OnClick(w.cancelEdit)
			})
		}, func() {})
		ui.Row().Style(widgets.Gap(4), s.Align(s.Center), s.Wrap(true)).Children(func() {
			ui.Box().Style(agentChip).Role(ui.RoleButton).Focusable().
				Label(locales.AgentScope()).Tooltip(locales.AgentScope()).
				Menu(w.scopeMenu).Children(func() {
				ui.Text(w.scopeLabel).Style(widgets.Fs(11), s.TextColor(widgets.ColorTextSecondary),
					s.NoWrap(true), s.MaxLines(1), s.MaxWidth(150))
			})
			ui.Box().Style(agentChip).Role(ui.RoleButton).Focusable().
				Label(locales.AgentMention()).Tooltip(locales.AgentMentionHint()).
				Menu(w.mentionMenu).Children(func() {
				ui.Text("@ "+locales.AgentMention()).Style(widgets.Fs(11), s.TextColor(widgets.ColorTextSecondary), s.NoWrap(true))
			})
			ui.For(w.mentions, func(name string) string { return name }, w.mentionTag)
		})
		ui.Row().Style(agentComposer).Children(func() {
			input := ui.TextArea(w.composer).Lines(2, 5).
				Placeholder(locales.AgentInputPlaceholder()).OnSubmit(w.send)
			input.OnTextKey(func(k ui.TextKey) bool {
				if w.atOpen.Peek() {
					switch k.Key {
					case ui.KeyDown:
						w.atIndex.Set((w.atIndex.Peek() + 1) % max(1, len(w.atOptions.Peek())))
						return true
					case ui.KeyUp:
						n := max(1, len(w.atOptions.Peek()))
						w.atIndex.Set((w.atIndex.Peek() - 1 + n) % n)
						return true
					case ui.KeyEnter, ui.KeyTab:
						w.chooseMention(input)
						return true
					case ui.KeyEscape:
						w.atOpen.Set(false)
						return true
					}
				}
				if k.Key == ui.KeyEscape && w.editMsg.Peek() != nil {
					w.cancelEdit()
					return true
				}
				if k.Key != ui.KeyEnter || k.Mods != 0 || input.Composing() {
					return false
				}
				if w.running.Peek() || !w.ready.Peek() || strings.TrimSpace(w.composer.Peek()) == "" {
					return false
				}
				w.send()
				return true
			})
			input.ReadOnly(func() bool { return len(w.txStmts.Get()) > 0 })
			input.Label(locales.AgentMessageInput())
			input.Style(s.Grow(1), s.MinHeight(56))
			w.composerInput = input
			ui.Watch(w.composer.Get, func(_, _ string) { w.updateMentionSuggest(input) })
			ui.Popover(input.Element, w.atOpen, func(panel ui.Element) {
				panel.Style(s.Width(240), s.MaxHeight(220))
				w.mentionSuggestPanel(input, panel)
			}, ui.Placement{Side: ui.SideTop, Align: s.Start, Offset: 6})
			ui.Column().Style(widgets.Gap(6), s.Justify(s.End)).Children(func() {
				ui.PrimaryButton(func() string {
					if w.editMsg.Get() != nil {
						return locales.AgentResend()
					}
					return locales.AgentSend()
				}).Disabled(func() bool {
					return w.running.Get() || len(w.txStmts.Get()) > 0 ||
						strings.TrimSpace(w.composer.Get()) == "" || !w.ready.Get()
				}).OnClick(w.send)
				ui.Show(func() bool { return w.running.Get() }, func() {
					ui.Button(locales.AgentCancel()).OnClick(w.cancel)
				}, func() {})
			})
		})
	})
}

func (w *agentPanel) mentionTag(name string) {
	ui.Row().Style(agentTag).Children(func() {
		ui.Text("@"+name).Style(widgets.Fs(11), s.TextColor(widgets.ColorTextPrimary), s.NoWrap(true), s.MaxLines(1))
		ui.Box().Style(iconButton, s.Width(14), s.Height(14), s.Radius(3)).Role(ui.RoleButton).Focusable().
			Label(locales.AgentMentionRemove(name)).OnClick(func() { w.removeMention(name) }).Children(func() {
			ui.Icon(widgets.Icons.Close).Style(s.Width(8), s.Height(8))
		})
	})
}

func (w *agentPanel) statusBar() {
	ui.Row().Style(agentStatusBar).Children(func() {
		ui.Text(func() string { return w.status.Get() }).Style(widgets.Fs(11), s.TextColor(widgets.ColorTextSecondary), s.NoWrap(true))
		ui.Box().Style(s.Grow(1))
		ui.Show(func() bool { return w.watermarkOK.Get() }, func() {
			ui.Box().Style(s.Width(44), s.Height(5), s.Radius(2.5), s.Background(widgets.ColorHoverFill),
				s.Overflow(s.Clip)).Tooltip(func() string {
				return locales.AgentWatermarkTooltip(fmt.Sprint(int(w.watermark.Get() * 100)))
			}).Children(func() {
				ui.Box().Style(s.Height(5), s.Background(func() s.Color {
					if w.watermark.Get() > 0.7 {
						return widgets.ColorDanger
					}
					return widgets.ColorAccent
				}), s.Width(func() float32 {
					v := w.watermark.Get()
					if v > 1 {
						v = 1
					}
					return float32(44 * v)
				}))
			})
		}, func() {})
		ui.Show(func() bool { return w.tokens.Get() != "" }, func() {
			ui.Text(func() string { return w.tokens.Get() }).Style(widgets.Fs(11), s.TextColor(widgets.ColorTextTertiary), s.NoWrap(true))
		}, func() {})
	})
}

var (
	agentKeyHint = s.Of(widgets.Fs(11), s.TextColor(widgets.ColorTextTertiary), s.NoWrap(true))
	agentChip    = s.Of(s.Height(20), widgets.Pad(0, 7), s.Radius(4), s.Background(widgets.ColorHoverFill),
		widgets.Gap(4), s.Align(s.Center), s.NoShrink(true))
	agentTag = s.Of(s.Height(20), widgets.Pad(0, 6), s.Radius(4), widgets.Gap(4), s.Align(s.Center),
		s.Background(widgets.ColorContent), s.BorderWidth(1), s.BorderColor(widgets.ColorSeparator), s.NoShrink(true))
	agentMentionTag = s.Of(widgets.Fs(11), s.TextColor(widgets.ColorTextSecondary), widgets.Pad(0, 5),
		s.Radius(3), s.Background(widgets.ColorHoverFill), s.NoWrap(true))
)

// --- data -------------------------------------------------------------------

// turnHintBar explains a turn that stopped at the iteration or token cap, or
// whose answer failed the delivery check.
func (w *agentPanel) turnHintBar() {
	ui.Show(func() bool { return w.turnHint.Get() != "" }, func() {
		ui.Row().Style(widgets.Pad(6, 12), widgets.Gap(8), s.Align(s.Center), s.Background(widgets.ColorChrome),
			s.BorderWidth(1, 0, 0, 0), s.BorderColor(widgets.ColorSeparator)).Children(func() {
			ui.Text(func() string { return w.turnHint.Get() }).Style(widgets.Fs(11), s.TextColor(widgets.ColorTextSecondary),
				s.Grow(1), s.LineHeight(1.35), s.MaxLines(3))
			ui.Box().Style(iconButton, s.Width(20), s.Height(20), s.Radius(4)).Role(ui.RoleButton).Focusable().
				Label(locales.CommonClose()).OnClick(func() { w.turnHint.Set("") }).Children(func() {
				ui.Icon(widgets.Icons.Close).Style(s.Width(10), s.Height(10))
			})
		})
	}, func() {})
}

func (w *agentPanel) loadProviders() {
	if w.app.Deps.AgentSettings == nil {
		w.setupOpen.Set(true)
		return
	}
	ctx := context.Background()
	if settings, err := w.app.Deps.AgentSettings.GetAgentSettings(ctx); err == nil {
		w.pricing = settings.Pricing
	}
	providers, err := w.app.Deps.AgentSettings.ListProviders(ctx)
	if err != nil {
		w.status.Set(err.Error())
	}
	w.providers = providers
	def, _ := w.app.Deps.AgentSettings.GetDefaults(ctx)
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
		if key, err := w.app.Deps.AgentSettings.HasProviderKey(ctx, cur.ID); err == nil {
			w.hasKey = key
		}
	}
	w.ready.Set(w.providerID != "" && w.providerModel != "" && w.hasKey)
	w.setupOpen.Set(!w.ready.Peek())
}

func (w *agentPanel) loadSessions(selectID string) {
	if w.app.Deps.Agent == nil {
		return
	}
	sessions, err := w.app.Deps.Agent.ListSessions(context.Background(), w.connID)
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
		w.draft.Set(false)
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
	w.initScope()
	w.updateScopeLabel()
	if db, _ := w.scope(); db != "" {
		w.loadAgentSchemas(db)
	}
}

// scope returns the session's current database/schema.
func (w *agentPanel) scope() (string, string) {
	if sess := w.currentSession(); sess != nil {
		return sess.CurrentDB, sess.CurrentSchema
	}
	return "", ""
}

// initScope binds a fresh session to the tree's selected namespace, so tools
// and @table mentions resolve against the database the user is looking at.
func (w *agentPanel) initScope() {
	sess := w.currentSession()
	if sess == nil || w.app.Deps.Agent == nil {
		return
	}
	if sess.CurrentDB != "" || sess.CurrentSchema != "" {
		return
	}
	db, schema := treeScope(w.app)
	if db == "" && schema == "" {
		return
	}
	if err := w.app.Deps.Agent.SetNamespace(context.Background(), sess.ID, db, schema); err != nil {
		return
	}
	w.patchSession(sess.ID, func(s *storage.AgentSession) { s.CurrentDB, s.CurrentSchema = db, schema })
	w.loadMentionTables()
}

func (w *agentPanel) patchSession(id string, fn func(*storage.AgentSession)) {
	sessions := append([]storage.AgentSession(nil), w.sessions.Peek()...)
	for i := range sessions {
		if sessions[i].ID == id {
			fn(&sessions[i])
		}
	}
	w.sessions.Set(sessions)
}

func (w *agentPanel) updateScopeLabel() {
	sess := w.currentSession()
	label := locales.AgentScopeDefault()
	if sess != nil {
		switch {
		case sess.CurrentDB != "" && sess.CurrentSchema != "":
			label = sess.CurrentDB + "." + sess.CurrentSchema
		case sess.CurrentDB != "":
			label = sess.CurrentDB
		case sess.CurrentSchema != "":
			label = sess.CurrentSchema
		}
	}
	w.scopeLabel.Set(label)
}

func (w *agentPanel) setScope(db, schema string) {
	sess := w.currentSession()
	if sess == nil || w.app.Deps.Agent == nil {
		return
	}
	if sess.CurrentDB == db && sess.CurrentSchema == schema {
		return
	}
	if err := w.app.Deps.Agent.SetNamespace(context.Background(), sess.ID, db, schema); err != nil {
		w.status.Set(err.Error())
		return
	}
	w.patchSession(sess.ID, func(s *storage.AgentSession) { s.CurrentDB, s.CurrentSchema = db, schema })
	w.mentions.Set(nil)
	w.updateScopeLabel()
	w.loadMentionTables()
	if db != "" {
		w.loadAgentSchemas(db)
	}
}

// loadAgentChoices loads the database list once per panel; the scope menu is
// built synchronously from this cache because menus cannot fetch.
func (w *agentPanel) loadAgentChoices() {
	if w.app.Deps.Metadata == nil {
		return
	}
	connID := w.connID
	go func() {
		dbs, err := w.app.Deps.Metadata.ListDatabases(context.Background(), connID)
		if err != nil {
			return
		}
		w.post(func() {
			w.dbNames.Set(dbs)
			w.loadMentionTables()
		})
	}()
}

func (w *agentPanel) loadMentionTables() {
	if w.app.Deps.Metadata == nil {
		return
	}
	db, schema := w.scope()
	connID := w.connID
	go func() {
		tables, err := w.app.Deps.Metadata.ListTables(context.Background(), connID, db, schema)
		if err != nil {
			return
		}
		names := make([]string, 0, len(tables))
		for _, t := range tables {
			names = append(names, t.Name)
		}
		w.post(func() { w.menuTables.Set(names) })
	}()
}

func (w *agentPanel) scopeMenu(m *ui.Menu) {
	db, schema := w.scope()
	m.Item(locales.AgentScopeDefault()).Radio(db == "" && schema == "").
		OnClick(func() { w.setScope("", "") })
	m.Separator()
	for _, name := range w.dbNames.Peek() {
		name := name
		m.Item(name).Radio(db == name).OnClick(func() { w.setScope(name, "") })
	}
	if db == "" || !driverCaps(w.app, w.connID).Schemas {
		return
	}
	m.Separator()
	m.Submenu(locales.AgentSchema(), func(sm *ui.Menu) {
		sm.Item(locales.WorkspaceDefaultSchema()).Radio(schema == "").
			OnClick(func() { w.setScope(db, "") })
		if w.schemaDB != db {
			sm.Item(locales.ObjectTreeLoading()).Disabled(true)
			return
		}
		for _, name := range w.schemaNames.Peek() {
			name := name
			sm.Item(name).Radio(schema == name).OnClick(func() { w.setScope(db, name) })
		}
	})
}

func (w *agentPanel) mentionMenu(m *ui.Menu) {
	tables := w.menuTables.Peek()
	if len(tables) == 0 {
		m.Item(locales.AgentMentionEmpty()).Disabled(true)
		return
	}
	for _, name := range tables {
		name := name
		m.Item(name).Checked(w.hasMention(name)).OnClick(func() { w.addMention(name) })
	}
}

var agentGrantKeys = []string{"insert", "update", "delete", "ddl"}

// connEnv is the selected connection's environment label, "" when unmarked.
func (w *agentPanel) connEnv() string {
	if conn, ok := w.app.M.Lookup(w.connID); ok {
		return conn.Environment
	}
	return ""
}

// prod reports whether the panel's connection is marked Production: the
// engine makes the agent read-only there, so the panel says so and leaves
// the write grants alone.
func (w *agentPanel) prod() bool { return w.connEnv() == "prod" }

// readOnlyBanner tells Agent-mode users their connection is Production
// before they ask for a write.
func (w *agentPanel) readOnlyBanner() {
	ui.Show(func() bool { return w.prod() && w.mode.Get() == 1 }, func() {
		ui.Row().Style(widgets.Pad(4, 12), widgets.Gap(6), s.Align(s.Center), s.Background(widgets.ColorChrome),
			s.BorderWidth(0, 0, 1, 0), s.BorderColor(widgets.ColorSeparator)).Children(func() {
			ui.Icon(widgets.Icons.Lock).Style(s.Width(11), s.Height(11), s.TextColor(widgets.ColorDanger))
			ui.Text(locales.AgentEnvReadOnly()).Style(widgets.Fs(11), s.TextColor(widgets.ColorDanger), s.NoWrap(true))
		})
	}, func() {})
}

func (w *agentPanel) hasGrant(name string) bool {
	sess := w.currentSession()
	if sess == nil {
		return false
	}
	for _, g := range sess.Grants {
		if g == name {
			return true
		}
	}
	return false
}

// toggleGrant flips one write verb in the session's grant set (gate 3); each
// statement still needs approval.
func (w *agentPanel) toggleGrant(name string) {
	sess := w.currentSession()
	if sess == nil || w.app.Deps.Agent == nil || w.prod() {
		return
	}
	out := make([]string, 0, len(sess.Grants)+1)
	found := false
	for _, g := range sess.Grants {
		if g == name {
			found = true
			continue
		}
		out = append(out, g)
	}
	if !found {
		out = append(out, name)
	}
	if err := w.app.Deps.Agent.SetGrants(context.Background(), sess.ID, out); err != nil {
		w.status.Set(err.Error())
		return
	}
	w.patchSession(sess.ID, func(s *storage.AgentSession) { s.Grants = out })
}

func (w *agentPanel) hasMention(name string) bool {
	for _, m := range w.mentions.Peek() {
		if m == name {
			return true
		}
	}
	return false
}

func (w *agentPanel) addMention(name string) {
	if w.hasMention(name) {
		return
	}
	if len(w.mentions.Peek()) >= 8 {
		w.status.Set(locales.AgentMentionLimit())
		return
	}
	w.mentions.Set(append(append([]string(nil), w.mentions.Peek()...), name))
}

func (w *agentPanel) removeMention(name string) {
	out := make([]string, 0, len(w.mentions.Peek()))
	for _, m := range w.mentions.Peek() {
		if m != name {
			out = append(out, m)
		}
	}
	w.mentions.Set(out)
}

func (w *agentPanel) updateModelName() {
	if sess := w.currentSession(); sess != nil {
		w.modelName.Set(sess.Model)
		return
	}
	w.modelName.Set("")
}

func (w *agentPanel) buildLabels(sessions []storage.AgentSession) []string {
	out := make([]string, 0, len(sessions))
	seen := map[string]bool{}
	for _, sess := range sessions {
		title := sess.Title
		if title == "" {
			title = locales.AgentUntitled()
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

func (w *agentPanel) labelOf(sessID string) string {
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

func (w *agentPanel) selectSession() {
	label := w.sessionName.Peek()
	for i, sess := range w.sessions.Peek() {
		names := w.names.Peek()
		if i < len(names) && names[i] == label {
			w.draft.Set(false)
			w.currentID.Set(sess.ID)
			w.editMsg.Set(nil)
			w.errBar.Set("")
			w.turnHint.Set("")
			w.watermarkOK.Set(false)
			w.watermark.Set(0)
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
			w.updateScopeLabel()
			w.loadMentionTables()
			if db, _ := w.scope(); db != "" {
				w.loadAgentSchemas(db)
			}
			return
		}
	}
}

func (w *agentPanel) loadMessages() {
	id := w.currentID.Peek()
	if id == "" || w.app.Deps.Agent == nil {
		w.messages.Set(nil)
		return
	}
	msgs, err := w.app.Deps.Agent.GetMessages(context.Background(), id)
	if err != nil {
		w.status.Set(err.Error())
		return
	}
	calls := map[string]toolCallInfo{}
	for _, m := range msgs {
		var c agentContent
		if json.Unmarshal([]byte(m.Content), &c) != nil {
			continue
		}
		for _, call := range c.ToolCalls {
			calls[call.ID] = toolCallInfo{name: call.Name, args: string(call.Args)}
		}
	}
	w.baseIn, w.baseOut, w.turnIn, w.turnOut = 0, 0, 0, 0
	for _, m := range msgs {
		if m.TokensIn != nil {
			w.baseIn += *m.TokensIn
		}
		if m.TokensOut != nil {
			w.baseOut += *m.TokensOut
		}
	}
	w.updateUsage()
	views := make([]agentMsgView, 0, len(msgs))
	for _, m := range msgs {
		v := parseAgentMessage(m)
		if v.role == "tool" {
			if info, ok := calls[v.callID]; ok {
				v.tools = []string{info.name}
				v.args = info.args
			}
		}
		views = append(views, v)
	}
	w.messages.Set(views)
	// Persisted tables now render inline with their tool message; drop the
	// live-only copies so a finished run does not show them twice.
	w.results.Set(nil)
	w.toolSteps.Set(nil)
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
	if len(c.Extra) > 0 {
		var ex struct {
			Tables []struct {
				Name string `json:"name"`
			} `json:"tables"`
		}
		if json.Unmarshal(c.Extra, &ex) == nil {
			for _, t := range ex.Tables {
				if t.Name != "" {
					v.mentions = append(v.mentions, t.Name)
				}
			}
		}
	}
	for _, call := range c.ToolCalls {
		v.tools = append(v.tools, call.Name)
	}
	if c.Result != nil {
		v.result = c.Result.Content
		v.callID = c.Result.CallID
		v.isError = c.Result.IsError
		if t := c.Result.Table; t != nil && len(t.Columns) > 0 {
			v.table = &agentResult{
				id: "hist-" + v.id, callID: c.Result.CallID,
				columns: t.Columns, rows: t.Rows, truncated: t.Truncated,
			}
		}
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

func (w *agentPanel) openTrace() {
	if !w.traceOn || w.app.Deps.Traces == nil {
		return
	}
	id := w.currentID.Peek()
	if id == "" {
		return
	}
	tr := w.app.Deps.Traces
	w.traceOpen.Set(true)
	w.traceBody.Set("")
	w.traceBusy.Set(true)
	go func() {
		text, err := tr.GetTrace(context.Background(), id)
		w.post(func() {
			w.traceBusy.Set(false)
			if err != nil {
				w.traceBody.Set(err.Error())
				return
			}
			w.traceBody.Set(text)
		})
	}()
}

func (w *agentPanel) clearTrace() {
	if w.app.Deps.Traces == nil {
		return
	}
	if err := w.app.Deps.Traces.ClearTraces(context.Background()); err != nil {
		w.status.Set(err.Error())
		return
	}
	w.traceBody.Set("")
	w.status.Set(locales.AgentTraceCleared())
}

// traceText caps what the dialog draws; Copy still gets the whole file.
func traceText(raw string) string {
	const max = 200_000
	if len(raw) <= max {
		return raw
	}
	return raw[:max] + fmt.Sprintf("\n\n… %d more bytes", len(raw)-max)
}

func (w *agentPanel) traceDialog() {
	ui.DialogFor(w.traceOpen, func(_ bool, panel ui.Element) {
		panel.Style(s.Width(760))
		close := func() { w.traceOpen.Set(false) }
		ui.Column().Style(widgets.Gap(10)).Children(func() {
			ui.Text(locales.AgentTraceTitle()).Style(widgets.Fs(15), s.FontWeight(s.Semibold), s.TextColor(widgets.ColorTextPrimary))
			ui.Text(locales.AgentTraceHint()).Style(welcomeHint)
			ui.Show(func() bool { return w.traceBusy.Get() }, func() {
				ui.Spinner().Style(s.Width(14), s.Height(14))
			}, func() {})
			ui.Show(func() bool { return !w.traceBusy.Get() && w.traceBody.Get() != "" }, func() {
				ui.ScrollView().Style(s.MaxHeight(440), s.Width(s.Fill), s.Background(widgets.ColorChrome), widgets.Pad(8)).Children(func() {
					ui.Text(func() string { return traceText(w.traceBody.Get()) }).
						Style(s.Font("monospace"), widgets.Fs(11), s.TextColor(widgets.ColorTextPrimary)).Selectable()
				})
			}, func() {})
			ui.Show(func() bool { return !w.traceBusy.Get() && w.traceBody.Get() == "" }, func() {
				ui.Text(locales.AgentTraceEmpty()).Style(welcomeHint)
			}, func() {})
			ui.Row().Style(widgets.Gap(8), s.Justify(s.End)).Children(func() {
				ui.Button(locales.AgentTraceCopy()).Disabled(func() bool {
					return w.traceBody.Get() == ""
				}).OnClick(func() {
					ui.Current().Clipboard().SetText(w.traceBody.Peek())
					w.status.Set(locales.AgentTraceCopied())
				})
				ui.Button(locales.AgentTraceClear()).OnClick(w.clearTrace)
				ui.PrimaryButton(locales.CommonClose()).OnClick(close)
			})
		})
	})
}

func (w *agentPanel) beginEdit(m agentMsgView) {
	if w.running.Peek() || strings.HasPrefix(m.id, "local-") {
		return
	}
	w.editMsg.Set(&agentEdit{msgID: m.id, text: m.text, mentions: append([]string(nil), m.mentions...)})
	w.composer.Set(m.text)
	w.mentions.Set(append([]string(nil), m.mentions...))
}

func (w *agentPanel) cancelEdit() {
	w.editMsg.Set(nil)
	w.composer.Set("")
	w.mentions.Set(nil)
}

func (w *agentPanel) send() {
	if w.running.Peek() || w.app.Deps.Agent == nil {
		return
	}
	if len(w.txStmts.Peek()) > 0 {
		w.errBar.Set(locales.AgentErrTxPending())
		return
	}
	text := strings.TrimSpace(w.composer.Peek())
	if text == "" {
		return
	}
	if !w.ready.Peek() {
		w.setupOpen.Set(true)
		w.status.Set(locales.AgentNeedProvider())
		return
	}
	sess := w.currentID.Peek()
	if sess == "" {
		mode := "ask"
		if w.mode.Peek() == 1 {
			mode = "agent"
		}
		created, err := w.app.Deps.Agent.CreateSession(context.Background(), w.connID, mode)
		if err != nil {
			w.errBar.Set(err.Error())
			return
		}
		sess = created.ID
		w.draft.Set(false)
		w.loadSessions(sess)
		w.sessionName.Set(w.labelOf(sess))
	}
	mentions := extractMentions(text, w.menuTables.Peek(), w.mentions.Peek())
	edit := w.editMsg.Peek()
	// A new turn starts with a clean card area: decided approvals stay
	// readable during their turn, then go.
	if decided := w.decidedCards(); len(decided) > 0 {
		w.cards.Set(decided)
	}
	w.composer.Set("")
	w.editMsg.Set(nil)
	w.mentions.Set(nil)
	w.errBar.Set("")
	w.turnHint.Set("")
	w.toolSteps.Set(nil)
	w.turnIn, w.turnOut = 0, 0
	w.updateUsage()
	w.watermarkOK.Set(false)
	w.running.Set(true)
	w.live.Set("")
	w.thinking.Set("")
	w.status.Set(locales.AgentThinking())
	w.messages.Set(append(w.messages.Peek(), agentMsgView{
		id: fmt.Sprintf("local-%d", time.Now().UnixNano()), role: "user", text: text, mentions: mentions,
	}))
	w.scrollBottom()
	agent := w.app.Deps.Agent
	go func() {
		var err error
		if edit != nil {
			err = agent.EditResend(context.Background(), sess, edit.msgID, text, mentions)
		} else {
			err = agent.SendMessage(context.Background(), sess, text, mentions)
		}
		w.post(func() {
			canceled := err != nil && strings.Contains(strings.ToLower(err.Error()), "cancel")
			partial := strings.TrimSpace(w.live.Peek())
			w.running.Set(false)
			w.live.Set("")
			w.thinking.Set("")
			if canceled {
				w.status.Set(locales.AgentCanceled())
				// Keep what had streamed before the stop rather than
				// discarding a nearly finished answer.
				if partial != "" {
					w.messages.Set(append(w.messages.Peek(), agentMsgView{
						id:   fmt.Sprintf("local-cancel-%d", time.Now().UnixNano()),
						role: "assistant", text: partial,
					}))
					return
				}
				w.loadMessages()
				return
			}
			if err != nil {
				w.status.Set(locales.AgentFailed(err.Error()))
			} else {
				w.status.Set(locales.AgentReady())
			}
			w.loadMessages()
		})
	}()
}

func (w *agentPanel) cancel() {
	if w.app.Deps.Agent == nil || w.currentID.Peek() == "" {
		return
	}
	_ = w.app.Deps.Agent.Cancel(context.Background(), w.currentID.Peek())
	w.status.Set(locales.AgentCanceled())
}

func (w *agentPanel) decide(c agentCard, approve bool, scope, reason string) {
	if w.app.Deps.Agent == nil {
		return
	}
	var err error
	if approve {
		err = w.app.Deps.Agent.Approve(context.Background(), c.id, scope)
	} else {
		err = w.app.Deps.Agent.Reject(context.Background(), c.id, reason)
	}
	if err != nil {
		w.errBar.Set(err.Error())
		return
	}
	status := "approved"
	if !approve {
		status = "rejected"
	}
	w.finishCard(c.id, status, reason)
	w.status.Set(locales.AgentReady())
}

// finishCard freezes a decided card in place, so the turn keeps a record of
// what was approved or rejected and why.
func (w *agentPanel) finishCard(id, status, reason string) {
	cards := append([]agentCard(nil), w.cards.Peek()...)
	for i := range cards {
		if cards[i].id == id {
			cards[i].status = status
			cards[i].reason = reason
		}
	}
	w.cards.Set(cards)
	delete(w.cardReasons, id)
}

// decidedCards removes the cards already approved or rejected.
func (w *agentPanel) decidedCards() []agentCard {
	cards := w.cards.Peek()
	out := make([]agentCard, 0, len(cards))
	for _, c := range cards {
		if c.status == "" {
			out = append(out, c)
		}
	}
	if len(out) == len(cards) {
		return cards
	}
	return out
}

// reasonFor is the rejection reason box of one card, kept across renders.
func (w *agentPanel) reasonFor(id string) *ui.Signal[string] {
	if w.cardReasons == nil {
		w.cardReasons = map[string]*ui.Signal[string]{}
	}
	if sig, ok := w.cardReasons[id]; ok {
		return sig
	}
	sig := ui.NewSignal("")
	w.cardReasons[id] = sig
	return sig
}

func (w *agentPanel) removeCard(id string) {
	cards := w.cards.Peek()
	out := make([]agentCard, 0, len(cards))
	for _, c := range cards {
		if c.id != id {
			out = append(out, c)
		}
	}
	w.cards.Set(out)
}

func (w *agentPanel) newSession() {
	// A new chat is a draft: nothing is stored until the first message, so
	// history does not fill with empty sessions.
	w.draft.Set(true)
	w.currentID.Set("")
	w.sessionName.Set(locales.AgentNewChat())
	w.editMsg.Set(nil)
	w.messages.Set(nil)
	w.live.Set("")
	w.thinking.Set("")
	w.turnHint.Set("")
	w.errBar.Set("")
	w.toolSteps.Set(nil)
	w.watermarkOK.Set(false)
	w.watermark.Set(0)
	w.tokens.Set("")
	w.baseIn, w.baseOut, w.turnIn, w.turnOut = 0, 0, 0, 0
	w.cards.Set(nil)
	w.cardReasons = nil
	w.txStmts.Set(nil)
	w.results.Set(nil)
	w.updateModelName()
	w.updateScopeLabel()
	w.loadMentionTables()
	if db, _ := w.scope(); db != "" {
		w.loadAgentSchemas(db)
	}
}

func (w *agentPanel) tx(commit bool) {
	if w.app.Deps.Agent == nil || w.currentID.Peek() == "" || w.txBusy.Peek() {
		return
	}
	sess := w.currentID.Peek()
	agent := w.app.Deps.Agent
	w.txBusy.Set(true)
	go func() {
		var err error
		if commit {
			err = agent.CommitTx(context.Background(), sess)
		} else {
			err = agent.RollbackTx(context.Background(), sess)
		}
		w.post(func() {
			w.txBusy.Set(false)
			if err != nil {
				w.errBar.Set(err.Error())
				return
			}
			w.txStmts.Set(nil)
			w.txOpen.Set(false)
			w.status.Set(locales.AgentReady())
			w.loadMessages()
		})
	}()
}

func (w *agentPanel) saveProvider() {
	if w.app.Deps.AgentSettings == nil {
		return
	}
	model := strings.TrimSpace(w.provModel.Peek())
	if model == "" {
		w.status.Set(locales.AgentNeedModel())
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
	saved, err := w.app.Deps.AgentSettings.SaveProvider(context.Background(), p)
	if err != nil {
		w.status.Set(err.Error())
		return
	}
	key := strings.TrimSpace(w.provKey.Peek())
	if key != "" {
		if err := w.app.Deps.AgentSettings.SetProviderKey(context.Background(), saved.ID, key); err != nil {
			w.status.Set(err.Error())
			return
		}
		w.hasKey = true
	}
	if err := w.app.Deps.AgentSettings.SetDefaults(context.Background(), saved.ID, model); err != nil {
		w.status.Set(err.Error())
		return
	}
	w.providerID, w.providerModel = saved.ID, model
	w.hasSaved = true
	w.provKey.Set("")
	w.ready.Set(w.hasKey)
	w.setupOpen.Set(!w.hasKey)
	w.status.Set(locales.AgentProviderSaved())
}

func (w *agentPanel) testProvider() {
	if w.app.Deps.AgentSettings == nil || w.providerID == "" {
		w.status.Set(locales.AgentSaveFirst())
		return
	}
	model := strings.TrimSpace(w.provModel.Peek())
	settings := w.app.Deps.AgentSettings
	w.status.Set(locales.AgentTesting())
	go func() {
		err := settings.TestProvider(context.Background(), w.providerID, model)
		w.post(func() {
			if err != nil {
				w.status.Set(locales.AgentTestFailed(err.Error()))
			} else {
				w.status.Set(locales.AgentTestOK())
			}
		})
	}()
}

// --- events -----------------------------------------------------------------

func (w *agentPanel) subscribe() {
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
		call := strOf(m["callId"])
		if strOf(m["phase"]) == "start" {
			w.status.Set(locales.AgentRunningTool(strOf(m["name"])))
			w.toolSteps.Set(append(w.toolSteps.Peek(), agentToolStep{
				id: call, name: strOf(m["name"]), running: true,
			}))
			w.scrollBottom()
			return
		}
		errFlag, _ := m["isError"].(bool)
		steps := append([]agentToolStep(nil), w.toolSteps.Peek()...)
		found := false
		for i := range steps {
			if steps[i].id != call {
				continue
			}
			steps[i].summary = strOf(m["summary"])
			steps[i].args = strOf(m["args"])
			steps[i].result = strOf(m["result"])
			steps[i].isError = errFlag
			steps[i].running = false
			found = true
		}
		if !found {
			steps = append(steps, agentToolStep{
				id: call, name: strOf(m["name"]), summary: strOf(m["summary"]),
				args: strOf(m["args"]), result: strOf(m["result"]), isError: errFlag,
			})
		}
		w.toolSteps.Set(steps)
		w.scrollBottom()
	})
	on("agent:approval", func(m map[string]any) {
		offered, _ := m["autoOffered"].(bool)
		w.cards.Set(append(w.cards.Peek(), agentCard{
			id: strOf(m["approvalID"]), kind: "approval",
			sql: strOf(m["sql"]), class: strOf(m["class"]), verb: strOf(m["verb"]),
			warning: strOf(m["warning"]), explain: strOf(m["explain"]), autoOffered: offered,
		}))
		w.status.Set(locales.AgentApproval())
	})
	on("agent:plan", func(m map[string]any) {
		w.cards.Set(append(w.cards.Peek(), agentCard{
			id: strOf(m["planID"]), kind: "plan", goal: strOf(m["goal"]),
			statements: stringsOf(m["statements"]), impact: strOf(m["impact"]),
		}))
		w.status.Set(locales.AgentPlan())
	})
	on("agent:usage", func(m map[string]any) {
		w.turnIn += int(int64Of(m["tokensIn"]))
		w.turnOut += int(int64Of(m["tokensOut"]))
		if mark, ok := m["watermark"].(float64); ok && mark > 0 {
			w.watermark.Set(mark)
			w.watermarkOK.Set(true)
		}
		w.updateUsage()
	})
	on("agent:done", func(m map[string]any) {
		w.running.Set(false)
		w.live.Set("")
		w.thinking.Set("")
		w.status.Set(locales.AgentReady())
		w.turnHint.Set(doneHint(strOf(m["stopReason"]), m["deliveryWarning"] == true))
		w.loadMessages()
	})
	on("agent:error", func(m map[string]any) {
		w.running.Set(false)
		w.errBar.Set(agentErrorText(strOf(m["slug"]), strOf(m["detail"])))
		w.status.Set(locales.AgentReady())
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
		w.txStmts.Set(txStmtsOf(m["statements"]))
	})
	on("agent:compacted", func(m map[string]any) {
		w.status.Set(locales.AgentCompacted())
	})
}

func (w *agentPanel) post(fn func()) {
	if w.ctx != nil {
		w.ctx.Post(fn)
		return
	}
	post(w.app, fn)
}

func (w *agentPanel) ensureSubscribed() {
	if len(w.unsub) == 0 {
		w.subscribe()
	}
}

func (w *agentPanel) unsubscribe() {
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

// txStmtsOf reads the pending transaction's statements from an event.
func txStmtsOf(v any) []agentTxStmt {
	switch items := v.(type) {
	case []agentTxStmt:
		return items
	case []any:
		out := make([]agentTxStmt, 0, len(items))
		for _, item := range items {
			switch x := item.(type) {
			case agentTxStmt:
				out = append(out, x)
			case map[string]any:
				out = append(out, agentTxStmt{SQL: strOf(x["sql"]), Rows: int64Of(x["rows"])})
			}
		}
		return out
	}
	return nil
}

func int64Of(v any) int64 {
	switch n := v.(type) {
	case int:
		return int64(n)
	case int64:
		return n
	case float64:
		return int64(n)
	case string:
		var out int64
		fmt.Sscan(n, &out)
		return out
	}
	return 0
}

var _ = services.AgentDefaults{}

// currentSession is the selected session, or nil.
func (w *agentPanel) currentSession() *storage.AgentSession {
	id := w.currentID.Peek()
	for _, sess := range w.sessions.Peek() {
		if sess.ID == id {
			s := sess
			return &s
		}
	}
	return nil
}

func (w *agentPanel) scrollBottom() {
	w.bottom.ScrollIntoView(ui.ScrollIntoViewOptions{Align: s.End, Animation: &ui.Smooth})
}

func (w *agentPanel) resultRow(r agentResult) { w.resultTable(r) }

// resultTable renders one inline result grid, shared by live events and the
// tables restored from message history.
func (w *agentPanel) resultTable(r agentResult) {
	cols := make([]ui.TableColumn, 0, len(r.columns)+1)
	cols = append(cols, ui.TableColumn{Title: "#", Width: 44, RowHeader: true, Align: s.End})
	for i, name := range r.columns {
		cols = append(cols, ui.TableColumn{Title: name, ID: "c" + fmt.Sprint(i), Width: 140, MinWidth: 70, Sortable: true})
	}
	order := ui.NewSignal(ui.SortOrder{})
	rows := ui.NewMemoFunc(func() []agentRow {
		out := make([]agentRow, len(r.rows))
		for i, cells := range r.rows {
			out[i] = agentRow{index: i, cells: cells}
		}
		o := order.Get()
		if o.Column == "" {
			return out
		}
		ci, err := strconv.Atoi(strings.TrimPrefix(o.Column, "c"))
		if err != nil {
			return out
		}
		sort.SliceStable(out, func(i, j int) bool {
			less := agentCellLess(out[i].cells, out[j].cells, ci)
			if o.Descending {
				return !less && !agentCellEqual(out[i].cells, out[j].cells, ci)
			}
			return less
		})
		return out
	}, nil)
	ui.Column().Style(agentCardStyle).Children(func() {
		ui.Row().Style(widgets.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Text(locales.AgentResultRows(fmt.Sprint(len(r.rows)))).Style(agentCardTitle)
			if r.truncated {
				ui.Text(locales.AgentTruncated()).Style(agentKeyHint)
			}
			ui.Box().Style(s.Grow(1))
			ui.Box().Style(iconButton, s.Width(20), s.Height(20), s.Radius(4)).Role(ui.RoleButton).Focusable().
				Label(locales.AgentToolCopyResult()).Tooltip(locales.AgentToolCopyResult()).
				OnClick(func() {
					ui.Current().Clipboard().SetText(agentRowsTSV(r.columns, rows.Peek()))
					toast(w.app, locales.CommonCopied())
				}).Children(func() {
				ui.Icon(widgets.Icons.Copy).Style(s.Width(11), s.Height(11))
			})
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
			ui.Text(wtab.DisplayCell(x.cells[idx])).Style(gridCell)
		}).Sort(order).RowHeight(22).Style(s.Width(s.Fill), s.MaxHeight(260))
	})
}

// agentCellLess compares two result cells as numbers when both parse, else as
// text.
func agentCellLess(a, b []any, col int) bool {
	if col < 0 || col >= len(a) || col >= len(b) {
		return false
	}
	an, aok := agentNumber(a[col])
	bn, bok := agentNumber(b[col])
	if aok && bok {
		return an < bn
	}
	return wtab.DisplayCell(a[col]) < wtab.DisplayCell(b[col])
}

func agentCellEqual(a, b []any, col int) bool {
	if col < 0 || col >= len(a) || col >= len(b) {
		return true
	}
	return wtab.DisplayCell(a[col]) == wtab.DisplayCell(b[col])
}

func agentNumber(v any) (float64, bool) {
	n, err := strconv.ParseFloat(wtab.DisplayCell(v), 64)
	return n, err == nil
}

// agentRowsTSV renders the rows in their displayed order as tab-separated
// text, with the column names first.
func agentRowsTSV(columns []string, rows []agentRow) string {
	var b strings.Builder
	b.WriteString(strings.Join(columns, "\t"))
	b.WriteByte('\n')
	for _, row := range rows {
		for i, v := range row.cells {
			if i > 0 {
				b.WriteByte('\t')
			}
			text := strings.NewReplacer("\t", " ", "\n", " ", "\r", " ").Replace(wtab.DisplayCell(v))
			b.WriteString(text)
		}
		b.WriteByte('\n')
	}
	return b.String()
}

// filteredSessions is the history list: newest first (as the service
// returns them), narrowed by the search text. It reads signals, so the list
// follows new chats and typing.
func (w *agentPanel) filteredSessions() []storage.AgentSession {
	sessions := w.sessions.Get()
	q := strings.ToLower(strings.TrimSpace(w.historyQuery.Get()))
	if q == "" {
		return sessions
	}
	out := make([]storage.AgentSession, 0, len(sessions))
	for _, sess := range sessions {
		title := sess.Title
		if title == "" {
			title = locales.AgentUntitled()
		}
		if strings.Contains(strings.ToLower(title), q) {
			out = append(out, sess)
		}
	}
	return out
}

// historyRow is one chat in the history dialog: title, mode tag, and when it
// was last used.
func (w *agentPanel) historyRow(sess storage.AgentSession) {
	active := func() bool { return w.currentID.Get() == sess.ID }
	title := sess.Title
	if title == "" {
		title = locales.AgentUntitled()
	}
	row := ui.Row().Style(widgets.Pad(6, 8), widgets.Gap(6), s.Align(s.Center), s.Radius(5),
		s.When(active, s.Background(widgets.ColorAccentSoft))).
		Role(ui.RoleButton).Focusable().Label(title).
		OnClick(func() { w.chooseSession(sess.ID) }).
		ContextMenu(func(m *ui.Menu) {
			s := sess
			m.Item(locales.AgentRename()).OnClick(func() { w.rename.Set(&s) })
			m.Item(locales.AgentDeleteSession()).Danger().OnClick(func() { w.remove.Set(&s) })
		})
	row.Children(func() {
		ui.Column().Style(widgets.Gap(1), s.Grow(1), s.MinWidth(0)).Children(func() {
			ui.Text(title).Style(widgets.Fs(12), s.TextColor(widgets.ColorTextPrimary), s.NoWrap(true), s.MaxLines(1))
			if sess.Mode == "agent" {
				ui.Text(locales.AgentModeAgent()).Style(widgets.Fs(10), s.TextColor(widgets.ColorTextTertiary))
			}
		})
		if stamp := formatSessionTime(sess.UpdatedAt); stamp != "" {
			ui.Text(stamp).Style(widgets.Fs(10), s.TextColor(widgets.ColorTextTertiary), s.NoWrap(true))
		}
	})
}

// chooseSession switches to a chat from the history dialog.
func (w *agentPanel) chooseSession(id string) {
	for i, sess := range w.sessions.Peek() {
		if sess.ID != id {
			continue
		}
		if names := w.names.Peek(); i < len(names) {
			w.sessionName.Set(names[i])
		}
		w.selectSession()
		w.historyOpen.Set(false)
		return
	}
}

// formatSessionTime stamps a chat's last update compactly: today's time,
// this year's month and day, or the full date.
func formatSessionTime(v time.Time) string {
	if v.IsZero() {
		return ""
	}
	t := v.Local()
	now := time.Now()
	if t.Year() == now.Year() && t.YearDay() == now.YearDay() {
		return t.Format("15:04")
	}
	if t.Year() == now.Year() {
		return t.Format("01-02 15:04")
	}
	return t.Format("2006-01-02")
}

// clearSessions deletes this connection's chats. Other connections keep
// theirs: the panel shows one connection at a time, so its "clear all" must
// not reach further.
func (w *agentPanel) clearSessions() {
	if w.app.Deps.Agent == nil {
		return
	}
	w.clearAll.Set(false)
	agent := w.app.Deps.Agent
	go func() {
		sessions, err := agent.ListSessions(context.Background(), w.connID)
		if err == nil {
			for _, sess := range sessions {
				if err = agent.DeleteSession(context.Background(), sess.ID); err != nil {
					break
				}
			}
		}
		w.post(func() {
			if err != nil {
				w.status.Set(err.Error())
				return
			}
			w.currentID.Set("")
			w.messages.Set(nil)
			w.results.Set(nil)
			w.status.Set(locales.AgentClearedAll())
			w.loadSessions("")
		})
	}()
}

func (w *agentPanel) sessionDialogs() {
	ui.DialogFor(w.historyOpen, func(_ bool, panel ui.Element) {
		panel.Style(s.Width(460))
		ui.Column().Style(widgets.Gap(10), s.Height(430)).Children(func() {
			ui.Row().Style(widgets.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text(locales.AgentHistoryTitle()).Style(widgets.Fs(15), s.FontWeight(s.Semibold),
					s.TextColor(widgets.ColorTextPrimary))
				ui.Box().Style(s.Grow(1))
				ui.Button(locales.AgentClearAll()).Style(s.Height(22), widgets.Fs(11)).
					Disabled(func() bool { return len(w.sessions.Get()) == 0 }).
					OnClick(func() {
						w.historyOpen.Set(false)
						w.clearAll.Set(true)
					})
			})
			input := ui.TextInput(w.historyQuery).Search().
				Placeholder(locales.AgentSearchSessions()).
				Label(locales.AgentSearchSessions())
			input.Style(s.Width(s.Fill)).Focus()
			ui.ScrollView().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
				ui.Column().Style(widgets.Gap(2)).Children(func() {
					ui.For(func() []storage.AgentSession { return w.filteredSessions() },
						func(sess storage.AgentSession) string { return sess.ID }, w.historyRow)
					ui.Show(func() bool { return len(w.filteredSessions()) == 0 }, func() {
						ui.Text(func() string {
							if strings.TrimSpace(w.historyQuery.Get()) != "" {
								return locales.AgentNoMatches()
							}
							return locales.AgentNoSessions()
						}).Style(welcomeHint)
					}, func() {})
				})
			})
			ui.Row().Style(widgets.Gap(8), s.Justify(s.End)).Children(func() {
				ui.Button(locales.CommonClose()).OnClick(func() { w.historyOpen.Set(false) })
			})
		})
	})

	ui.DialogFor(w.clearAll, func(bool, ui.Element) {
		ui.Column().Style(s.Width(420), widgets.Gap(10)).Children(func() {
			ui.Text(locales.AgentClearAllTitle()).Style(widgets.Fs(15), s.FontWeight(s.Semibold),
				s.TextColor(widgets.ColorTextPrimary))
			ui.Text(locales.AgentClearAllConfirm()).Style(welcomeHint)
			ui.Row().Style(widgets.Gap(8), s.Justify(s.End)).Children(func() {
				ui.Button(locales.CommonCancel()).OnClick(func() { w.clearAll.Set(false) })
				ui.Button(locales.CommonDelete()).Style(s.TextColor(widgets.ColorDanger)).OnClick(w.clearSessions)
			})
		})
	})

	ui.DialogFor(w.rename, func(sess *storage.AgentSession, panel ui.Element) {
		panel.Style(s.Width(420))
		name := ui.NewSignal(sess.Title)
		close := func() { w.rename.Set(nil) }
		save := func() {
			title := strings.TrimSpace(name.Peek())
			if title == "" || w.app.Deps.Agent == nil {
				return
			}
			if err := w.app.Deps.Agent.RenameSession(context.Background(), sess.ID, title); err != nil {
				w.status.Set(err.Error())
				return
			}
			close()
			w.loadSessions(sess.ID)
			w.sessionName.Set(w.labelOf(sess.ID))
		}
		ui.Column().Style(widgets.Gap(10)).Children(func() {
			ui.Text(locales.AgentRenameTitle()).Style(widgets.Fs(15), s.FontWeight(s.Semibold), s.TextColor(widgets.ColorTextPrimary))
			ui.TextInput(name).Style(s.Width(s.Fill))
			ui.Row().Style(widgets.Gap(8), s.Justify(s.End)).Children(func() {
				ui.Button(locales.CommonCancel()).OnClick(close)
				ui.PrimaryButton(locales.AgentSave()).OnClick(save)
			})
		})
	})

	ui.DialogFor(w.remove, func(sess *storage.AgentSession, panel ui.Element) {
		panel.Style(s.Width(440))
		close := func() { w.remove.Set(nil) }
		del := func() {
			if w.app.Deps.Agent == nil {
				return
			}
			if err := w.app.Deps.Agent.DeleteSession(context.Background(), sess.ID); err != nil {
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
		ui.Column().Style(widgets.Gap(10)).Children(func() {
			ui.Text(locales.AgentDeleteTitle()).Style(widgets.Fs(15), s.FontWeight(s.Semibold), s.TextColor(widgets.ColorTextPrimary))
			ui.Text(locales.AgentDeleteMessage(displayTitle(sess.Title))).Style(welcomeHint)
			ui.Row().Style(widgets.Gap(8), s.Justify(s.End)).Children(func() {
				ui.Button(locales.CommonCancel()).OnClick(close)
				ui.Button(locales.AgentDelete()).Style(s.TextColor(widgets.ColorDanger)).OnClick(del)
			})
		})
	})

	ui.DialogFor(w.modelEdit, func(sess *storage.AgentSession, panel ui.Element) {
		panel.Style(s.Width(460))
		model := ui.NewSignal(sess.Model)
		close := func() { w.modelEdit.Set(nil) }
		save := func() {
			name := strings.TrimSpace(model.Peek())
			if name == "" || w.app.Deps.Agent == nil {
				return
			}
			provider := sess.ProviderID
			if provider == "" {
				provider = w.providerID
			}
			if err := w.app.Deps.Agent.SetSessionModel(context.Background(), sess.ID, provider, name); err != nil {
				w.status.Set(err.Error())
				return
			}
			close()
			w.loadSessions(sess.ID)
			w.sessionName.Set(w.labelOf(sess.ID))
		}
		ui.Column().Style(widgets.Gap(10)).Children(func() {
			ui.Text(locales.AgentModelTitle()).Style(widgets.Fs(15), s.FontWeight(s.Semibold), s.TextColor(widgets.ColorTextPrimary))
			ui.Text(locales.AgentModelHint()).Style(welcomeHint)
			provider := sess.ProviderID
			if provider == "" {
				provider = w.providerID
			}
			ui.Combobox(model, func() []string { return w.providerModels(provider) }).
				Placeholder(locales.AgentModel()).Style(s.Width(s.Fill))
			ui.Row().Style(widgets.Gap(8), s.Justify(s.End)).Children(func() {
				ui.Button(locales.CommonCancel()).OnClick(close)
				ui.PrimaryButton(locales.AgentSave()).OnClick(save)
			})
		})
	})
}

func displayTitle(title string) string {
	if title == "" {
		return locales.AgentUntitled()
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

// agentErrorText turns an agent:* error slug into copy, keeping the raw
// detail for unexpected failures.
func agentErrorText(slug, detail string) string {
	switch slug {
	case "agent.env-readonly":
		return locales.AgentErrEnvReadonly()
	case "agent.tx-pending-block":
		return locales.AgentErrTxPending()
	}
	if detail != "" {
		return locales.AgentFailed(detail)
	}
	if slug != "" {
		return locales.AgentFailed(slug)
	}
	return locales.AgentErrGeneric()
}

// errorBar keeps a failed turn visible above the composer until dismissed,
// instead of letting the status line overwrite it.
func (w *agentPanel) errorBar() {
	ui.Show(func() bool { return w.errBar.Get() != "" }, func() {
		ui.Row().Style(widgets.Pad(6, 12), widgets.Gap(8), s.Align(s.Center), s.Background(widgets.ColorChrome),
			s.BorderWidth(1, 0, 0, 0), s.BorderColor(widgets.ColorSeparator)).Children(func() {
			ui.Text(func() string { return w.errBar.Get() }).Style(widgets.Fs(11), s.TextColor(widgets.ColorDanger),
				s.Grow(1), s.LineHeight(1.35), s.MaxLines(3)).Selectable()
			ui.Box().Style(iconButton, s.Width(20), s.Height(20), s.Radius(4)).Role(ui.RoleButton).Focusable().
				Label(locales.CommonClose()).Tooltip(locales.CommonClose()).
				OnClick(func() { w.errBar.Set("") }).Children(func() {
				ui.Icon(widgets.Icons.Close).Style(s.Width(10), s.Height(10))
			})
		})
	}, func() {})
}

// sqlBlock shows a ```sql block with the default copy header plus the two
// ways into the editor: insert at the cursor, or a new query tab.
func (w *agentPanel) sqlBlock(b *markdown.CodeBlockView) {
	ui.Column().Style(widgets.Gap(4)).Children(func() {
		markdown.DefaultCodeBlock(b)
		ui.Row().Style(widgets.Gap(6), s.Justify(s.End)).Children(func() {
			ui.Button(locales.AgentSqlInsert()).Style(s.Height(20), widgets.Fs(10)).
				Disabled(func() bool { return b.Open() }).
				OnClick(func() { w.insertAgentSQL(b.Code()) })
			ui.Button(locales.AgentSqlNewTab()).Style(s.Height(20), widgets.Fs(10)).
				Disabled(func() bool { return b.Open() }).
				OnClick(func() { w.openAgentSQL(b.Code()) })
		})
	})
}

// insertAgentSQL puts the block at the active query editor's cursor.
func (w *agentPanel) insertAgentSQL(sql string) {
	tab := activeTab(w.app)
	if tab == nil || tab.Kind != wtab.TabQuery || tab.Buffer == nil {
		toast(w.app, locales.AgentSqlNoEditor())
		return
	}
	pos := tab.State.Cursor()
	tab.Buffer.Edit(editor.Edit{Start: pos, End: pos, Text: sql})
	toast(w.app, locales.AgentSqlInserted())
}

// openAgentSQL opens the block in a new query tab in the session's scope.
func (w *agentPanel) openAgentSQL(sql string) {
	db, schema := w.scope()
	newQueryTab(w.app, w.connID, sql, locales.AgentSqlTabTitle(), db, schema, "", "")
}

// agentMarkdownText keeps the single line breaks an assistant writes, as
// the Vue panel's breaks:true did: a bare newline outside a code fence
// becomes a hard break, so prose does not reflow into one paragraph.
func agentMarkdownText(src string) string {
	if !strings.Contains(src, "\n") {
		return src
	}
	lines := strings.Split(src, "\n")
	fenced := false
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			fenced = !fenced
			continue
		}
		if fenced || trimmed == "" || strings.HasSuffix(line, "  ") || strings.HasSuffix(line, "\\") {
			continue
		}
		lines[i] = line + "  "
	}
	return strings.Join(lines, "\n")
}

// toolCallInfo is an assistant message's tool call, joined to its result
// when history loads so the tool row can name the call and show its args.
type toolCallInfo struct {
	name string
	args string
}

// toolStepRow draws a tool call made during this turn.
func (w *agentPanel) toolStepRow(st agentToolStep) {
	w.toolCard(st.id, st.name, st.summary, st.args, st.result, st.isError, st.running, st.table)
}

// toolOpenFor is a tool card's expanded state, kept across renders.
func (w *agentPanel) toolOpenFor(id string) *ui.Signal[bool] {
	if w.toolOpen == nil {
		w.toolOpen = map[string]*ui.Signal[bool]{}
	}
	if sig, ok := w.toolOpen[id]; ok {
		return sig
	}
	sig := ui.NewSignal(false)
	w.toolOpen[id] = sig
	return sig
}

// toolCard is one tool call: its name and summary while it runs, and its
// arguments, result and result table when expanded. An error tints it.
func (w *agentPanel) toolCard(id, name, summary, args, result string, isError, running bool, table *agentResult) {
	open := w.toolOpenFor(id)
	style := agentCardStyle
	if isError {
		style = s.Of(agentCardStyle, s.BorderColor(widgets.ColorDanger))
	}
	ui.Column().Style(style).Children(func() {
		ui.Row().Style(widgets.Gap(6), s.Align(s.Center)).Role(ui.RoleButton).Focusable().
			Label(name).OnClick(func() { open.Set(!open.Peek()) }).Children(func() {
			if running {
				ui.Spinner().Style(s.Width(10), s.Height(10))
			} else {
				ui.Icon(widgets.Icons.ChevronDown).Style(s.Width(10), s.Height(10), s.Rotate(func() float32 {
					if open.Get() {
						return 0
					}
					return -90
				}))
			}
			ui.Text(name).Style(agentCardTitle)
			if summary != "" {
				ui.Text(summary).Style(widgets.Fs(11), s.TextColor(widgets.ColorTextSecondary), s.NoWrap(true), s.MaxLines(1))
			}
			ui.Box().Style(s.Grow(1))
			if name == "run_sql" {
				if sql := toolSQL(args); sql != "" {
					ui.Box().Style(iconButton, s.Width(20), s.Height(20), s.Radius(4)).Role(ui.RoleButton).Focusable().
						Label(locales.AgentToolCopySql()).Tooltip(locales.AgentToolCopySql()).
						OnClick(func() {
							ui.Current().Clipboard().SetText(sql)
							toast(w.app, locales.CommonCopied())
						}).Children(func() {
						ui.Icon(widgets.Icons.Copy).Style(s.Width(11), s.Height(11))
					})
				}
			}
		})
		ui.Show(func() bool { return open.Get() }, func() {
			if args != "" {
				ui.Text(prettyJSON(args)).Style(agentMono).Selectable()
			}
			if result != "" {
				ui.Text(truncateText(result, 6000)).Style(agentMono).Selectable()
			}
			if table != nil {
				w.resultTable(*table)
			}
		}, func() {})
	})
}

// toolSQL reads the sql argument of a run_sql call.
func toolSQL(args string) string {
	var v struct {
		SQL string `json:"sql"`
	}
	if json.Unmarshal([]byte(args), &v) == nil {
		return v.SQL
	}
	return ""
}

// prettyJSON indents args for reading, leaving unparsable text as it came.
func prettyJSON(raw string) string {
	var out bytes.Buffer
	if json.Indent(&out, []byte(raw), "", "  ") != nil {
		return raw
	}
	return out.String()
}

// updateUsage shows the session's cumulative tokens and estimated cost.
func (w *agentPanel) updateUsage() {
	in, out := w.baseIn+w.turnIn, w.baseOut+w.turnOut
	total := in + out
	if total == 0 {
		w.tokens.Set("")
		return
	}
	text := locales.AgentTokensTotal(humanTokens(total))
	if cost, ok := w.estimateCost(in, out); ok {
		text += " · " + cost
	}
	w.tokens.Set(text)
}

// estimateCost prices the session's tokens with the model's configured
// rates, if any.
func (w *agentPanel) estimateCost(in, out int) (string, bool) {
	if len(w.pricing) == 0 {
		return "", false
	}
	model := ""
	if sess := w.currentSession(); sess != nil {
		model = sess.Model
	}
	if model == "" {
		model = w.providerModel
	}
	price, ok := w.pricing[model]
	if !ok {
		for name, p := range w.pricing {
			if strings.EqualFold(name, model) {
				price, ok = p, true
				break
			}
		}
	}
	if !ok || price.InputPer1M <= 0 && price.OutputPer1M <= 0 {
		return "", false
	}
	cost := (float64(in)*price.InputPer1M + float64(out)*price.OutputPer1M) / 1_000_000
	return fmt.Sprintf("$%.4f", cost), true
}

// humanTokens shortens a token count for the status bar.
func humanTokens(n int) string {
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1_000_000)
	case n >= 10_000:
		return fmt.Sprintf("%dk", n/1000)
	case n >= 1_000:
		return fmt.Sprintf("%.1fk", float64(n)/1000)
	}
	return fmt.Sprint(n)
}

// doneHint explains why a turn stopped early.
func doneHint(stopReason string, deliveryWarning bool) string {
	switch stopReason {
	case "max_iterations":
		return locales.AgentHintMaxIterations()
	case "token_budget":
		return locales.AgentHintTokenBudget()
	}
	if deliveryWarning {
		return locales.AgentHintDelivery()
	}
	return ""
}

// loadAgentSchemas caches the schemas of db for the scope menu, which cannot
// fetch while it is open.
func (w *agentPanel) loadAgentSchemas(db string) {
	if db == "" || w.app.Deps.Metadata == nil || !driverCaps(w.app, w.connID).Schemas {
		return
	}
	if w.schemaDB == db {
		return
	}
	w.schemaDB = db
	w.schemaNames.Set(nil)
	meta, connID := w.app.Deps.Metadata, w.connID
	go func() {
		schemas, err := meta.ListSchemas(context.Background(), connID, db)
		if err != nil {
			return
		}
		w.post(func() {
			if w.schemaDB == db {
				w.schemaNames.Set(schemas)
			}
		})
	}()
}

// updateMentionSuggest shows the tables matching the @token the caret is in.
func (w *agentPanel) updateMentionSuggest(input *ui.TextAreaElement) {
	if w.atOpen == nil {
		return
	}
	text := []rune(w.composer.Peek())
	_, end := input.TextSelection()
	if end <= 0 || end > len(text) {
		end = len(text)
	}
	start := end
	for start > 0 && !unicode.IsSpace(text[start-1]) && text[start-1] != '@' {
		start--
	}
	if start == 0 || text[start-1] != '@' || (start > 1 && !unicode.IsSpace(text[start-2])) {
		w.atOpen.Set(false)
		return
	}
	token := strings.ToLower(string(text[start:end]))
	if len([]rune(token)) > 40 {
		w.atOpen.Set(false)
		return
	}
	options := make([]string, 0, 8)
	for _, name := range w.menuTables.Peek() {
		if strings.Contains(strings.ToLower(name), token) {
			options = append(options, name)
			if len(options) == 8 {
				break
			}
		}
	}
	w.atStart, w.atEnd = start-1, end
	w.atIndex.Set(0)
	w.atOptions.Set(options)
	w.atOpen.Set(len(options) > 0)
}

// mentionSuggestPanel lists the matching tables under the composer.
func (w *agentPanel) mentionSuggestPanel(input *ui.TextAreaElement, panel ui.Element) {
	ui.Column().Style(widgets.Gap(1)).Children(func() {
		ui.For(func() []string { return w.atOptions.Get() }, func(name string) string { return name },
			func(name string) {
				idx := slices.Index(w.atOptions.Peek(), name)
				ui.Row().Style(widgets.Pad(3, 6), widgets.Gap(4), s.Align(s.Center), s.Radius(4),
					s.When(func() bool { return idx == w.atIndex.Get() }, s.Background(widgets.ColorAccentSoft)),
					s.Hover(s.Background(widgets.ColorHoverFill))).
					Role(ui.RoleButton).Focusable().Label(name).
					OnClick(func() {
						w.atIndex.Set(idx)
						w.chooseMention(input)
					}).Children(func() {
					ui.Text("@"+name).Style(widgets.Fs(12), s.TextColor(widgets.ColorTextPrimary), s.NoWrap(true))
				})
			})
	})
}

// chooseMention replaces the @token with the highlighted table and keeps it
// as a mention chip too.
func (w *agentPanel) chooseMention(input *ui.TextAreaElement) {
	options := w.atOptions.Peek()
	idx := w.atIndex.Peek()
	if idx < 0 || idx >= len(options) {
		w.atOpen.Set(false)
		return
	}
	name := options[idx]
	input.ReplaceText(w.atStart, w.atEnd, "@"+name+" ")
	w.addMention(name)
	w.atOpen.Set(false)
	input.Focus()
}

// extractMentions finds @table tokens in text that name a known table, adds
// the chips, and keeps at most eight.
func extractMentions(text string, tables, chips []string) []string {
	known := map[string]string{}
	for _, name := range tables {
		known[strings.ToLower(name)] = name
	}
	out := make([]string, 0, len(chips)+4)
	seen := map[string]bool{}
	add := func(name string) {
		key := strings.ToLower(name)
		if name == "" || seen[key] || len(out) >= 8 {
			return
		}
		seen[key] = true
		out = append(out, name)
	}
	for _, name := range chips {
		add(name)
	}
	for _, m := range mentionRe.FindAllStringSubmatch(text, -1) {
		if name, ok := known[strings.ToLower(m[1])]; ok {
			add(name)
		}
	}
	return out
}

var mentionRe = regexp.MustCompile(`@([A-Za-z_][A-Za-z0-9_$]*(?:\.[A-Za-z_][A-Za-z0-9_$]*)?)`)

// providerModels lists the saved models of a provider, for the session's
// model picker.
func (w *agentPanel) providerModels(providerID string) []string {
	for _, p := range w.providers {
		if p.ID != providerID {
			continue
		}
		out := make([]string, 0, len(p.Models))
		for _, m := range p.Models {
			if m.ID != "" {
				out = append(out, m.ID)
			}
		}
		return out
	}
	return nil
}
