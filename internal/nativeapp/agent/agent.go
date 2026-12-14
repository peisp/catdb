package agent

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

// AgentMsgView is one message parsed from storage.AgentMessage.Content.
type AgentMsgView struct {
	Id       string
	Role     string
	Text     string
	thinking string
	tools    []string
	args     string
	result   string
	isError  bool
	callID   string
	Table    *AgentResult
	notice   string
	count    int
	Mentions []string
}

// AgentToolStep is one tool call as it runs, and once it ends: its name,
// arguments, summary and result, so the transcript shows what the model did.
type AgentToolStep struct {
	Id      string
	Name    string
	Summary string
	Args    string
	Result  string
	isError bool
	running bool
	table   *AgentResult
}

// agentEdit is the user message being rewritten; sending runs EditResend.
type agentEdit struct {
	msgID    string
	text     string
	mentions []string
}

type AgentCard struct {
	Id          string
	Kind        string // approval | plan
	Sql         string
	Class       string
	Verb        string
	Warning     string
	explain     string
	goal        string
	statements  []string
	impact      string
	AutoOffered bool
	Status      string // "" pending, approved, rejected
	Reason      string
}

// AgentTxStmt is one statement awaiting commit, with the rows it touched.
type AgentTxStmt struct {
	SQL  string `json:"sql"`
	Rows int64  `json:"rows"`
}

type AgentResult struct {
	Id        string
	CallID    string
	Columns   []string
	Rows      [][]any
	Truncated bool
}

type AgentRow struct {
	Index int
	Cells []any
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

// AgentPanel is the native AI assistant: sessions, messages, streaming
// deltas, approvals, plans and the task transaction bar.
type AgentPanel struct {
	App      *core.App
	ctx      *ui.Context
	connID   string
	connName string

	Sessions      *ui.Signal[[]storage.AgentSession]
	names         *ui.Signal[[]string]
	sessionName   *ui.Signal[string]
	CurrentID     *ui.Signal[string]
	Draft         *ui.Signal[bool]
	Mode          *ui.Signal[int]
	Messages      *ui.Signal[[]AgentMsgView]
	Cards         *ui.Signal[[]AgentCard]
	cardReasons   map[string]*ui.Signal[string]
	ToolSteps     *ui.Signal[[]AgentToolStep]
	toolOpen      map[string]*ui.Signal[bool]
	TxStmts       *ui.Signal[[]AgentTxStmt]
	txOpen        *ui.Signal[bool]
	txBusy        *ui.Signal[bool]
	Results       *ui.Signal[[]AgentResult]
	live          *ui.Signal[string]
	thinking      *ui.Signal[string]
	Composer      *ui.Signal[string]
	Mentions      *ui.Signal[[]string]
	EditMsg       *ui.Signal[*agentEdit]
	MenuTables    *ui.Signal[[]string]
	atOpen        *ui.Signal[bool]
	atOptions     *ui.Signal[[]string]
	atIndex       *ui.Signal[int]
	atStart       int
	atEnd         int
	composerInput *ui.TextAreaElement
	dbNames       *ui.Signal[[]string]
	SchemaNames   *ui.Signal[[]string]
	schemaDB      string
	ScopeLabel    *ui.Signal[string]
	choicesOnce   bool
	Running       *ui.Signal[bool]
	Status        *ui.Signal[string]
	Tokens        *ui.Signal[string]
	watermark     *ui.Signal[float64]
	watermarkOK   *ui.Signal[bool]
	turnHint      *ui.Signal[string]
	Pricing       map[string]llmconfig.ModelPricing
	BaseIn        int
	BaseOut       int
	TurnIn        int
	TurnOut       int
	TraceOn       bool
	TraceOpen     *ui.Signal[bool]
	TraceBody     *ui.Signal[string]
	TraceBusy     *ui.Signal[bool]
	ErrBar        *ui.Signal[string]

	SetupOpen     *ui.Signal[bool]
	Ready         *ui.Signal[bool]
	Providers     []llmconfig.ProviderConfig
	providerID    string
	ProviderModel string
	hasKey        bool
	hasSaved      bool

	provType  *ui.Signal[int]
	ProvName  *ui.Signal[string]
	ProvBase  *ui.Signal[string]
	ProvModel *ui.Signal[string]
	ProvKey   *ui.Signal[string]

	HistoryOpen  *ui.Signal[bool]
	HistoryQuery *ui.Signal[string]
	Rename       *ui.Signal[*storage.AgentSession]
	Remove       *ui.Signal[*storage.AgentSession]
	ClearAll     *ui.Signal[bool]
	ModelEdit    *ui.Signal[*storage.AgentSession]
	modelName    *ui.Signal[string]
	bottom       ui.Element

	unsub []func()
}

// ToggleAgent shows or hides the right-side assistant panel. The panel is
// bound to the selected connection; switching connections closes it.
func ToggleAgent(a *core.App) {
	if a.AgentOpen.Peek() {
		CloseAgent(a)
		return
	}
	conn, ok := a.M.Selected()
	if !ok {
		core.Toast(a, locales.AgentNeedConn())
		return
	}
	if panel(a) == nil || panel(a).connID != conn.ID {
		if panel(a) != nil {
			panel(a).Unsubscribe()
		}
		a.Agent = NewAgentPanel(a, conn.ID, conn.Name)
	}
	a.AgentOpen.Set(true)
	panel(a).ensureSubscribed()
}

func CloseAgent(a *core.App) {
	a.AgentOpen.Set(false)
	if panel(a) != nil {
		panel(a).Unsubscribe()
	}
}

// panel is the open Agent panel, or nil.
func panel(a *core.App) *AgentPanel {
	p, _ := a.Agent.(*AgentPanel)
	return p
}

// ConnID is the connection the panel is scoped to.
func (p *AgentPanel) ConnID() string { return p.connID }

// AgentPane is the embedded right-hand panel: it shares the main window's
// height and never opens a child window. The split's own 1px divider is
// its left edge.
func AgentPane(a *core.App) {
	if panel(a) == nil {
		return
	}
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(widgets.ColorContent)).Children(func() {
		panel(a).View()
	})
}

func NewAgentPanel(a *core.App, connID, connName string) *AgentPanel {
	w := &AgentPanel{
		App: a, connID: connID, connName: connName,
		TraceOn: a.Deps.Traces != nil && a.Deps.Traces.TraceEnabled(context.Background()),
		Sessions: ui.NewSignalFunc[[]storage.AgentSession](nil, func(a, b []storage.AgentSession) bool {
			return reflect.DeepEqual(a, b)
		}),
		names: ui.NewSignalFunc[[]string](nil, func(a, b []string) bool {
			return reflect.DeepEqual(a, b)
		}),
		sessionName: ui.NewSignal(""),
		CurrentID:   ui.NewSignal(""),
		Draft:       ui.NewSignal(false),
		Mode:        ui.NewSignal(0),
		Messages: ui.NewSignalFunc[[]AgentMsgView](nil, func(a, b []AgentMsgView) bool {
			return reflect.DeepEqual(a, b)
		}),
		Cards: ui.NewSignalFunc[[]AgentCard](nil, func(a, b []AgentCard) bool {
			return reflect.DeepEqual(a, b)
		}),
		ToolSteps: ui.NewSignalFunc[[]AgentToolStep](nil, func(a, b []AgentToolStep) bool {
			return reflect.DeepEqual(a, b)
		}),
		TxStmts: ui.NewSignalFunc[[]AgentTxStmt](nil, func(a, b []AgentTxStmt) bool {
			return reflect.DeepEqual(a, b)
		}),
		txOpen: ui.NewSignal(false),
		txBusy: ui.NewSignal(false),
		Results: ui.NewSignalFunc[[]AgentResult](nil, func(a, b []AgentResult) bool {
			return reflect.DeepEqual(a, b)
		}),
		live:     ui.NewSignal(""),
		thinking: ui.NewSignal(""),
		Composer: ui.NewSignal(""),
		Mentions: ui.NewSignalFunc[[]string](nil, func(a, b []string) bool {
			return reflect.DeepEqual(a, b)
		}),
		EditMsg: ui.NewSignal[*agentEdit](nil),
		MenuTables: ui.NewSignalFunc[[]string](nil, func(a, b []string) bool {
			return reflect.DeepEqual(a, b)
		}),
		atOpen:    ui.NewSignal(false),
		atOptions: ui.NewSignalFunc[[]string](nil, func(a, b []string) bool { return reflect.DeepEqual(a, b) }),
		atIndex:   ui.NewSignal(0),
		dbNames: ui.NewSignalFunc[[]string](nil, func(a, b []string) bool {
			return reflect.DeepEqual(a, b)
		}),
		SchemaNames: ui.NewSignalFunc[[]string](nil, func(a, b []string) bool {
			return reflect.DeepEqual(a, b)
		}),
		ScopeLabel:   ui.NewSignal(locales.AgentScopeDefault()),
		Running:      ui.NewSignal(false),
		Status:       ui.NewSignal(""),
		Tokens:       ui.NewSignal(""),
		watermark:    ui.NewSignal(0.0),
		watermarkOK:  ui.NewSignal(false),
		turnHint:     ui.NewSignal(""),
		TraceOpen:    ui.NewSignal(false),
		TraceBody:    ui.NewSignal(""),
		TraceBusy:    ui.NewSignal(false),
		ErrBar:       ui.NewSignal(""),
		SetupOpen:    ui.NewSignal(false),
		Ready:        ui.NewSignal(false),
		provType:     ui.NewSignal(0),
		ProvName:     ui.NewSignal(""),
		ProvBase:     ui.NewSignal(""),
		ProvModel:    ui.NewSignal(""),
		ProvKey:      ui.NewSignal(""),
		HistoryOpen:  ui.NewSignal(false),
		HistoryQuery: ui.NewSignal(""),
		Rename:       ui.NewSignal[*storage.AgentSession](nil),
		Remove:       ui.NewSignal[*storage.AgentSession](nil),
		ClearAll:     ui.NewSignal(false),
		ModelEdit:    ui.NewSignal[*storage.AgentSession](nil),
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
	w.LoadMessages()
	return w
}

func (w *AgentPanel) View() {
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
				ui.For(w.Messages, func(m AgentMsgView) string { return m.Id }, w.messageRow)
				ui.For(w.ToolSteps, func(st AgentToolStep) string { return st.Id }, w.toolStepRow)
				ui.For(w.Results, func(r AgentResult) string { return r.Id }, w.resultRow)
				w.liveRow()
				w.bottom = ui.Box()
				ui.Show(func() bool {
					return len(w.Messages.Get()) == 0 && !w.Running.Get()
				}, func() {
					ui.Text(locales.AgentNoMessages()).Style(widgets.WelcomeHint)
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

func (w *AgentPanel) header() {
	ui.Row().Style(agentHeader).Children(func() {
		ui.Column().Style(widgets.Gap(1), s.MinWidth(0), s.MaxWidth(150)).Children(func() {
			ui.Text(locales.AgentTitle()).Style(widgets.Fs(14), s.FontWeight(s.Semibold), s.TextColor(widgets.ColorTextPrimary), s.NoWrap(true))
			ui.Row().Style(widgets.Gap(4), s.Align(s.Center)).Children(func() {
				driver := ""
				if conn, ok := w.App.M.Lookup(w.connID); ok {
					driver = conn.Driver
				}
				ui.Icon(widgets.DriverIcon(driver)).Style(s.Width(12), s.Height(12),
					s.TextColor(widgets.ColorTextSecondary))
				ui.Text(w.connName).Style(widgets.Fs(11), s.TextColor(widgets.ColorTextSecondary), s.NoWrap(true))
				ui.Text(func() string { return core.EnvLabel(w.connEnv()) }).Style(widgets.Fs(10),
					s.TextColor(func() s.Color {
						if w.Prod() {
							return widgets.ColorDanger
						}
						return widgets.ColorTextTertiary
					}), s.NoWrap(true)).Tooltip(func() string {
					if w.Prod() {
						return locales.AgentEnvProdTooltip()
					}
					return locales.AgentEnvUnmarkedTooltip()
				})
			})
		})
		ui.Box().Style(s.Grow(1))
		ui.Tabs(w.Mode, locales.AgentModeAsk(), locales.AgentModeAgent()).
			Style(widgets.TabRow).
			OnChange(func() {
				id := w.CurrentID.Peek()
				if id == "" || w.App.Deps.Agent == nil {
					return
				}
				mode := "ask"
				if w.Mode.Peek() == 1 {
					mode = "agent"
				}
				if err := w.App.Deps.Agent.SetMode(context.Background(), id, mode); err != nil {
					w.Status.Set(err.Error())
				}
			})
		ui.Box().Style(widgets.IconButton).Role(ui.RoleButton).Focusable().Label(locales.AgentProvider()).
			Tooltip(locales.AgentProvider()).OnClick(func() { w.SetupOpen.Set(!w.SetupOpen.Peek()) }).Children(func() {
			ui.Icon(widgets.Icons.Settings).Style(s.Width(14), s.Height(14))
		})
		ui.Box().Style(widgets.IconButton).Role(ui.RoleButton).Focusable().Label(locales.CommonClose()).
			Tooltip(locales.CommonClose()).OnClick(func() { CloseAgent(w.App) }).Children(func() {
			ui.Icon(widgets.Icons.Close).Style(s.Width(13), s.Height(13))
		})
	})
}

func (w *AgentPanel) setupCard() {
	ui.Show(func() bool { return w.SetupOpen.Get() }, func() {
		ui.Column().Style(widgets.Pad(10, 12), widgets.Gap(6), s.Background(widgets.ColorChrome),
			s.BorderWidth(0, 0, 1, 0), s.BorderColor(widgets.ColorSeparator)).Children(func() {
			ui.Row().Style(widgets.Gap(6), s.Align(s.Center)).Children(func() {
				ui.Text(locales.AgentProvider()).Style(agentCardTitle)
				ui.Box().Style(s.Grow(1))
				ui.Show(func() bool { return w.hasSaved }, func() {
					ui.Text(locales.AgentProviderSavedKey()).Style(AgentKeyHint)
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
				return ui.TextInput(w.ProvName)
			})
			field(locales.AgentProviderBase(), func() *ui.TextInputElement {
				return ui.TextInput(w.ProvBase).Placeholder("https://api.openai.com/v1")
			})
			field(locales.AgentProviderModel(), func() *ui.TextInputElement {
				return ui.TextInput(w.ProvModel).Placeholder("gpt-4o-mini")
			})
			field(locales.AgentProviderKey(), func() *ui.TextInputElement {
				return ui.TextInput(w.ProvKey).Password(true).Placeholder(locales.AgentProviderKeyHint())
			})
			ui.Row().Style(widgets.Gap(6), s.Align(s.Center)).Children(func() {
				ui.Text(locales.AgentProviderHint()).Style(AgentKeyHint)
				ui.Box().Style(s.Grow(1))
				ui.Button(locales.AgentTest()).Style(s.Height(24), widgets.Fs(11)).OnClick(w.testProvider)
				ui.PrimaryButton(locales.AgentSave()).Style(s.Height(24), widgets.Fs(11)).OnClick(w.SaveProvider)
			})
			ui.Row().Style(s.Justify(s.End)).Children(func() {
				ui.Button(locales.AgentOpenSettings()).Style(s.Height(22), widgets.Fs(11)).
					OnClick(func() { w.App.Actions.OpenSettingsAt(1) })
			})
		})
	}, func() {})
}

func (w *AgentPanel) sessionBar() {
	ui.Row().Style(agentBar).Children(func() {
		ui.Show(func() bool { return w.Draft.Get() }, func() {
			ui.Text(locales.AgentNewChat()).Style(widgets.Fs(12), s.TextColor(widgets.ColorTextPrimary), s.Grow(1))
			w.historyButton()
			ui.Button(locales.AgentNewChat()).Style(s.Height(24), widgets.Fs(11)).OnClick(w.NewSession)
		}, func() {})
		ui.Show(func() bool { return !w.Draft.Get() && len(w.Sessions.Get()) == 0 }, func() {
			ui.Text(locales.AgentNoSessions()).Style(widgets.WelcomeHint)
			ui.Box().Style(s.Grow(1))
			ui.Button(locales.AgentNewChat()).Style(s.Height(24), widgets.Fs(11)).OnClick(w.NewSession)
		}, func() {})
		ui.Show(func() bool { return !w.Draft.Get() && len(w.Sessions.Get()) > 0 }, func() {
			ui.Select(w.sessionName, w.names).Style(s.Grow(1), s.MinWidth(80)).OnChange(w.selectSession)
			w.historyButton()
			ui.MenuButton("⋯", func(m *ui.Menu) {
				sess := w.currentSession()
				if sess == nil {
					return
				}
				m.Item(locales.AgentRename()).OnClick(func() { w.Rename.Set(sess) })
				m.Item(locales.AgentModel()).Subtitle(sess.Model).OnClick(func() { w.ModelEdit.Set(sess) })
				m.Item(locales.AgentCompact()).Disabled(w.Running.Peek()).OnClick(func() { w.compactSession(sess) })
				m.Submenu(locales.AgentGrants(), func(sm *ui.Menu) {
					prod := w.Prod()
					for _, g := range agentGrantKeys {
						g := g
						item := sm.Item(locales.Say("agent.grant."+g, nil)).Checked(w.HasGrant(g)).Disabled(prod)
						if prod {
							item.Tooltip(locales.AgentEnvProdTooltip())
						}
						item.OnClick(func() { w.ToggleGrant(g) })
					}
				})
				if w.TraceOn {
					m.Item(locales.AgentTrace()).OnClick(w.OpenTrace)
				}
				m.Separator()
				m.Item(locales.AgentDeleteSession()).Danger().OnClick(func() { w.Remove.Set(sess) })
				m.Item(locales.AgentClearAll()).Danger().OnClick(func() { w.ClearAll.Set(true) })
			}).Style(s.Width(26), s.Height(24), widgets.Fs(14))
			ui.Button(locales.AgentNewChat()).Style(s.Height(24), widgets.Fs(11)).OnClick(w.NewSession)
		}, func() {})
	})
}

// historyButton opens the chat history sheet.
func (w *AgentPanel) historyButton() {
	ui.Box().Style(widgets.IconButton).Role(ui.RoleButton).Focusable().
		Label(locales.AgentHistoryTitle()).Tooltip(locales.AgentHistoryTitle()).
		OnClick(func() {
			w.HistoryQuery.Set("")
			w.HistoryOpen.Set(true)
		}).Children(func() {
		ui.Icon(widgets.Icons.History).Style(s.Width(13), s.Height(13))
	})
}

// compactSession replaces the earlier turns with a summary so the context
// fits the model window (the engine posts agent:compacted when done).
func (w *AgentPanel) compactSession(sess *storage.AgentSession) {
	if w.App.Deps.Agent == nil || w.Running.Peek() || sess == nil {
		return
	}
	w.Status.Set(locales.AgentCompacting())
	agent := w.App.Deps.Agent
	go func() {
		err := agent.Compact(context.Background(), sess.ID)
		w.post(func() {
			if err != nil {
				w.Status.Set(err.Error())
				return
			}
			w.Status.Set(locales.AgentCompactDone())
			w.LoadMessages()
		})
	}()
}

func (w *AgentPanel) messageRow(m AgentMsgView) {
	bg := widgets.ColorChrome
	role := locales.AgentRole()
	switch m.Role {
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
			if m.Role == "user" && !strings.HasPrefix(m.Id, "local-") && m.Id != "" {
				ui.Box().Style(widgets.IconButton, s.Width(16), s.Height(16), s.Radius(3)).Role(ui.RoleButton).Focusable().
					Label(locales.AgentEditMessage()).Tooltip(locales.AgentEditMessage()).
					Disabled(func() bool { return w.Running.Get() }).
					OnClick(func() { w.BeginEdit(m) }).Children(func() {
					ui.Icon(widgets.Icons.Pencil).Style(s.Width(10), s.Height(10))
				})
			}
		})
		if m.thinking != "" {
			ui.Text(m.thinking).Style(widgets.Fs(11), s.TextColor(widgets.ColorTextTertiary), s.LineHeight(1.4))
		}
		if m.Text != "" {
			if m.Role == "assistant" {
				markdown.View(AgentMarkdownText(m.Text), &agentMarkdown)
			} else {
				ui.Text(m.Text).Style(agentText).Selectable()
			}
		}
		if m.Role == "tool" && (m.result != "" || len(m.tools) > 0) {
			name := ""
			if len(m.tools) > 0 {
				name = m.tools[0]
			}
			w.toolCard("hist-"+m.Id, name, wtab.FirstLine(m.result), m.args, m.result, m.isError, false, m.Table)
		} else {
			for _, name := range m.tools {
				ui.Text("→ " + name).Style(agentMono)
			}
			if m.result != "" {
				ui.Text(truncateText(m.result, 6000)).Style(agentMono).Selectable()
			}
			if m.Table != nil {
				w.resultTable(*m.Table)
			}
		}
		if len(m.Mentions) > 0 {
			ui.Row().Style(widgets.Gap(4), s.Wrap(true)).Children(func() {
				for _, name := range m.Mentions {
					ui.Text("@" + name).Style(agentMentionTag)
				}
			})
		}
		if m.notice != "" {
			ui.Text(locales.Say(m.notice, map[string]any{"n": fmt.Sprint(m.count)})).Style(widgets.Fs(11), s.TextColor(widgets.ColorTextSecondary))
		}
	})
}

func (w *AgentPanel) liveRow() {
	ui.Show(func() bool { return w.Running.Get() || w.live.Get() != "" }, func() {
		ui.Column().Style(agentMsgBody, s.Background(widgets.ColorChrome)).Children(func() {
			ui.Row().Style(widgets.Gap(6), s.Align(s.Center)).Children(func() {
				ui.Text(locales.AgentAssistant()).Style(agentRole)
				ui.Show(func() bool { return w.Running.Get() }, func() {
					ui.Spinner().Style(s.Width(10), s.Height(10))
				}, func() {})
			})
			ui.Show(func() bool { return w.thinking.Get() != "" }, func() {
				ui.Text(func() string { return w.thinking.Get() }).Style(widgets.Fs(11), s.TextColor(widgets.ColorTextTertiary))
			}, func() {})
			ui.Show(func() bool { return w.live.Get() == "" }, func() {
				ui.Text(locales.AgentThinking()).Style(agentText)
			}, func() {
				markdown.Stream(func() string { return AgentMarkdownText(w.live.Get()) }, func() bool { return !w.Running.Get() }, &agentMarkdown)
			})
		})
	}, func() {})
}

func (w *AgentPanel) cardsArea() {
	ui.Show(func() bool { return len(w.Cards.Get()) > 0 }, func() {
		ui.ScrollView().Style(s.MaxHeight(240), s.NoShrink(true), widgets.Pad(8, 16), s.Background(widgets.ColorContent)).Children(func() {
			ui.Column().Style(widgets.Gap(8)).Children(func() {
				ui.For(w.Cards, func(c AgentCard) string { return c.Id }, w.cardRow)
			})
		})
	}, func() {})
}

func (w *AgentPanel) cardRow(c AgentCard) {
	cardStyle := agentCardStyle
	if c.Warning != "" && c.Status == "" {
		cardStyle = s.Of(agentCardStyle, s.BorderColor(widgets.ColorDanger))
	}
	ui.Column().Style(cardStyle).Children(func() {
		if c.Kind == "plan" {
			ui.Text(locales.AgentPlan()).Style(agentCardTitle)
			ui.Text(c.goal).Style(agentText).Selectable()
			for _, stmt := range c.statements {
				ui.Text(stmt).Style(agentMono).Selectable()
			}
			if c.impact != "" {
				ui.Text(c.impact).Style(widgets.Fs(11), s.TextColor(widgets.ColorTextSecondary))
			}
			if c.Status != "" {
				w.cardStatusLine(c)
				return
			}
			ui.Row().Style(widgets.Gap(8), s.Justify(s.End)).Children(func() {
				ui.Button(locales.AgentReject()).OnClick(func() { w.Decide(c, false, "", "") })
				ui.PrimaryButton(locales.AgentApprovePlan()).OnClick(func() { w.Decide(c, true, "once", "") })
			})
			return
		}
		ui.Text(locales.AgentApproval()).Style(agentCardTitle)
		ui.Text(c.Sql).Style(agentMono, s.TextColor(widgets.ColorTextPrimary)).Selectable()
		ui.Text(c.Class+" · "+c.Verb).Style(widgets.Fs(11), s.TextColor(widgets.ColorTextSecondary))
		if c.Warning != "" {
			text := c.Warning
			if c.Warning == "no-where-clause" {
				text = locales.AgentWarnNoWhere()
			}
			ui.Text(text).Style(widgets.Fs(11), s.TextColor(widgets.ColorDanger), s.LineHeight(1.35))
		}
		if c.explain != "" {
			ui.Text(c.explain).Style(agentMono).Selectable()
		}
		if c.Status != "" {
			w.cardStatusLine(c)
			return
		}
		reason := w.reasonFor(c.Id)
		ui.TextInput(reason).Placeholder(locales.AgentReasonPlaceholder()).
			Label(locales.AgentReasonPlaceholder()).
			Style(s.Width(s.Fill), s.Height(24), widgets.Fs(11))
		ui.Row().Style(widgets.Gap(8), s.Justify(s.End)).Children(func() {
			ui.Button(locales.AgentReject()).OnClick(func() {
				w.Decide(c, false, "", strings.TrimSpace(reason.Peek()))
			})
			if c.Verb != "" && c.AutoOffered {
				ui.Button(locales.AgentApproveVerb(c.Verb)).OnClick(func() { w.Decide(c, true, "task-verb", "") })
			}
			ui.PrimaryButton(locales.AgentApproveOnce()).OnClick(func() { w.Decide(c, true, "once", "") })
		})
	})
}

// cardStatusLine is the frozen result of a decision, kept in the timeline.
func (w *AgentPanel) cardStatusLine(c AgentCard) {
	text := locales.AgentApproved()
	if c.Status == "rejected" {
		text = locales.AgentRejected()
		if c.Reason != "" {
			text = locales.AgentRejectedReason(c.Reason)
		}
	}
	ui.Text(text).Style(widgets.Fs(11), s.TextColor(func() s.Color {
		if c.Status == "rejected" {
			return widgets.ColorDanger
		}
		return widgets.ColorTextSecondary
	}))
}

func (w *AgentPanel) txBar() {
	ui.Show(func() bool { return len(w.TxStmts.Get()) > 0 }, func() {
		ui.Column().Style(s.Background(widgets.ColorAccentSoft), s.BorderWidth(1, 0, 1, 0),
			s.BorderColor(widgets.ColorSeparator)).Children(func() {
			var rows int64
			for _, st := range w.TxStmts.Peek() {
				rows += st.Rows
			}
			ui.Row().Style(widgets.Pad(8, 16), widgets.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Box().Style(widgets.IconButton, s.Width(18), s.Height(18), s.Radius(4)).Role(ui.RoleButton).Focusable().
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
					return locales.AgentTxPending(fmt.Sprint(len(w.TxStmts.Get())), fmt.Sprint(rows))
				}).Style(agentText)
				ui.Box().Style(s.Grow(1))
				ui.Show(func() bool { return w.txBusy.Get() }, func() {
					ui.Spinner().Style(s.Width(12), s.Height(12))
				}, func() {})
				ui.Button(locales.AgentRollback()).Disabled(func() bool { return w.txBusy.Get() }).
					OnClick(func() { w.Tx(false) })
				ui.PrimaryButton(locales.AgentCommit()).Disabled(func() bool { return w.txBusy.Get() }).
					OnClick(func() { w.Tx(true) })
			})
			ui.Text(locales.AgentTxBlockHint()).Style(widgets.Fs(10), s.TextColor(widgets.ColorTextSecondary), widgets.Pad(0, 16, 6, 16))
			ui.Show(func() bool { return w.txOpen.Get() }, func() {
				ui.ScrollView().Style(s.MaxHeight(150), widgets.Pad(0, 16, 8, 16)).Children(func() {
					ui.Column().Style(widgets.Gap(4)).Children(func() {
						ui.For(w.TxStmts, func(st AgentTxStmt) string { return st.SQL },
							func(st AgentTxStmt) {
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

func (w *AgentPanel) composerBar() {
	ui.Column().Style(widgets.Gap(6)).Children(func() {
		ui.Show(func() bool { return w.EditMsg.Get() != nil }, func() {
			ui.Row().Style(widgets.Gap(6), s.Align(s.Center)).Children(func() {
				ui.Text(locales.AgentEditing()).Style(AgentKeyHint)
				ui.Box().Style(s.Grow(1))
				ui.Button(locales.AgentEditCancel()).Style(s.Height(22), widgets.Fs(11)).OnClick(w.CancelEdit)
			})
		}, func() {})
		ui.Row().Style(widgets.Gap(4), s.Align(s.Center), s.Wrap(true)).Children(func() {
			ui.Box().Style(agentChip).Role(ui.RoleButton).Focusable().
				Label(locales.AgentScope()).Tooltip(locales.AgentScope()).
				Menu(w.scopeMenu).Children(func() {
				ui.Text(w.ScopeLabel).Style(widgets.Fs(11), s.TextColor(widgets.ColorTextSecondary),
					s.NoWrap(true), s.MaxLines(1), s.MaxWidth(150))
			})
			ui.Box().Style(agentChip).Role(ui.RoleButton).Focusable().
				Label(locales.AgentMention()).Tooltip(locales.AgentMentionHint()).
				Menu(w.mentionMenu).Children(func() {
				ui.Text("@ "+locales.AgentMention()).Style(widgets.Fs(11), s.TextColor(widgets.ColorTextSecondary), s.NoWrap(true))
			})
			ui.For(w.Mentions, func(name string) string { return name }, w.mentionTag)
		})
		ui.Row().Style(agentComposer).Children(func() {
			input := ui.TextArea(w.Composer).Lines(2, 5).
				Placeholder(locales.AgentInputPlaceholder()).OnSubmit(w.Send)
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
				if k.Key == ui.KeyEscape && w.EditMsg.Peek() != nil {
					w.CancelEdit()
					return true
				}
				if k.Key != ui.KeyEnter || k.Mods != 0 || input.Composing() {
					return false
				}
				if w.Running.Peek() || !w.Ready.Peek() || strings.TrimSpace(w.Composer.Peek()) == "" {
					return false
				}
				w.Send()
				return true
			})
			input.ReadOnly(func() bool { return len(w.TxStmts.Get()) > 0 })
			input.Label(locales.AgentMessageInput())
			input.Style(s.Grow(1), s.MinHeight(56))
			w.composerInput = input
			ui.Watch(w.Composer.Get, func(_, _ string) { w.updateMentionSuggest(input) })
			ui.Popover(input.Element, w.atOpen, func(panel ui.Element) {
				panel.Style(s.Width(240), s.MaxHeight(220))
				w.mentionSuggestPanel(input, panel)
			}, ui.Placement{Side: ui.SideTop, Align: s.Start, Offset: 6})
			ui.Column().Style(widgets.Gap(6), s.Justify(s.End)).Children(func() {
				ui.PrimaryButton(func() string {
					if w.EditMsg.Get() != nil {
						return locales.AgentResend()
					}
					return locales.AgentSend()
				}).Disabled(func() bool {
					return w.Running.Get() || len(w.TxStmts.Get()) > 0 ||
						strings.TrimSpace(w.Composer.Get()) == "" || !w.Ready.Get()
				}).OnClick(w.Send)
				ui.Show(func() bool { return w.Running.Get() }, func() {
					ui.Button(locales.AgentCancel()).OnClick(w.cancel)
				}, func() {})
			})
		})
	})
}

func (w *AgentPanel) mentionTag(name string) {
	ui.Row().Style(agentTag).Children(func() {
		ui.Text("@"+name).Style(widgets.Fs(11), s.TextColor(widgets.ColorTextPrimary), s.NoWrap(true), s.MaxLines(1))
		ui.Box().Style(widgets.IconButton, s.Width(14), s.Height(14), s.Radius(3)).Role(ui.RoleButton).Focusable().
			Label(locales.AgentMentionRemove(name)).OnClick(func() { w.removeMention(name) }).Children(func() {
			ui.Icon(widgets.Icons.Close).Style(s.Width(8), s.Height(8))
		})
	})
}

func (w *AgentPanel) statusBar() {
	ui.Row().Style(agentStatusBar).Children(func() {
		ui.Text(func() string { return w.Status.Get() }).Style(widgets.Fs(11), s.TextColor(widgets.ColorTextSecondary), s.NoWrap(true))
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
		ui.Show(func() bool { return w.Tokens.Get() != "" }, func() {
			ui.Text(func() string { return w.Tokens.Get() }).Style(widgets.Fs(11), s.TextColor(widgets.ColorTextTertiary), s.NoWrap(true))
		}, func() {})
	})
}

var (
	AgentKeyHint = s.Of(widgets.Fs(11), s.TextColor(widgets.ColorTextTertiary), s.NoWrap(true))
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
func (w *AgentPanel) turnHintBar() {
	ui.Show(func() bool { return w.turnHint.Get() != "" }, func() {
		ui.Row().Style(widgets.Pad(6, 12), widgets.Gap(8), s.Align(s.Center), s.Background(widgets.ColorChrome),
			s.BorderWidth(1, 0, 0, 0), s.BorderColor(widgets.ColorSeparator)).Children(func() {
			ui.Text(func() string { return w.turnHint.Get() }).Style(widgets.Fs(11), s.TextColor(widgets.ColorTextSecondary),
				s.Grow(1), s.LineHeight(1.35), s.MaxLines(3))
			ui.Box().Style(widgets.IconButton, s.Width(20), s.Height(20), s.Radius(4)).Role(ui.RoleButton).Focusable().
				Label(locales.CommonClose()).OnClick(func() { w.turnHint.Set("") }).Children(func() {
				ui.Icon(widgets.Icons.Close).Style(s.Width(10), s.Height(10))
			})
		})
	}, func() {})
}

func (w *AgentPanel) loadProviders() {
	if w.App.Deps.AgentSettings == nil {
		w.SetupOpen.Set(true)
		return
	}
	ctx := context.Background()
	if settings, err := w.App.Deps.AgentSettings.GetAgentSettings(ctx); err == nil {
		w.Pricing = settings.Pricing
	}
	providers, err := w.App.Deps.AgentSettings.ListProviders(ctx)
	if err != nil {
		w.Status.Set(err.Error())
	}
	w.Providers = providers
	def, _ := w.App.Deps.AgentSettings.GetDefaults(ctx)
	w.providerID, w.ProviderModel = def.ProviderID, def.Model
	if w.providerID == "" && len(providers) > 0 {
		w.providerID, w.ProviderModel = providers[0].ID, providers[0].DefaultModel
	}
	var cur *llmconfig.ProviderConfig
	for i := range w.Providers {
		if w.Providers[i].ID == w.providerID {
			cur = &w.Providers[i]
			break
		}
	}
	if cur != nil {
		w.hasSaved = true
		w.ProvName.Set(cur.Name)
		w.ProvBase.Set(cur.BaseURL)
		w.ProvModel.Set(w.ProviderModel)
		if cur.Type == llmconfig.TypeOpenAICompat {
			w.provType.Set(1)
		}
		if key, err := w.App.Deps.AgentSettings.HasProviderKey(ctx, cur.ID); err == nil {
			w.hasKey = key
		}
	}
	w.Ready.Set(w.providerID != "" && w.ProviderModel != "" && w.hasKey)
	w.SetupOpen.Set(!w.Ready.Peek())
}

func (w *AgentPanel) loadSessions(selectID string) {
	if w.App.Deps.Agent == nil {
		return
	}
	sessions, err := w.App.Deps.Agent.ListSessions(context.Background(), w.connID)
	if err != nil {
		w.Status.Set(err.Error())
		return
	}
	w.Sessions.Set(sessions)
	labels := w.buildLabels(sessions)
	w.names.Set(labels)
	target := selectID
	if target == "" && len(sessions) > 0 {
		target = sessions[0].ID
	}
	w.CurrentID.Set(target)
	if target != "" {
		w.Draft.Set(false)
		w.sessionName.Set(w.labelOf(target))
		for _, sess := range sessions {
			if sess.ID == target {
				if sess.Mode == "agent" {
					w.Mode.Set(1)
				} else {
					w.Mode.Set(0)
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
		w.LoadAgentSchemas(db)
	}
}

// scope returns the session's current database/schema.
func (w *AgentPanel) scope() (string, string) {
	if sess := w.currentSession(); sess != nil {
		return sess.CurrentDB, sess.CurrentSchema
	}
	return "", ""
}

// initScope binds a fresh session to the tree's selected namespace, so tools
// and @table mentions resolve against the database the user is looking at.
func (w *AgentPanel) initScope() {
	sess := w.currentSession()
	if sess == nil || w.App.Deps.Agent == nil {
		return
	}
	if sess.CurrentDB != "" || sess.CurrentSchema != "" {
		return
	}
	db, schema := core.TreeScope(w.App)
	if db == "" && schema == "" {
		return
	}
	if err := w.App.Deps.Agent.SetNamespace(context.Background(), sess.ID, db, schema); err != nil {
		return
	}
	w.patchSession(sess.ID, func(s *storage.AgentSession) { s.CurrentDB, s.CurrentSchema = db, schema })
	w.loadMentionTables()
}

func (w *AgentPanel) patchSession(id string, fn func(*storage.AgentSession)) {
	sessions := append([]storage.AgentSession(nil), w.Sessions.Peek()...)
	for i := range sessions {
		if sessions[i].ID == id {
			fn(&sessions[i])
		}
	}
	w.Sessions.Set(sessions)
}

func (w *AgentPanel) updateScopeLabel() {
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
	w.ScopeLabel.Set(label)
}

func (w *AgentPanel) SetScope(db, schema string) {
	sess := w.currentSession()
	if sess == nil || w.App.Deps.Agent == nil {
		return
	}
	if sess.CurrentDB == db && sess.CurrentSchema == schema {
		return
	}
	if err := w.App.Deps.Agent.SetNamespace(context.Background(), sess.ID, db, schema); err != nil {
		w.Status.Set(err.Error())
		return
	}
	w.patchSession(sess.ID, func(s *storage.AgentSession) { s.CurrentDB, s.CurrentSchema = db, schema })
	w.Mentions.Set(nil)
	w.updateScopeLabel()
	w.loadMentionTables()
	if db != "" {
		w.LoadAgentSchemas(db)
	}
}

// loadAgentChoices loads the database list once per panel; the scope menu is
// built synchronously from this cache because menus cannot fetch.
func (w *AgentPanel) loadAgentChoices() {
	if w.App.Deps.Metadata == nil {
		return
	}
	connID := w.connID
	go func() {
		dbs, err := w.App.Deps.Metadata.ListDatabases(context.Background(), connID)
		if err != nil {
			return
		}
		w.post(func() {
			w.dbNames.Set(dbs)
			w.loadMentionTables()
		})
	}()
}

func (w *AgentPanel) loadMentionTables() {
	if w.App.Deps.Metadata == nil {
		return
	}
	db, schema := w.scope()
	connID := w.connID
	go func() {
		tables, err := w.App.Deps.Metadata.ListTables(context.Background(), connID, db, schema)
		if err != nil {
			return
		}
		names := make([]string, 0, len(tables))
		for _, t := range tables {
			names = append(names, t.Name)
		}
		w.post(func() { w.MenuTables.Set(names) })
	}()
}

func (w *AgentPanel) scopeMenu(m *ui.Menu) {
	db, schema := w.scope()
	m.Item(locales.AgentScopeDefault()).Radio(db == "" && schema == "").
		OnClick(func() { w.SetScope("", "") })
	m.Separator()
	for _, name := range w.dbNames.Peek() {
		name := name
		m.Item(name).Radio(db == name).OnClick(func() { w.SetScope(name, "") })
	}
	if db == "" || !core.DriverCaps(w.App, w.connID).Schemas {
		return
	}
	m.Separator()
	m.Submenu(locales.AgentSchema(), func(sm *ui.Menu) {
		sm.Item(locales.WorkspaceDefaultSchema()).Radio(schema == "").
			OnClick(func() { w.SetScope(db, "") })
		if w.schemaDB != db {
			sm.Item(locales.ObjectTreeLoading()).Disabled(true)
			return
		}
		for _, name := range w.SchemaNames.Peek() {
			name := name
			sm.Item(name).Radio(schema == name).OnClick(func() { w.SetScope(db, name) })
		}
	})
}

func (w *AgentPanel) mentionMenu(m *ui.Menu) {
	tables := w.MenuTables.Peek()
	if len(tables) == 0 {
		m.Item(locales.AgentMentionEmpty()).Disabled(true)
		return
	}
	for _, name := range tables {
		name := name
		m.Item(name).Checked(w.HasMention(name)).OnClick(func() { w.AddMention(name) })
	}
}

var agentGrantKeys = []string{"insert", "update", "delete", "ddl"}

// connEnv is the selected connection's environment label, "" when unmarked.
func (w *AgentPanel) connEnv() string {
	if conn, ok := w.App.M.Lookup(w.connID); ok {
		return conn.Environment
	}
	return ""
}

// Prod reports whether the panel's connection is marked Production: the
// engine makes the agent read-only there, so the panel says so and leaves
// the write grants alone.
func (w *AgentPanel) Prod() bool { return w.connEnv() == "prod" }

// readOnlyBanner tells Agent-mode users their connection is Production
// before they ask for a write.
func (w *AgentPanel) readOnlyBanner() {
	ui.Show(func() bool { return w.Prod() && w.Mode.Get() == 1 }, func() {
		ui.Row().Style(widgets.Pad(4, 12), widgets.Gap(6), s.Align(s.Center), s.Background(widgets.ColorChrome),
			s.BorderWidth(0, 0, 1, 0), s.BorderColor(widgets.ColorSeparator)).Children(func() {
			ui.Icon(widgets.Icons.Lock).Style(s.Width(11), s.Height(11), s.TextColor(widgets.ColorDanger))
			ui.Text(locales.AgentEnvReadOnly()).Style(widgets.Fs(11), s.TextColor(widgets.ColorDanger), s.NoWrap(true))
		})
	}, func() {})
}

func (w *AgentPanel) HasGrant(name string) bool {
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

// ToggleGrant flips one write verb in the session's grant set (gate 3); each
// statement still needs approval.
func (w *AgentPanel) ToggleGrant(name string) {
	sess := w.currentSession()
	if sess == nil || w.App.Deps.Agent == nil || w.Prod() {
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
	if err := w.App.Deps.Agent.SetGrants(context.Background(), sess.ID, out); err != nil {
		w.Status.Set(err.Error())
		return
	}
	w.patchSession(sess.ID, func(s *storage.AgentSession) { s.Grants = out })
}

func (w *AgentPanel) HasMention(name string) bool {
	for _, m := range w.Mentions.Peek() {
		if m == name {
			return true
		}
	}
	return false
}

func (w *AgentPanel) AddMention(name string) {
	if w.HasMention(name) {
		return
	}
	if len(w.Mentions.Peek()) >= 8 {
		w.Status.Set(locales.AgentMentionLimit())
		return
	}
	w.Mentions.Set(append(append([]string(nil), w.Mentions.Peek()...), name))
}

func (w *AgentPanel) removeMention(name string) {
	out := make([]string, 0, len(w.Mentions.Peek()))
	for _, m := range w.Mentions.Peek() {
		if m != name {
			out = append(out, m)
		}
	}
	w.Mentions.Set(out)
}

func (w *AgentPanel) updateModelName() {
	if sess := w.currentSession(); sess != nil {
		w.modelName.Set(sess.Model)
		return
	}
	w.modelName.Set("")
}

func (w *AgentPanel) buildLabels(sessions []storage.AgentSession) []string {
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

func (w *AgentPanel) labelOf(sessID string) string {
	for i, sess := range w.Sessions.Peek() {
		if sess.ID == sessID {
			names := w.names.Peek()
			if i < len(names) {
				return names[i]
			}
		}
	}
	return ""
}

func (w *AgentPanel) selectSession() {
	label := w.sessionName.Peek()
	for i, sess := range w.Sessions.Peek() {
		names := w.names.Peek()
		if i < len(names) && names[i] == label {
			w.Draft.Set(false)
			w.CurrentID.Set(sess.ID)
			w.EditMsg.Set(nil)
			w.ErrBar.Set("")
			w.turnHint.Set("")
			w.watermarkOK.Set(false)
			w.watermark.Set(0)
			w.live.Set("")
			w.thinking.Set("")
			w.Cards.Set(nil)
			w.TxStmts.Set(nil)
			w.Results.Set(nil)
			w.updateModelName()
			w.LoadMessages()
			if sess.Mode == "agent" {
				w.Mode.Set(1)
			} else {
				w.Mode.Set(0)
			}
			w.updateScopeLabel()
			w.loadMentionTables()
			if db, _ := w.scope(); db != "" {
				w.LoadAgentSchemas(db)
			}
			return
		}
	}
}

func (w *AgentPanel) LoadMessages() {
	id := w.CurrentID.Peek()
	if id == "" || w.App.Deps.Agent == nil {
		w.Messages.Set(nil)
		return
	}
	msgs, err := w.App.Deps.Agent.GetMessages(context.Background(), id)
	if err != nil {
		w.Status.Set(err.Error())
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
	w.BaseIn, w.BaseOut, w.TurnIn, w.TurnOut = 0, 0, 0, 0
	for _, m := range msgs {
		if m.TokensIn != nil {
			w.BaseIn += *m.TokensIn
		}
		if m.TokensOut != nil {
			w.BaseOut += *m.TokensOut
		}
	}
	w.UpdateUsage()
	views := make([]AgentMsgView, 0, len(msgs))
	for _, m := range msgs {
		v := ParseAgentMessage(m)
		if v.Role == "tool" {
			if info, ok := calls[v.callID]; ok {
				v.tools = []string{info.name}
				v.args = info.args
			}
		}
		views = append(views, v)
	}
	w.Messages.Set(views)
	// Persisted tables now render inline with their tool message; drop the
	// live-only copies so a finished run does not show them twice.
	w.Results.Set(nil)
	w.ToolSteps.Set(nil)
	w.scrollBottom()
}

func ParseAgentMessage(m storage.AgentMessage) AgentMsgView {
	v := AgentMsgView{Id: m.ID, Role: m.Role}
	var c agentContent
	if err := json.Unmarshal([]byte(m.Content), &c); err != nil {
		v.Text = m.Content
		return v
	}
	v.Text, v.thinking, v.notice, v.count = c.Text, c.Thinking, c.Notice, c.Count
	if len(c.Extra) > 0 {
		var ex struct {
			Tables []struct {
				Name string `json:"name"`
			} `json:"tables"`
		}
		if json.Unmarshal(c.Extra, &ex) == nil {
			for _, t := range ex.Tables {
				if t.Name != "" {
					v.Mentions = append(v.Mentions, t.Name)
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
			v.Table = &AgentResult{
				Id: "hist-" + v.Id, CallID: c.Result.CallID,
				Columns: t.Columns, Rows: t.Rows, Truncated: t.Truncated,
			}
		}
	}
	if v.Id == "" {
		v.Id = fmt.Sprintf("%s-%d", m.SessionID, m.Seq)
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

func (w *AgentPanel) OpenTrace() {
	if !w.TraceOn || w.App.Deps.Traces == nil {
		return
	}
	id := w.CurrentID.Peek()
	if id == "" {
		return
	}
	tr := w.App.Deps.Traces
	w.TraceOpen.Set(true)
	w.TraceBody.Set("")
	w.TraceBusy.Set(true)
	go func() {
		text, err := tr.GetTrace(context.Background(), id)
		w.post(func() {
			w.TraceBusy.Set(false)
			if err != nil {
				w.TraceBody.Set(err.Error())
				return
			}
			w.TraceBody.Set(text)
		})
	}()
}

func (w *AgentPanel) ClearTrace() {
	if w.App.Deps.Traces == nil {
		return
	}
	if err := w.App.Deps.Traces.ClearTraces(context.Background()); err != nil {
		w.Status.Set(err.Error())
		return
	}
	w.TraceBody.Set("")
	w.Status.Set(locales.AgentTraceCleared())
}

// traceText caps what the dialog draws; Copy still gets the whole file.
func traceText(raw string) string {
	const max = 200_000
	if len(raw) <= max {
		return raw
	}
	return raw[:max] + fmt.Sprintf("\n\n… %d more bytes", len(raw)-max)
}

func (w *AgentPanel) traceDialog() {
	ui.DialogFor(w.TraceOpen, func(_ bool, panel ui.Element) {
		panel.Style(s.Width(760))
		close := func() { w.TraceOpen.Set(false) }
		ui.Column().Style(widgets.Gap(10)).Children(func() {
			ui.Text(locales.AgentTraceTitle()).Style(widgets.Fs(15), s.FontWeight(s.Semibold), s.TextColor(widgets.ColorTextPrimary))
			ui.Text(locales.AgentTraceHint()).Style(widgets.WelcomeHint)
			ui.Show(func() bool { return w.TraceBusy.Get() }, func() {
				ui.Spinner().Style(s.Width(14), s.Height(14))
			}, func() {})
			ui.Show(func() bool { return !w.TraceBusy.Get() && w.TraceBody.Get() != "" }, func() {
				ui.ScrollView().Style(s.MaxHeight(440), s.Width(s.Fill), s.Background(widgets.ColorChrome), widgets.Pad(8)).Children(func() {
					ui.Text(func() string { return traceText(w.TraceBody.Get()) }).
						Style(s.Font("monospace"), widgets.Fs(11), s.TextColor(widgets.ColorTextPrimary)).Selectable()
				})
			}, func() {})
			ui.Show(func() bool { return !w.TraceBusy.Get() && w.TraceBody.Get() == "" }, func() {
				ui.Text(locales.AgentTraceEmpty()).Style(widgets.WelcomeHint)
			}, func() {})
			ui.Row().Style(widgets.Gap(8), s.Justify(s.End)).Children(func() {
				ui.Button(locales.AgentTraceCopy()).Disabled(func() bool {
					return w.TraceBody.Get() == ""
				}).OnClick(func() {
					ui.Current().Clipboard().SetText(w.TraceBody.Peek())
					w.Status.Set(locales.AgentTraceCopied())
				})
				ui.Button(locales.AgentTraceClear()).OnClick(w.ClearTrace)
				ui.PrimaryButton(locales.CommonClose()).OnClick(close)
			})
		})
	})
}

func (w *AgentPanel) BeginEdit(m AgentMsgView) {
	if w.Running.Peek() || strings.HasPrefix(m.Id, "local-") {
		return
	}
	w.EditMsg.Set(&agentEdit{msgID: m.Id, text: m.Text, mentions: append([]string(nil), m.Mentions...)})
	w.Composer.Set(m.Text)
	w.Mentions.Set(append([]string(nil), m.Mentions...))
}

func (w *AgentPanel) CancelEdit() {
	w.EditMsg.Set(nil)
	w.Composer.Set("")
	w.Mentions.Set(nil)
}

func (w *AgentPanel) Send() {
	if w.Running.Peek() || w.App.Deps.Agent == nil {
		return
	}
	if len(w.TxStmts.Peek()) > 0 {
		w.ErrBar.Set(locales.AgentErrTxPending())
		return
	}
	text := strings.TrimSpace(w.Composer.Peek())
	if text == "" {
		return
	}
	if !w.Ready.Peek() {
		w.SetupOpen.Set(true)
		w.Status.Set(locales.AgentNeedProvider())
		return
	}
	sess := w.CurrentID.Peek()
	if sess == "" {
		mode := "ask"
		if w.Mode.Peek() == 1 {
			mode = "agent"
		}
		created, err := w.App.Deps.Agent.CreateSession(context.Background(), w.connID, mode)
		if err != nil {
			w.ErrBar.Set(err.Error())
			return
		}
		sess = created.ID
		w.Draft.Set(false)
		w.loadSessions(sess)
		w.sessionName.Set(w.labelOf(sess))
	}
	mentions := ExtractMentions(text, w.MenuTables.Peek(), w.Mentions.Peek())
	edit := w.EditMsg.Peek()
	// A new turn starts with a clean card area: decided approvals stay
	// readable during their turn, then go.
	if decided := w.decidedCards(); len(decided) > 0 {
		w.Cards.Set(decided)
	}
	w.Composer.Set("")
	w.EditMsg.Set(nil)
	w.Mentions.Set(nil)
	w.ErrBar.Set("")
	w.turnHint.Set("")
	w.ToolSteps.Set(nil)
	w.TurnIn, w.TurnOut = 0, 0
	w.UpdateUsage()
	w.watermarkOK.Set(false)
	w.Running.Set(true)
	w.live.Set("")
	w.thinking.Set("")
	w.Status.Set(locales.AgentThinking())
	w.Messages.Set(append(w.Messages.Peek(), AgentMsgView{
		Id: fmt.Sprintf("local-%d", time.Now().UnixNano()), Role: "user", Text: text, Mentions: mentions,
	}))
	w.scrollBottom()
	agent := w.App.Deps.Agent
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
			w.Running.Set(false)
			w.live.Set("")
			w.thinking.Set("")
			if canceled {
				w.Status.Set(locales.AgentCanceled())
				// Keep what had streamed before the stop rather than
				// discarding a nearly finished answer.
				if partial != "" {
					w.Messages.Set(append(w.Messages.Peek(), AgentMsgView{
						Id:   fmt.Sprintf("local-cancel-%d", time.Now().UnixNano()),
						Role: "assistant", Text: partial,
					}))
					return
				}
				w.LoadMessages()
				return
			}
			if err != nil {
				w.Status.Set(locales.AgentFailed(err.Error()))
			} else {
				w.Status.Set(locales.AgentReady())
			}
			w.LoadMessages()
		})
	}()
}

func (w *AgentPanel) cancel() {
	if w.App.Deps.Agent == nil || w.CurrentID.Peek() == "" {
		return
	}
	_ = w.App.Deps.Agent.Cancel(context.Background(), w.CurrentID.Peek())
	w.Status.Set(locales.AgentCanceled())
}

func (w *AgentPanel) Decide(c AgentCard, approve bool, scope, reason string) {
	if w.App.Deps.Agent == nil {
		return
	}
	var err error
	if approve {
		err = w.App.Deps.Agent.Approve(context.Background(), c.Id, scope)
	} else {
		err = w.App.Deps.Agent.Reject(context.Background(), c.Id, reason)
	}
	if err != nil {
		w.ErrBar.Set(err.Error())
		return
	}
	status := "approved"
	if !approve {
		status = "rejected"
	}
	w.finishCard(c.Id, status, reason)
	w.Status.Set(locales.AgentReady())
}

// finishCard freezes a decided card in place, so the turn keeps a record of
// what was approved or rejected and why.
func (w *AgentPanel) finishCard(id, status, reason string) {
	cards := append([]AgentCard(nil), w.Cards.Peek()...)
	for i := range cards {
		if cards[i].Id == id {
			cards[i].Status = status
			cards[i].Reason = reason
		}
	}
	w.Cards.Set(cards)
	delete(w.cardReasons, id)
}

// decidedCards removes the cards already approved or rejected.
func (w *AgentPanel) decidedCards() []AgentCard {
	cards := w.Cards.Peek()
	out := make([]AgentCard, 0, len(cards))
	for _, c := range cards {
		if c.Status == "" {
			out = append(out, c)
		}
	}
	if len(out) == len(cards) {
		return cards
	}
	return out
}

// reasonFor is the rejection reason box of one card, kept across renders.
func (w *AgentPanel) reasonFor(id string) *ui.Signal[string] {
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

func (w *AgentPanel) removeCard(id string) {
	cards := w.Cards.Peek()
	out := make([]AgentCard, 0, len(cards))
	for _, c := range cards {
		if c.Id != id {
			out = append(out, c)
		}
	}
	w.Cards.Set(out)
}

func (w *AgentPanel) NewSession() {
	// A new chat is a draft: nothing is stored until the first message, so
	// history does not fill with empty sessions.
	w.Draft.Set(true)
	w.CurrentID.Set("")
	w.sessionName.Set(locales.AgentNewChat())
	w.EditMsg.Set(nil)
	w.Messages.Set(nil)
	w.live.Set("")
	w.thinking.Set("")
	w.turnHint.Set("")
	w.ErrBar.Set("")
	w.ToolSteps.Set(nil)
	w.watermarkOK.Set(false)
	w.watermark.Set(0)
	w.Tokens.Set("")
	w.BaseIn, w.BaseOut, w.TurnIn, w.TurnOut = 0, 0, 0, 0
	w.Cards.Set(nil)
	w.cardReasons = nil
	w.TxStmts.Set(nil)
	w.Results.Set(nil)
	w.updateModelName()
	w.updateScopeLabel()
	w.loadMentionTables()
	if db, _ := w.scope(); db != "" {
		w.LoadAgentSchemas(db)
	}
}

func (w *AgentPanel) Tx(commit bool) {
	if w.App.Deps.Agent == nil || w.CurrentID.Peek() == "" || w.txBusy.Peek() {
		return
	}
	sess := w.CurrentID.Peek()
	agent := w.App.Deps.Agent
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
				w.ErrBar.Set(err.Error())
				return
			}
			w.TxStmts.Set(nil)
			w.txOpen.Set(false)
			w.Status.Set(locales.AgentReady())
			w.LoadMessages()
		})
	}()
}

func (w *AgentPanel) SaveProvider() {
	if w.App.Deps.AgentSettings == nil {
		return
	}
	model := strings.TrimSpace(w.ProvModel.Peek())
	if model == "" {
		w.Status.Set(locales.AgentNeedModel())
		return
	}
	typ := llmconfig.TypeAnthropic
	if w.provType.Peek() == 1 {
		typ = llmconfig.TypeOpenAICompat
	}
	name := strings.TrimSpace(w.ProvName.Peek())
	if name == "" {
		name = typ
	}
	p := llmconfig.ProviderConfig{
		ID: w.providerID, Name: name, Type: typ,
		BaseURL: strings.TrimSpace(w.ProvBase.Peek()), DefaultModel: model,
		Models: []llm.ModelInfo{{ID: model, ContextWindow: 128000, SupportsTools: true}},
	}
	saved, err := w.App.Deps.AgentSettings.SaveProvider(context.Background(), p)
	if err != nil {
		w.Status.Set(err.Error())
		return
	}
	key := strings.TrimSpace(w.ProvKey.Peek())
	if key != "" {
		if err := w.App.Deps.AgentSettings.SetProviderKey(context.Background(), saved.ID, key); err != nil {
			w.Status.Set(err.Error())
			return
		}
		w.hasKey = true
	}
	if err := w.App.Deps.AgentSettings.SetDefaults(context.Background(), saved.ID, model); err != nil {
		w.Status.Set(err.Error())
		return
	}
	w.providerID, w.ProviderModel = saved.ID, model
	w.hasSaved = true
	w.ProvKey.Set("")
	w.Ready.Set(w.hasKey)
	w.SetupOpen.Set(!w.hasKey)
	w.Status.Set(locales.AgentProviderSaved())
}

func (w *AgentPanel) testProvider() {
	if w.App.Deps.AgentSettings == nil || w.providerID == "" {
		w.Status.Set(locales.AgentSaveFirst())
		return
	}
	model := strings.TrimSpace(w.ProvModel.Peek())
	settings := w.App.Deps.AgentSettings
	w.Status.Set(locales.AgentTesting())
	go func() {
		err := settings.TestProvider(context.Background(), w.providerID, model)
		w.post(func() {
			if err != nil {
				w.Status.Set(locales.AgentTestFailed(err.Error()))
			} else {
				w.Status.Set(locales.AgentTestOK())
			}
		})
	}()
}

// --- events -----------------------------------------------------------------

func (w *AgentPanel) subscribe() {
	on := func(name string, fn func(map[string]any)) {
		w.unsub = append(w.unsub, bridge.Subscribe(name, func(data any) {
			m, ok := data.(map[string]any)
			if !ok {
				return
			}
			if sess := StrOf(m["sessId"]); sess != "" && sess != w.CurrentID.Peek() {
				return
			}
			fn(m)
		}))
	}
	on("agent:delta", func(m map[string]any) {
		if w.Running.Peek() {
			w.live.Set(w.live.Peek() + StrOf(m["text"]))
		}
	})
	on("agent:thinking", func(m map[string]any) {
		if w.Running.Peek() {
			w.thinking.Set(w.thinking.Peek() + StrOf(m["text"]))
		}
	})
	on("agent:tool", func(m map[string]any) {
		call := StrOf(m["callId"])
		if StrOf(m["phase"]) == "start" {
			w.Status.Set(locales.AgentRunningTool(StrOf(m["name"])))
			w.ToolSteps.Set(append(w.ToolSteps.Peek(), AgentToolStep{
				Id: call, Name: StrOf(m["name"]), running: true,
			}))
			w.scrollBottom()
			return
		}
		errFlag, _ := m["isError"].(bool)
		steps := append([]AgentToolStep(nil), w.ToolSteps.Peek()...)
		found := false
		for i := range steps {
			if steps[i].Id != call {
				continue
			}
			steps[i].Summary = StrOf(m["summary"])
			steps[i].Args = StrOf(m["args"])
			steps[i].Result = StrOf(m["result"])
			steps[i].isError = errFlag
			steps[i].running = false
			found = true
		}
		if !found {
			steps = append(steps, AgentToolStep{
				Id: call, Name: StrOf(m["name"]), Summary: StrOf(m["summary"]),
				Args: StrOf(m["args"]), Result: StrOf(m["result"]), isError: errFlag,
			})
		}
		w.ToolSteps.Set(steps)
		w.scrollBottom()
	})
	on("agent:approval", func(m map[string]any) {
		offered, _ := m["autoOffered"].(bool)
		w.Cards.Set(append(w.Cards.Peek(), AgentCard{
			Id: StrOf(m["approvalID"]), Kind: "approval",
			Sql: StrOf(m["sql"]), Class: StrOf(m["class"]), Verb: StrOf(m["verb"]),
			Warning: StrOf(m["warning"]), explain: StrOf(m["explain"]), AutoOffered: offered,
		}))
		w.Status.Set(locales.AgentApproval())
	})
	on("agent:plan", func(m map[string]any) {
		w.Cards.Set(append(w.Cards.Peek(), AgentCard{
			Id: StrOf(m["planID"]), Kind: "plan", goal: StrOf(m["goal"]),
			statements: stringsOf(m["statements"]), impact: StrOf(m["impact"]),
		}))
		w.Status.Set(locales.AgentPlan())
	})
	on("agent:usage", func(m map[string]any) {
		w.TurnIn += int(Int64Of(m["tokensIn"]))
		w.TurnOut += int(Int64Of(m["tokensOut"]))
		if mark, ok := m["watermark"].(float64); ok && mark > 0 {
			w.watermark.Set(mark)
			w.watermarkOK.Set(true)
		}
		w.UpdateUsage()
	})
	on("agent:done", func(m map[string]any) {
		w.Running.Set(false)
		w.live.Set("")
		w.thinking.Set("")
		w.Status.Set(locales.AgentReady())
		w.turnHint.Set(DoneHint(StrOf(m["stopReason"]), m["deliveryWarning"] == true))
		w.LoadMessages()
	})
	on("agent:error", func(m map[string]any) {
		w.Running.Set(false)
		w.ErrBar.Set(agentErrorText(StrOf(m["slug"]), StrOf(m["detail"])))
		w.Status.Set(locales.AgentReady())
	})
	on("agent:result", func(m map[string]any) {
		call := StrOf(m["callId"])
		if call == "" {
			call = fmt.Sprint(time.Now().UnixNano())
		}
		truncated, _ := m["truncated"].(bool)
		w.Results.Set(append(w.Results.Peek(), AgentResult{
			Id: "r-" + call, CallID: call,
			Columns: stringsOf(m["columns"]), Rows: resultRowsOf(m["rows"]), Truncated: truncated,
		}))
		w.scrollBottom()
	})
	on("agent:tx-pending", func(m map[string]any) {
		w.TxStmts.Set(txStmtsOf(m["statements"]))
	})
	on("agent:compacted", func(m map[string]any) {
		w.Status.Set(locales.AgentCompacted())
	})
}

func (w *AgentPanel) post(fn func()) {
	if w.ctx != nil {
		w.ctx.Post(fn)
		return
	}
	core.Post(w.App, fn)
}

func (w *AgentPanel) ensureSubscribed() {
	if len(w.unsub) == 0 {
		w.subscribe()
	}
}

func (w *AgentPanel) Unsubscribe() {
	for _, off := range w.unsub {
		off()
	}
	w.unsub = nil
}

func StrOf(v any) string {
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
		return StrOf(v)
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
		out = append(out, StrOf(item))
	}
	return out
}

// txStmtsOf reads the pending transaction's statements from an event.
func txStmtsOf(v any) []AgentTxStmt {
	switch items := v.(type) {
	case []AgentTxStmt:
		return items
	case []any:
		out := make([]AgentTxStmt, 0, len(items))
		for _, item := range items {
			switch x := item.(type) {
			case AgentTxStmt:
				out = append(out, x)
			case map[string]any:
				out = append(out, AgentTxStmt{SQL: StrOf(x["sql"]), Rows: Int64Of(x["rows"])})
			}
		}
		return out
	}
	return nil
}

func Int64Of(v any) int64 {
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
func (w *AgentPanel) currentSession() *storage.AgentSession {
	id := w.CurrentID.Peek()
	for _, sess := range w.Sessions.Peek() {
		if sess.ID == id {
			s := sess
			return &s
		}
	}
	return nil
}

func (w *AgentPanel) scrollBottom() {
	w.bottom.ScrollIntoView(ui.ScrollIntoViewOptions{Align: s.End, Animation: &ui.Smooth})
}

func (w *AgentPanel) resultRow(r AgentResult) { w.resultTable(r) }

// resultTable renders one inline result grid, shared by live events and the
// tables restored from message history.
func (w *AgentPanel) resultTable(r AgentResult) {
	cols := make([]ui.TableColumn, 0, len(r.Columns)+1)
	cols = append(cols, ui.TableColumn{Title: "#", Width: 44, RowHeader: true, Align: s.End})
	for i, name := range r.Columns {
		cols = append(cols, ui.TableColumn{Title: name, ID: "c" + fmt.Sprint(i), Width: 140, MinWidth: 70, Sortable: true})
	}
	order := ui.NewSignal(ui.SortOrder{})
	rows := ui.NewMemoFunc(func() []AgentRow {
		out := make([]AgentRow, len(r.Rows))
		for i, cells := range r.Rows {
			out[i] = AgentRow{Index: i, Cells: cells}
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
			less := AgentCellLess(out[i].Cells, out[j].Cells, ci)
			if o.Descending {
				return !less && !agentCellEqual(out[i].Cells, out[j].Cells, ci)
			}
			return less
		})
		return out
	}, nil)
	ui.Column().Style(agentCardStyle).Children(func() {
		ui.Row().Style(widgets.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Text(locales.AgentResultRows(fmt.Sprint(len(r.Rows)))).Style(agentCardTitle)
			if r.Truncated {
				ui.Text(locales.AgentTruncated()).Style(AgentKeyHint)
			}
			ui.Box().Style(s.Grow(1))
			ui.Box().Style(widgets.IconButton, s.Width(20), s.Height(20), s.Radius(4)).Role(ui.RoleButton).Focusable().
				Label(locales.AgentToolCopyResult()).Tooltip(locales.AgentToolCopyResult()).
				OnClick(func() {
					ui.Current().Clipboard().SetText(AgentRowsTSV(r.Columns, rows.Peek()))
					core.Toast(w.App, locales.CommonCopied())
				}).Children(func() {
				ui.Icon(widgets.Icons.Copy).Style(s.Width(11), s.Height(11))
			})
		})
		ui.Table(rows, func(x AgentRow) int { return x.Index }, cols, func(x AgentRow, col int) {
			if col == 0 {
				ui.Text(fmt.Sprint(x.Index + 1)).Style(widgets.GridRowNum)
				return
			}
			idx := col - 1
			if idx >= len(x.Cells) {
				return
			}
			ui.Text(wtab.GridText(x.Cells[idx])).Style(widgets.GridCell)
		}).Sort(order).RowHeight(22).Style(s.Width(s.Fill), s.MaxHeight(260))
	})
}

// AgentCellLess compares two result cells as numbers when both parse, else as
// text.
func AgentCellLess(a, b []any, col int) bool {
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

// AgentRowsTSV renders the rows in their displayed order as tab-separated
// text, with the column names first.
func AgentRowsTSV(columns []string, rows []AgentRow) string {
	var b strings.Builder
	b.WriteString(strings.Join(columns, "\t"))
	b.WriteByte('\n')
	for _, row := range rows {
		for i, v := range row.Cells {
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

// FilteredSessions is the history list: newest first (as the service
// returns them), narrowed by the search text. It reads signals, so the list
// follows new chats and typing.
func (w *AgentPanel) FilteredSessions() []storage.AgentSession {
	sessions := w.Sessions.Get()
	q := strings.ToLower(strings.TrimSpace(w.HistoryQuery.Get()))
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
func (w *AgentPanel) historyRow(sess storage.AgentSession) {
	active := func() bool { return w.CurrentID.Get() == sess.ID }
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
			m.Item(locales.AgentRename()).OnClick(func() { w.Rename.Set(&s) })
			m.Item(locales.AgentDeleteSession()).Danger().OnClick(func() { w.Remove.Set(&s) })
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
func (w *AgentPanel) chooseSession(id string) {
	for i, sess := range w.Sessions.Peek() {
		if sess.ID != id {
			continue
		}
		if names := w.names.Peek(); i < len(names) {
			w.sessionName.Set(names[i])
		}
		w.selectSession()
		w.HistoryOpen.Set(false)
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

// ClearSessions deletes this connection's chats. Other connections keep
// theirs: the panel shows one connection at a time, so its "clear all" must
// not reach further.
func (w *AgentPanel) ClearSessions() {
	if w.App.Deps.Agent == nil {
		return
	}
	w.ClearAll.Set(false)
	agent := w.App.Deps.Agent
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
				w.Status.Set(err.Error())
				return
			}
			w.CurrentID.Set("")
			w.Messages.Set(nil)
			w.Results.Set(nil)
			w.Status.Set(locales.AgentClearedAll())
			w.loadSessions("")
		})
	}()
}

func (w *AgentPanel) sessionDialogs() {
	ui.DialogFor(w.HistoryOpen, func(_ bool, panel ui.Element) {
		panel.Style(s.Width(460))
		ui.Column().Style(widgets.Gap(10), s.Height(430)).Children(func() {
			ui.Row().Style(widgets.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text(locales.AgentHistoryTitle()).Style(widgets.Fs(15), s.FontWeight(s.Semibold),
					s.TextColor(widgets.ColorTextPrimary))
				ui.Box().Style(s.Grow(1))
				ui.Button(locales.AgentClearAll()).Style(s.Height(22), widgets.Fs(11)).
					Disabled(func() bool { return len(w.Sessions.Get()) == 0 }).
					OnClick(func() {
						w.HistoryOpen.Set(false)
						w.ClearAll.Set(true)
					})
			})
			input := ui.TextInput(w.HistoryQuery).Search().
				Placeholder(locales.AgentSearchSessions()).
				Label(locales.AgentSearchSessions())
			input.Style(s.Width(s.Fill)).Focus()
			ui.ScrollView().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
				ui.Column().Style(widgets.Gap(2)).Children(func() {
					ui.For(func() []storage.AgentSession { return w.FilteredSessions() },
						func(sess storage.AgentSession) string { return sess.ID }, w.historyRow)
					ui.Show(func() bool { return len(w.FilteredSessions()) == 0 }, func() {
						ui.Text(func() string {
							if strings.TrimSpace(w.HistoryQuery.Get()) != "" {
								return locales.AgentNoMatches()
							}
							return locales.AgentNoSessions()
						}).Style(widgets.WelcomeHint)
					}, func() {})
				})
			})
			ui.Row().Style(widgets.Gap(8), s.Justify(s.End)).Children(func() {
				ui.Button(locales.CommonClose()).OnClick(func() { w.HistoryOpen.Set(false) })
			})
		})
	})

	ui.DialogFor(w.ClearAll, func(bool, ui.Element) {
		ui.Column().Style(s.Width(420), widgets.Gap(10)).Children(func() {
			ui.Text(locales.AgentClearAllTitle()).Style(widgets.Fs(15), s.FontWeight(s.Semibold),
				s.TextColor(widgets.ColorTextPrimary))
			ui.Text(locales.AgentClearAllConfirm()).Style(widgets.WelcomeHint)
			ui.Row().Style(widgets.Gap(8), s.Justify(s.End)).Children(func() {
				ui.Button(locales.CommonCancel()).OnClick(func() { w.ClearAll.Set(false) })
				ui.Button(locales.CommonDelete()).Style(s.TextColor(widgets.ColorDanger)).OnClick(w.ClearSessions)
			})
		})
	})

	ui.DialogFor(w.Rename, func(sess *storage.AgentSession, panel ui.Element) {
		panel.Style(s.Width(420))
		name := ui.NewSignal(sess.Title)
		close := func() { w.Rename.Set(nil) }
		save := func() {
			title := strings.TrimSpace(name.Peek())
			if title == "" || w.App.Deps.Agent == nil {
				return
			}
			if err := w.App.Deps.Agent.RenameSession(context.Background(), sess.ID, title); err != nil {
				w.Status.Set(err.Error())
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

	ui.DialogFor(w.Remove, func(sess *storage.AgentSession, panel ui.Element) {
		panel.Style(s.Width(440))
		close := func() { w.Remove.Set(nil) }
		del := func() {
			if w.App.Deps.Agent == nil {
				return
			}
			if err := w.App.Deps.Agent.DeleteSession(context.Background(), sess.ID); err != nil {
				w.Status.Set(err.Error())
				return
			}
			close()
			if w.CurrentID.Peek() == sess.ID {
				w.CurrentID.Set("")
				w.Messages.Set(nil)
				w.Results.Set(nil)
				w.modelName.Set("")
			}
			w.loadSessions("")
			w.LoadMessages()
		}
		ui.Column().Style(widgets.Gap(10)).Children(func() {
			ui.Text(locales.AgentDeleteTitle()).Style(widgets.Fs(15), s.FontWeight(s.Semibold), s.TextColor(widgets.ColorTextPrimary))
			ui.Text(locales.AgentDeleteMessage(displayTitle(sess.Title))).Style(widgets.WelcomeHint)
			ui.Row().Style(widgets.Gap(8), s.Justify(s.End)).Children(func() {
				ui.Button(locales.CommonCancel()).OnClick(close)
				ui.Button(locales.AgentDelete()).Style(s.TextColor(widgets.ColorDanger)).OnClick(del)
			})
		})
	})

	ui.DialogFor(w.ModelEdit, func(sess *storage.AgentSession, panel ui.Element) {
		panel.Style(s.Width(460))
		model := ui.NewSignal(sess.Model)
		close := func() { w.ModelEdit.Set(nil) }
		save := func() {
			name := strings.TrimSpace(model.Peek())
			if name == "" || w.App.Deps.Agent == nil {
				return
			}
			provider := sess.ProviderID
			if provider == "" {
				provider = w.providerID
			}
			if err := w.App.Deps.Agent.SetSessionModel(context.Background(), sess.ID, provider, name); err != nil {
				w.Status.Set(err.Error())
				return
			}
			close()
			w.loadSessions(sess.ID)
			w.sessionName.Set(w.labelOf(sess.ID))
		}
		ui.Column().Style(widgets.Gap(10)).Children(func() {
			ui.Text(locales.AgentModelTitle()).Style(widgets.Fs(15), s.FontWeight(s.Semibold), s.TextColor(widgets.ColorTextPrimary))
			ui.Text(locales.AgentModelHint()).Style(widgets.WelcomeHint)
			provider := sess.ProviderID
			if provider == "" {
				provider = w.providerID
			}
			ui.Combobox(model, func() []string { return w.ProviderModels(provider) }).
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
func (w *AgentPanel) errorBar() {
	ui.Show(func() bool { return w.ErrBar.Get() != "" }, func() {
		ui.Row().Style(widgets.Pad(6, 12), widgets.Gap(8), s.Align(s.Center), s.Background(widgets.ColorChrome),
			s.BorderWidth(1, 0, 0, 0), s.BorderColor(widgets.ColorSeparator)).Children(func() {
			ui.Text(func() string { return w.ErrBar.Get() }).Style(widgets.Fs(11), s.TextColor(widgets.ColorDanger),
				s.Grow(1), s.LineHeight(1.35), s.MaxLines(3)).Selectable()
			ui.Box().Style(widgets.IconButton, s.Width(20), s.Height(20), s.Radius(4)).Role(ui.RoleButton).Focusable().
				Label(locales.CommonClose()).Tooltip(locales.CommonClose()).
				OnClick(func() { w.ErrBar.Set("") }).Children(func() {
				ui.Icon(widgets.Icons.Close).Style(s.Width(10), s.Height(10))
			})
		})
	}, func() {})
}

// sqlBlock shows a ```sql block with the default copy header plus the two
// ways into the editor: insert at the cursor, or a new query tab.
func (w *AgentPanel) sqlBlock(b *markdown.CodeBlockView) {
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
func (w *AgentPanel) insertAgentSQL(sql string) {
	tab := core.ActiveTab(w.App)
	if tab == nil || tab.Kind != wtab.TabQuery || tab.Buffer == nil {
		core.Toast(w.App, locales.AgentSqlNoEditor())
		return
	}
	pos := tab.State.Cursor()
	tab.Buffer.Edit(editor.Edit{Start: pos, End: pos, Text: sql})
	core.Toast(w.App, locales.AgentSqlInserted())
}

// openAgentSQL opens the block in a new query tab in the session's scope.
func (w *AgentPanel) openAgentSQL(sql string) {
	db, schema := w.scope()
	w.App.Actions.NewQueryTab(w.connID, sql, locales.AgentSqlTabTitle(), db, schema, "", "")
}

// AgentMarkdownText keeps the single line breaks an assistant writes: a bare
// newline outside a code fence becomes a hard break, so prose does not reflow
// into one paragraph.
func AgentMarkdownText(src string) string {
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
func (w *AgentPanel) toolStepRow(st AgentToolStep) {
	w.toolCard(st.Id, st.Name, st.Summary, st.Args, st.Result, st.isError, st.running, st.table)
}

// toolOpenFor is a tool card's expanded state, kept across renders.
func (w *AgentPanel) toolOpenFor(id string) *ui.Signal[bool] {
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
func (w *AgentPanel) toolCard(id, name, summary, args, result string, isError, running bool, table *AgentResult) {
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
					ui.Box().Style(widgets.IconButton, s.Width(20), s.Height(20), s.Radius(4)).Role(ui.RoleButton).Focusable().
						Label(locales.AgentToolCopySql()).Tooltip(locales.AgentToolCopySql()).
						OnClick(func() {
							ui.Current().Clipboard().SetText(sql)
							core.Toast(w.App, locales.CommonCopied())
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

// UpdateUsage shows the session's cumulative tokens and estimated cost.
func (w *AgentPanel) UpdateUsage() {
	in, out := w.BaseIn+w.TurnIn, w.BaseOut+w.TurnOut
	total := in + out
	if total == 0 {
		w.Tokens.Set("")
		return
	}
	text := locales.AgentTokensTotal(HumanTokens(total))
	if cost, ok := w.estimateCost(in, out); ok {
		text += " · " + cost
	}
	w.Tokens.Set(text)
}

// estimateCost prices the session's tokens with the model's configured
// rates, if any.
func (w *AgentPanel) estimateCost(in, out int) (string, bool) {
	if len(w.Pricing) == 0 {
		return "", false
	}
	model := ""
	if sess := w.currentSession(); sess != nil {
		model = sess.Model
	}
	if model == "" {
		model = w.ProviderModel
	}
	price, ok := w.Pricing[model]
	if !ok {
		for name, p := range w.Pricing {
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

// HumanTokens shortens a token count for the status bar.
func HumanTokens(n int) string {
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

// DoneHint explains why a turn stopped early.
func DoneHint(stopReason string, deliveryWarning bool) string {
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

// LoadAgentSchemas caches the schemas of db for the scope menu, which cannot
// fetch while it is open.
func (w *AgentPanel) LoadAgentSchemas(db string) {
	if db == "" || w.App.Deps.Metadata == nil || !core.DriverCaps(w.App, w.connID).Schemas {
		return
	}
	if w.schemaDB == db {
		return
	}
	w.schemaDB = db
	w.SchemaNames.Set(nil)
	meta, connID := w.App.Deps.Metadata, w.connID
	go func() {
		schemas, err := meta.ListSchemas(context.Background(), connID, db)
		if err != nil {
			return
		}
		w.post(func() {
			if w.schemaDB == db {
				w.SchemaNames.Set(schemas)
			}
		})
	}()
}

// updateMentionSuggest shows the tables matching the @token the caret is in.
func (w *AgentPanel) updateMentionSuggest(input *ui.TextAreaElement) {
	if w.atOpen == nil {
		return
	}
	text := []rune(w.Composer.Peek())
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
	for _, name := range w.MenuTables.Peek() {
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
func (w *AgentPanel) mentionSuggestPanel(input *ui.TextAreaElement, panel ui.Element) {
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
func (w *AgentPanel) chooseMention(input *ui.TextAreaElement) {
	options := w.atOptions.Peek()
	idx := w.atIndex.Peek()
	if idx < 0 || idx >= len(options) {
		w.atOpen.Set(false)
		return
	}
	name := options[idx]
	input.ReplaceText(w.atStart, w.atEnd, "@"+name+" ")
	w.AddMention(name)
	w.atOpen.Set(false)
	input.Focus()
}

// ExtractMentions finds @table tokens in text that name a known table, adds
// the chips, and keeps at most eight.
func ExtractMentions(text string, tables, chips []string) []string {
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

// ProviderModels lists the saved models of a provider, for the session's
// model picker.
func (w *AgentPanel) ProviderModels(providerID string) []string {
	for _, p := range w.Providers {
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
