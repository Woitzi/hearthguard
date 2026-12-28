package remote

import (
	"context"
	"strconv"
	"strings"

	"github.com/Woitzi/hearthguard/internal/protocol"
)

// Sample: counters and values at one moment, for the graphs of a PC. Rates follow from two
// samples.
type Sample struct {
	Uptime                 float64 // seconds; the PC's own clock for the rates
	busy, total            uint64  // CPU ticks
	DiskRead, DiskWritten  uint64  // bytes since the start
	NetReceived, NetSent   uint64
	MemTotal, MemAvailable uint64 // bytes
	Cached, Committed      uint64
	SwapTotal, SwapFree    uint64
	ZramStored, ZramUsed   uint64  // compressed memory: content and what it takes
	GPU                    float64 // percent, -1 = unknown
	VRAMUsed, VRAMTotal    uint64
	Temperature, MHz       float64
	Processes              int
}

// Rates between two samples.
type Rates struct {
	CPU                                   float64 // percent
	DiskRead, DiskWritten, Received, Sent float64 // bytes per second
}

// only real devices: no partitions, loop devices, bridges or tunnels
const sampleScript = `echo @@uptime; cat /proc/uptime
echo @@cpu; head -n 1 /proc/stat
echo @@mem; cat /proc/meminfo
echo @@disk; for d in /sys/block/*/device; do cat "${d%/device}/stat"; done 2>/dev/null
echo @@net; for d in /sys/class/net/*/device; do n=${d%/device}/statistics; echo "$(cat "$n/rx_bytes") $(cat "$n/tx_bytes")"; done 2>/dev/null
echo @@zram; cat /sys/block/zram*/mm_stat 2>/dev/null
echo @@mhz; sed -n 's/^cpu MHz[^:]*: //p' /proc/cpuinfo
echo @@procs; ls /proc | grep -c '^[0-9]'
echo @@temp
` + tempScript + gpuScript + `echo @@end`

// Sample reads the current values; it needs no root.
func (p PC) Sample(ctx context.Context) (Sample, error) {
	s, err := p.read(ctx, sampleScript)
	if err != nil {
		return Sample{}, err
	}
	return parseSample(s), nil
}

func parseSample(s map[string]string) Sample {
	var v Sample
	up, _, _ := strings.Cut(firstLine(s["uptime"]), " ")
	v.Uptime, _ = strconv.ParseFloat(up, 64)
	idle, total := cpuTicks(firstLine(s["cpu"]))
	v.busy, v.total = total-idle, total
	mem := map[string]uint64{}
	for l := range strings.Lines(s["mem"]) {
		if f := strings.Fields(l); len(f) >= 2 {
			mem[strings.TrimSuffix(f[0], ":")] = number(f[1]) * 1024
		}
	}
	v.MemTotal, v.MemAvailable = mem["MemTotal"], min(mem["MemAvailable"], mem["MemTotal"])
	v.Cached, v.Committed = mem["Cached"]+mem["Buffers"]+mem["SReclaimable"], mem["Committed_AS"]
	v.SwapTotal, v.SwapFree = mem["SwapTotal"], min(mem["SwapFree"], mem["SwapTotal"])
	columns := func(section string, a, b int, unit uint64) (x, y uint64) {
		for l := range strings.Lines(s[section]) {
			if f := strings.Fields(l); len(f) > max(a, b) {
				x += number(f[a]) * unit
				y += number(f[b]) * unit
			}
		}
		return x, y
	}
	v.DiskRead, v.DiskWritten = columns("disk", 2, 6, 512) // sectors
	v.NetReceived, v.NetSent = columns("net", 0, 1, 1)
	v.ZramStored, v.ZramUsed = columns("zram", 0, 2, 1)
	cores := 0
	for l := range strings.Lines(s["mhz"]) {
		if f, err := strconv.ParseFloat(strings.TrimSpace(l), 64); err == nil {
			v.MHz += f
			cores++
		}
	}
	if cores > 0 {
		v.MHz /= float64(cores)
	}
	v.Processes = int(number(s["procs"]))
	if t, err := strconv.ParseFloat(firstLine(s["temp"]), 64); err == nil {
		v.Temperature = t / 1000
	}
	load := protocol.Load{GPU: -1}
	parseGPU(s, &load)
	v.GPU, v.VRAMUsed, v.VRAMTotal = load.GPU, load.VRAMUsed, load.VRAMTotal
	return v
}

// Since calculates the rates since an earlier sample. ok = false: not comparable, because
// there is none yet (Sample{}) or because the PC was restarted in between.
func (v Sample) Since(old Sample) (r Rates, ok bool) {
	t := v.Uptime - old.Uptime
	if old.total == 0 || t <= 0 || v.total <= old.total || v.busy < old.busy {
		return r, false
	}
	rate := func(now, before uint64) float64 {
		if now < before { // a device was unplugged
			return 0
		}
		return float64(now-before) / t
	}
	return Rates{CPU: 100 * float64(v.busy-old.busy) / float64(v.total-old.total), DiskRead: rate(v.DiskRead, old.DiskRead),
		DiskWritten: rate(v.DiskWritten, old.DiskWritten), Received: rate(v.NetReceived, old.NetReceived), Sent: rate(v.NetSent, old.NetSent)}, true
}
