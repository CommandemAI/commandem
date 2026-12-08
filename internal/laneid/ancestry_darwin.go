package laneid

import (
	"os"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

// The ledger stores ps lstart in system local time. Read the system zone
// directly so a caller's TZ or locale cannot change an authority check.
func processBirthLocation() (*time.Location, error) {
	data, err := os.ReadFile("/etc/localtime")
	if err != nil {
		return nil, err
	}
	return time.LoadLocationFromTZData("system", data)
}

func formatProcessBirth(proc unix.ExternProc, zone *time.Location) string {
	if proc.P_starttime.Sec <= 0 {
		return ""
	}
	return time.Unix(proc.P_starttime.Sec, 0).In(zone).Format("Mon Jan _2 15:04:05 2006")
}

func darwinProcessBirth(pid int) string {
	proc, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
	if err != nil || proc == nil || int(proc.Proc.P_pid) != pid {
		return ""
	}
	zone, err := processBirthLocation()
	if err != nil {
		return ""
	}
	return formatProcessBirth(proc.Proc, zone)
}

func observeDarwinAncestors() []processAncestor {
	return processAncestorsFromRows(observeDarwinRows(), os.Getpid())
}

// darwinLiveBirths maps each non-zombie pid to its birth time from one
// kernel snapshot. It returns nil when the table cannot be read.
func darwinLiveBirths() map[int]string {
	table, err := unix.SysctlKinfoProcSlice("kern.proc.all")
	if err != nil {
		return nil
	}
	zone, err := processBirthLocation()
	if err != nil {
		return nil
	}
	births := make(map[int]string, len(table))
	for _, proc := range table {
		const szomb = 5
		if proc.Proc.P_stat == szomb {
			continue
		}
		if b := formatProcessBirth(proc.Proc, zone); b != "" {
			births[int(proc.Proc.P_pid)] = strings.Join(strings.Fields(b), " ")
		}
	}
	return births
}

func observeDarwinRows() map[int]processRow {
	// A single snapshot binds each parent PID and its birth time together.
	table, err := unix.SysctlKinfoProcSlice("kern.proc.all")
	if err != nil {
		return nil
	}
	zone, err := processBirthLocation()
	if err != nil {
		return nil
	}
	rows := make(map[int]processRow, len(table))
	for _, proc := range table {
		rows[int(proc.Proc.P_pid)] = processRow{
			ppid:  int(proc.Eproc.Ppid),
			birth: formatProcessBirth(proc.Proc, zone),
			name:  unix.ByteSliceToString(proc.Proc.P_comm[:]),
		}
	}
	return rows
}
