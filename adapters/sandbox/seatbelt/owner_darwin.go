package seatbelt

/*
#include <arpa/inet.h>
#include <libproc.h>
#include <stdlib.h>
#include <sys/proc_info.h>

// Private to the system: the flags the kernel holds of a program's signature.
extern int csops(pid_t pid, unsigned int ops, void *useraddr, size_t usersize);

// The start time, which tells one process from a later one with its pid. 0 is no answer.
static int reel_began(pid_t pid, uint64_t *sec, uint64_t *usec) {
	struct proc_bsdinfo info;
	if (proc_pidinfo(pid, PROC_PIDTBSDINFO, 0, &info, sizeof info) != sizeof info) return 0;
	*sec = info.pbi_start_tvsec;
	*usec = info.pbi_start_tvusec;
	return 1;
}

// 0 is CS_OPS_STATUS.
static int reel_signed(pid_t pid, uint32_t *flags) { return csops(pid, 0, flags, sizeof *flags) == 0; }

// Whether the process has a TCP socket between these ports: 1 yes, 0 no, -1 no answer.
static int reel_holds(pid_t pid, int local, int foreign) {
	int size = proc_pidinfo(pid, PROC_PIDLISTFDS, 0, NULL, 0);
	if (size <= 0) return -1;
	struct proc_fdinfo *fds = NULL;
	int n = 0;
	// A list that filled its room may have been cut short.
	for (size += 64 * sizeof *fds; ; size *= 2) {
		struct proc_fdinfo *more = realloc(fds, size);
		if (!more) { free(fds); return -1; }
		fds = more;
		n = proc_pidinfo(pid, PROC_PIDLISTFDS, 0, fds, size);
		if (n <= 0) { free(fds); return -1; }
		if (n + (int)sizeof *fds <= size) break;
	}
	int held = 0;
	for (int i = 0; i < n / (int)sizeof *fds && !held; i++) {
		struct socket_fdinfo s;
		if (fds[i].proc_fdtype != PROX_FDTYPE_SOCKET) continue;
		if (proc_pidfdinfo(pid, fds[i].proc_fd, PROC_PIDFDSOCKETINFO, &s, sizeof s) != sizeof s) continue;
		if (s.psi.soi_kind != SOCKINFO_TCP) continue;
		struct in_sockinfo *in = &s.psi.soi_proto.pri_tcp.tcpsi_ini;
		held = ntohs(in->insi_lport) == local && ntohs(in->insi_fport) == foreign;
	}
	free(fds);
	return held;
}
*/
import "C"

import (
	"net"
	"sync/atomic"
	"time"
)

// What a signature has to say for the program's memory to be closed to a debugger.
const (
	csGetTaskAllow   = 0x4
	csRuntime        = 0x10000
	csPlatformBinary = 0x4000000
)

const (
	// sharedWait is how long another holder of the socket is given to let go: a child has it for a
	// moment between fork and exec.
	sharedWait = 500 * time.Millisecond
	sharedLook = 10 * time.Millisecond
)

// shared counts the looks that found the command's socket held by another process too.
var shared atomic.Int64

// holder is the owner of a proxy's own names, once the command has started. set is closed when owner
// is what it will be: nil when nothing started.
type holder struct {
	set   chan struct{}
	owner *owner
}

func (h *holder) why(client net.Conn, host string) string {
	<-h.set
	if h.owner == nil {
		return byCommand(host)
	}
	return h.owner.why(client, host)
}

// owner is one instance of a started command: a pid and the time it began.
type owner struct {
	pid       int
	sec, usec C.uint64_t
	known     bool
	over      func() bool // the command has ended and was reaped
}

// newOwner is called while the pid cannot be anybody else's yet.
func newOwner(pid int, over func() bool) *owner {
	o := &owner{pid: pid, over: over}
	o.known = C.reel_began(C.pid_t(pid), &o.sec, &o.usec) != 0
	return o
}

func byCommand(host string) string {
	return "a command asked for " + host + ", and only the agent itself reaches it"
}

func untold(host string) string {
	return "Reel could not tell that the agent itself asked for " + host
}

func unguarded(host string) string {
	return "the agent's program is not protected from a debugger, so it does not reach " + host +
		": install the official build of Claude Code"
}

// gone says why the command is not there to have asked, "" when it is.
func (o *owner) gone(host string) string {
	if o.over() || ended(o.pid) {
		return byCommand(host)
	}
	var sec, usec C.uint64_t
	if !o.known || C.reel_began(C.pid_t(o.pid), &sec, &usec) == 0 {
		return untold(host)
	}
	if sec != o.sec || usec != o.usec {
		return byCommand(host)
	}
	return ""
}

// why says why the other end of client, a connection to the proxy, is not the command alone, ""
// when it is. The kernel is asked, and nothing the request says is believed.
func (o *owner) why(client net.Conn, host string) string {
	there, ok := client.RemoteAddr().(*net.TCPAddr)
	here, also := client.LocalAddr().(*net.TCPAddr)
	if !ok || !also {
		return untold(host)
	}
	// The command's end of the connection: Reel's own has the two ports the other way round.
	local, foreign := C.int(there.Port), C.int(here.Port)
	if why := o.gone(host); why != "" {
		return why
	}
	switch C.reel_holds(C.pid_t(o.pid), local, foreign) {
	case 0:
		return byCommand(host)
	case -1:
		if why := o.gone(host); why != "" {
			return why
		}
		return untold(host)
	}
	var flags C.uint32_t
	if C.reel_signed(C.pid_t(o.pid), &flags) == 0 {
		return untold(host)
	}
	if flags&(csRuntime|csPlatformBinary) == 0 || flags&csGetTaskAllow != 0 {
		return unguarded(host)
	}
	for until := time.Now().Add(sharedWait); ; time.Sleep(sharedLook) {
		another, err := o.another(local, foreign)
		if err != nil {
			return untold(host)
		}
		if !another {
			break
		}
		shared.Add(1)
		if time.Now().After(until) {
			return untold(host)
		}
	}
	// The same instance still, after all the looks.
	return o.gone(host)
}

// another says whether a process beside the command holds the socket. One the kernel is silent
// about is passed over: it is another user's, which no process of a sandbox becomes, or it has ended
// and holds nothing.
func (o *owner) another(local, foreign C.int) (bool, error) {
	pids, err := processes()
	if err != nil {
		return false, err
	}
	for _, pid := range pids {
		if pid != o.pid && pid != 0 && C.reel_holds(C.pid_t(pid), local, foreign) == 1 {
			return true, nil
		}
	}
	return false, nil
}
