//go:build windows

package transaction

import (
	"context"
	"fmt"
	"os/exec"
	"syscall"
	"unsafe"
)

const (
	jobObjectExtendedLimitInformation = 9
	jobObjectLimitKillOnJobClose       = 0x00002000
	processTerminate                   = 0x0001
	processSetQuota                    = 0x0100
)

type ioCounters struct {
	ReadOperationCount  uint64
	WriteOperationCount uint64
	OtherOperationCount uint64
	ReadTransferCount   uint64
	WriteTransferCount  uint64
	OtherTransferCount  uint64
}

type basicLimitInformation struct {
	PerProcessUserTimeLimit int64
	PerJobUserTimeLimit     int64
	LimitFlags              uint32
	MinimumWorkingSetSize   uintptr
	MaximumWorkingSetSize   uintptr
	ActiveProcessLimit      uint32
	Affinity                uintptr
	PriorityClass           uint32
	SchedulingClass         uint32
}

type extendedLimitInformation struct {
	BasicLimitInformation basicLimitInformation
	IoInfo                ioCounters
	ProcessMemoryLimit    uintptr
	JobMemoryLimit        uintptr
	PeakProcessMemoryUsed uintptr
	PeakJobMemoryUsed     uintptr
}

var (
	kernel32                = syscall.NewLazyDLL("kernel32.dll")
	procCreateJobObjectW    = kernel32.NewProc("CreateJobObjectW")
	procSetInformationJob  = kernel32.NewProc("SetInformationJobObject")
	procAssignProcessToJob = kernel32.NewProc("AssignProcessToJobObject")
	procTerminateJobObject = kernel32.NewProc("TerminateJobObject")
	procOpenProcess        = kernel32.NewProc("OpenProcess")
	procCloseHandle        = kernel32.NewProc("CloseHandle")
)

// runSupervised assigns the child to a Windows Job Object configured to
// terminate all job members when its handle closes. Assignment occurs just
// after CreateProcess returns, so a child that spawns descendants before
// assignment may create descendants outside the job. This is process
// supervision, not a security boundary.
func runSupervised(ctx context.Context, cmd *exec.Cmd) error {
	job, err := createKillOnCloseJob()
	if err != nil {
		return fmt.Errorf("create Windows job object: %w", err)
	}
	defer closeWindowsHandle(job)

	if err := cmd.Start(); err != nil {
		return err
	}

	process, err := openProcessForJob(cmd.Process.Pid)
	if err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return fmt.Errorf("open command process for job assignment: %w", err)
	}
	assignErr := assignToJob(job, process)
	closeWindowsHandle(process)
	if assignErr != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return fmt.Errorf("assign command to Windows job object: %w", assignErr)
	}

	wait := make(chan error, 1)
	go func() { wait <- cmd.Wait() }()
	select {
	case err := <-wait:
		// Closing the kill-on-close job also terminates any descendants that
		// remain after the direct command exits.
		return err
	case <-ctx.Done():
		if err := terminateJob(job); err != nil {
			_ = cmd.Process.Kill()
			<-wait
			return fmt.Errorf("%w (terminating Windows job also failed: %v)", ctx.Err(), err)
		}
		<-wait
		return ctx.Err()
	}
}

func openProcessForJob(pid int) (syscall.Handle, error) {
	r1, _, callErr := procOpenProcess.Call(
		processTerminate|processSetQuota,
		0,
		uintptr(uint32(pid)),
	)
	if r1 == 0 {
		return 0, callErr
	}
	return syscall.Handle(r1), nil
}

func createKillOnCloseJob() (syscall.Handle, error) {
	r1, _, callErr := procCreateJobObjectW.Call(0, 0)
	if r1 == 0 {
		return 0, callErr
	}
	job := syscall.Handle(r1)
	info := extendedLimitInformation{}
	info.BasicLimitInformation.LimitFlags = jobObjectLimitKillOnJobClose
	r1, _, callErr = procSetInformationJob.Call(
		uintptr(job),
		jobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)),
		unsafe.Sizeof(info),
	)
	if r1 == 0 {
		closeWindowsHandle(job)
		return 0, callErr
	}
	return job, nil
}

func assignToJob(job, process syscall.Handle) error {
	r1, _, callErr := procAssignProcessToJob.Call(uintptr(job), uintptr(process))
	if r1 == 0 {
		return callErr
	}
	return nil
}

func terminateJob(job syscall.Handle) error {
	r1, _, callErr := procTerminateJobObject.Call(uintptr(job), 1)
	if r1 == 0 {
		return callErr
	}
	return nil
}

func closeWindowsHandle(handle syscall.Handle) {
	if handle != 0 {
		_, _, _ = procCloseHandle.Call(uintptr(handle))
	}
}
