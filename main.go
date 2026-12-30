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
	"fmt"
	"log"
	"os"
	"path/filepath"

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
	if handled, err := bridge.RunUpdateHelper(os.Args[1:]); handled {
		if err != nil {
			log.Fatal(err)
		}
		return
	}
	mygo.Use(updater.Plugin)
	if !mygo.App.RequestSingleInstanceLock() {
		return // the running instance takes the command line
	}

	store, err := storage.Open("")
	if err != nil {
		log.Fatalf("storage: %v", err)
	}
	defer store.Close()

	// A `-con` (or DBeaver-style) command line is parsed before the window
	// opens; failures are logged and the GUI still starts.
	workDir, _ := os.Getwd()
	resolver := builtinVars(store)
	launchReq, parseErr := cli.ParseArgs(os.Args[1:], resolver, workDir)
	if parseErr != nil {
		log.Printf("cli: %v", parseErr)
		fmt.Fprint(os.Stderr, cliUsage)
	} else if len(launchReq.Specs) > 0 {
		// An external launcher probes for DBeaver's SWT_Window0 before it
		// starts feeding the authentication dialog (docs/CLI_CON_DESIGN.md §6.1).
		bridge.EnsureDBeaverMarker()
	}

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
	backups := services.NewBackupService(store, mgr)
	if err := backups.Reconcile(context.Background()); err != nil {
		log.Printf("backup reconciliation: %v", err)
	}
	defer backups.Shutdown()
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
	// A `-con` that wants to connect without a password asks for one. On
	// Windows the native dialog is the one external launchers drive through
	// the Win32 API; elsewhere — and whenever it is not available — the
	// in-app dialog answers through the broker.
	launcher.SetPrompter(launch.PrompterFunc(func(ctx context.Context, req launch.PromptRequest) (string, bool) {
		if pwd, ok, handled := bridge.PromptPasswordNative(req.ConnectionName, req.User, req.Locale, ctx.Done()); handled {
			return pwd, ok
		}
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
		Backups:       backups,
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
		if len(req.Specs) > 0 {
			// The first instance may have started without a `-con` request,
			// so the marker has to be ensured on this path as well.
			bridge.EnsureDBeaverMarker()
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

// cliUsage is printed to stderr when the command line cannot be parsed. It is
// technical output, deliberately English and un-localized.
const cliUsage = `usage: catdb [-con <spec>]... [-vars <file>] [-f <file>] [-nl <locale>]
  -con <spec>   connection specification, DBeaver syntax:
                "driver=mysql|host=localhost|port=3306|database=app|user=root|password=secret"
                or an existing connection's name/id: "-con MyConnection"
  -vars <file>  Java properties file feeding ${variable} expansion
  -f <file>     SQL file to open in a query tab
  -nl <locale>  language of the Windows authentication dialog
`

// builtinVars supplies the ${…} names catdb can answer on its own. Workspace is
// the directory holding the SQLite profile store.
func builtinVars(store *storage.Store) cli.VarResolver {
	return cli.NewBuiltinResolver(cli.Environment{
		Workspace:  filepath.Dir(store.Path()),
		AppName:    "catdb",
		AppVersion: mygo.App.Version(),
	})
}
