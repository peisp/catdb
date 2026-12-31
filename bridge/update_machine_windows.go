package bridge

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/egoist/mygo"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const (
	machineUpdateArg = "--catdb-install-update"
	uninstallKey     = `Software\Microsoft\Windows\CurrentVersion\Uninstall\com.catdb.app`
)

var machineUpdatesEnabled = sync.OnceValue(func() bool {
	if mygo.IsDev() || windows.GetCurrentProcessToken().IsElevated() {
		return false
	}
	exe, err := os.Executable()
	if err != nil {
		return false
	}
	key, err := machineUninstallKey(exe, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	key.Close()
	return true
})

// NSIS registers the all-users installation in HKLM using its own registry
// view. Match it to this executable so a separate per-user copy keeps its
// own updater.
func machineUninstallKey(exe string, access uint32) (registry.Key, error) {
	dir, err := os.Stat(filepath.Dir(exe))
	if err != nil {
		return 0, err
	}
	for _, view := range []uint32{registry.WOW64_32KEY, registry.WOW64_64KEY} {
		key, err := registry.OpenKey(registry.LOCAL_MACHINE, uninstallKey, access|view)
		if err != nil {
			continue
		}
		path, _, err := key.GetStringValue("InstallLocation")
		if err == nil && filepath.IsAbs(path) {
			if registered, err := os.Stat(path); err == nil && os.SameFile(registered, dir) {
				return key, nil
			}
		}
		key.Close()
	}
	return 0, errors.New("running executable does not match an all-users installation")
}

func checkMachineUpdateFeed(ctx context.Context, beta bool) (machineUpdateRelease, error) {
	return checkGitHubUpdate(ctx, mygo.App.Version(), "update-windows-"+runtime.GOARCH+".json", beta)
}

// RunUpdateHelper handles only the elevated installation command, before the
// app opens a user profile or acquires its single-instance lock.
func RunUpdateHelper(args []string) (bool, error) {
	if len(args) == 0 || args[0] != machineUpdateArg {
		return false, nil
	}
	if len(args) != 3 || (args[2] != "true" && args[2] != "false") {
		return true, errors.New("invalid update arguments")
	}
	return true, applyMachineUpdate(args[1], args[2] == "true")
}

func applyMachineUpdate(version string, beta bool) error {
	if !windows.GetCurrentProcessToken().IsElevated() {
		return errors.New("administrator permission is required for an all-users update")
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	key, err := machineUninstallKey(exe, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer key.Close()

	lockPath, err := windows.UTF16PtrFromString(filepath.Join(filepath.Dir(exe), ".catdb-update.lock"))
	if err != nil {
		return err
	}
	lock, err := windows.CreateFile(lockPath, windows.GENERIC_WRITE|windows.DELETE, 0, nil,
		windows.OPEN_ALWAYS, windows.FILE_FLAG_DELETE_ON_CLOSE, 0)
	if err != nil {
		return fmt.Errorf("locking the installation: %w", err)
	}
	defer windows.CloseHandle(lock)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	// Re-read the built-in feed. No caller-supplied archive, URL, install
	// directory or key is accepted by the elevated process.
	mygo.Updater.SetPrereleases(beta)
	up, err := mygo.Updater.Check(ctx)
	if err != nil {
		return err
	}
	if up == nil || up.Version != version {
		return errors.New("the available version changed, check for updates again")
	}
	if err := up.Install(ctx, nil); err != nil {
		return err
	}
	if err := key.SetStringValue("DisplayVersion", up.Version); err != nil {
		log.Printf("updating the all-users uninstall entry: %v", err)
	}
	return nil
}

type shellExecuteInfo struct {
	size, mask            uint32
	window                windows.Handle
	verb, file, args, dir *uint16
	show                  int32
	instance              windows.Handle
	idList                uintptr
	class                 *uint16
	classKey              windows.Handle
	hotKey                uint32
	icon                  windows.Handle
	process               windows.Handle
}

var shellExecuteEx = windows.NewLazySystemDLL("shell32.dll").NewProc("ShellExecuteExW")

// Wait for the helper before the ordinary process relaunches into the update.
func installMachineUpdate(version string, beta bool) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	file, err := windows.UTF16PtrFromString(exe)
	if err != nil {
		return err
	}
	dir, err := windows.UTF16PtrFromString(filepath.Dir(exe))
	if err != nil {
		return err
	}
	args, err := windows.UTF16PtrFromString(windows.ComposeCommandLine([]string{machineUpdateArg, version, strconv.FormatBool(beta)}))
	if err != nil {
		return err
	}
	verb, _ := windows.UTF16PtrFromString("runas")
	info := shellExecuteInfo{
		mask: 0x00000040 | 0x00000100, // SEE_MASK_NOCLOSEPROCESS | SEE_MASK_NOASYNC
		verb: verb, file: file, args: args, dir: dir, show: windows.SW_SHOWNORMAL,
	}
	info.size = uint32(unsafe.Sizeof(info))
	if err := startUpdateProcess(&info); err != nil {
		if errors.Is(err, windows.ERROR_CANCELLED) {
			return errElevationCanceled
		}
		return err
	}
	if info.process == 0 {
		return errors.New("Windows did not return an update process handle")
	}
	defer windows.CloseHandle(info.process)
	if _, err := windows.WaitForSingleObject(info.process, windows.INFINITE); err != nil {
		return err
	}
	var exitCode uint32
	if err := windows.GetExitCodeProcess(info.process, &exitCode); err != nil {
		return err
	}
	if exitCode != 0 {
		return fmt.Errorf("update process exited with code %d", exitCode)
	}
	return nil
}

func startUpdateProcess(info *shellExecuteInfo) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED|windows.COINIT_DISABLE_OLE1DDE)
	if err != nil && !errors.Is(err, syscall.Errno(1)) { // S_FALSE means COM was already initialized.
		return err
	}
	defer windows.CoUninitialize()
	result, _, err := shellExecuteEx.Call(uintptr(unsafe.Pointer(info)))
	runtime.KeepAlive(info)
	if result == 0 {
		return err
	}
	return nil
}
