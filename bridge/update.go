package bridge

import (
	"context"
	"errors"
	"log"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/updater"

	"catdb/locales"
)

// Update channels: stable offers released versions, beta also offers
// prereleases.
const (
	UpdateChannelStable = "stable"
	UpdateChannelBeta   = "beta"
)

// SetUpdateChannel applies the user's update channel to MyGo's updater. It is
// called at launch and when the settings window changes it; beta makes the
// checks offer prereleases too.
func SetUpdateChannel(channel string) {
	mygo.Updater.SetPrereleases(channel == UpdateChannelBeta)
}

// AppVersion returns the version of the running build.
func AppVersion() string {
	return mygo.App.Version()
}

// StartUpdateChecks connects the status bar and starts checks for an all-users
// install when the normal updater cannot write to its installation directory.
func StartUpdateChecks(setVersion func(string)) {
	if !machineUpdatesEnabled() {
		setVersion(updater.AvailableVersion())
		updater.OnChange(func() { setVersion(updater.AvailableVersion()) })
		return
	}
	go func() {
		time.Sleep(10 * time.Second)
		ticker := time.NewTicker(24 * time.Hour)
		defer ticker.Stop()
		for {
			if updater.AutomaticChecks() {
				checkMachineUpdate(nil, setVersion, false)
			}
			<-ticker.C
		}
	}()
}

func SetAutomaticUpdateChecks(on bool, setVersion func(string)) {
	updater.SetAutomaticChecks(on)
	if on && machineUpdatesEnabled() {
		go checkMachineUpdate(nil, setVersion, false)
	}
}

func CheckForUpdates(parent *mygo.Window, setVersion func(string)) {
	if machineUpdatesEnabled() {
		go checkMachineUpdate(parent, setVersion, true)
		return
	}
	updater.CheckForUpdates()
}

var (
	machineUpdateMu        sync.Mutex
	machineUpdateInstalled bool // protected by machineUpdateMu
	errElevationCanceled   = errors.New("update elevation canceled")
)

func checkMachineUpdate(parent *mygo.Window, setVersion func(string), manual bool) {
	if !machineUpdateMu.TryLock() {
		return
	}
	defer machineUpdateMu.Unlock()
	if machineUpdateInstalled {
		if manual {
			mygo.App.Relaunch()
		}
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	beta := mygo.Updater.Prereleases()
	version, err := checkMachineUpdateFeed(ctx, beta)
	cancel()
	if mygo.Updater.Prereleases() != beta {
		return // The result belongs to the previous update channel.
	}
	if err != nil {
		log.Printf("checking for an update: %v", err)
		if manual {
			machineUpdateMessage(parent, mygo.MessageError, locales.SettingsUpdateCheckFailed(), err.Error())
		}
		return
	}
	mygo.RunOnMain(func() { setVersion(version) })
	if !manual {
		return
	}
	if version == "" {
		machineUpdateMessage(parent, mygo.MessageInfo, locales.SettingsUpdateCurrent(), "")
		return
	}
	res, err := mygo.Dialog.Message(mygo.MessageOptions{
		Parent: parent, Type: mygo.MessageQuestion, Title: locales.SettingsTabUpdates(),
		Message: locales.SettingsUpdateAvailable(version), Detail: locales.SettingsUpdateAdminHint(),
		Buttons: []string{locales.CommonCancel(), locales.SettingsUpdateInstallRestart()},
	})
	if err != nil || res.Button != 1 {
		return
	}
	if err := installMachineUpdate(version, beta); err != nil {
		if !errors.Is(err, errElevationCanceled) {
			machineUpdateMessage(parent, mygo.MessageError, locales.SettingsUpdateInstallFailed(), err.Error())
		}
		return
	}
	machineUpdateInstalled = true
	mygo.App.Relaunch()
}

func machineUpdateMessage(parent *mygo.Window, kind mygo.MessageType, message, detail string) {
	_, _ = mygo.Dialog.Message(mygo.MessageOptions{
		Parent: parent, Type: kind, Title: locales.SettingsTabUpdates(), Message: message, Detail: detail,
	})
}
