//go:build windows

package winproc

import (
	"fmt"
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

type JobObject struct {
	handle windows.Handle
}

func NewKillOnCloseJob() (*JobObject, error) {
	h, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return nil, fmt.Errorf("CreateJobObject: %w", err)
	}

	var info windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE | windows.JOB_OBJECT_LIMIT_BREAKAWAY_OK
	_, err = windows.SetInformationJobObject(
		h,
		windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)),
		uint32(unsafe.Sizeof(info)),
	)
	if err != nil {
		windows.CloseHandle(h)
		return nil, fmt.Errorf("SetInformationJobObject: %w", err)
	}
	return &JobObject{handle: h}, nil
}

func (j *JobObject) AssignPID(pid uint32) error {
	if j == nil || j.handle == 0 {
		return nil
	}
	hp, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, pid)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(hp)
	return windows.AssignProcessToJobObject(j.handle, hp)
}

func (j *JobObject) TerminateAndClose() error {
	if j == nil || j.handle == 0 {
		return nil
	}
	h := j.handle
	j.handle = 0
	_ = windows.TerminateJobObject(h, 0)
	return windows.CloseHandle(h)
}

const stillActiveExitCode = 259

// IsProcessAlive returns true only if the PID currently exists in the kernel AND has not exited yet.
func IsProcessAlive(pid uint32) bool {
	if pid <= 4 {
		return true
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		// If limited query itself is denied, check toolhelp snapshot to see if PID still exists.
		if err == windows.ERROR_ACCESS_DENIED {
			snap := SnapshotAllProcesses()
			_, exists := snap[pid]
			return exists
		}
		return false
	}
	defer windows.CloseHandle(h)

	var exitCode uint32
	if err := windows.GetExitCodeProcess(h, &exitCode); err != nil {
		return false
	}
	return exitCode == stillActiveExitCode
}

// terminateSinglePID terminates one PID and treats already-exited processes as success
// (Windows returns ERROR_INVALID_PARAMETER or ERROR_ACCESS_DENIED when TerminateProcess races with process exit).
func terminateSinglePID(pid uint32) error {
	if !IsProcessAlive(pid) {
		return nil
	}
	h, err := windows.OpenProcess(windows.PROCESS_TERMINATE, false, pid)
	if err != nil {
		if !IsProcessAlive(pid) {
			return nil
		}
		return err
	}
	termErr := windows.TerminateProcess(h, 1)
	windows.CloseHandle(h)
	if termErr != nil {
		if !IsProcessAlive(pid) {
			return nil
		}
		// Give kernel 40ms in case parent tree kill is finishing teardown concurrently.
		for i := 0; i < 2; i++ {
			if !IsProcessAlive(pid) {
				return nil
			}
		}
		return termErr
	}
	return nil
}

// KillProcessTree terminates a root PID and all of its descendant processes safely.
func KillProcessTree(rootPID uint32) error {
	selfPID := uint32(os.Getpid())
	if rootPID <= 4 || rootPID == selfPID {
		return fmt.Errorf("refusing to terminate protected PID %d", rootPID)
	}
	if !IsProcessAlive(rootPID) {
		return nil
	}

	snap := SnapshotAllProcesses()
	childrenMap := make(map[uint32][]uint32)
	for pid, entry := range snap {
		if pid <= 4 || pid == selfPID {
			continue
		}
		childrenMap[entry.ParentPID] = append(childrenMap[entry.ParentPID], pid)
	}

	var order []uint32
	visited := make(map[uint32]bool)
	var collect func(uint32)
	collect = func(id uint32) {
		if visited[id] {
			return
		}
		visited[id] = true
		for _, child := range childrenMap[id] {
			collect(child)
		}
		order = append(order, id)
	}
	collect(rootPID)

	var rootErr error
	for _, pid := range order {
		if pid == selfPID || pid <= 4 {
			continue
		}
		if err := terminateSinglePID(pid); err != nil && pid == rootPID {
			rootErr = err
		}
	}
	if rootErr != nil && IsProcessAlive(rootPID) {
		return rootErr
	}
	return nil
}

// KillSupervisorFirstTree terminates the root watchdog/supervisor PID FIRST so it cannot
// respawn children during teardown, and then terminates all descendant processes.
func KillSupervisorFirstTree(rootPID uint32) error {
	selfPID := uint32(os.Getpid())
	if rootPID <= 4 || rootPID == selfPID {
		return fmt.Errorf("refusing to terminate protected PID %d", rootPID)
	}
	if !IsProcessAlive(rootPID) {
		return nil
	}

	snap := SnapshotAllProcesses()
	childrenMap := make(map[uint32][]uint32)
	for pid, entry := range snap {
		if pid <= 4 || pid == selfPID {
			continue
		}
		childrenMap[entry.ParentPID] = append(childrenMap[entry.ParentPID], pid)
	}

	var preOrder []uint32
	visited := make(map[uint32]bool)
	var collect func(uint32)
	collect = func(id uint32) {
		if visited[id] {
			return
		}
		visited[id] = true
		preOrder = append(preOrder, id)
		for _, child := range childrenMap[id] {
			collect(child)
		}
	}
	collect(rootPID)

	var rootErr error
	for _, pid := range preOrder {
		if pid == selfPID || pid <= 4 {
			continue
		}
		if err := terminateSinglePID(pid); err != nil && pid == rootPID {
			rootErr = err
		}
	}
	if rootErr != nil && IsProcessAlive(rootPID) {
		return rootErr
	}
	return nil
}
