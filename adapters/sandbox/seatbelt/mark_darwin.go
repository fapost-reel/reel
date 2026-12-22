package seatbelt

/*
#include <errno.h>
#include <libproc.h>
#include <stdlib.h>
#include <sys/proc_info.h>

// Both are private to libsandbox, and sandbox_check is variadic, which cgo cannot call.
extern int sandbox_check(pid_t pid, const char *operation, int type, ...);
extern const int SANDBOX_CHECK_NO_REPORT;

// 2 is SANDBOX_FILTER_GLOBAL_NAME.
static int reel_check(pid_t pid, const char *name) {
	return sandbox_check(pid, "mach-lookup", 2 | SANDBOX_CHECK_NO_REPORT, name);
}

// A process that has ended, a zombie too, has no information left.
static int reel_ended(pid_t pid) {
	struct proc_bsdshortinfo info;
	errno = 0;
	return proc_pidinfo(pid, PROC_PIDT_SHORTBSDINFO, 0, &info, sizeof info) <= 0 && errno == ESRCH;
}
*/
import "C"

import (
	"errors"
	"fmt"
	"unsafe"
)

// markReader tells whether the kernel would let the process look the service name up.
type markReader func(pid int, name string) (bool, error)

func sandboxCheck(pid int, name string) (bool, error) {
	cname := C.CString(name)
	defer C.free(unsafe.Pointer(cname))
	switch answer, err := C.reel_check(C.pid_t(pid), cname); answer {
	case 0:
		return true, nil
	case 1:
		return false, nil
	default:
		return false, fmt.Errorf("seatbelt: sandbox_check of process %d: %d (%v)", pid, answer, err)
	}
}

func ended(pid int) bool { return C.reel_ended(C.pid_t(pid)) != 0 }

// processes are the pids the kernel had at one moment.
func processes() ([]int, error) {
	for size := 4096; size <= 1<<22; size *= 2 {
		pids := make([]C.pid_t, size)
		n, err := C.proc_listallpids(unsafe.Pointer(&pids[0]), C.int(size)*C.sizeof_pid_t)
		if n <= 0 {
			return nil, fmt.Errorf("seatbelt: no list of processes: %v", err)
		}
		if int(n) < size {
			all := make([]int, n)
			for i := range all {
				all[i] = int(pids[i])
			}
			return all, nil
		}
	}
	return nil, errors.New("seatbelt: too many processes to list")
}
