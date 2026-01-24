//go:build darwin

package procattr

/*
#include <libproc.h>
#include <sys/proc_info.h>
#include <sys/socket.h>
#include <netinet/in.h>
#include <arpa/inet.h>
#include <stdlib.h>
#include <string.h>

// Helper struct to hold extracted socket info
typedef struct {
    int protocol;
    int family;
    uint32_t local_addr4;
    uint32_t remote_addr4;
    uint16_t local_port;
    uint16_t remote_port;
} extracted_socket_t;

// Extract socket info from the socket_fdinfo union safely in C
static extracted_socket_t extract_socket(struct socket_fdinfo *si) {
    extracted_socket_t result;
    memset(&result, 0, sizeof(result));

    result.protocol = si->psi.soi_protocol;
    result.family = si->psi.soi_family;

    if (result.protocol == IPPROTO_TCP) {
        if (result.family == AF_INET) {
            result.local_addr4 = si->psi.soi_proto.pri_tcp.tcpsi_ini.insi_laddr.ina_46.i46a_addr4.s_addr;
            result.remote_addr4 = si->psi.soi_proto.pri_tcp.tcpsi_ini.insi_faddr.ina_46.i46a_addr4.s_addr;
            result.local_port = ntohs((uint16_t)(si->psi.soi_proto.pri_tcp.tcpsi_ini.insi_lport));
            result.remote_port = ntohs((uint16_t)(si->psi.soi_proto.pri_tcp.tcpsi_ini.insi_fport));
        }
    } else if (result.protocol == IPPROTO_UDP) {
        if (result.family == AF_INET) {
            result.local_addr4 = si->psi.soi_proto.pri_in.insi_laddr.ina_46.i46a_addr4.s_addr;
            result.remote_addr4 = si->psi.soi_proto.pri_in.insi_faddr.ina_46.i46a_addr4.s_addr;
            result.local_port = ntohs((uint16_t)(si->psi.soi_proto.pri_in.insi_lport));
            result.remote_port = ntohs((uint16_t)(si->psi.soi_proto.pri_in.insi_fport));
        }
    }

    return result;
}
*/
import "C"

import (
	"fmt"
	"net"
	"unsafe"
)

// listAllSockets enumerates all processes and their socket FDs.
func listAllSockets() []SocketInfo {
	bufSize := C.proc_listpids(C.PROC_ALL_PIDS, 0, nil, 0)
	if bufSize <= 0 {
		return nil
	}

	pids := make([]C.int, int(bufSize)/int(unsafe.Sizeof(C.int(0))))
	bufSize = C.proc_listpids(C.PROC_ALL_PIDS, 0, unsafe.Pointer(&pids[0]), bufSize)
	if bufSize <= 0 {
		return nil
	}

	numPids := int(bufSize) / int(unsafe.Sizeof(C.int(0)))
	var result []SocketInfo

	for i := 0; i < numPids; i++ {
		pid := pids[i]
		if pid == 0 {
			continue
		}
		socks := pidSockets(int32(pid))
		result = append(result, socks...)
	}

	return result
}

func pidSockets(pid int32) []SocketInfo {
	bufSize := C.proc_pidinfo(C.int(pid), C.PROC_PIDLISTFDS, 0, nil, 0)
	if bufSize <= 0 {
		return nil
	}

	fdInfoSize := C.int(unsafe.Sizeof(C.struct_proc_fdinfo{}))
	numFDs := int(bufSize) / int(fdInfoSize)
	if numFDs == 0 {
		return nil
	}

	fds := make([]C.struct_proc_fdinfo, numFDs)
	bufSize = C.proc_pidinfo(C.int(pid), C.PROC_PIDLISTFDS, 0, unsafe.Pointer(&fds[0]), bufSize)
	if bufSize <= 0 {
		return nil
	}

	numFDs = int(bufSize) / int(fdInfoSize)
	var result []SocketInfo

	for i := 0; i < numFDs; i++ {
		if fds[i].proc_fdtype != C.PROX_FDTYPE_SOCKET {
			continue
		}

		var si C.struct_socket_fdinfo
		siSize := C.int(unsafe.Sizeof(si))
		ret := C.proc_pidfdinfo(C.int(pid), fds[i].proc_fd, C.PROC_PIDFDSOCKETINFO, unsafe.Pointer(&si), siSize)
		if ret < siSize {
			continue
		}

		// Use C helper to safely extract from union
		extracted := C.extract_socket(&si)

		proto := int(extracted.protocol)
		if proto != 6 && proto != 17 {
			continue
		}

		family := int(extracted.family)
		if family != C.AF_INET {
			// Only IPv4 for now (IPv6 requires more complex extraction)
			continue
		}

		if extracted.local_port == 0 {
			continue
		}

		info := SocketInfo{
			PID:        pid,
			Protocol:   uint8(proto),
			LocalIP:    uint32ToIP(uint32(extracted.local_addr4)),
			LocalPort:  uint16(extracted.local_port),
			RemoteIP:   uint32ToIP(uint32(extracted.remote_addr4)),
			RemotePort: uint16(extracted.remote_port),
		}

		result = append(result, info)
	}

	return result
}

func uint32ToIP(addr uint32) string {
	ip := net.IPv4(
		byte(addr),
		byte(addr>>8),
		byte(addr>>16),
		byte(addr>>24),
	)
	return ip.String()
}

// processName returns the name of the process with the given PID.
func processName(pid int32) string {
	buf := make([]byte, C.PROC_PIDPATHINFO_MAXSIZE)
	ret := C.proc_name(C.int(pid), unsafe.Pointer(&buf[0]), C.uint32_t(len(buf)))
	if ret <= 0 {
		return fmt.Sprintf("pid:%d", pid)
	}
	return C.GoString((*C.char)(unsafe.Pointer(&buf[0])))
}

// processPath returns the full executable path for the given PID.
func processPath(pid int32) string {
	buf := make([]byte, C.PROC_PIDPATHINFO_MAXSIZE)
	ret := C.proc_pidpath(C.int(pid), unsafe.Pointer(&buf[0]), C.uint32_t(len(buf)))
	if ret <= 0 {
		return ""
	}
	return C.GoString((*C.char)(unsafe.Pointer(&buf[0])))
}
