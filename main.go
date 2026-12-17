// catdb — a cross-platform database management tool.
//
// The UI is native MyGo: the main window with its connection sidebar, object
// tree, query workspace and table tabs, plus the connection editor and
// settings windows. This file wires storage, sessions and services, handles
// the single-instance lock and the `-con` command line, and starts the app.
//
// IMPORTANT: per AGENT.md #1, framework calls stay behind bridge/ (dialogs,
// menus, theme/locale, updates) and internal/nativeapp/ (window and view).
// Everything else — services, core, plugins — stays framework-agnostic.
package main

import (
	"context"
	"log"
	"os"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/updater"

	"catdb/bridge"
	"catdb/internal/agent"
	"catdb/internal/cli"
	"catdb/internal/core/session"
	"catdb/internal/launch"
	"catdb/internal/llm"
	"catdb/internal/llmconfig"
	"catdb/internal/nativeapp"
	"catdb/internal/services"
	"catdb/internal/storage"

	// The catalogs make the app's languages its own; MyGo says its own
	// menus and controls in them too.
	_ "catdb/locales"
	_ "catdb/plugins"
)

func main() {
	mygo.Use(updater.Plugin)
	if !mygo.App.RequestSingleInstanceLock() {
		return // the running instance takes the command line
	}

	// A `-con` (or DBeaver-style) command line is parsed before the window
	// opens; failures are logged and the GUI still starts.
	workDir, _ := os.Getwd()
	resolver := cli.NewBuiltinResolver(cli.Environment{
		AppName: "catdb", AppVersion: mygo.App.Version(),
	})
	launchReq, parseErr := cli.ParseArgs(os.Args[1:], resolver, workDir)
	if parseErr != nil {
		log.Printf("cli: %v", parseErr)
	}

	store, err := storage.Open("")
	if err != nil {
		log.Fatalf("storage: %v", err)
	}
	defer store.Close()

	// Empty service name → storage's build-tag default ("catdb" / "catdb-dev"),
	// keeping dev keyring entries separate from a production install.
	secrets := storage.NewSecrets("")
	mgr := session.NewManager(store, secrets)
	// Queries, metadata and tools open connections lazily. Tell the shell
	// whenever the live set changes so the sidebar and tree follow it.
	mgr.SetOnChange(func() { bridge.Emit("connection:live-changed", nil) })
	defer mgr.CloseAll()

	settings := services.NewSettingsService(store)
	conns := services.NewConnectionService(store, secrets, mgr)
	defer func() { _ = conns.ServiceShutdown() }()
	meta := services.NewMetadataService(mgr)
	query := services.NewQueryService(mgr)
	edit := services.NewEditService(mgr)
	transfer := services.NewTransferService(mgr)
	sync := services.NewSyncService(mgr)
	defer func() { _ = query.ServiceShutdown() }()
	savedQueries := services.NewSavedQueryService(store)

	agentEngine := agent.NewEngine(store, mgr, func(ctx context.Context, providerID string) (llm.Provider, error) {
		return llmconfig.Resolve(ctx, store, secrets, providerID)
	})
	agentSvc := services.NewAgentService(store, agentEngine)
	agentSettingsSvc := services.NewAgentSettingsService(store, secrets)
	traceSvc := services.NewAgentTraceService(store)
	go agentSettingsSvc.AutoCleanAudit(context.Background())
	launcher := launch.New(conns, store, secrets)
	launchAuth := services.NewLaunchPasswordBroker()
	launcher.SetPrompter(launch.PrompterFunc(func(ctx context.Context, req launch.PromptRequest) (string, bool) {
		return launchAuth.Prompt(ctx, req.ConnectionName, req.User)
	}))
	launcher.CleanupEphemeral(context.Background())
	launcher.SetPending(launchReq)

	// The stored appearance and language win; without them the app follows
	// the desktop's. Both are seeded in WhenReady, on the main thread: MyGo's
	// setters wait for it, and it runs before the first window.
	storedTheme, _ := settings.GetTheme(context.Background())
	storedLocale, _ := settings.GetLocale(context.Background())
	storedUpdateChannel, _ := settings.GetUpdateChannel(context.Background())

	app := nativeapp.New(nativeapp.Deps{
		Connections:   conns,
		Metadata:      meta,
		Query:         query,
		Edit:          edit,
		Transfer:      transfer,
		Sync:          sync,
		Agent:         agentSvc,
		AgentSettings: agentSettingsSvc,
		Traces:        traceSvc,
		LaunchAuth:    launchAuth,
		SavedQueries:  savedQueries,
		Settings:      settings,
	})
	mygo.App.OnSecondInstance(func(args []string, wd string) {
		req, err := cli.ParseArgs(args, resolver, wd)
		if err != nil {
			log.Printf("cli: %v", err)
			bridge.FocusMainWindow()
			return
		}
		if req.IsEmpty() {
			bridge.FocusMainWindow()
			return
		}
		go nativeapp.HandleLaunch(app, launcher.ExecuteLaunch(context.Background(), req))
	})

	mygo.App.WhenReady(func() {
		// Seed the appearance before the first window, so it does not flash
		// the system defaults.
		mygo.Theme.SetSource(mygo.ThemeSource(bridge.NormalizeTheme(storedTheme)))
		// The stored language wins; "" follows the user's languages, as MyGo
		// keeps the choice and its language for the next launches.
		bridge.InitLocale(storedLocale)
		// The update channel decides whether checks offer prereleases.
		bridge.SetUpdateChannel(storedUpdateChannel)
		nativeapp.Start(app)
		go nativeapp.HandleLaunch(app, launcher.ConsumePendingLaunch(context.Background()))
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
