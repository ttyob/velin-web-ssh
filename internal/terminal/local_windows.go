package terminal

import (
	"fmt"
	"os"
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

type windowsLocalProcess struct {
	input, output     *os.File
	console, job      windows.Handle
	once, consoleOnce sync.Once
}

func (p *windowsLocalProcess) Read(b []byte) (int, error)  { return p.output.Read(b) }
func (p *windowsLocalProcess) Write(b []byte) (int, error) { return p.input.Write(b) }
func (p *windowsLocalProcess) Resize(rows, cols int) error {
	return windows.ResizePseudoConsole(p.console, windows.Coord{X: int16(cols), Y: int16(rows)})
}
func (p *windowsLocalProcess) closeConsole() {
	p.consoleOnce.Do(func() { windows.ClosePseudoConsole(p.console) })
}
func (p *windowsLocalProcess) Close() error {
	p.once.Do(func() {
		_ = windows.TerminateJobObject(p.job, 1)
		_ = p.input.Close()
		_ = p.output.Close()
		p.closeConsole()
		_ = windows.CloseHandle(p.job)
	})
	return nil
}
func startLocalProcess(shell string, args []string, directory string) (localProcess, error) {
	if err := windows.NewLazySystemDLL("kernel32.dll").NewProc("CreatePseudoConsole").Find(); err != nil {
		return nil, fmt.Errorf("ConPTY requires Windows 10 1809 or later: %w", err)
	}
	var inRead, inWrite, outRead, outWrite windows.Handle
	if err := windows.CreatePipe(&inRead, &inWrite, nil, 0); err != nil {
		return nil, err
	}
	defer windows.CloseHandle(inRead)
	if err := windows.CreatePipe(&outRead, &outWrite, nil, 0); err != nil {
		windows.CloseHandle(inWrite)
		return nil, err
	}
	defer windows.CloseHandle(outWrite)
	p := &windowsLocalProcess{input: os.NewFile(uintptr(inWrite), "local-input"), output: os.NewFile(uintptr(outRead), "local-output")}
	if err := windows.CreatePseudoConsole(windows.Coord{X: 80, Y: 24}, inRead, outWrite, 0, &p.console); err != nil {
		p.input.Close()
		p.output.Close()
		return nil, fmt.Errorf("ConPTY requires Windows 10 1809 or later: %w", err)
	}
	success := false
	defer func() {
		if !success {
			p.Close()
		}
	}()
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return nil, err
	}
	p.job = job
	limits := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	limits.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err = windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits))); err != nil {
		return nil, err
	}
	attributes, err := windows.NewProcThreadAttributeList(1)
	if err != nil {
		return nil, err
	}
	defer attributes.Delete()
	if err = attributes.Update(windows.PROC_THREAD_ATTRIBUTE_PSEUDOCONSOLE, unsafe.Pointer(p.console), unsafe.Sizeof(p.console)); err != nil {
		return nil, err
	}
	startup := windows.StartupInfoEx{}
	startup.Cb = uint32(unsafe.Sizeof(startup))
	// Windows may duplicate the GUI/redirected parent's standard handles into
	// the child when STARTF_USESTDHANDLES is absent. PowerShell then bypasses
	// the ConPTY output pipe, leaving the web terminal with a cursor but no text.
	// Keeping all three handles NULL plus this flag forces ConPTY to own them.
	startup.Flags |= windows.STARTF_USESTDHANDLES
	startup.ProcThreadAttributeList = attributes.List()
	parts := []string{syscall.EscapeArg(shell)}
	for _, arg := range args {
		parts = append(parts, syscall.EscapeArg(arg))
	}
	command, err := windows.UTF16PtrFromString(strings.Join(parts, " "))
	if err != nil {
		return nil, err
	}
	dir, err := windows.UTF16PtrFromString(directory)
	if err != nil {
		return nil, err
	}
	var proc windows.ProcessInformation
	flags := uint32(windows.EXTENDED_STARTUPINFO_PRESENT | windows.CREATE_UNICODE_ENVIRONMENT | windows.CREATE_SUSPENDED)
	if err = windows.CreateProcess(nil, command, nil, nil, false, flags, nil, dir, &startup.StartupInfo, &proc); err != nil {
		return nil, err
	}
	defer windows.CloseHandle(proc.Thread)
	if err = windows.AssignProcessToJobObject(job, proc.Process); err != nil {
		windows.TerminateProcess(proc.Process, 1)
		windows.CloseHandle(proc.Process)
		return nil, err
	}
	if _, err = windows.ResumeThread(proc.Thread); err != nil {
		windows.TerminateProcess(proc.Process, 1)
		windows.CloseHandle(proc.Process)
		return nil, err
	}
	success = true
	go func() {
		windows.WaitForSingleObject(proc.Process, windows.INFINITE)
		windows.CloseHandle(proc.Process)
		p.closeConsole()
	}()
	return p, nil
}
