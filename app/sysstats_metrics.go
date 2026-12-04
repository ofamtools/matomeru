package app

import (
	"encoding/binary"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"ofam.dev/ochazuke/ui"
)

const (
	mtmDiskSampleTTL = 60 * time.Second

	swapShowThreshold  uint64 = 512 * 1024 * 1024
	swapWarnThreshold  uint64 = 2 * 1024 * 1024 * 1024
	swapErrorThreshold uint64 = 6 * 1024 * 1024 * 1024

	diskWarnFreeBytes  uint64 = 25 * 1024 * 1024 * 1024
	diskErrorFreeBytes uint64 = 10 * 1024 * 1024 * 1024
)

type darwinVMStatPages struct {
	anon, active, wired, compressed        uint64
	free, inactive, speculative, purgeable uint64
	hasAnon, hasActive, hasWired           bool
	hasCompressed, hasFree, hasInactive    bool
}

// darwinVMStatUsedBytes computes macOS physical memory used bytes from vm_stat
// counters. When "Anonymous pages" is present (all modern macOS builds), it
// matches Activity Monitor's Memory Used formula:
//
//	(Anonymous - Purgeable) + Wired + Occupied by compressor
//
// because "Pages inactive" includes large amounts of idle anonymous app memory
// (not just reclaimable file cache). Older synthetic outputs without Anonymous
// pages fall back to active+wired+compressed or total-available.
func darwinVMStatUsedBytes(p darwinVMStatPages, totalBytes, pageSize uint64) (uint64, bool) {
	switch {
	case p.hasAnon:
		appPages := p.anon
		if appPages > p.purgeable {
			appPages -= p.purgeable
		} else {
			appPages = 0
		}
		return (appPages + p.wired + p.compressed) * pageSize, true
	case p.hasCompressed && (p.hasActive || p.hasWired):
		return (p.active + p.wired + p.compressed) * pageSize, true
	case p.hasFree || p.hasInactive:
		availBytes := (p.free + p.inactive + p.speculative + p.purgeable) * pageSize
		if availBytes < totalBytes {
			return totalBytes - availBytes, true
		}
		return 0, true
	default:
		return 0, false
	}
}

// parseDarwinSwapUsage decodes the 32-byte xsw_usage struct returned by
// sysctl("vm.swapusage"): total [0:8], avail [8:16], used [16:24].
func parseDarwinSwapUsage(raw []byte) (usedBytes, totalBytes uint64, ok bool) {
	if len(raw) < 24 {
		return 0, 0, false
	}
	totalBytes = binary.LittleEndian.Uint64(raw[0:8])
	usedBytes = binary.LittleEndian.Uint64(raw[16:24])
	return usedBytes, totalBytes, true
}

type darwinPSProcessStats struct {
	sysCPUPct    float64
	mtmCPUPct    float64
	mtmRAMBytes  uint64
	hasMTM       bool
	paneCPUPct   float64
	paneRAMBytes uint64
	hasPanes     bool
}

type psProcEntry struct {
	pid  int
	ppid int
	cpu  float64
	rss  uint64 // bytes
	comm string
}

func parsePSProcLine(line string) (psProcEntry, bool) {
	fields := strings.Fields(line)
	if len(fields) < 5 {
		return psProcEntry{}, false
	}
	pid, err1 := strconv.Atoi(fields[0])
	ppid, err2 := strconv.Atoi(fields[1])
	cpu, err3 := strconv.ParseFloat(fields[2], 64)
	rssKB, err4 := strconv.ParseUint(fields[3], 10, 64)
	if err1 != nil || err2 != nil || err3 != nil || err4 != nil || math.IsNaN(cpu) || math.IsInf(cpu, 0) || cpu < 0 {
		return psProcEntry{}, false
	}
	return psProcEntry{
		pid:  pid,
		ppid: ppid,
		cpu:  cpu,
		rss:  rssKB * 1024,
		comm: strings.Join(fields[4:], " "),
	}, true
}

func isMatomeruProcess(e psProcEntry, selfPID int) bool {
	if selfPID > 0 && e.pid == selfPID {
		return true
	}
	base := filepath.Base(strings.TrimSpace(e.comm))
	return base == "mtm"
}

// parseDarwinPSProcesses parses `ps -A -o pid=,ppid=,%cpu=,rss=,comm=` in one
// pass into whole-system CPU %, Matomeru (`mtm` client + daemon) CPU % and RSS,
// and the aggregate CPU % and RSS of all non-mtm descendant pane processes.
func parseDarwinPSProcesses(out string, selfPID, numCPU int) (darwinPSProcessStats, bool) {
	if numCPU <= 0 {
		return darwinPSProcessStats{}, false
	}
	procs := make(map[int]psProcEntry, 256)
	children := make(map[int][]int, 64)
	var mtmPIDs []int
	var sysCPUSum float64
	parsed := 0

	for line := range strings.SplitSeq(out, "\n") {
		e, ok := parsePSProcLine(line)
		if !ok {
			continue
		}
		parsed++
		sysCPUSum += e.cpu
		procs[e.pid] = e
		children[e.ppid] = append(children[e.ppid], e.pid)
		if isMatomeruProcess(e, selfPID) {
			mtmPIDs = append(mtmPIDs, e.pid)
		}
	}
	if parsed == 0 {
		return darwinPSProcessStats{}, false
	}

	res := darwinPSProcessStats{
		sysCPUPct: clampPct(sysCPUSum / float64(numCPU)),
	}
	if len(mtmPIDs) == 0 {
		return res, true
	}

	mtmSet := make(map[int]bool, len(mtmPIDs))
	var mtmCPUSum float64
	for _, pid := range mtmPIDs {
		mtmSet[pid] = true
		e := procs[pid]
		mtmCPUSum += e.cpu
		res.mtmRAMBytes += e.rss
	}
	res.mtmCPUPct = clampPct(mtmCPUSum / float64(numCPU))
	res.hasMTM = true

	res.paneCPUPct, res.paneRAMBytes, res.hasPanes = sumPaneDescendants(procs, children, mtmPIDs, mtmSet, numCPU)
	return res, true
}

func sumPaneDescendants(procs map[int]psProcEntry, children map[int][]int, roots []int, mtmSet map[int]bool, numCPU int) (cpuPct float64, ramBytes uint64, hasPanes bool) {
	visited := make(map[int]bool, 128)
	stack := make([]int, 0, len(roots)*2)
	for _, root := range roots {
		visited[root] = true
		stack = append(stack, children[root]...)
	}
	var cpuSum float64
	for len(stack) > 0 {
		pid := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if visited[pid] {
			continue
		}
		visited[pid] = true
		if e, ok := procs[pid]; ok && !mtmSet[pid] {
			cpuSum += e.cpu
			ramBytes += e.rss
			hasPanes = true
		}
		stack = append(stack, children[pid]...)
	}
	return clampPct(cpuSum / float64(numCPU)), ramBytes, hasPanes
}

func matomeruDiskDirs() []string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return nil
	}
	xdg := func(envKey, fallback string) string {
		if v := strings.TrimSpace(os.Getenv(envKey)); v != "" {
			return filepath.Join(v, "matomeru")
		}
		return filepath.Join(home, fallback, "matomeru")
	}
	candidates := []string{
		xdg("XDG_DATA_HOME", filepath.Join(".local", "share")),
		xdg("XDG_STATE_HOME", filepath.Join(".local", "state")),
		xdg("XDG_CONFIG_HOME", ".config"),
	}
	seen := make(map[string]bool, len(candidates))
	out := make([]string, 0, len(candidates))
	for _, dir := range candidates {
		clean := filepath.Clean(dir)
		if !seen[clean] {
			seen[clean] = true
			out = append(out, clean)
		}
	}
	return out
}

func readDirTreeBytes(dirs []string) (uint64, bool) {
	var total uint64
	found := false
	for _, root := range dirs {
		info, err := os.Stat(root)
		if err != nil || !info.IsDir() {
			continue
		}
		found = true
		_ = filepath.WalkDir(root, func(_ string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil || d.IsDir() || d.Type()&os.ModeSymlink != 0 {
				return nil
			}
			if fi, err := d.Info(); err == nil && fi.Size() > 0 {
				total += uint64(fi.Size())
			}
			return nil
		})
	}
	return total, found
}

// parseProcStatusRSS parses Linux /proc/self/status for VmRSS bytes.
func parseProcStatusRSS(content string) (uint64, bool) {
	for line := range strings.SplitSeq(content, "\n") {
		if !strings.HasPrefix(line, "VmRSS:") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			return 0, false
		}
		kb, err := strconv.ParseUint(fields[1], 10, 64)
		if err != nil {
			return 0, false
		}
		return kb * 1024, true
	}
	return 0, false
}

// parseProcMeminfoSwap parses Linux /proc/meminfo for SwapUsed and SwapTotal bytes.
func parseProcMeminfoSwap(content string) (usedBytes, totalBytes uint64, ok bool) {
	var totalKB, freeKB uint64
	var hasTotal, hasFree bool
	for line := range strings.SplitSeq(content, "\n") {
		key, rest, found := strings.Cut(line, ":")
		if !found {
			continue
		}
		fields := strings.Fields(rest)
		if len(fields) == 0 {
			continue
		}
		val, err := strconv.ParseUint(fields[0], 10, 64)
		if err != nil {
			continue
		}
		switch strings.TrimSpace(key) {
		case "SwapTotal":
			totalKB, hasTotal = val, true
		case "SwapFree":
			freeKB, hasFree = val, true
		}
	}
	if !hasTotal || !hasFree {
		return 0, 0, false
	}
	totalBytes = totalKB * 1024
	if freeKB < totalKB {
		usedBytes = (totalKB - freeKB) * 1024
	}
	return usedBytes, totalBytes, true
}

type chromeSysStatsSegment struct {
	Text string
	Tone string // "" (muted), "warning", or "error"
}

func cpuSegmentTone(s SysStats) string {
	if !s.HasSysCPU {
		return ""
	}
	if s.SysCPUPct >= 90 {
		return "error"
	}
	if s.SysCPUPct >= 75 {
		return "warning"
	}
	return ""
}

func ramSegmentTone(s SysStats) string {
	if !s.HasRAM {
		return ""
	}
	if s.RAMUsedPct >= 90 {
		return "error"
	}
	if s.RAMUsedPct >= 80 {
		return "warning"
	}
	return ""
}

func swapSegmentTone(s SysStats) string {
	if !s.HasSwap {
		return ""
	}
	if s.SwapUsedBytes >= swapErrorThreshold {
		return "error"
	}
	if s.SwapUsedBytes >= swapWarnThreshold {
		return "warning"
	}
	return ""
}

func diskSegmentTone(s SysStats) string {
	if !s.HasDisk || s.DiskTotalBytes == 0 {
		return ""
	}
	freePct := float64(s.DiskFreeBytes) / float64(s.DiskTotalBytes) * 100
	if s.DiskFreeBytes < diskErrorFreeBytes || freePct < 5 {
		return "error"
	}
	if s.DiskFreeBytes < diskWarnFreeBytes || freePct < 10 {
		return "warning"
	}
	return ""
}

func panesSegmentTone(s SysStats) string {
	if !s.HasPaneTree || !s.HasRAM || s.RAMTotalBytes == 0 {
		return ""
	}
	if s.PaneRAMBytes >= s.RAMTotalBytes/2 {
		return "error"
	}
	if s.PaneRAMBytes >= s.RAMTotalBytes/3 {
		return "warning"
	}
	return ""
}

func formatRAMSegment(s SysStats) string {
	if !s.HasRAM || s.RAMTotalBytes == 0 {
		if s.HasProcRAM {
			return fmt.Sprintf("ram %s", FormatBytesCompact(s.ProcRAMBytes))
		}
		return ""
	}
	if s.HasProcRAM {
		return fmt.Sprintf("ram %s/%d%%", FormatBytesCompact(s.ProcRAMBytes), roundPct(s.RAMUsedPct))
	}
	return fmt.Sprintf("ram %d%%/%s", roundPct(s.RAMUsedPct), FormatBytesCompact(s.RAMTotalBytes))
}

func formatDiskSegment(s SysStats) string {
	if !s.HasDisk || s.DiskTotalBytes == 0 {
		if s.HasProcDisk {
			return fmt.Sprintf("disk %s", FormatBytesCompact(s.ProcDiskBytes))
		}
		return ""
	}
	if s.HasProcDisk {
		return fmt.Sprintf("disk %s/%s free", FormatBytesCompact(s.ProcDiskBytes), FormatBytesCompact(s.DiskFreeBytes))
	}
	return fmt.Sprintf("disk %s/%s", FormatBytesCompact(s.DiskFreeBytes), FormatBytesCompact(s.DiskTotalBytes))
}

// FormatChromeSysStatsSegments formats s into individually toned telemetry
// segments that fit within maxWidth cells, dropping trailing segments when
// narrow.
func FormatChromeSysStatsSegments(s SysStats, maxWidth int) []chromeSysStatsSegment {
	if !s.Ready || maxWidth <= 0 {
		return nil
	}
	segs := make([]chromeSysStatsSegment, 0, 5)
	if cpuSeg := formatCPUSegment(s); cpuSeg != "" {
		segs = append(segs, chromeSysStatsSegment{Text: cpuSeg, Tone: cpuSegmentTone(s)})
	}
	if ramSeg := formatRAMSegment(s); ramSeg != "" {
		segs = append(segs, chromeSysStatsSegment{Text: ramSeg, Tone: ramSegmentTone(s)})
	}
	if s.HasSwap && s.SwapUsedBytes >= swapShowThreshold {
		segs = append(segs, chromeSysStatsSegment{
			Text: fmt.Sprintf("swp %s", FormatBytesCompact(s.SwapUsedBytes)),
			Tone: swapSegmentTone(s),
		})
	}
	if diskSeg := formatDiskSegment(s); diskSeg != "" {
		segs = append(segs, chromeSysStatsSegment{Text: diskSeg, Tone: diskSegmentTone(s)})
	}
	if s.HasPaneTree && s.PaneRAMBytes > 0 {
		segs = append(segs, chromeSysStatsSegment{
			Text: fmt.Sprintf("panes %s", FormatBytesCompact(s.PaneRAMBytes)),
			Tone: panesSegmentTone(s),
		})
	}
	for n := len(segs); n >= 1; n-- {
		if joinSysStatsSegmentsWidth(segs[:n]) <= maxWidth {
			return segs[:n]
		}
	}
	return nil
}

func joinSysStatsSegmentsWidth(segs []chromeSysStatsSegment) int {
	w := 0
	for i, seg := range segs {
		if i > 0 {
			w += 3 // " · "
		}
		w += visibleWidth(seg.Text)
	}
	return w
}

func joinSysStatsSegments(segs []chromeSysStatsSegment) string {
	if len(segs) == 0 {
		return ""
	}
	parts := make([]string, len(segs))
	for i, seg := range segs {
		parts[i] = seg.Text
	}
	return strings.Join(parts, " · ")
}

func appendChromeStatSpan(spans []ui.ToneSpan, text string, seg chromeSysStatsSegment, cursor, searchByte, rightFrom int, hasRight bool) ([]ui.ToneSpan, int, int, bool) {
	if seg.Tone == "" || seg.Text == "" {
		return spans, cursor, searchByte, true
	}
	rel := strings.Index(text[searchByte:], seg.Text)
	if rel < 0 {
		return spans, cursor, searchByte, true
	}
	byteStart := searchByte + rel
	runeStart := len([]rune(text[:byteStart]))
	runeEnd := runeStart + len([]rune(seg.Text))
	if hasRight && runeEnd > rightFrom {
		return spans, cursor, searchByte, false
	}
	if runeStart > cursor {
		spans = append(spans, ui.ToneSpan{From: cursor, To: runeStart, Tone: "muted"})
	}
	spans = append(spans, ui.ToneSpan{From: runeStart, To: runeEnd, Tone: seg.Tone})
	return spans, runeEnd, byteStart + len(seg.Text), true
}

func buildChromeSepSpans(text, right string, statSegs []chromeSysStatsSegment) []ui.ToneSpan {
	rightFrom := len([]rune(text))
	hasRight := false
	if right != "" {
		if idx := strings.LastIndex(text, right); idx >= 0 {
			rightFrom = len([]rune(text[:idx]))
			hasRight = true
		}
	}
	spans := make([]ui.ToneSpan, 0, len(statSegs)*2+2)
	cursor, searchByte := 0, 0
	for _, seg := range statSegs {
		var cont bool
		spans, cursor, searchByte, cont = appendChromeStatSpan(spans, text, seg, cursor, searchByte, rightFrom, hasRight)
		if !cont {
			break
		}
	}
	if hasRight {
		if rightFrom > cursor {
			spans = append(spans, ui.ToneSpan{From: cursor, To: rightFrom, Tone: "muted"})
		}
		return append(spans, ui.ToneSpan{From: rightFrom, Tone: "accent"})
	}
	if cursor == 0 {
		return []ui.ToneSpan{{From: 0, Tone: "muted"}}
	}
	if cursor < len([]rune(text)) {
		spans = append(spans, ui.ToneSpan{From: cursor, Tone: "muted"})
	}
	return spans
}
