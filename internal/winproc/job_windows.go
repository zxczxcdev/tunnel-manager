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

// KillProcessTree terminates a root PID and all of its descendant processes safely.
func KillProcessTree(rootPID uint32) error {
	selfPID := uint32(os.Getpid())
	if rootPID <= 4 || rootPID == selfPID {
		return fmt.Errorf("refusing to terminate protected PID %d", rootPID)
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

	var firstErr error
	killedAny := false
	for _, pid := range order {
		if pid == selfPID || pid <= 4 {
			continue
		}
		h, err := windows.OpenProcess(windows.PROCESS_TERMINATE, false, pid)
		if err != nil {
			if pid == rootPID {
				firstErr = err
			}
			continue
		}
		err = windows.TerminateProcess(h, 1)
		windows.CloseHandle(h)
		if err == nil {
			killedAny = true
		} else if pid == rootPID && firstErr == nil {
			firstErr = err
		}
	}
	if !killedAny && firstErr != nil {
		return firstErr
	}
	return nil
}
