//go:build !windows

package bridge

import "context"

func machineUpdatesEnabled() bool { return false }

func checkMachineUpdateFeed(context.Context, bool) (machineUpdateRelease, error) {
	return machineUpdateRelease{}, nil
}

func installMachineUpdate(string, bool) error { return nil }

func RunUpdateHelper([]string) (bool, error) { return false, nil }
