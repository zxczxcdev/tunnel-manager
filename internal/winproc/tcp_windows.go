//go:build windows

package winproc

import (
	"fmt"
	"net"
	"sort"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	modiphlpapi             = windows.NewLazySystemDLL("iphlpapi.dll")
	procGetExtendedTcpTable = modiphlpapi.NewProc("GetExtendedTcpTable")
)

const (
	afInet                     = 2
	afInet6                    = 23
	tcpTableOwnerPIDListener   = 3
	errorInsufficientBuffer    = 122
)

type TCPListener struct {
	Port      int    `json:"port"`
	LocalAddr string `json:"localAddr"`
	IPVersion string `json:"ipVersion"`
	PID       uint32 `json:"pid"`
}

type mibTcpRowOwnerPid struct {
	dwState      uint32
	dwLocalAddr  uint32
	dwLocalPort  uint32
	dwRemoteAddr uint32
	dwRemotePort uint32
	dwOwningPid  uint32
}

type mibTcp6RowOwnerPid struct {
	ucLocalAddr     [16]byte
	dwLocalScopeId  uint32
	dwLocalPort     uint32
	ucRemoteAddr    [16]byte
	dwRemoteScopeId uint32
	dwRemotePort    uint32
	dwState         uint32
	dwOwningPid     uint32
}

func decodeNetworkPort(raw uint32) int {
	return int(uint16(byte(raw))<<8 | uint16(byte(raw>>8)))
}

func ListTCPListeners() ([]TCPListener, error) {
	v4, err := listTCPv4Listeners()
	if err != nil {
		return nil, err
	}
	v6, err := listTCPv6Listeners()
	if err != nil {
		// IPv6 may be disabled on some adapters; return IPv4 results if available.
		v6 = nil
	}

	seen := make(map[string]struct{}, len(v4)+len(v6))
	out := make([]TCPListener, 0, len(v4)+len(v6))
	for _, item := range append(v4, v6...) {
		if item.Port <= 0 {
			continue
		}
		key := fmt.Sprintf("%d|%s|%d", item.Port, item.LocalAddr, item.PID)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, item)
	}

	sort.Slice(out, func(i, j int) bool {
		if out[i].Port != out[j].Port {
			return out[i].Port < out[j].Port
		}
		if out[i].PID != out[j].PID {
			return out[i].PID < out[j].PID
		}
		return out[i].LocalAddr < out[j].LocalAddr
	})
	return out, nil
}

func fetchTcpTable(family uintptr) ([]byte, error) {
	var size uint32 = 16384
	for attempt := 0; attempt < 6; attempt++ {
		buf := make([]byte, size)
		ret, _, _ := procGetExtendedTcpTable.Call(
			uintptr(unsafe.Pointer(&buf[0])),
			uintptr(unsafe.Pointer(&size)),
			0,
			family,
			tcpTableOwnerPIDListener,
			0,
		)
		if ret == 0 {
			return buf, nil
		}
		if ret == errorInsufficientBuffer {
			size += 8192
			continue
		}
		return nil, fmt.Errorf("GetExtendedTcpTable(af=%d) failed with code %d", family, ret)
	}
	return nil, fmt.Errorf("GetExtendedTcpTable(af=%d) exceeded buffer retries", family)
}

func listTCPv4Listeners() ([]TCPListener, error) {
	buf, err := fetchTcpTable(afInet)
	if err != nil {
		return nil, err
	}
	if len(buf) < 4 {
		return nil, nil
	}
	count := *(*uint32)(unsafe.Pointer(&buf[0]))
	if count == 0 {
		return nil, nil
	}
	rowSize := unsafe.Sizeof(mibTcpRowOwnerPid{})
	maxRows := uint32(( uintptr(len(buf)) - 4 ) / rowSize)
	if count > maxRows {
		count = maxRows
	}
	rows := unsafe.Slice((*mibTcpRowOwnerPid)(unsafe.Pointer(&buf[4])), count)
	res := make([]TCPListener, 0, count)
	for _, r := range rows {
		ip := net.IPv4(
			byte(r.dwLocalAddr),
			byte(r.dwLocalAddr>>8),
			byte(r.dwLocalAddr>>16),
			byte(r.dwLocalAddr>>24),
		)
		res = append(res, TCPListener{
			Port:      decodeNetworkPort(r.dwLocalPort),
			LocalAddr: ip.String(),
			IPVersion: "v4",
			PID:       r.dwOwningPid,
		})
	}
	return res, nil
}

func listTCPv6Listeners() ([]TCPListener, error) {
	buf, err := fetchTcpTable(afInet6)
	if err != nil {
		return nil, err
	}
	if len(buf) < 4 {
		return nil, nil
	}
	count := *(*uint32)(unsafe.Pointer(&buf[0]))
	if count == 0 {
		return nil, nil
	}
	rowSize := unsafe.Sizeof(mibTcp6RowOwnerPid{})
	maxRows := uint32(( uintptr(len(buf)) - 4 ) / rowSize)
	if count > maxRows {
		count = maxRows
	}
	rows := unsafe.Slice((*mibTcp6RowOwnerPid)(unsafe.Pointer(&buf[4])), count)
	res := make([]TCPListener, 0, count)
	for _, r := range rows {
		ip := net.IP(r.ucLocalAddr[:])
		res = append(res, TCPListener{
			Port:      decodeNetworkPort(r.dwLocalPort),
			LocalAddr: ip.String(),
			IPVersion: "v6",
			PID:       r.dwOwningPid,
		})
	}
	return res, nil
}
