package sync

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// killAll ends every process of a user. Going through a list of them would lose a
// race against a script that keeps starting new ones. The kernel's "everything I
// may signal" does not, so one thread briefly becomes that user to ask for it.
func killAll(user int) error {
	if user < firstUser || user >= lastUser {
		return errors.New("not a build user")
	}
	for range 100 {
		failed := make(chan syscall.Errno)
		go signalAll(user, failed)
		if e := <-failed; e != 0 {
			return e
		}
		if !running(user) {
			return nil
		}
		time.Sleep(20 * time.Millisecond)
	}
	return errors.New("the build left processes that do not end")
}

// killDelay gives tests time to attack the thread that does the killing.
var killDelay time.Duration

func signalAll(user int, failed chan<- syscall.Errno) {
	// Not unlocked again, so the thread ends together with this function, and its
	// new identity with it.
	runtime.LockOSThread()
	if syscall.Gettid() == os.Getpid() {
		// Except for the main thread, which never ends. Hold on to it while another
		// one does this.
		other := make(chan syscall.Errno)
		go signalAll(user, other)
		e := <-other
		runtime.UnlockOSThread()
		failed <- e
		return
	}
	// These are raw calls because Go's own would change the whole process.
	// Only the effective user changes to the build's: that is enough to signal its
	// processes. They could signal this thread, and so freeze the worker, if its real
	// or saved user were theirs too, so those become one that no build ever gets.
	_, _, e := syscall.RawSyscall(syscall.SYS_SETRESUID, lastUser, uintptr(user), lastUser)
	if e == 0 {
		if killDelay > 0 {
			time.Sleep(killDelay)
		}
		_, _, e = syscall.RawSyscall(syscall.SYS_KILL, ^uintptr(0), uintptr(syscall.SIGKILL), 0)
		if e == syscall.ESRCH { // there was nothing to kill
			e = 0
		}
	}
	failed <- e
}

func running(user int) bool {
	all, _ := filepath.Glob("/proc/[0-9]*/status")
	for _, name := range all {
		b, err := os.ReadFile(name)
		if err != nil {
			continue
		}
		var state, id string
		for line := range strings.Lines(string(b)) {
			if f := strings.Fields(line); len(f) > 1 && f[0] == "State:" {
				state = f[1]
			} else if len(f) > 1 && f[0] == "Uid:" {
				id = f[1]
			}
		}
		// A zombie is dead already, only not yet collected.
		if id == strconv.Itoa(user) && state != "Z" && state != "X" {
			return true
		}
	}
	return false
}
