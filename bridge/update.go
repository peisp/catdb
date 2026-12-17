package bridge

import "github.com/egoist/mygo"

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
