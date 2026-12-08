//go:build windows

package winproc

import (
	"encoding/binary"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	modntdll                      = windows.NewLazySystemDLL("ntdll.dll")
	procNtQueryInformationProcess = modntdll.NewProc("NtQueryInformationProcess")

	modpsapi                 = windows.NewLazySystemDLL("psapi.dll")
	procGetProcessMemoryInfo = modpsapi.NewProc("GetProcessMemoryInfo")
)

const (
	processBasicInformation = 0
	processWow64Information = 26
)

type ProcessInfo struct {
	PID            uint32    `json:"pid"`
	ParentPID      uint32    `json:"parentPid"`
	Name           string    `json:"name"`
	ExecutablePath string    `json:"executablePath"`
	WorkingDir     string    `json:"workingDir"`
	CommandLine    string    `json:"commandLine"`
	MemoryBytes    uint64    `json:"memoryBytes"`
	StartedAt      time.Time `json:"startedAt,omitempty"`
	AccessDenied   bool      `json:"accessDenied,omitempty"`
}

type procBasicInfo struct {
	Reserved1                    uintptr
	PebBaseAddress               uintptr
	Reserved2                    [2]uintptr
	UniqueProcessId              uintptr
	InheritedFromUniqueProcessId uintptr
}

type processMemoryCounters struct {
	CB                         uint32
	PageFaultCount             uint32
	PeakWorkingSetSize         uintptr
	WorkingSetSize             uintptr
	QuotaPeakPagedPoolUsage    uintptr
	QuotaPagedPoolUsage        uintptr
	QuotaPeakNonPagedPoolUsage uintptr
	QuotaNonPagedPoolUsage     uintptr
	PagefileUsage              uintptr
	PeakPagefileUsage          uintptr
}

type ProcessSnapshotEntry struct {
	PID       uint32
	ParentPID uint32
	Name      string
}

func SnapshotAllProcesses() map[uint32]ProcessSnapshotEntry {
	result := make(map[uint32]ProcessSnapshotEntry, 256)
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return result
	}
	defer windows.CloseHandle(snap)

	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	if err := windows.Process32First(snap, &entry); err != nil {
		return result
	}
	for {
		name := windows.UTF16ToString(entry.ExeFile[:])
		result[entry.ProcessID] = ProcessSnapshotEntry{
			PID:       entry.ProcessID,
			ParentPID: entry.ParentProcessID,
			Name:      name,
		}
		if err := windows.Process32Next(snap, &entry); err != nil {
			break
		}
	}
	return result
}

func InspectProcess(pid uint32, snap map[uint32]ProcessSnapshotEntry) ProcessInfo {
	info := ProcessInfo{PID: pid}
	if s, ok := snap[pid]; ok {
		info.Name = s.Name
		info.ParentPID = s.ParentPID
	}
	if pid == 0 {
		info.Name = "Idle"
		return info
	}
	if pid == 4 {
		info.Name = "System"
		return info
	}

	// Step 1: Limited query works even on many protected/elevated processes.
	if hLim, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid); err == nil {
		var exeBuf [windows.MAX_PATH * 4]uint16
		size := uint32(len(exeBuf))
		if err := windows.QueryFullProcessImageName(hLim, 0, &exeBuf[0], &size); err == nil && size > 0 {
			info.ExecutablePath = windows.UTF16ToString(exeBuf[:size])
			if info.Name == "" {
				info.Name = filepath.Base(info.ExecutablePath)
			}
		}

		var cTime, eTime, kTime, uTime windows.Filetime
		if err := windows.GetProcessTimes(hLim, &cTime, &eTime, &kTime, &uTime); err == nil {
			ns := cTime.Nanoseconds()
			if ns > 0 {
				info.StartedAt = time.Unix(0, ns)
			}
		}

		var mem processMemoryCounters
		mem.CB = uint32(unsafe.Sizeof(mem))
		if r1, _, _ := procGetProcessMemoryInfo.Call(uintptr(hLim), uintptr(unsafe.Pointer(&mem)), uintptr(mem.CB)); r1 != 0 {
			info.MemoryBytes = uint64(mem.WorkingSetSize)
		}
		windows.CloseHandle(hLim)
	}

	// Step 2: Read PEB for exact CurrentDirectory and CommandLine.
	hVM, err := windows.OpenProcess(windows.PROCESS_QUERY_INFORMATION|windows.PROCESS_VM_READ, false, pid)
	if err != nil {
		info.AccessDenied = true
		return info
	}
	defer windows.CloseHandle(hVM)

	var isWow64 bool
	_ = windows.IsWow64Process(hVM, &isWow64)
	if isWow64 {
		cwd, cmdLine, ppid := readPEB32(hVM)
		if ppid != 0 && info.ParentPID == 0 {
			info.ParentPID = ppid
		}
		if cwd != "" {
			info.WorkingDir = cleanDirPath(cwd)
		}
		if cmdLine != "" {
			info.CommandLine = strings.TrimSpace(cmdLine)
		}
	}

	if info.WorkingDir == "" && info.CommandLine == "" {
		cwd, cmdLine, ppid := readPEB64(hVM)
		if ppid != 0 && info.ParentPID == 0 {
			info.ParentPID = ppid
		}
		if cwd != "" {
			info.WorkingDir = cleanDirPath(cwd)
		}
		if cmdLine != "" {
			info.CommandLine = strings.TrimSpace(cmdLine)
		}
	}

	return info
}

func readPEB64(h windows.Handle) (cwd string, cmdLine string, parentPID uint32) {
	var pbi procBasicInfo
	var retLen uint32
	status, _, _ := procNtQueryInformationProcess.Call(
		uintptr(h),
		processBasicInformation,
		uintptr(unsafe.Pointer(&pbi)),
		unsafe.Sizeof(pbi),
		uintptr(unsafe.Pointer(&retLen)),
	)
	if status != 0 || pbi.PebBaseAddress == 0 {
		return "", "", 0
	}
	parentPID = uint32(pbi.InheritedFromUniqueProcessId)

	// On x64 Windows, PEB.ProcessParameters is at offset 0x20.
	var ptrBuf [8]byte
	if !readMem(h, pbi.PebBaseAddress+0x20, ptrBuf[:]) {
		return "", "", parentPID
	}
	procParams := uintptr(binary.LittleEndian.Uint64(ptrBuf[:]))
	if procParams == 0 {
		return "", "", parentPID
	}

	// RTL_USER_PROCESS_PARAMETERS (x64):
	// CurrentDirectory.DosPath (UNICODE_STRING) at +0x38
	// CommandLine (UNICODE_STRING) at +0x70
	cwd = readUnicodeString64(h, procParams+0x38)
	cmdLine = readUnicodeString64(h, procParams+0x70)
	return cwd, cmdLine, parentPID
}

func readPEB32(h windows.Handle) (cwd string, cmdLine string, parentPID uint32) {
	var pbi procBasicInfo
	var retLen uint32
	status, _, _ := procNtQueryInformationProcess.Call(
		uintptr(h),
		processBasicInformation,
		uintptr(unsafe.Pointer(&pbi)),
		unsafe.Sizeof(pbi),
		uintptr(unsafe.Pointer(&retLen)),
	)
	if status == 0 {
		parentPID = uint32(pbi.InheritedFromUniqueProcessId)
	}

	var peb32 uintptr
	status, _, _ = procNtQueryInformationProcess.Call(
		uintptr(h),
		processWow64Information,
		uintptr(unsafe.Pointer(&peb32)),
		unsafe.Sizeof(peb32),
		uintptr(unsafe.Pointer(&retLen)),
	)
	if status != 0 || peb32 == 0 {
		return "", "", parentPID
	}

	// On WOW64 32-bit PEB, ProcessParameters is uint32 at +0x10.
	var ptrBuf [4]byte
	if !readMem(h, peb32+0x10, ptrBuf[:]) {
		return "", "", parentPID
	}
	procParams := uintptr(binary.LittleEndian.Uint32(ptrBuf[:]))
	if procParams == 0 {
		return "", "", parentPID
	}

	// 32-bit RTL_USER_PROCESS_PARAMETERS:
	// CurrentDirectory.DosPath at +0x24, CommandLine at +0x40
	cwd = readUnicodeString32(h, procParams+0x24)
	cmdLine = readUnicodeString32(h, procParams+0x40)
	return cwd, cmdLine, parentPID
}

func readUnicodeString64(h windows.Handle, addr uintptr) string {
	var us [16]byte
	if !readMem(h, addr, us[:]) {
		return ""
	}
	byteLen := int(binary.LittleEndian.Uint16(us[0:2]))
	strPtr := uintptr(binary.LittleEndian.Uint64(us[8:16]))
	return readUTF16Bytes(h, strPtr, byteLen)
}

func readUnicodeString32(h windows.Handle, addr uintptr) string {
	var us [8]byte
	if !readMem(h, addr, us[:]) {
		return ""
	}
	byteLen := int(binary.LittleEndian.Uint16(us[0:2]))
	strPtr := uintptr(binary.LittleEndian.Uint32(us[4:8]))
	return readUTF16Bytes(h, strPtr, byteLen)
}

func readUTF16Bytes(h windows.Handle, strPtr uintptr, byteLen int) string {
	if strPtr == 0 || byteLen <= 0 || byteLen > 65536 {
		return ""
	}
	raw := make([]byte, byteLen)
	if !readMem(h, strPtr, raw) {
		return ""
	}
	u16 := make([]uint16, byteLen/2)
	for i := range u16 {
		u16[i] = binary.LittleEndian.Uint16(raw[i*2 : i*2+2])
	}
	return strings.TrimRight(string(utf16.Decode(u16)), "\x00")
}

func readMem(h windows.Handle, addr uintptr, buf []byte) bool {
	var read uintptr
	err := windows.ReadProcessMemory(h, addr, &buf[0], uintptr(len(buf)), &read)
	return err == nil && read == uintptr(len(buf))
}

func cleanDirPath(p string) string {
	p = strings.TrimSpace(p)
	p = strings.TrimPrefix(p, `\\?\`)
	if p == "" {
		return ""
	}
	return filepath.Clean(p)
}
