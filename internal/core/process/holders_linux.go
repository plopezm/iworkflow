//go:build linux

package process

import (
	"fmt"
	"os"
	"strconv"
	"syscall"
)

// holdersOf returns the pids, other than this process, that hold one of pipes open. Every descriptor onto a pipe links
// to "pipe:[inode]", and both ends share that inode, so the scan matches on it across all of /proc. A process whose
// descriptors cannot be read is skipped: the same owner check also stops the signal.
func holdersOf(pipes []*os.File) []int {
	names := make(map[string]bool, len(pipes))
	for _, pipe := range pipes {
		info, err := pipe.Stat()
		if err != nil {
			// A pipe already closed has no holders left to find.
			continue
		}
		stat, ok := info.Sys().(*syscall.Stat_t)
		if !ok {
			continue
		}
		names[fmt.Sprintf("pipe:[%d]", stat.Ino)] = true
	}
	if len(names) == 0 {
		return nil
	}
	entries, err := os.ReadDir(procRoot)
	if err != nil {
		return nil
	}
	self := os.Getpid()
	var holders []int
	for _, entry := range entries {
		pid, err := strconv.Atoi(entry.Name())
		if err != nil || pid == self {
			continue
		}
		fdDir := procRoot + "/" + entry.Name() + "/fd"
		fds, err := os.ReadDir(fdDir)
		if err != nil {
			continue
		}
		for _, fd := range fds {
			target, err := os.Readlink(fdDir + "/" + fd.Name())
			if err == nil && names[target] {
				holders = append(holders, pid)
				break
			}
		}
	}
	return holders
}
