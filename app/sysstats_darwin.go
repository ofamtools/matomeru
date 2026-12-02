//go:build darwin

package app

import (
	"context"
	"encoding/binary"
	"os"
	"os/exec"
	"runtime"
	"syscall"
	"time"
)

const darwinCmdTimeout = time.Second

type darwinSysStatsReader struct {
	hasPrevProc      bool
	prevProcCPUNanos int64
	prevProcWall     time.Time

	// Cached subprocess readings and timestamps (see sysCPUSampleDue).
	psStats    darwinPSProcessStats
	sysCPUAt   time.Time
	sysCPULoad float64
	ramUsedPct float64
	ramTotal   uint64
	ramAt      time.Time
	procDisk   uint64
	hasProcDsk bool
	procDiskAt time.Time
}

func newPlatformSysStatsReader() sysStatsReader {
	return &darwinSysStatsReader{}
}

func (r *darwinSysStatsReader) Read(ctx context.Context, diskPath string) SysStats {
	var out SysStats

	if !r.hasPrevProc {
		if cpuNanos, ok := readProcCPUNanos(); ok {
			r.prevProcCPUNanos = cpuNanos
			r.prevProcWall = time.Now()
			r.hasPrevProc = true
		}
	}

	now := time.Now()
	r.samplePSMetrics(ctx, now, &out)
	r.sampleMemoryMetrics(ctx, now, &out)
	r.sampleDiskMetrics(now, diskPath, &out)
	r.sampleSelfCPU(&out)

	if out.HasProcCPU || out.HasSysCPU || out.HasRAM || out.HasDisk || out.HasProcRAM {
		out.Ready = true
		out.SampledAt = time.Now()
	}
	return out
}

func (r *darwinSysStatsReader) samplePSMetrics(ctx context.Context, now time.Time, out *SysStats) {
	load, haveLoad := readDarwinLoadAvg()
	if r.sysCPUAt.IsZero() || sysCPUSampleDue(now.Sub(r.sysCPUAt), r.sysCPULoad, load, haveLoad) {
		if stats, ok := readDarwinPSProcesses(ctx); ok {
			r.psStats, r.sysCPUAt, r.sysCPULoad = stats, now, load
		} else {
			r.sysCPUAt = time.Time{}
		}
	}
	if r.sysCPUAt.IsZero() {
		return
	}
	out.SysCPUPct = r.psStats.sysCPUPct
	out.HasSysCPU = true
	if r.psStats.hasMTM {
		out.ProcCPUPct = r.psStats.mtmCPUPct
		out.HasProcCPU = true
		out.ProcRAMBytes = r.psStats.mtmRAMBytes
		out.HasProcRAM = true
	}
	if r.psStats.hasPanes {
		out.PaneCPUPct = r.psStats.paneCPUPct
		out.PaneRAMBytes = r.psStats.paneRAMBytes
		out.HasPaneTree = true
	}
}

func (r *darwinSysStatsReader) sampleMemoryMetrics(ctx context.Context, now time.Time, out *SysStats) {
	if r.ramAt.IsZero() || now.Sub(r.ramAt) >= sysRAMSampleTTL {
		if usedPct, totalBytes, ok := readDarwinRAM(ctx); ok {
			r.ramUsedPct, r.ramTotal, r.ramAt = usedPct, totalBytes, now
		} else {
			r.ramAt = time.Time{}
		}
	}
	if !r.ramAt.IsZero() {
		out.RAMUsedPct = r.ramUsedPct
		out.RAMTotalBytes = r.ramTotal
		out.HasRAM = true
	}
	if swapUsed, swapTotal, ok := readDarwinSwap(); ok {
		out.SwapUsedBytes = swapUsed
		out.SwapTotalBytes = swapTotal
		out.HasSwap = true
	}
}

func (r *darwinSysStatsReader) sampleDiskMetrics(now time.Time, diskPath string, out *SysStats) {
	if freeBytes, totalBytes, ok := readDarwinDisk(diskPath); ok {
		out.DiskFreeBytes = freeBytes
		out.DiskTotalBytes = totalBytes
		out.HasDisk = true
	}
	if r.procDiskAt.IsZero() || now.Sub(r.procDiskAt) >= mtmDiskSampleTTL {
		if bytes, ok := readDirTreeBytes(matomeruDiskDirs()); ok {
			r.procDisk, r.hasProcDsk = bytes, true
		}
		r.procDiskAt = now
	}
	if r.hasProcDsk {
		out.ProcDiskBytes = r.procDisk
		out.HasProcDisk = true
	}
}

func (r *darwinSysStatsReader) sampleSelfCPU(out *SysStats) {
	curCPUNanos, ok := readProcCPUNanos()
	if !ok {
		return
	}
	now := time.Now()
	if r.hasPrevProc && !out.HasProcCPU {
		if pct, valid := procCPUPercent(r.prevProcCPUNanos, curCPUNanos, now.Sub(r.prevProcWall), runtime.NumCPU()); valid {
			out.ProcCPUPct = pct
			out.HasProcCPU = true
		}
	}
	r.prevProcCPUNanos = curCPUNanos
	r.prevProcWall = now
	r.hasPrevProc = true
}

func readProcCPUNanos() (int64, bool) {
	var ru syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &ru); err != nil {
		return 0, false
	}
	return ru.Utime.Nano() + ru.Stime.Nano(), true
}

func readDarwinPSProcesses(ctx context.Context) (darwinPSProcessStats, bool) {
	subCtx, cancel := context.WithTimeout(ctx, darwinCmdTimeout)
	defer cancel()
	out, err := exec.CommandContext(subCtx, "ps", "-A", "-o", "pid=,ppid=,%cpu=,rss=,comm=").Output()
	if err != nil {
		return darwinPSProcessStats{}, false
	}
	return parseDarwinPSProcesses(string(out), os.Getpid(), runtime.NumCPU())
}

// readDarwinLoadAvg reads the 1-minute load average from the vm.loadavg
// sysctl (struct loadavg: three fixed-point averages, then their scale), which
// needs no subprocess.
func readDarwinLoadAvg() (float64, bool) {
	raw, err := syscall.Sysctl("vm.loadavg")
	if err != nil || len(raw) < 17 || len(raw) > 24 {
		return 0, false
	}
	var buf [24]byte // Sysctl drops a trailing NUL byte; the copy puts it back
	copy(buf[:], raw)
	scale := binary.LittleEndian.Uint64(buf[16:])
	if scale == 0 {
		return 0, false
	}
	return float64(binary.LittleEndian.Uint32(buf[:4])) / float64(scale), true
}

func readDarwinMemTotal() (uint64, bool) {
	raw, err := syscall.Sysctl("hw.memsize")
	if err != nil || len(raw) == 0 || len(raw) > 8 {
		return 0, false
	}
	var buf [8]byte
	copy(buf[:], raw)
	total := binary.LittleEndian.Uint64(buf[:])
	if total == 0 {
		return 0, false
	}
	return total, true
}

func readDarwinSwap() (usedBytes, totalBytes uint64, ok bool) {
	raw, err := syscall.Sysctl("vm.swapusage")
	if err != nil || len(raw) < 24 {
		return 0, 0, false
	}
	var buf [32]byte
	copy(buf[:], raw)
	return parseDarwinSwapUsage(buf[:])
}

func readDarwinRAM(ctx context.Context) (usedPct float64, totalBytes uint64, ok bool) {
	totalBytes, ok = readDarwinMemTotal()
	if !ok {
		return 0, 0, false
	}
	subCtx, cancel := context.WithTimeout(ctx, darwinCmdTimeout)
	defer cancel()
	out, err := exec.CommandContext(subCtx, "vm_stat").Output()
	if err != nil {
		return 0, 0, false
	}
	usedPct, ok = parseDarwinVMStat(string(out), totalBytes, uint64(os.Getpagesize()))
	if !ok {
		return 0, 0, false
	}
	return usedPct, totalBytes, true
}

func readDarwinDisk(path string) (freeBytes, totalBytes uint64, ok bool) {
	if path == "" {
		path = "/"
	}
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		if path == "/" {
			return 0, 0, false
		}
		if err = syscall.Statfs("/", &st); err != nil {
			return 0, 0, false
		}
	}
	if st.Bsize == 0 || st.Blocks == 0 {
		return 0, 0, false
	}
	bsize := uint64(st.Bsize)
	return st.Bavail * bsize, st.Blocks * bsize, true
}
