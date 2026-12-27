package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"reflect"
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
	"catdb/internal/llmconfig"
	"catdb/internal/nativeapp/core"
	wtab "catdb/internal/nativeapp/tab"
	"catdb/internal/nativeapp/widgets"
	"catdb/internal/services"
	"catdb/internal/storage"
	"catdb/locales"
)

var (
	agentHeader = s.Of(s.Height(core.WorkspaceTabHeight), s.NoShrink(true), widgets.Pad(0, 8), widgets.Gap(6), s.Align(s.Center),
		s.Background(widgets.ColorContent), s.BorderWidth(0, 0, 1, 0), s.BorderColor(widgets.ColorSeparator))
	agentScrollStyle = ui.ScrollbarStyle{
		ThumbWidth: 4, TrackWidth: 12, MaxLengthRatio: .8,
		Thumb:  widgets.ColorTextSecondary.Alpha(.36),
		Hover:  widgets.ColorTextSecondary.Alpha(.58),
		Active: widgets.ColorTextSecondary.Alpha(.8),
	}
	agentBody      = s.Of(s.Grow(1), s.MinHeight(0), widgets.Pad(16), widgets.Gap(20), s.Background(widgets.ColorContent))
	agentText      = s.Of(widgets.Fs(13), s.TextColor(widgets.ColorTextPrimary), s.LineHeight(1.45))
	agentMono      = s.Of(widgets.Fs(11), s.Font("monospace"), s.TextColor(widgets.ColorTextSecondary), s.LineHeight(1.4))
	agentCardStyle = s.Of(widgets.Gap(8), widgets.Pad(12), s.Radius(8), s.BorderWidth(1), s.BorderColor(widgets.ColorSeparator),
		s.Background(widgets.ColorChrome))
	agentCardTitle = s.Of(widgets.Fs(12), s.FontWeight(s.Semibold), s.TextColor(widgets.ColorTextPrimary))
	agentDock      = s.Of(s.NoShrink(true), widgets.Pad(10), widgets.Gap(9),
		s.Background(widgets.ColorChrome), s.BorderWidth(1, 0, 0, 0), s.BorderColor(widgets.ColorSeparator))
	agentTitleMenu = s.Of(s.Height(28), s.Direction(s.Horizontal), s.MaxWidth(220), s.MinWidth(42),
		widgets.Gap(3), s.Align(s.Center), s.Radius(4), s.Padding(0, 2),
		s.Hover(s.Background(widgets.ColorHoverFill)))
	agentUserBubble = s.Of(widgets.Pad(10, 13), s.Radius(14, 14, 4, 14), s.Background(widgets.ColorAccent.Alpha(.10)))
	agentAssistant  = s.Of(widgets.Gap(8), s.Width(s.Fill), s.MinWidth(0))
	agentNoticeLine = s.Of(widgets.Fs(10.5), s.TextColor(widgets.ColorTextTertiary), s.LineHeight(1.35), s.TextAlign(s.Center))
	agentInputWrap  = s.Of(s.Width(s.Fill), s.MinHeight(0))
	agentSendButton = s.Of(s.NoShrink(true), s.Width(28), s.Height(28), s.Radius(14),
		s.Align(s.Center), s.Justify(s.Center), s.Background(widgets.ColorAccent), s.TextColor(widgets.ColorTextOnAccent),
		s.Hover(s.Background(widgets.ColorAccent.Alpha(0.88))), s.Pressed(s.Background(widgets.ColorPressedFill)),
		s.Disabled(s.Opacity(0.35)))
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
	tables  []AgentResult
}

// agentEdit is the user message being rewritten; sending runs EditResend.
type agentEdit struct {
	msgID         string
	draft         string
	draftMentions []string
}

type AgentCard struct {
	Id         string
	Kind       string // approval | plan
	Sql        string
	Class      string
	Verb       string
	Warning    string
	explain    string
	goal       string
	statements []string
	impact     string
	Status     string // "" pending, approved, rejected
	Reason     string
}

// AgentTxStmt is one statement awaiting commit, with the rows it touched.
type AgentTxStmt = services.AgentTxStmt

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
	connID   *ui.Signal[string]
	markdown markdown.Options

	Sessions                 *ui.Signal[[]storage.AgentSession]
	CurrentID                *ui.Signal[string]
	Draft                    *ui.Signal[bool]
	Mode                     *ui.Signal[int]
	Messages                 *ui.Signal[[]AgentMsgView]
	Cards                    *ui.Signal[[]AgentCard]
	cardReasons              map[string]*ui.Signal[string]
	ToolSteps                *ui.Signal[[]AgentToolStep]
	toolOpen                 map[string]*ui.Signal[bool]
	thinkingOpen             map[string]*ui.Signal[bool]
	grantSignals             map[string]*ui.Signal[bool]
	draftGrants              []string
	draftDB                  string
	draftSchema              string
	TxStmts                  *ui.Signal[[]AgentTxStmt]
	txOpen                   *ui.Signal[bool]
	txBusy                   *ui.Signal[bool]
	Results                  *ui.Signal[[]AgentResult]
	live                     *ui.Signal[string]
	thinking                 *ui.Signal[string]
	Composer                 *ui.Signal[string]
	Mentions                 *ui.Signal[[]string]
	EditMsg                  *ui.Signal[*agentEdit]
	MenuTables               *ui.Signal[[]string]
	atOpen                   *ui.Signal[bool]
	atOptions                *ui.Signal[[]string]
	atIndex                  *ui.Signal[int]
	atStart                  int
	atEnd                    int
	composerInput            *ui.TextAreaElement
	dbNames                  *ui.Signal[[]string]
	SchemaNames              *ui.Signal[[]string]
	schemaDB                 string
	ScopeLabel               *ui.Signal[string]
	scopeDB, scopeSchema     *ui.Signal[string]
	tableOpen, schemaLoading *ui.Signal[bool]
	tablesLoading            *ui.Signal[bool]
	tablesLoaded             bool
	cancelTables             context.CancelFunc
	dbLoading                *ui.Signal[bool]
	filterDBs                []string
	cancelDBs                context.CancelFunc
	cancelSchemas            context.CancelFunc
	clearing                 *ui.Signal[bool]
	compacting               *ui.Signal[bool]
	Running                  *ui.Signal[bool]
	Status                   *ui.Signal[string]
	Tokens                   *ui.Signal[string]
	watermark                *ui.Signal[float64]
	watermarkOK              *ui.Signal[bool]
	Pricing                  map[string]llmconfig.ModelPricing
	BaseIn                   int
	BaseOut                  int
	TurnIn                   int
	TurnOut                  int
	TraceOn                  bool
	TraceOpen                *ui.Signal[bool]
	TraceBody                *ui.Signal[string]
	TraceBusy                *ui.Signal[bool]
	ErrBar                   *ui.Signal[string]

	hasModels                 *ui.Signal[bool]
	Ready                     *ui.Signal[bool]
	Providers                 []llmconfig.ProviderConfig
	providerID                string
	ProviderModel             string
	draftProvider, draftModel string

	HistoryOpen  *ui.Signal[bool]
	HistoryQuery *ui.Signal[string]
	Rename       *ui.Signal[*storage.AgentSession]
	Remove       *ui.Signal[*storage.AgentSession]
	ClearAll     *ui.Signal[bool]
	modelName    *ui.Signal[string]
	transcript   ui.Element

	unsub []func()
}

// ToggleAgent leaves the conversation attached to its own connection while
// the workspace changes or the drawer is hidden.
func ToggleAgent(a *core.App) {
	if a.AgentOpen.Peek() {
		CloseAgent(a)
		return
	}
	if panel(a) == nil {
		conn, ok := a.M.Selected()
		if !ok {
			conns := a.M.Conns.Peek()
			if len(conns) == 0 {
				core.Toast(a, locales.AgentNeedConn())
				return
			}
			conn = conns[0]
			for _, c := range conns {
				if a.M.Live.PeekHas(c.ID) {
					conn = c
					break
				}
			}
		}
		a.Agent = NewAgentPanel(a, conn.ID, conn.Name)
	}
	a.AgentOpen.Set(true)
	panel(a).ensureSubscribed()
}

func CloseAgent(a *core.App) {
	a.AgentOpen.Set(false)
}

// panel is the open Agent panel, or nil.
func panel(a *core.App) *AgentPanel {
	p, _ := a.Agent.(*AgentPanel)
	return p
}

// ConnID is the connection the panel is scoped to.
func (p *AgentPanel) ConnID() string { return p.connID.Peek() }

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

func NewAgentPanel(a *core.App, connID, _ string) *AgentPanel {
	w := &AgentPanel{
		App:           a,
		connID:        ui.NewSignal(connID),
		clearing:      ui.NewSignal(false),
		compacting:    ui.NewSignal(false),
		tablesLoading: ui.NewSignal(false),
		dbLoading:     ui.NewSignal(false),
		TraceOn:       a.Deps.Traces != nil && a.Deps.Traces.TraceEnabled(context.Background()),
		Sessions: ui.NewSignalFunc[[]storage.AgentSession](nil, func(a, b []storage.AgentSession) bool {
			return reflect.DeepEqual(a, b)
		}),
		CurrentID: ui.NewSignal(""),
		Draft:     ui.NewSignal(false),
		Mode:      ui.NewSignal(0),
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
		ScopeLabel:    ui.NewSignal(""),
		scopeDB:       ui.NewSignal(""),
		scopeSchema:   ui.NewSignal(""),
		tableOpen:     ui.NewSignal(false),
		schemaLoading: ui.NewSignal(false),
		Running:       ui.NewSignal(false),
		Status:        ui.NewSignal(""),
		Tokens:        ui.NewSignal(""),
		watermark:     ui.NewSignal(0.0),
		watermarkOK:   ui.NewSignal(false),
		TraceOpen:     ui.NewSignal(false),
		TraceBody:     ui.NewSignal(""),
		TraceBusy:     ui.NewSignal(false),
		ErrBar:        ui.NewSignal(""),
		hasModels:     ui.NewSignal(false),
		Ready:         ui.NewSignal(false),
		HistoryOpen:   ui.NewSignal(false),
		HistoryQuery:  ui.NewSignal(""),
		Rename:        ui.NewSignal[*storage.AgentSession](nil),
		Remove:        ui.NewSignal[*storage.AgentSession](nil),
		ClearAll:      ui.NewSignal(false),
		modelName:     ui.NewSignal(""),
	}
	w.markdown.WrapCode = true
	w.markdown.Code = map[string]func(*markdown.CodeBlockView){"sql": w.sqlBlock}
	w.loadProviders()
	w.loadSessions("")
	w.LoadMessages()
	return w
}

func (w *AgentPanel) View() {
	if w.ctx == nil {
		w.ctx = ui.Current()
	}
	w.ensureSubscribed()
	ui.Show(func() bool { return w.HistoryOpen.Get() }, w.historyView, w.chatView)
	w.sessionDialogs()
	w.traceDialog()
}

func (w *AgentPanel) chatView() {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Direction(s.Vertical)).Children(func() {
		scroll := ui.NewScrollState()
		w.header(scroll)
		w.contextRow()
		w.readOnlyBanner()
		ui.ScrollView().ScrollbarStyle(agentScrollStyle).FollowEnd().TrackScroll(scroll).
			Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.Background(widgets.ColorContent)).Children(func() {
			w.transcript = ui.Column().Style(agentBody).Children(func() {
				ui.For(w.messageGroups, func(group messageGroup) string { return group.messages[0].Id }, w.renderGroup)
				w.liveReply()
				ui.Show(func() bool {
					return len(w.Messages.Get()) == 0 && !w.Running.Get() && len(w.Cards.Get()) == 0 && w.TxStmts.Get() == nil && w.connection().ID != ""
				}, w.welcome, func() {})
				w.cardsArea()
				w.txBar()
				w.statusNotice()
			})
		})
		w.errorBar()
		w.composerBar()
	})
}

// historyView replaces the chat inside the drawer, as the legacy panel did.
// The history is a list, not a window-sized sheet that spills over the
// workspace and hides the drawer it belongs to.
func (w *AgentPanel) historyView() {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Direction(s.Vertical), s.Background(widgets.ColorContent)).
		Children(func() {
			ui.Row().Style(agentHeader).Children(func() {
				w.headerButton(widgets.Icons.ArrowLeft, locales.AgentBack(), func() { w.HistoryOpen.Set(false) })
				ui.Text(locales.AgentHistoryTitle()).Style(widgets.Fs(13), s.FontWeight(s.Semibold),
					s.TextColor(widgets.ColorTextPrimary), s.NoWrap(true))
				ui.Box().Style(s.Grow(1))
				ui.Button(locales.AgentClearAll()).Style(s.Height(24), widgets.Fs(11)).
					Disabled(func() bool { return len(w.Sessions.Get()) == 0 }).
					OnClick(func() {
						w.HistoryOpen.Set(false)
						w.ClearAll.Set(true)
					})
			})
			ui.Column().Style(widgets.Pad(8), widgets.Gap(8), s.Grow(1), s.MinHeight(0)).Children(func() {
				input := ui.TextInput(w.HistoryQuery).Search().
					Placeholder(locales.AgentSearchSessions()).Label(locales.AgentSearchSessions())
				input.Style(s.Width(s.Fill)).Focus()
				ui.ScrollView().ScrollbarStyle(agentScrollStyle).Style(s.Grow(1), s.MinHeight(0)).Children(func() {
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
			})
		})
}

func (w *AgentPanel) header(scroll *ui.ScrollState) {
	ui.Row().Style(agentHeader).Children(func() {
		ui.Icon(widgets.Icons.Agent).Style(s.Width(15), s.Height(15), s.TextColor(widgets.ColorAccent)).
			Label(locales.AgentTitle()).Tooltip(locales.AgentTitle())
		ui.Box().Style(agentTitleMenu).Role(ui.RoleButton).Focusable().
			Label(w.sessionTitle).Menu(w.sessionMenu).Children(func() {
			ui.Text(w.sessionTitle).Style(widgets.Fs(13), s.FontWeight(s.Semibold), s.TextColor(widgets.ColorTextPrimary),
				s.SingleLine(true), s.MinWidth(0)).TooltipTruncated()
			ui.Icon(widgets.Icons.ChevronDown).Style(s.Width(10), s.Height(10), s.TextColor(widgets.ColorTextTertiary))
		})
		ui.Box().Style(s.Grow(1))
		ui.Show(func() bool { return w.watermarkOK.Get() }, func() {
			w.watermarkBar()
		}, func() {})
		ui.Show(func() bool { return w.Tokens.Get() != "" }, func() {
			ui.Text(func() string { return w.Tokens.Get() }).Style(widgets.Fs(10.5), s.TextColor(widgets.ColorTextTertiary),
				s.SingleLine(true), s.MaxWidth(82)).TooltipTruncated()
		}, func() {})
		ui.Show(func() bool { return scroll.MaxY()-scroll.Y() > 32 }, func() {
			w.headerButton(widgets.Icons.ChevronDown, locales.AgentJumpLatest(), w.scrollBottom)
		}, func() {})
		w.historyButton()
		w.headerButton(widgets.Icons.Plus, locales.AgentNewChat(), w.NewSession).Disabled(w.busy)
		w.headerButton(widgets.Icons.Close, locales.CommonClose(), func() { CloseAgent(w.App) })
	})
}

// headerButton is the icon-only action shared by the drawer header.
func (w *AgentPanel) headerButton(icon *ui.SVG, label string, fn func()) ui.Element {
	return ui.Box().Style(widgets.IconButton).Role(ui.RoleButton).Focusable().Label(label).
		Tooltip(label).OnClick(fn).Children(func() {
		ui.Icon(icon).Style(s.Width(14), s.Height(14))
	})
}

// sessionTitle is the title of the conversation open in the drawer. A
// conversation that is not stored yet is a draft and already has its name.
func (w *AgentPanel) sessionTitle() string {
	if w.Draft.Get() {
		return locales.AgentNewChat()
	}
	id := w.CurrentID.Get()
	if id != "" {
		for _, sess := range w.Sessions.Get() {
			if sess.ID == id {
				return displayTitle(sess.Title)
			}
		}
	}
	return locales.AgentTitle()
}

// sessionMenu holds the conversation-level actions. The title itself is the
// menu button, so the header keeps its width for the conversation title and
// the token meter instead of adding another toolbar row.
func (w *AgentPanel) sessionMenu(m *ui.Menu) {
	sess := w.currentSession()
	m.Item(locales.AgentNewChat()).OnClick(w.NewSession).Disabled(w.busy())
	m.Submenu(locales.AgentSwitchConnection(), w.connectionMenu).Disabled(w.busy())
	if sess != nil {
		m.Item(locales.AgentRename()).OnClick(func() { w.Rename.Set(sess) })
		m.Separator()
		m.Item(locales.AgentCompact()).Disabled(w.busy() || w.connection().ID == "").OnClick(func() { w.compactSession(sess) })
		if w.TraceOn {
			m.Item(locales.AgentTrace()).OnClick(w.OpenTrace)
		}
		m.Separator()
		m.Item(locales.AgentDeleteSession()).Disabled(w.busy()).Danger().OnClick(func() { w.Remove.Set(sess) })
	}
	if w.TraceOn && sess == nil {
		m.Item(locales.AgentTrace()).Disabled(true)
	}
	m.Separator()
	m.Item(locales.AgentOpenSettings()).OnClick(w.openSettings)
	if len(w.Sessions.Peek()) > 0 {
		m.Item(locales.AgentClearAll()).Disabled(w.busy()).Danger().OnClick(func() { w.ClearAll.Set(true) })
	}
}

// watermarkBar is the thin context-usage meter in the header.
func (w *AgentPanel) watermarkBar() {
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
}

// refreshHistory updates titles and timestamps without changing the selection.
func (w *AgentPanel) refreshHistory() {
	if svc := w.App.Deps.Agent; svc != nil {
		sessions, err := svc.ListSessions(context.Background(), w.ConnID())
		if err != nil {
			w.ErrBar.Set(err.Error())
			return
		}
		w.Sessions.Set(sessions)
	}
}

func (w *AgentPanel) historyButton() {
	w.headerButton(widgets.Icons.History, locales.AgentHistoryTitle(), func() {
		w.refreshHistory()
		w.HistoryQuery.Set("")
		w.HistoryOpen.Set(true)
	}).Disabled(w.busy)
}

// compactSession replaces the earlier turns with a summary so the context
// fits the model window (the engine posts agent:compacted when done).
func (w *AgentPanel) compactSession(sess *storage.AgentSession) {
	if w.App.Deps.Agent == nil || w.busy() || sess == nil {
		return
	}
	before := len(w.Messages.Peek())
	w.compacting.Set(true)
	w.Status.Set(locales.AgentCompacting())
	w.scrollBottom()
	agent := w.App.Deps.Agent
	go func() {
		err := agent.Compact(context.Background(), sess.ID)
		w.post(func() {
			w.compacting.Set(false)
			if w.CurrentID.Peek() != sess.ID || w.Running.Peek() {
				return
			}
			if err != nil {
				w.Status.Set(err.Error())
				return
			}
			w.Status.Set("")
			w.LoadMessages()
			if msgs := w.Messages.Peek(); w.Status.Peek() == "" && (len(msgs) <= before || msgs[len(msgs)-1].Role != "summary") {
				w.Status.Set(locales.AgentCompactSkipped())
			}
			w.scrollBottom()
		})
	}()
}

func (w *AgentPanel) messageRow(m AgentMsgView) {
	switch m.Role {
	case "user":
		w.userMessage(m)
	case "assistant":
		w.assistantMessage(m)
	case "tool":
		w.toolMessage(m)
	case "summary":
		w.compactionMessage(m)
	case "notice":
		if m.notice == "canceled" && m.Text != "" {
			w.assistantMessage(AgentMsgView{Id: m.Id, Role: "assistant", Text: m.Text})
		}
		w.noticeMessage(m)
	default:
		if m.notice != "" {
			w.noticeMessage(m)
			return
		}
		w.assistantMessage(m)
	}
}

// Message actions stay beside their text, including on narrow panels.
func (w *AgentPanel) userMessage(m AgentMsgView) {
	text := withTableRefs(m.Text, m.Mentions)
	ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Align(s.Center), widgets.Gap(6)).Children(func() {
		if !strings.HasPrefix(m.Id, "local-") && m.Id != "" {
			w.headerButton(widgets.Icons.Pencil, locales.AgentEditMessage(), func() { w.BeginEdit(m) }).
				Disabled(func() bool { return w.busy() || w.connection().ID == "" })
		}
		ui.Column().Style(agentUserBubble, s.MaxWidth(s.Percent(86)), s.MinWidth(0)).Children(func() {
			ui.Spans(messageSpans(text, m.Mentions)).Style(agentText).Selectable()
		})
	})
}

func (w *AgentPanel) assistantMessage(m AgentMsgView) {
	ui.Column().Style(agentAssistant).Children(func() {
		if m.thinking != "" {
			w.thinkingBlock(m.Id, func() string { return m.thinking }, false)
		}
		if m.Text != "" {
			markdown.View(AgentMarkdownText(m.Text), &w.markdown)
		}
		for _, name := range m.tools {
			ui.Text("→ " + name).Style(agentMono)
		}
		if m.result != "" {
			ui.Text(truncateText(m.result, 6000)).Style(agentMono).Selectable()
		}
		if m.Table != nil {
			w.resultTable(*m.Table)
		}
		if m.notice != "" {
			w.noticeText(m)
		}
	})
}

func (w *AgentPanel) toolMessage(m AgentMsgView) {
	if m.result == "" && len(m.tools) == 0 && m.Table == nil {
		if m.Text != "" {
			ui.Text(m.Text).Style(agentMono).Selectable()
		}
		return
	}
	name := locales.AgentTool()
	if len(m.tools) > 0 && m.tools[0] != "" {
		name = m.tools[0]
	}
	var tables []AgentResult
	if m.Table != nil {
		tables = []AgentResult{*m.Table}
	}
	w.toolCard("hist-"+m.Id, name, wtab.FirstLine(m.result), m.args, m.result, m.isError, false, tables)
}

func (w *AgentPanel) compactionMessage(m AgentMsgView) {
	open := ui.NewSignal(false)
	ui.Column().Style(s.Width(s.Fill), widgets.Gap(4)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.Center)).Children(func() {
			disclosure(open, locales.AgentCompactSummary(), func() {
				ui.Text(locales.AgentCompactDone()).Style(agentNoticeLine)
				if m.count > 0 {
					ui.Text(locales.AgentCompactCount(fmt.Sprint(m.count))).Style(agentNoticeLine)
				}
			})
		})
		activityBody(open, func() {
			ui.Text(m.Text).Style(widgets.Fs(12), s.TextColor(widgets.ColorTextSecondary), s.LineHeight(1.5)).Selectable()
		})
	})
}

func (w *AgentPanel) noticeMessage(m AgentMsgView) {
	text := w.noticeText(m)
	if text == "" {
		return
	}
	ui.Row().Style(s.Width(s.Fill), s.Justify(s.Center), widgets.Pad(2, 8)).Children(func() {
		ui.Text(text).Style(agentNoticeLine).Selectable()
	})
}

func (w *AgentPanel) noticeText(m AgentMsgView) string {
	switch m.notice {
	case "canceled":
		return locales.AgentCanceled()
	case "max_iterations", "token_budget":
		return DoneHint(m.notice, false)
	case "delivery-warning":
		return DoneHint("", true)
	case "model-switched":
		return locales.AgentModelSwitched(m.Text)
	case "tx-committed":
		return locales.AgentTxCommitted(fmt.Sprint(m.count))
	case "tx-rolledback":
		return locales.AgentTxRolledBack()
	}
	if m.notice == "" {
		return m.Text
	}
	return locales.Say(m.notice, map[string]any{"n": fmt.Sprint(m.count)})
}

func (w *AgentPanel) thinkingOpenFor(id string) *ui.Signal[bool] {
	if w.thinkingOpen == nil {
		w.thinkingOpen = map[string]*ui.Signal[bool]{}
	}
	if sig, ok := w.thinkingOpen[id]; ok {
		return sig
	}
	sig := ui.NewSignal(false)
	w.thinkingOpen[id] = sig
	return sig
}

func (w *AgentPanel) awaitingDecision() bool {
	for _, card := range w.Cards.Get() {
		if card.Status == "" {
			return true
		}
	}
	return false
}

func (w *AgentPanel) liveRow() {
	ui.Show(func() bool {
		return w.live.Get() != "" || w.thinking.Get() != "" || (w.Running.Get() && !w.awaitingDecision() && !w.toolRunning())
	}, func() {
		ui.Column().Style(agentAssistant).Children(func() {
			ui.Show(func() bool { return w.thinking.Get() != "" }, func() {
				w.thinkingBlock("live", w.thinking.Get, true)
			}, func() {})
			ui.Show(func() bool { return w.live.Get() != "" }, func() {
				markdown.Stream(func() string { return AgentMarkdownText(w.live.Get()) }, func() bool { return !w.Running.Get() }, &w.markdown)
			}, func() {
				ui.Show(func() bool { return w.thinking.Get() == "" }, func() {
					ui.Row().Style(widgets.Gap(6), s.Align(s.Center)).Children(func() {
						ui.Show(func() bool { return w.Running.Get() }, func() {
							ui.Spinner().Style(s.Width(10), s.Height(10))
						}, func() {})
						ui.Text(locales.AgentThinking()).Style(agentText)
					})
				}, func() {})
			})
		})
	}, func() {})
}

func (w *AgentPanel) cardsArea() {
	ui.Show(func() bool { return len(w.Cards.Get()) > 0 }, func() {
		// Use the transcript's scroll view so long or multiple approvals cannot
		// squeeze the composer or create a competing vertical scroll region.
		ui.Column().Style(s.Width(s.Fill), s.MinWidth(0), widgets.Gap(8)).Children(func() {
			ui.For(w.Cards, func(c AgentCard) string { return c.Id }, w.cardRow)
		})
	}, func() {})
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
	color := widgets.ColorSuccess
	if c.Status == "rejected" {
		color = widgets.ColorDanger
	}
	ui.Text(text).Style(agentCardTitle, s.TextColor(color), s.MinWidth(0), s.Grow(1))
}

func (w *AgentPanel) txBar() {
	ui.Show(func() bool { return w.TxStmts.Get() != nil }, func() {
		ui.Column().Style(s.Width(s.Fill), s.MinWidth(0), s.Background(widgets.ColorAccentSoft), s.Radius(8), s.BorderWidth(1),
			s.BorderColor(widgets.ColorSeparator)).Children(func() {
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
					statements := w.TxStmts.Get()
					var rows int64
					for _, st := range statements {
						rows += st.Rows
					}
					return locales.AgentTxPending(fmt.Sprint(len(statements)), fmt.Sprint(rows))
				}).Style(agentText, s.Grow(1), s.MinWidth(0))
			})
			ui.Text(locales.AgentTxBlockHint()).Style(widgets.Fs(10), s.TextColor(widgets.ColorTextSecondary), widgets.Pad(0, 16, 6, 16))
			ui.Show(func() bool { return w.txOpen.Get() }, func() {
				ui.Column().Style(widgets.Pad(0, 16, 8, 16), widgets.Gap(4)).Children(func() {
					ui.Dynamic(func() {
						for _, st := range w.TxStmts.Get() {
							ui.Row().Style(widgets.Gap(8), s.Align(s.Center)).Children(func() {
								ui.Text(st.SQL).Style(agentMono, s.Grow(1), s.MinWidth(0)).Selectable()
								ui.Text(locales.AgentTxRows(fmt.Sprint(st.Rows))).Style(widgets.Fs(10), s.TextColor(widgets.ColorTextTertiary))
							})
						}
					})
				})
			}, func() {})
			ui.Row().Style(widgets.Pad(0, 12, 8, 12), widgets.Gap(6), s.Align(s.Center), s.Justify(s.End), s.Wrap(true)).Children(func() {
				ui.Show(func() bool { return w.txBusy.Get() }, func() {
					ui.Spinner().Style(s.Width(12), s.Height(12))
				}, func() {})
				ui.Button(locales.AgentRollback()).Disabled(func() bool { return w.txBusy.Get() || w.Running.Get() }).
					OnClick(func() { w.Tx(false) })
				ui.PrimaryButton(locales.AgentCommit()).Disabled(func() bool { return w.txBusy.Get() || w.Running.Get() }).
					OnClick(func() { w.Tx(true) })
			})
		})
	}, func() {})
}

func (w *AgentPanel) composerBar() {
	ui.Column().Style(agentDock).Children(func() {
		ui.Show(func() bool { return w.EditMsg.Get() != nil }, func() {
			ui.Row().Style(widgets.Gap(6), s.Align(s.Center)).Children(func() {
				ui.Text(locales.AgentEditing()).Style(agentHint)
				ui.Box().Style(s.Grow(1))
				ui.Button(locales.AgentEditCancel()).Style(s.Height(22), widgets.Fs(11)).OnClick(w.CancelEdit)
			})
		}, func() {})
		w.grantsRow()
		ui.Column().Style(s.Background(widgets.ColorContent), s.BorderWidth(1), s.BorderColor(widgets.ColorSeparator), s.Radius(12), widgets.Pad(5, 7, 7), widgets.Gap(4),
			s.FocusWithin(s.BorderColor(widgets.ColorAccent.Alpha(.65)))).Children(func() {
			w.inputArea()
			w.modeRow()
		})
	})
}

// grantsRow is the session's statement authorization, always visible in
// Agent mode. SELECT is the baseline; the write verbs can be switched on and
// off here instead of hiding behind the session menu.
func (w *AgentPanel) grantsRow() {
	ui.Show(func() bool { return w.Mode.Get() == 1 }, func() {
		ui.Row().Style(widgets.Gap(10), s.Align(s.Center), s.Wrap(true)).Children(func() {
			ui.Text(locales.AgentGrants()).Style(widgets.Fs(10.5), s.TextColor(widgets.ColorTextSecondary), s.NoShrink(true))
			ui.Checkbox(ui.NewSignal(true), locales.AgentGrantSelect()).
				Style(widgets.Fs(11)).Disabled(true)
			for _, name := range agentGrantKeys {
				name := name
				box := ui.Checkbox(w.grantSignal(name), locales.Say("agent.grant."+name, nil)).
					Style(widgets.Fs(11)).OnChange(func() { w.ToggleGrant(name) })
				box.Tooltip(locales.AgentGrantHint())
				box.Disabled(func() bool { return w.Prod() || w.busy() || w.connection().ID == "" })
			}
		})
	}, func() {})
}

// The connection and namespace apply to the whole conversation.
func (w *AgentPanel) contextRow() {
	ui.Row().Style(widgets.QueryBar, widgets.Pad(0, 10), widgets.Gap(4)).Children(func() {
		ui.DynamicOn(w.connection, func(conn panelConnection) {
			ui.Row().Style(scopeButton, s.MaxWidth(s.Percent(46))).Role(ui.RoleButton).Focusable().
				Label(locales.AgentSwitchConnection()).Tooltip(func() string {
				if conn.ID != "" && conn.Environment == "" {
					return locales.AgentSwitchConnection() + " · " + core.EnvLabel("")
				}
				return locales.AgentSwitchConnection()
			}).Menu(w.connectionMenu).Disabled(w.busy).Children(func() {
				if conn.ID == "" {
					ui.Text(locales.AgentMissingConnection()).Style(widgets.Fs(11), s.SingleLine(true), s.TextColor(widgets.ColorDanger)).TooltipTruncated()
					return
				}
				ui.Icon(widgets.DriverIcon(conn.Driver)).Style(s.Width(13), s.Height(13), s.TextColor(widgets.ColorTextSecondary))
				ui.Text(conn.Name).Style(widgets.Fs(12), s.MinWidth(0), s.TextColor(widgets.ColorTextSecondary), s.SingleLine(true), s.MaxWidth(108)).TooltipTruncated()
				ui.Icon(widgets.Icons.ChevronDown).Style(s.Width(9), s.Height(9))
				if conn.Environment == "" {
					return
				}
				if conn.Environment == "prod" {
					ui.Icon(widgets.Icons.Lock).Style(s.Width(10), s.Height(10), s.TextColor(widgets.ColorDanger))
				}
				ui.Text(func() string { return core.EnvLabel(w.connEnv()) }).Style(widgets.Fs(10),
					s.FontWeight(s.Semibold), s.TextColor(func() s.Color {
						if w.Prod() {
							return widgets.ColorDanger
						}
						return widgets.ColorTextTertiary
					}), s.NoWrap(true)).Tooltip(func() string {
					if w.Prod() {
						return locales.AgentEnvProdTooltip()
					}
					return ""
				})
			})
		})
		ui.Show(func() bool { return w.connection().ID != "" }, w.scopePicker, func() {})
	})
}

// inputArea keeps the full line width available for queries.
func (w *AgentPanel) inputArea() {
	ui.Column().Style(agentInputWrap).Children(func() {
		input := ui.TextArea(w.Composer).Lines(2, 5).
			Placeholder(locales.AgentInputPlaceholder()).OnSubmit(w.Send)
		input.ScrollbarStyle(agentScrollStyle)
		input.OnTextKey(func(k ui.TextKey) bool {
			if input.Composing() {
				return false
			}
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
				case ui.KeyLeft, ui.KeyRight, ui.KeyHome, ui.KeyEnd:
					w.atOpen.Set(false)
					return false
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
		input.ReadOnly(func() bool { return w.connection().ID == "" || w.TxStmts.Get() != nil })
		input.Label(locales.AgentMessageInput())
		input.Style(s.Width(s.Fill), s.MinHeight(54), widgets.Pad(6), widgets.Fs(13), s.BorderWidth(0), s.Background(s.Transparent))
		w.composerInput = input
		ui.OnCleanup(func() { w.composerInput = nil })
		input.TextRanges(func() []ui.TextRange { return inlineRanges(w.Composer.Get(), w.Mentions.Get()) })
		ui.Watch(w.Composer.Get, func(string, string) {
			w.syncMentions()
			if !w.tableOpen.Peek() && input.Focused() {
				w.updateMentionSuggest(input)
			}
		})
		ui.Popover(input.Element, w.atOpen, func(panel ui.Element) {
			panel.Style(s.Width(240), s.MaxHeight(240))
			w.mentionSuggestPanel(input, panel)
		}, ui.Placement{Side: ui.SideTop, Align: s.Start, Offset: 6})
	})
}

// sendButton turns into Stop while a turn is running; one control replaces
// the separate rectangular Send and Stop buttons.
func (w *AgentPanel) sendButton() ui.Element {
	return ui.Box().Style(agentSendButton).Role(ui.RoleButton).Focusable().
		Label(func() string {
			if w.Running.Get() {
				return locales.AgentCancel()
			}
			if w.EditMsg.Get() != nil {
				return locales.AgentResend()
			}
			return locales.AgentSend()
		}).Tooltip(func() string {
		if w.Running.Get() {
			return locales.AgentCancel()
		}
		if w.EditMsg.Get() != nil {
			return locales.AgentResend()
		}
		return locales.AgentInputKeys()
	}).Disabled(func() bool {
		if w.Running.Get() {
			return false
		}
		return w.connection().ID == "" || w.clearing.Get() || w.compacting.Get() || (w.tablesLoading.Get() && strings.ContainsAny(w.Composer.Get(), "@＠")) || w.TxStmts.Get() != nil || strings.TrimSpace(w.Composer.Get()) == "" || !w.Ready.Get()
	}).OnClick(func() {
		if w.Running.Peek() {
			w.cancel()
			return
		}
		w.Send()
	}).Children(func() {
		ui.Show(func() bool { return w.Running.Get() }, func() {
			ui.Icon(widgets.Icons.CircleStop).Style(s.Width(15), s.Height(15))
		}, func() {
			ui.Icon(widgets.Icons.ArrowUp).Style(s.Width(15), s.Height(15))
		})
	})
}

// modeRow is the bottom switch between Ask and Agent plus the session model
// picker.
func (w *AgentPanel) modeRow() {
	ui.Row().Style(widgets.Gap(6), s.Align(s.Center)).Children(func() {
		w.tablePicker()
		w.modePicker()
		ui.Show(w.hasModels.Get, w.modelPicker, func() {
			ui.Show(func() bool { return len(w.Messages.Get()) > 0 || w.connection().ID == "" }, func() {
				w.headerButton(widgets.Icons.Settings, locales.AgentOpenSettings(), w.openSettings)
			}, func() {})
		})
		ui.Box().Style(s.Grow(1))
		w.sendButton()
	})
}

// modeChanged persists the Ask/Agent switch after the segmented control has
// already moved the Mode signal. A draft keeps it locally until its first
// message creates the session.
func (w *AgentPanel) modeChanged() {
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
		w.Mode.Set(1 - w.Mode.Peek())
		return
	}
	w.patchSession(id, func(s *storage.AgentSession) { s.Mode = mode })
}

// modelPicker is the inline session-model menu in the composer dock.
func (w *AgentPanel) modelPicker() {
	ui.Box().Style(agentChip, s.MaxWidth(190), s.MinWidth(0), s.NoShrink(false)).Disabled(w.busy).Role(ui.RoleButton).Focusable().
		Label(locales.AgentModel()).Tooltip(func() string {
		if w.Ready.Get() {
			return w.modelName.Get()
		}
		return locales.AgentModel()
	}).Menu(w.modelMenu).Children(func() {
		ui.Text(func() string {
			if name := w.modelName.Get(); w.Ready.Get() && name != "" {
				return name
			}
			return locales.AgentModel()
		}).Style(widgets.Fs(11), s.TextColor(widgets.ColorTextSecondary), s.SingleLine(true))
		ui.Icon(widgets.Icons.ChevronDown).Style(s.Width(9), s.Height(9), s.TextColor(widgets.ColorTextTertiary))
	})
}

func (w *AgentPanel) modelMenu(m *ui.Menu) {
	curProvider, curModel := w.selectedModel()
	// Each item selects a model directly. The source distinguishes identical model IDs.
	for _, p := range w.Providers {
		for _, model := range w.ProviderModels(p.ID) {
			item := m.Item(model).Radio(curProvider == p.ID && curModel == model)
			if len(w.Providers) > 1 {
				item.Subtitle(p.Name)
			}
			item.OnClick(func() { w.setModel(p.ID, model) })
		}
	}
	m.Separator()
	m.Item(locales.AgentOpenSettings()).OnClick(w.openSettings)
}

func (w *AgentPanel) openSettings() {
	w.App.Actions.OpenSettingsAt(1)
}

func (w *AgentPanel) setModel(providerID, model string) {
	if providerID == "" || model == "" {
		return
	}
	sess := w.currentSession()
	if sess == nil {
		if w.Draft.Peek() {
			w.draftProvider, w.draftModel = providerID, model
			w.updateModelName()
		}
		return
	}
	if sess.ProviderID == providerID && sess.Model == model {
		return
	}
	if w.App.Deps.Agent == nil {
		return
	}
	if err := w.App.Deps.Agent.SetSessionModel(context.Background(), sess.ID, providerID, model); err != nil {
		w.Status.Set(err.Error())
		return
	}
	w.patchSession(sess.ID, func(s *storage.AgentSession) {
		s.ProviderID, s.Model = providerID, model
	})
	w.updateModelName()
	w.Status.Set("")
	w.LoadMessages()
	w.scrollBottom()
}

func (w *AgentPanel) statusNotice() {
	ui.Show(func() bool {
		status := w.Status.Get()
		return status != "" && status != locales.AgentReady()
	}, func() {
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.Center), s.Align(s.Center), widgets.Gap(4), widgets.Pad(2, 8)).Children(func() {
			ui.Text(w.Status).Style(agentNoticeLine, s.MinWidth(0)).Selectable()
			ui.Box().Style(widgets.IconButton, s.Width(18), s.Height(18)).Role(ui.RoleButton).Focusable().Label(locales.CommonClose()).OnClick(func() { w.Status.Set("") }).Children(func() {
				ui.Icon(widgets.Icons.Close).Style(s.Width(10), s.Height(10))
			})
		})
	}, func() {})
}

var (
	agentHint = s.Of(widgets.Fs(11), s.TextColor(widgets.ColorTextTertiary), s.NoWrap(true))
	agentChip = s.Of(s.Height(20), s.Direction(s.Horizontal), widgets.Pad(0, 7), s.Radius(4), s.Background(widgets.ColorHoverFill), s.Hover(s.Background(widgets.ColorPressedFill)),
		widgets.Gap(4), s.Align(s.Center), s.NoShrink(true))
)

// --- data -------------------------------------------------------------------

func (w *AgentPanel) loadProviders() {
	if w.App.Deps.AgentSettings == nil {
		return
	}
	ctx := context.Background()
	if settings, err := w.App.Deps.AgentSettings.GetAgentSettings(ctx); err == nil {
		w.Pricing = settings.Pricing
	}
	providers, err := w.App.Deps.AgentSettings.ListProviders(ctx)
	if err != nil {
		w.Status.Set(err.Error())
		return
	}
	def, err := w.App.Deps.AgentSettings.GetDefaults(ctx)
	if err != nil {
		w.ErrBar.Set(err.Error())
		return
	}
	w.applyProviders(providers, def)
}

func (w *AgentPanel) applyProviders(providers []llmconfig.ProviderConfig, def services.AgentDefaults) {
	w.Providers = providers
	index := slices.IndexFunc(providers, func(p llmconfig.ProviderConfig) bool { return p.ID == def.ProviderID })
	if index < 0 && len(providers) > 0 {
		index = 0
		def.Model = ""
	}
	var cur llmconfig.ProviderConfig
	if index >= 0 {
		cur = providers[index]
	}
	if def.Model == "" || cur.ID == "" {
		def.Model = cur.DefaultModel
	}
	w.providerID, w.ProviderModel = cur.ID, def.Model
	w.hasModels.Set(slices.ContainsFunc(providers, func(p llmconfig.ProviderConfig) bool {
		if p.DefaultModel != "" || (p.ID == cur.ID && def.Model != "") {
			return true
		}
		for _, model := range p.Models {
			if model.ID != "" {
				return true
			}
		}
		return false
	}))
	w.updateModelName()
}

func (w *AgentPanel) loadSessions(selectID string) {
	if w.App.Deps.Agent == nil {
		return
	}
	sessions, err := w.App.Deps.Agent.ListSessions(context.Background(), w.ConnID())
	if err != nil {
		w.Status.Set(err.Error())
		return
	}
	w.Sessions.Set(sessions)
	target := selectID
	if target == "" && len(sessions) > 0 {
		target = sessions[0].ID
	}
	w.CurrentID.Set(target)
	if target != "" {
		w.Draft.Set(false)
		w.draftGrants, w.draftDB, w.draftSchema = nil, "", ""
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
		w.resetDraft()
		return
	}
	w.updateModelName()
	w.updateScopeLabel()
	w.syncGrantSignals()
}

// scope returns the session's current database/schema.
func (w *AgentPanel) scope() (string, string) {
	if sess := w.currentSession(); sess != nil {
		return sess.CurrentDB, sess.CurrentSchema
	}
	if w.Draft.Peek() {
		return w.draftDB, w.draftSchema
	}
	return "", ""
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
	db, schema := w.scope()
	w.scopeDB.Set(db)
	w.scopeSchema.Set(schema)
	label := ""
	if db != "" || schema != "" {
		switch {
		case db != "" && schema != "":
			label = db + "." + schema
		case db != "":
			label = db
		case schema != "":
			label = schema
		}
	}
	w.ScopeLabel.Set(label)
}

func (w *AgentPanel) SetScope(db, schema string) {
	if w.busy() {
		return
	}
	sess := w.currentSession()
	if sess == nil && !w.Draft.Peek() {
		return
	}
	curDB, curSchema := w.scope()
	if curDB == db && curSchema == schema {
		return
	}
	if sess == nil {
		w.draftDB, w.draftSchema = db, schema
	} else {
		if w.App.Deps.Agent == nil {
			return
		}
		if err := w.App.Deps.Agent.SetNamespace(context.Background(), sess.ID, db, schema); err != nil {
			w.Status.Set(err.Error())
			return
		}
		w.patchSession(sess.ID, func(s *storage.AgentSession) { s.CurrentDB, s.CurrentSchema = db, schema })
	}
	w.clearAttachments()
	if edit := w.EditMsg.Peek(); edit != nil {
		saved := *edit
		saved.draft = unmarkTables(saved.draft, saved.draftMentions)
		saved.draftMentions = nil
		w.EditMsg.Set(&saved)
	}
	w.resetTables()
	w.updateScopeLabel()
}

var agentGrantKeys = []string{"insert", "update", "delete", "ddl"}

// connEnv is the selected connection's environment label, "" when unmarked.
func (w *AgentPanel) connEnv() string {
	return w.connection().Environment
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
	if sess != nil {
		for _, g := range sess.Grants {
			if g == name {
				return true
			}
		}
		return false
	}
	if !w.Draft.Peek() {
		return false
	}
	for _, g := range w.draftGrants {
		if g == name {
			return true
		}
	}
	return false
}

// grantSignal is the checkbox state of one write verb. It mirrors the
// session (or the draft's) grants, kept as a signal so the check box can
// react to the toggle.
func (w *AgentPanel) grantSignal(name string) *ui.Signal[bool] {
	if w.grantSignals == nil {
		w.grantSignals = map[string]*ui.Signal[bool]{}
	}
	if sig, ok := w.grantSignals[name]; ok {
		return sig
	}
	sig := ui.NewSignal(w.HasGrant(name))
	w.grantSignals[name] = sig
	return sig
}

func (w *AgentPanel) syncGrantSignals() {
	for _, name := range agentGrantKeys {
		w.grantSignal(name).Set(w.HasGrant(name))
	}
}

// ToggleGrant grants or revokes a verb for this conversation only.
func (w *AgentPanel) ToggleGrant(name string) {
	sess := w.currentSession()
	if w.App.Deps.Agent == nil || w.Prod() || w.connection().ID == "" || w.busy() {
		return
	}
	if sess == nil {
		if !w.Draft.Peek() {
			return
		}
		w.draftGrants = toggleGrant(w.draftGrants, name)
		w.syncGrantSignals()
		return
	}
	out := toggleGrant(sess.Grants, name)
	if err := w.App.Deps.Agent.SetGrants(context.Background(), sess.ID, out); err != nil {
		w.Status.Set(err.Error())
		w.syncGrantSignals()
		return
	}
	w.patchSession(sess.ID, func(s *storage.AgentSession) { s.Grants = out })
	w.syncGrantSignals()
}

func toggleGrant(grants []string, name string) []string {
	out := make([]string, 0, len(grants)+1)
	found := false
	for _, g := range grants {
		if g == name {
			found = true
			continue
		}
		out = append(out, g)
	}
	if !found {
		out = append(out, name)
	}
	return out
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
	if w.HasMention(name) || w.composerInput == nil {
		return
	}
	start, end := w.composerInput.TextSelection()
	w.insertTable(name, start, end)
}

func (w *AgentPanel) selectedModel() (string, string) {
	if sess := w.currentSession(); sess != nil && sess.ProviderID != "" {
		return sess.ProviderID, sess.Model
	}
	if w.Draft.Peek() && w.draftProvider != "" {
		return w.draftProvider, w.draftModel
	}
	return w.providerID, w.ProviderModel
}

func (w *AgentPanel) updateModelName() {
	id, model := w.selectedModel()
	w.modelName.Set(model)
	// Local OpenAI-compatible servers can work without a key. Resolve and
	// authentication belong to the adapter, never to the UI thread.
	ready := model != "" && slices.ContainsFunc(w.Providers, func(p llmconfig.ProviderConfig) bool { return p.ID == id })
	w.Ready.Set(ready)
	w.UpdateUsage()
}

func (w *AgentPanel) clearTurn() {
	w.EditMsg.Set(nil)
	w.clearAttachments()
	w.ErrBar.Set("")
	w.watermarkOK.Set(false)
	w.watermark.Set(0)
	w.live.Set("")
	w.thinking.Set("")
	w.Cards.Set(nil)
	w.cardReasons = nil
	delete(w.thinkingOpen, "live")
	w.txOpen.Set(false)
	w.TxStmts.Set(nil)
	w.Results.Set(nil)
	w.ToolSteps.Set(nil)
	w.Status.Set("")
	w.resetTables()
}

func (w *AgentPanel) LoadMessages() {
	id := w.CurrentID.Peek()
	if id == "" || w.App.Deps.Agent == nil {
		w.Messages.Set(nil)
		return
	}
	w.TxStmts.Set(w.App.Deps.Agent.PendingTx(id))
	msgs, err := w.App.Deps.Agent.GetMessages(context.Background(), id)
	if err != nil {
		w.Status.Set(err.Error())
		return
	}
	calls := map[string]toolCallInfo{}
	returned := map[string]bool{}
	for _, m := range msgs {
		var c agentContent
		if json.Unmarshal([]byte(m.Content), &c) != nil {
			continue
		}
		if c.Result != nil && m.Role == "tool" && c.Result.CallID != "" {
			returned[c.Result.CallID] = true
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
		v := parseAgentMessage(m, returned)
		if v.Role == "tool" {
			if info, ok := calls[v.callID]; ok {
				v.tools = []string{info.name}
				v.args = info.args
			}
		}
		// Paired calls already have a tool row. Avoid an empty assistant
		// message and duplicate tool names above the result.
		if v.Role == "assistant" && v.Text == "" && v.thinking == "" && v.notice == "" && len(v.tools) == 0 && v.result == "" && v.Table == nil {
			continue
		}
		views = append(views, v)
	}
	w.Messages.Set(views)
	// Persisted tables now render inline with their tool message; drop the
	// live-only copies so a finished run does not show them twice.
	w.Results.Set(nil)
	w.ToolSteps.Set(nil)
}

func ParseAgentMessage(m storage.AgentMessage) AgentMsgView { return parseAgentMessage(m, nil) }
func parseAgentMessage(m storage.AgentMessage, returned map[string]bool) AgentMsgView {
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
		if !returned[call.ID] {
			v.tools = append(v.tools, call.Name)
		}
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
				ui.ScrollView().ScrollbarStyle(agentScrollStyle).Style(s.MaxHeight(440), s.Width(s.Fill), s.Background(widgets.ColorChrome), widgets.Pad(8)).Children(func() {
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
	if w.busy() || w.connection().ID == "" || strings.HasPrefix(m.Id, "local-") {
		return
	}
	edit := &agentEdit{msgID: m.Id, draft: w.Composer.Peek(), draftMentions: slices.Clone(w.Mentions.Peek())}
	if old := w.EditMsg.Peek(); old != nil {
		edit.draft, edit.draftMentions = old.draft, old.draftMentions
	}
	w.EditMsg.Set(edit)
	w.Composer.Set(withTableRefs(m.Text, m.Mentions))
	w.Mentions.Set(slices.Clone(m.Mentions))
	w.focusComposer()
}

func (w *AgentPanel) CancelEdit() {
	edit := w.EditMsg.Peek()
	if edit == nil {
		return
	}
	w.EditMsg.Set(nil)
	w.Composer.Set(edit.draft)
	w.Mentions.Set(edit.draftMentions)
	w.focusComposer()
}

func (w *AgentPanel) Send() {
	if w.Running.Peek() || w.clearing.Peek() || w.compacting.Peek() || (w.tablesLoading.Peek() && strings.ContainsAny(w.Composer.Peek(), "@＠")) || w.App.Deps.Agent == nil || w.connection().ID == "" {
		return
	}
	// Check before clearing the draft, including when a native event was missed.
	if id := w.CurrentID.Peek(); id != "" && w.TxStmts.Peek() == nil {
		w.TxStmts.Set(w.App.Deps.Agent.PendingTx(id))
	}
	if w.TxStmts.Peek() != nil || w.txBusy.Peek() {
		w.ErrBar.Set(locales.AgentErrTxPending())
		w.scrollBottom()
		return
	}
	draft := w.Composer.Peek()
	text := strings.TrimSpace(draft)
	if text == "" {
		return
	}
	if !w.Ready.Peek() {
		w.Status.Set(locales.AgentNeedProvider())
		return
	}
	sess := w.CurrentID.Peek()
	if sess == "" {
		mode := "ask"
		if w.Mode.Peek() == 1 {
			mode = "agent"
		}
		svc := w.App.Deps.Agent
		ctx := context.Background()
		created, err := svc.CreateSession(ctx, w.ConnID(), mode)
		if err != nil {
			w.ErrBar.Set(err.Error())
			return
		}
		provider, model := w.selectedModel()
		if hasWriteGrant(w.draftGrants) {
			err = svc.SetGrants(ctx, created.ID, w.draftGrants)
		}
		if err == nil && (w.draftDB != "" || w.draftSchema != "") {
			err = svc.SetNamespace(ctx, created.ID, w.draftDB, w.draftSchema)
		}
		if err == nil && provider != "" && (created.ProviderID != provider || created.Model != model) {
			err = svc.SetSessionModel(ctx, created.ID, provider, model)
		}
		if err != nil {
			_ = svc.DeleteSession(ctx, created.ID)
			w.ErrBar.Set(err.Error())
			return
		}
		sess = created.ID
		w.loadSessions(sess)
		if w.CurrentID.Peek() != sess {
			return
		}
	} else if current := w.currentSession(); current != nil && current.ProviderID == "" && w.providerID != "" {
		// Sessions created before a default provider was configured have no binding.
		w.setModel(w.providerID, w.ProviderModel)
		if w.currentSession().ProviderID == "" {
			return
		}
	}
	mentions := ExtractMentions(text, w.MenuTables.Peek(), w.Mentions.Peek())
	edit := w.EditMsg.Peek()
	// A new turn starts with a clean card area: decided approvals stay
	// readable during their turn, then go.
	w.Cards.Set(nil)
	w.cardReasons = nil
	delete(w.thinkingOpen, "live")
	w.Composer.Set("")
	w.EditMsg.Set(nil)
	w.Mentions.Set(nil)
	w.ErrBar.Set("")
	w.ToolSteps.Set(nil)
	w.Results.Set(nil)
	// Providers can reuse a tool call ID on the next turn.
	for id := range w.toolOpen {
		if strings.HasPrefix(id, "live-") || strings.HasPrefix(id, "result-") {
			delete(w.toolOpen, id)
		}
	}
	w.TurnIn, w.TurnOut = 0, 0
	w.UpdateUsage()
	w.watermarkOK.Set(false)
	w.Running.Set(true)
	w.live.Set("")
	w.thinking.Set("")
	w.Status.Set("")
	w.Messages.Set(append(slices.Clone(w.Messages.Peek()), AgentMsgView{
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
			if w.CurrentID.Peek() != sess {
				return
			}
			canceled := err != nil && strings.Contains(strings.ToLower(err.Error()), "cancel")
			partial := strings.TrimSpace(w.live.Peek())
			w.Running.Set(false)
			w.live.Set("")
			w.thinking.Set("")
			if err != nil {
				w.TxStmts.Set(agent.PendingTx(sess))
			}
			// A transaction can become pending between the preflight and
			// the engine's Send guard. The engine did not store this message.
			if err != nil && strings.Contains(err.Error(), "agent.tx-pending-block") {
				if w.Composer.Peek() == "" {
					w.Composer.Set(draft)
					w.Mentions.Set(mentions)
					w.EditMsg.Set(edit)
				}
				w.LoadMessages()
				w.ErrBar.Set(locales.AgentErrTxPending())
				w.scrollBottom()
				return
			}
			if canceled {
				w.Status.Set("")
				w.LoadMessages()
				if msgs := w.Messages.Peek(); len(msgs) > 0 && msgs[len(msgs)-1].notice == "canceled" {
					return
				}
				w.Status.Set(locales.AgentCanceled())
				// Keep what had streamed before the stop rather than
				// discarding a nearly finished answer.
				if partial != "" {
					w.Messages.Set(append(slices.Clone(w.Messages.Peek()), AgentMsgView{
						Id:   fmt.Sprintf("local-cancel-%d", time.Now().UnixNano()),
						Role: "assistant", Text: partial,
					}))
					return
				}
				return
			}
			if err != nil {
				w.Status.Set(locales.AgentFailed(err.Error()))
			} else {
				w.Status.Set(locales.AgentReady())
			}
			w.refreshHistory()
			w.LoadMessages()
		})
	}()
}

func hasWriteGrant(grants []string) bool {
	for _, g := range grants {
		if slices.Contains(agentGrantKeys, g) {
			return true
		}
	}
	return false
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

func (w *AgentPanel) NewSession() {
	if w.busy() {
		return
	}
	w.resetDraft()
	w.focusComposer()
}

// resetDraft starts a new, unpublished conversation. Its mode, grants,
// namespace and model choice stay local until the first Send persists it.
func (w *AgentPanel) resetDraft() {
	// A new chat is a draft: nothing is stored until the first message, so
	// history does not fill with empty sessions.
	w.Draft.Set(true)
	w.CurrentID.Set("")
	w.Mode.Set(0)
	w.draftGrants = []string{"select"}
	w.draftDB, w.draftSchema = "", ""
	if tree := w.App.Tree; tree != nil && tree.ConnID == w.ConnID() {
		w.draftDB, w.draftSchema = core.TreeScope(w.App)
	}
	w.draftProvider, w.draftModel = "", ""
	w.clearTurn()
	w.Messages.Set(nil)
	w.Tokens.Set("")
	w.BaseIn, w.BaseOut, w.TurnIn, w.TurnOut = 0, 0, 0, 0
	w.updateModelName()
	w.updateScopeLabel()
	w.syncGrantSignals()
}

func (w *AgentPanel) Tx(commit bool) {
	if w.App.Deps.Agent == nil || w.CurrentID.Peek() == "" || w.txBusy.Peek() || w.Running.Peek() {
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
			if w.CurrentID.Peek() != sess {
				return
			}
			w.TxStmts.Set(agent.PendingTx(sess))
			if err != nil {
				w.ErrBar.Set(err.Error())
				return
			}
			if w.ErrBar.Peek() == locales.AgentErrTxPending() {
				w.ErrBar.Set("")
			}
			w.txOpen.Set(false)
			w.Status.Set(locales.AgentReady())
			w.LoadMessages()
		})
	}()
}

// --- events -----------------------------------------------------------------

func (w *AgentPanel) subscribe() {
	w.unsub = append(w.unsub, bridge.Subscribe("agent:providers-changed", func(any) {
		w.loadProviders()
	}),
		bridge.Subscribe("agent:pricing-changed", func(data any) {
			if prices, ok := data.(map[string]llmconfig.ModelPricing); ok {
				w.Pricing = prices
				w.UpdateUsage()
			}
		}))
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
			w.Status.Set("")
			w.ToolSteps.Set(append(w.ToolSteps.Peek(), AgentToolStep{
				Id: call, Name: StrOf(m["name"]), running: true,
			}))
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
	})
	on("agent:approval", func(m map[string]any) {
		w.Cards.Set(append(w.Cards.Peek(), AgentCard{
			Id: StrOf(m["approvalID"]), Kind: "approval",
			Sql: StrOf(m["sql"]), Class: StrOf(m["class"]), Verb: StrOf(m["verb"]),
			Warning: StrOf(m["warning"]), explain: StrOf(m["explain"]),
		}))
		w.Status.Set("")
		w.scrollBottom()
	})
	on("agent:plan", func(m map[string]any) {
		w.Cards.Set(append(w.Cards.Peek(), AgentCard{
			Id: StrOf(m["planID"]), Kind: "plan", goal: StrOf(m["goal"]),
			statements: stringsOf(m["statements"]), impact: StrOf(m["impact"]),
		}))
		w.Status.Set("")
		w.scrollBottom()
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
	on("agent:error", func(m map[string]any) {
		if StrOf(m["slug"]) == "agent.tx-timeout" {
			w.TxStmts.Set(nil)
			w.txOpen.Set(false)
			w.LoadMessages()
		}
		w.ErrBar.Set(agentErrorText(StrOf(m["slug"]), StrOf(m["detail"])))
		w.Status.Set(locales.AgentReady())
	})
	on("agent:result", func(m map[string]any) {
		call := StrOf(m["callId"])
		if call == "" {
			call = fmt.Sprint(time.Now().UnixNano())
		}
		truncated, _ := m["truncated"].(bool)
		id := "r-" + call
		results := w.Results.Peek()
		for n := 2; ; n++ {
			duplicate := false
			for _, r := range results {
				if r.Id == id {
					duplicate = true
					break
				}
			}
			if !duplicate {
				break
			}
			id = fmt.Sprintf("r-%s-%d", call, n)
		}
		w.Results.Set(append(w.Results.Peek(), AgentResult{
			Id: id, CallID: call,
			Columns: stringsOf(m["columns"]), Rows: resultRowsOf(m["rows"]), Truncated: truncated,
		}))
	})
	on("agent:tx-pending", func(m map[string]any) {
		// Native events carry the engine's typed slice without JSON conversion.
		// Read the current snapshot so a delayed event cannot revive a closed tx.
		w.TxStmts.Set(w.App.Deps.Agent.PendingTx(w.CurrentID.Peek()))
		w.scrollBottom()
	})
	on("agent:compacted", func(m map[string]any) {
		if w.Running.Peek() {
			w.Status.Set(locales.AgentCompacted())
		}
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
	w.stopMetadata()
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
	w.transcript.ScrollIntoView(ui.ScrollIntoViewOptions{NearestContainer: true, Align: s.End, Animation: &ui.Smooth})
}

// resultTable renders one inline result grid, shared by live events and the
// tables restored from message history.
func (w *AgentPanel) resultTable(r AgentResult) {
	cols := make([]ui.TableColumn, 0, len(r.Columns)+1)
	cols = append(cols, ui.TableColumn{Title: "#", Width: 36, Frozen: true, Fixed: true, RowHeader: true, Align: s.End})
	for i, name := range r.Columns {
		cols = append(cols, ui.TableColumn{Title: name, ID: "c" + fmt.Sprint(i), MinWidth: 70, Sortable: true})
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
	ui.Column().Style(s.Width(s.Fill), s.MinWidth(0), s.Background(widgets.ColorContent), s.BorderWidth(1), s.BorderColor(widgets.ColorSeparator), s.Radius(6)).Children(func() {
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
		}).Sort(order).RowHeight(24).ScrollbarStyle(agentScrollStyle).Style(s.Width(s.Fill), s.MaxHeight(222))
		ui.Row().Style(widgets.Pad(2, 6), widgets.Gap(5), s.Align(s.Center)).Children(func() {
			ui.Text(locales.AgentGridSize(fmt.Sprint(len(r.Rows)), fmt.Sprint(len(r.Columns)))).Style(widgets.Fs(10.5), s.TextColor(widgets.ColorTextSecondary), s.SingleLine(true), s.MinWidth(0))
			if r.Truncated {
				ui.Text(locales.AgentTruncated()).Style(agentHint)
			}
			ui.Box().Style(s.Grow(1))
			w.headerButton(widgets.Icons.Copy, locales.AgentToolCopyResult(), func() {
				ui.Current().Clipboard().SetText(AgentRowsTSV(r.Columns, rows.Peek()))
				core.Toast(w.App, locales.CommonCopied())
			}).Style(s.Width(20), s.Height(20))
		})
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

// historyRow is one chat in the history view: title, mode tag, and when it
// was last used.
func (w *AgentPanel) historyRow(sess storage.AgentSession) {
	active := func() bool { return w.CurrentID.Get() == sess.ID }
	title := sess.Title
	if title == "" {
		title = locales.AgentUntitled()
	}
	item := sess
	ui.Row().Style(widgets.Pad(8, 6), widgets.Gap(5), s.Align(s.Center), s.Radius(8),
		s.When(active, s.Background(widgets.ColorAccentSoft))).Children(func() {
		ui.Row().Style(s.Grow(1), s.MinWidth(0), widgets.Gap(6), s.Align(s.Center), widgets.Pad(2, 4), s.Radius(4),
			s.Hover(s.Background(widgets.ColorHoverFill))).Role(ui.RoleButton).Focusable().Label(title).
			OnClick(func() { w.chooseSession(item.ID) }).
			ContextMenu(func(m *ui.Menu) {
				m.Item(locales.AgentRename()).OnClick(func() { w.Rename.Set(&item) })
				m.Item(locales.AgentDeleteSession()).Disabled(w.busy()).Danger().OnClick(func() { w.Remove.Set(&item) })
			}).Children(func() {
			ui.Column().Style(widgets.Gap(1), s.Grow(1), s.MinWidth(0)).Children(func() {
				ui.Text(title).Style(widgets.Fs(12), s.TextColor(widgets.ColorTextPrimary), s.SingleLine(true)).TooltipTruncated()
				mode := locales.AgentModeAsk()
				if item.Mode == "agent" {
					mode = locales.AgentModeAgent()
				}
				if item.Model != "" {
					mode += " · " + item.Model
				}
				ui.Text(mode).Style(widgets.Fs(11), s.SingleLine(true), s.TextColor(widgets.ColorTextSecondary)).TooltipTruncated()
			})
			if stamp := formatSessionTime(item.UpdatedAt); stamp != "" {
				ui.Text(stamp).Style(widgets.Fs(10), s.TextColor(widgets.ColorTextTertiary), s.NoWrap(true))
			}
		})
		ui.Box().Style(widgets.IconButton, s.Width(22), s.Height(22), s.Radius(4)).Role(ui.RoleButton).Focusable().
			Label(locales.AgentRename()).Tooltip(locales.AgentRename()).
			OnClick(func() { w.Rename.Set(&item) }).Children(func() {
			ui.Icon(widgets.Icons.Pencil).Style(s.Width(11), s.Height(11))
		})
		ui.Box().Style(widgets.IconButton, s.Width(22), s.Height(22), s.Radius(4)).Role(ui.RoleButton).Focusable().
			Label(locales.AgentDeleteSession()).Tooltip(locales.AgentDeleteSession()).
			OnClick(func() { w.Remove.Set(&item) }).Children(func() {
			ui.Icon(widgets.Icons.Trash).Style(s.Width(11), s.Height(11))
		})
	})
}

// Select by persistent ID. Titles can be duplicated or renamed.
func (w *AgentPanel) chooseSession(id string) {
	if w.busy() {
		return
	}
	for _, sess := range w.Sessions.Peek() {
		if sess.ID != id {
			continue
		}
		w.HistoryOpen.Set(false)
		if id == w.CurrentID.Peek() {
			return
		}
		w.clearTurn()
		w.Draft.Set(false)
		w.draftGrants, w.draftDB, w.draftSchema = nil, "", ""
		w.CurrentID.Set(id)
		w.Mode.Set(0)
		if sess.Mode == "agent" {
			w.Mode.Set(1)
		}
		w.updateModelName()
		w.updateScopeLabel()
		w.syncGrantSignals()
		w.LoadMessages()
		w.scrollBottom()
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
	if w.busy() {
		return
	}
	w.ClearAll.Set(false)
	w.clearing.Set(true)
	connID := w.ConnID()
	agent := w.App.Deps.Agent
	go func() {
		sessions, err := agent.ListSessions(context.Background(), connID)
		if err == nil {
			for _, sess := range sessions {
				if err = agent.DeleteSession(context.Background(), sess.ID); err != nil {
					break
				}
			}
		}
		w.post(func() {
			w.clearing.Set(false)
			if err != nil {
				w.Status.Set(err.Error())
				return
			}
			w.CurrentID.Set("")
			w.Messages.Set(nil)
			w.Results.Set(nil)
			w.loadSessions("")
			w.Status.Set(locales.AgentClearedAll())
		})
	}()
}

func (w *AgentPanel) sessionDialogs() {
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
			w.refreshHistory()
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
			if w.CurrentID.Peek() != sess.ID {
				w.refreshHistory()
				return
			}
			w.clearTurn()
			w.CurrentID.Set("")
			w.Messages.Set(nil)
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
	case "agent.tx-timeout":
		return locales.AgentErrTxTimeout()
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
	ui.Column().Style(s.Radius(9), s.BorderWidth(1), s.BorderColor(widgets.ColorSeparator), s.Background(widgets.ColorChrome), s.Overflow(s.Clip)).Children(func() {
		ui.Row().Style(s.Align(s.Center), widgets.Pad(4, 8), widgets.Gap(5), s.BorderWidth(0, 0, 1, 0), s.BorderColor(widgets.ColorSeparator)).Children(func() {
			ui.Icon(widgets.Icons.Code).Style(s.Width(14), s.Height(14), s.TextColor(widgets.ColorAccent))
			ui.Text("SQL").Style(agentCardTitle, s.Grow(1))
			b.CopyButton()
		})
		b.Body()
		ui.Row().Style(widgets.Pad(6, 8), widgets.Gap(6), s.Justify(s.End), s.Wrap(true), s.BorderWidth(1, 0, 0, 0), s.BorderColor(widgets.ColorSeparator)).Children(func() {
			ui.Button(locales.AgentSqlInsert()).Style(widgets.Fs(11)).Disabled(b.Open).OnClick(func() { w.insertAgentSQL(b.Code()) })
			ui.Button(locales.AgentSqlNewTab()).Style(widgets.Fs(11)).Disabled(b.Open).OnClick(func() { w.openAgentSQL(b.Code()) })
		})
	})
}

// insertAgentSQL puts the block at the active query editor's cursor.
func (w *AgentPanel) insertAgentSQL(sql string) {
	tab := core.ActiveTab(w.App)
	if tab == nil || tab.ConnID != w.ConnID() || tab.Kind != wtab.TabQuery || tab.Buffer == nil {
		core.Toast(w.App, locales.AgentSqlNoEditor())
		return
	}
	pos := tab.State.Cursor()
	tab.Buffer.Edit(editor.Edit{Start: pos, End: pos, Text: sql})
	core.Toast(w.App, locales.AgentSqlInserted())
}

// openAgentSQL opens the block in a new query tab in the session's scope.
func (w *AgentPanel) openAgentSQL(sql string) {
	if w.connection().ID == "" {
		return
	}
	if w.App.M.Sel.Peek() != w.ConnID() {
		w.App.Actions.SelectConn(w.ConnID())
	}
	db, schema := w.scope()
	w.App.Actions.NewQueryTab(w.ConnID(), sql, locales.AgentSqlTabTitle(), db, schema, "", "")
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

// liveTools joins tables to the tool disclosure even when result events
// arrive before the tool finishes. Unmatched tables get their own disclosure.
func (w *AgentPanel) liveTools() []AgentToolStep {
	steps := slices.Clone(w.ToolSteps.Get())
	byCall := make(map[string]int, len(steps))
	for i := range steps {
		byCall[steps[i].Id] = i
		steps[i].Id = "live-" + steps[i].Id
	}
	for _, r := range w.Results.Get() {
		if i, ok := byCall[r.CallID]; ok && r.CallID != "" {
			steps[i].tables = append(steps[i].tables, r)
		} else {
			steps = append(steps, AgentToolStep{Id: "result-" + r.Id, Name: "run_sql", tables: []AgentResult{r}})
		}
	}
	return steps
}

func (w *AgentPanel) toolStepRow(st AgentToolStep) {
	w.toolCard(st.Id, st.Name, st.Summary, st.Args, st.Result, st.isError, st.running, st.tables)
}

// toolOpenFor is a tool card's expanded state, kept across renders.
func (w *AgentPanel) toolOpenFor(id string, expanded bool) *ui.Signal[bool] {
	if w.toolOpen == nil {
		w.toolOpen = map[string]*ui.Signal[bool]{}
	}
	if sig, ok := w.toolOpen[id]; ok {
		return sig
	}
	sig := ui.NewSignal(expanded)
	w.toolOpen[id] = sig
	return sig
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

// updateMentionSuggest shows the tables matching the @token the caret is in.
func (w *AgentPanel) updateMentionSuggest(input *ui.TextAreaElement) {
	text := []rune(w.Composer.Peek())
	_, end := input.TextSelection()
	if end <= 0 || end > len(text) {
		w.atOpen.Set(false)
		return
	}
	start := end
	for start > 0 && (unicode.IsLetter(text[start-1]) || unicode.IsDigit(text[start-1]) || strings.ContainsRune("_$.-", text[start-1])) {
		start--
	}
	if start == 0 || (text[start-1] != '@' && text[start-1] != '＠') {
		w.atOpen.Set(false)
		if w.tablesLoading.Peek() && !strings.ContainsAny(string(text), "@＠") {
			w.resetTables()
		}
		return
	}
	token := strings.ToLower(string(text[start:end]))
	if end-start > 128 {
		w.atOpen.Set(false)
		return
	}
	if !w.tablesLoaded && len(w.MenuTables.Peek()) == 0 {
		w.loadMentionTables()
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
	w.atOpen.Set(len(options) > 0 || w.tablesLoading.Peek() || token == "")
}

// mentionSuggestPanel lists the matching tables under the composer.
func (w *AgentPanel) mentionSuggestPanel(input *ui.TextAreaElement, panel ui.Element) {
	ui.Column().Style(widgets.Gap(1)).Children(func() {
		ui.Show(func() bool { return len(w.atOptions.Get()) == 0 }, func() {
			ui.Text(func() string {
				if w.tablesLoading.Get() {
					return locales.AgentLoadingTables()
				}
				return locales.AgentMentionEmpty()
			}).Style(agentHint)
		}, func() {})
		ui.For(func() []string { return w.atOptions.Get() }, func(name string) string { return name },
			func(name string) {
				ui.Row().Style(widgets.Pad(5, 8), widgets.Gap(7), s.Align(s.Center), s.Radius(5),
					s.When(func() bool { return slices.Index(w.atOptions.Get(), name) == w.atIndex.Get() }, s.Background(widgets.ColorAccentSoft)),
					s.Hover(s.Background(widgets.ColorHoverFill))).
					Role(ui.RoleButton).Focusable().Label(name).
					OnClick(func() {
						w.atIndex.Set(slices.Index(w.atOptions.Peek(), name))
						w.chooseMention(input)
					}).Children(func() {
					ui.Icon(widgets.Icons.TableProperties).Style(s.Width(13), s.Height(13), s.TextColor(widgets.ColorAccent))
					ui.Text(name).Style(widgets.Fs(12), s.TextColor(widgets.ColorTextPrimary), s.MinWidth(0), s.SingleLine(true)).TooltipTruncated()
				})
			})
	})
}

// chooseMention replaces only the active token, preserving the surrounding draft.
func (w *AgentPanel) chooseMention(input *ui.TextAreaElement) {
	options := w.atOptions.Peek()
	idx := w.atIndex.Peek()
	if idx < 0 || idx >= len(options) {
		w.atOpen.Set(false)
		return
	}
	w.insertTable(options[idx], w.atStart, w.atEnd)
	w.atOpen.Set(false)
	input.Focus()
}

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
		if p.DefaultModel != "" && !slices.Contains(out, p.DefaultModel) {
			out = append(out, p.DefaultModel)
		}
		if w.providerID == providerID && w.ProviderModel != "" && !slices.Contains(out, w.ProviderModel) {
			out = append(out, w.ProviderModel)
		}
		return out
	}
	return nil
}
