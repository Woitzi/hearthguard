package main

import (
	"context"
	"fmt"
	"html"
	"slices"
	"strings"
	"time"

	qt "github.com/mappu/miqt/qt6"
	"github.com/mappu/miqt/qt6/mainthread"

	"github.com/Woitzi/hearthguard/internal/i18n"
	"github.com/Woitzi/hearthguard/internal/remote"
	"github.com/Woitzi/hearthguard/internal/view"
)

// The graphs of a PC, modelled on Mission Center: a page for each resource with its course
// over one minute and the values beside it.

const (
	samplePoll  = 2 * time.Second
	sampleRetry = 10 * time.Second // while the PC does not answer
	detailsPoll = 15 * time.Second // these values change more slowly
	historyPoll = 10 * time.Second // a new point does not come more often
)

type monitor struct {
	last     remote.Sample
	info     remote.Details
	sampling bool
	asking   bool
	next     time.Time // when to take the next sample at the earliest
	asked    time.Time // when the details were queried last

	cpu, mem, swap, gpu, vram, disk, net *chart
	memParts                             *splitBar
	disks                                []meter
	waiting                              *qt.QLabel // on the overview, until the details are there
	tiles                                struct{ pc, system, cpu, memory, gpu, storage, network, accounts tile }
	right, side                          map[int]*qt.QLabel // by section
}

func (m *monitor) charts() []*chart {
	return []*chart{m.cpu, m.mem, m.swap, m.gpu, m.vram, m.disk, m.net}
}

func percent(v float64) string { return fmt.Sprintf("%.0f %%", v) }
func rate(v float64) string    { return view.Size(v) + "/s" }

func newMonitor() *monitor {
	m := &monitor{right: map[int]*qt.QLabel{}, side: map[int]*qt.QLabel{}, memParts: newSplitBar(green)}
	m.cpu = newChart(i18n.T("Usage over 1 minute"), blue, 100, percent)
	m.mem = newChart(i18n.T("Memory use over 1 minute"), green, 1, view.Size)
	m.swap = newChart(i18n.T("Swap use over 1 minute"), green, 1, view.Size)
	m.gpu = newChart(i18n.T("Usage over 1 minute"), indigo, 100, percent)
	m.vram = newChart(i18n.T("Video memory use over 1 minute"), indigo, 1, view.Size)
	m.disk = newChart(i18n.T("Reading, dashed: writing, over 1 minute"), orange, 0, rate)
	m.net = newChart(i18n.T("Receiving, dashed: sending, over 1 minute"), violet, 0, rate)
	return m
}

// resource builds the page of a resource: title, graphs on the left, values on the right.
// below (may be nil) is placed under the graphs and does not grow.
func (m *monitor) resource(section int, title string, below *qt.QWidget, graphs ...*chart) *qt.QWidget {
	w := qt.NewQWidget2()
	lay := qt.NewQVBoxLayout(w)
	lay.SetContentsMargins(0, 0, 0, 0)
	lay.SetSpacing(10)
	head := qt.NewQHBoxLayout2()
	m.right[section] = plainLabel()
	m.right[section].SetStyleSheet("font-size: 12pt; font-weight: 600;")
	m.right[section].SetAlignment(qt.AlignRight | qt.AlignVCenter)
	head.AddWidget(pageTitle(title).QWidget)
	head.AddWidget2(m.right[section].QWidget, 1)
	lay.AddLayout(head.QLayout)

	left := qt.NewQVBoxLayout2()
	left.SetSpacing(10)
	for i, c := range graphs {
		left.AddWidget2(c.box, 3-i) // the first one is the largest
	}
	if below != nil {
		below.SetSizePolicy2(qt.QSizePolicy__Preferred, qt.QSizePolicy__Maximum)
		left.AddWidget(below)
	}
	side := qt.NewQLabel3(i18n.T("Loading …"))
	side.SetTextFormat(qt.RichText)
	side.SetWordWrap(true)
	side.SetAlignment(qt.AlignTop | qt.AlignLeft)
	side.SetFixedWidth(250)
	side.SetTextInteractionFlags(qt.TextSelectableByMouse)
	m.side[section] = side
	body := qt.NewQHBoxLayout2()
	body.SetSpacing(20)
	body.AddLayout2(left.QLayout, 1)
	body.AddWidget(side.QWidget)
	lay.AddLayout2(body.QLayout, 1)
	return column(w, 0, 14)
}

func pageTitle(s string) *qt.QLabel {
	l := plainLabel()
	l.SetText(s)
	l.SetStyleSheet("font-size: 20pt; font-weight: 700;")
	return l
}

func (m *monitor) storagePage() *qt.QWidget {
	box := qt.NewQWidget2()
	lay := qt.NewQVBoxLayout(box)
	lay.SetContentsMargins(0, 0, 0, 0)
	for range 6 {
		d := newMeter()
		d.box.Hide()
		lay.AddWidget(d.box)
		m.disks = append(m.disks, d)
	}
	return m.resource(secStorage, i18n.T("Storage"), box, m.disk)
}

func (m *monitor) memoryPage() *qt.QWidget {
	caption := qt.NewQLabel3(i18n.T("Made up of: in use, cache, free"))
	caption.SetStyleSheet("font-size: 8pt;")
	parts := qt.NewQWidget2()
	lay := qt.NewQVBoxLayout(parts)
	lay.SetContentsMargins(0, 0, 0, 0)
	lay.SetSpacing(3)
	lay.AddWidget(caption.QWidget)
	lay.AddWidget(m.memParts.area)
	return m.resource(secMemory, i18n.T("Memory"), parts, m.mem, m.swap)
}

// tile: one part of the PC on its overview.
type tile struct {
	box         *qt.QWidget
	text, small *qt.QLabel
}

func (t tile) show(text string, small ...string) {
	t.box.SetVisible(text != "")
	t.text.SetText(text)
	small = slices.DeleteFunc(small, func(s string) bool { return s == "" })
	t.small.SetText(strings.Join(small, "\n"))
	t.small.SetVisible(len(small) > 0)
}

// overviewPage shows what is built into the PC; a click on a part opens its graphs.
func (m *monitor) overviewPage(open func(section int)) *qt.QWidget {
	w := qt.NewQWidget2()
	lay := qt.NewQVBoxLayout(w)
	lay.SetContentsMargins(0, 0, 0, 0)
	lay.SetSpacing(12)
	m.waiting = plainLabel()
	m.waiting.SetText(i18n.T("Loading …"))
	lay.AddWidget(pageTitle(i18n.T("Device information")).QWidget)
	lay.AddWidget(m.waiting.QWidget)
	grid := qt.NewQGridLayout2()
	grid.SetSpacing(12)
	grid.SetColumnStretch(0, 1)
	grid.SetColumnStretch(1, 1)
	count := 0
	add := func(name string, section int) tile { // section 0 = nothing to open
		var click func()
		if section != 0 {
			click = func() { open(section) }
		}
		frame := cardFrame(name, click)
		box := qt.NewQVBoxLayout(frame.QWidget)
		box.SetContentsMargins(16, 12, 16, 12)
		box.SetSpacing(4)
		label := qt.NewQLabel3(name)
		label.SetStyleSheet(gray + " font-size: 8.5pt;")
		t := tile{box: frame.QWidget, text: plainLabel(), small: plainLabel()}
		t.text.SetStyleSheet("font-size: 12pt; font-weight: 600;")
		t.small.SetStyleSheet(gray)
		for _, l := range []*qt.QLabel{label, t.text, t.small} {
			l.SetWordWrap(true)
			box.AddWidget(l.QWidget)
		}
		box.AddStretch()
		frame.Hide()
		grid.AddWidget2(frame.QWidget, count/2, count%2)
		count++
		return t
	}
	m.tiles.pc, m.tiles.system = add(i18n.T("PC"), 0), add(i18n.T("System"), 0)
	m.tiles.cpu, m.tiles.memory = add(i18n.T("CPU"), secCPU), add(i18n.T("Memory"), secMemory)
	m.tiles.gpu, m.tiles.storage = add(i18n.T("Graphics card"), secGPU), add(i18n.T("Storage"), secStorage)
	m.tiles.network, m.tiles.accounts = add(i18n.T("Network"), secNetwork), add(i18n.T("Accounts"), 0)
	lay.AddLayout(grid.QLayout)
	lay.AddStretch()
	return scrolled(column(w, 0, 14))
}

func (m *monitor) showOverview() {
	d := m.info
	m.waiting.Hide()
	battery := ""
	if d.Battery >= 0 {
		battery = i18n.T("Battery") + " " + percent(float64(d.Battery))
		if d.Charging {
			battery += i18n.T(" (plugged in)")
		}
	}
	threads := ""
	if d.Cores > 0 {
		threads = fmt.Sprintf(i18n.T("%d threads"), d.Cores)
	}
	var total uint64
	var disks []string
	for _, x := range d.Disks {
		total += x.Total
		disks = append(disks, x.Mount+"  "+view.DiskBar("", x.Used, x.Total).Text)
	}
	storage, address, others := "", "", []string(nil)
	if total > 0 {
		storage = fmt.Sprintf("%d GB", total/1e9)
	}
	if len(d.Addresses) > 0 {
		address, others = d.Addresses[0], d.Addresses[1:]
	}
	memory := ""
	if d.Memory > 0 {
		memory = view.Size(float64(d.Memory))
	}
	m.tiles.pc.show(d.Model, battery)
	m.tiles.system.show(d.OS, i18n.T("Kernel")+" "+d.Kernel)
	m.tiles.cpu.show(d.CPU, threads)
	m.tiles.memory.show(memory)
	m.tiles.gpu.show(strings.Join(d.Graphics, "\n"))
	m.tiles.storage.show(storage, disks...)
	m.tiles.network.show(address, others...)
	m.tiles.accounts.show(strings.Join(d.Accounts, ", "))
}

// poll takes a sample, and now and then the details.
func (a *app) poll(p *pcPage) {
	m := p.mon
	if p.closed || !a.win.IsVisible() {
		return
	}
	now := time.Now()
	if !m.sampling && !now.Before(m.next) {
		m.sampling = true
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			s, err := a.h.Sample(ctx, p.id)
			cancel()
			mainthread.Start(func() {
				if p.closed {
					return
				}
				m.sampling = false
				p.fail(err)
				if err != nil {
					m.next, m.last = time.Now().Add(sampleRetry), remote.Sample{}
					for _, t := range p.usage.all() {
						t.setNow("–", "")
					}
					p.usage.refresh() // the graphs move on, with a gap
					return
				}
				m.show(p, s)
			})
		}()
	}
	if !m.asking && now.Sub(m.asked) >= detailsPoll {
		m.asking, m.asked = true, now
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			v, err := a.h.Details(ctx, p.id)
			cancel()
			mainthread.Start(func() {
				if p.closed {
					return
				}
				m.asking = false
				if err == nil {
					m.info = v
					m.showDetails(p)
				} else if m.info.OS == "" {
					m.waiting.SetText(err.Error())
				}
			})
		}()
	}
}

func (m *monitor) show(p *pcPage, s remote.Sample) {
	r, ok := s.Since(m.last)
	m.last = s
	at := time.Now()
	used, swap := s.MemTotal-s.MemAvailable, s.SwapTotal-s.SwapFree
	m.mem.top, m.swap.top, m.vram.top = max(float64(s.MemTotal), 1), max(float64(s.SwapTotal), 1), max(float64(s.VRAMTotal), 1)
	m.mem.add(at, float64(used))
	m.swap.box.SetVisible(s.SwapTotal > 0)
	m.swap.add(at, float64(swap))
	if s.MemTotal > 0 {
		total := float64(s.MemTotal)
		m.memParts.set(float64(used)/total, float64(min(s.Cached, s.MemAvailable))/total)
	}
	u := p.usage
	if s.GPU >= 0 {
		u.gpu.frame.Show()
		m.gpu.add(at, s.GPU)
		m.vram.add(at, float64(s.VRAMUsed))
		m.vram.box.SetVisible(s.VRAMTotal > 0)
		video := ""
		if s.VRAMTotal > 0 {
			video = view.Size(float64(s.VRAMUsed)) + " " + i18n.T("video memory")
		}
		u.gpu.setNow(percent(s.GPU), video)
	}
	if s.MemTotal > 0 {
		u.memory.setNow(view.Size(float64(used)), fmt.Sprintf(i18n.T("of %s"), view.Size(float64(s.MemTotal))))
	}
	if ok {
		m.cpu.add(at, r.CPU)
		m.disk.add(at, r.DiskRead, r.DiskWritten)
		m.net.add(at, r.Received, r.Sent)
		threads := ""
		if m.info.Cores > 0 {
			threads = fmt.Sprintf(i18n.T("%d threads"), m.info.Cores)
		}
		u.cpu.setNow(percent(r.CPU), threads)
		u.net.setNow(rate(r.Received+r.Sent), "↓ "+view.Size(r.Received)+" · ↑ "+view.Size(r.Sent))
	}
	if p.section == secHome && time.Since(u.at) >= historyPoll {
		u.refresh()
	}

	size := func(b uint64) string { return view.Size(float64(b)) }
	m.right[secMemory].SetText(size(s.MemTotal))
	cpu := []fact{{i18n.T("Usage"), "–"}, {i18n.T("Processes"), fmt.Sprint(s.Processes)}}
	disk, net := []fact{}, []fact{}
	if ok {
		cpu[0].value = percent(r.CPU)
		disk = []fact{{i18n.T("Reading"), rate(r.DiskRead)}, {i18n.T("Writing"), rate(r.DiskWritten)}}
		net = []fact{{i18n.T("Receiving"), rate(r.Received)}, {i18n.T("Sending"), rate(r.Sent)}}
	}
	if s.MHz > 0 {
		cpu = append(cpu, fact{i18n.T("Clock"), view.Decimal(s.MHz/1000, 2) + " GHz"})
	}
	if s.Temperature > 0 {
		cpu = append(cpu, fact{i18n.T("Temperature"), fmt.Sprintf("%.0f °C", s.Temperature)})
	}
	d := m.info
	m.side[secCPU].SetText(factsHTML(cpu, []fact{{i18n.T("Threads"), number(d.Cores)}, {i18n.T("Average load"), d.Load},
		{i18n.T("Running for"), uptime(s.Uptime)}}))
	mem := []fact{{i18n.T("In use"), size(used)}, {i18n.T("Available"), size(s.MemAvailable)}, {i18n.T("Committed"), size(s.Committed)},
		{i18n.T("Cache"), size(s.Cached)}}
	if s.SwapTotal > 0 {
		mem = append(mem, fact{i18n.T("Swap used"), size(swap)}, fact{i18n.T("Swap free"), size(s.SwapFree)})
	}
	if s.ZramStored > 0 {
		mem = append(mem, fact{i18n.T("Compressed"), size(s.ZramUsed)}, fact{i18n.T("Saved"), size(s.ZramStored - min(s.ZramUsed, s.ZramStored))})
	}
	var procs []fact
	for _, x := range d.Processes {
		procs = append(procs, fact{x.Name, size(x.Memory)})
	}
	m.side[secMemory].SetText(factsHTML(mem, nil) + smallHeading(i18n.T("Largest programs")) + factsHTML(nil, procs))
	gpu := []fact{{i18n.T("Usage"), percent(max(s.GPU, 0))}}
	if s.VRAMTotal > 0 {
		gpu = append(gpu, fact{i18n.T("Video memory"), size(s.VRAMUsed)}, fact{i18n.T("of"), size(s.VRAMTotal)})
	}
	m.side[secGPU].SetText(factsHTML(gpu, nil) + smallHeading(strings.Join(d.Graphics, "\n")))
	m.side[secStorage].SetText(factsHTML(append(disk, fact{i18n.T("Read since start"), size(s.DiskRead)}, fact{i18n.T("Written since start"), size(s.DiskWritten)}), nil))
	m.side[secNetwork].SetText(factsHTML(append(net, fact{i18n.T("Received since start"), size(s.NetReceived)}, fact{i18n.T("Sent since start"), size(s.NetSent)}), nil) +
		smallHeading(i18n.T("Addresses")+"\n"+strings.Join(d.Addresses, "\n")))
}

// showDetails: what does not come with every sample.
func (m *monitor) showDetails(p *pcPage) {
	d := m.info
	m.right[secCPU].SetText(d.CPU)
	for i := range m.disks {
		x := &m.disks[i] // it remembers its color
		x.box.SetVisible(i < len(d.Disks))
		if i < len(d.Disks) && d.Disks[i].Total > 0 {
			v := d.Disks[i]
			x.show(view.DiskBar(v.Mount, v.Used, v.Total))
		}
	}
	m.showOverview()
}

type fact struct{ label, value string }

// factsHTML: large values in two columns, below them small ones line by line.
func factsHTML(large, small []fact) string {
	var b strings.Builder
	b.WriteString(`<table width="100%" cellspacing="0" cellpadding="3">`)
	for i := 0; i < len(large); i += 2 {
		b.WriteString("<tr>")
		for _, f := range large[i:min(i+2, len(large))] {
			fmt.Fprintf(&b, `<td width="50%%"><span style="font-size:8pt">%s</span><br><span style="font-size:12pt; font-weight:600">%s</span></td>`,
				html.EscapeString(f.label), html.EscapeString(f.value))
		}
		b.WriteString("</tr>")
	}
	b.WriteString(`</table><table cellspacing="0" cellpadding="3">`)
	for _, r := range small {
		if r.value != "" {
			fmt.Fprintf(&b, `<tr><td style="color:%s">%s&nbsp;&nbsp;</td><td>%s</td></tr>`, look.muted, html.EscapeString(r.label), lines(r.value))
		}
	}
	b.WriteString("</table>")
	return b.String()
}

func smallHeading(s string) string {
	return `<p style="margin-top:12px; margin-bottom:4px; font-weight:600">` + lines(s) + "</p>"
}

func number(n int) string {
	if n == 0 {
		return ""
	}
	return fmt.Sprint(n)
}

func uptime(seconds float64) string {
	m := int(seconds) / 60
	if m >= 48*60 {
		return fmt.Sprintf(i18n.T("%d days"), m/60/24)
	}
	return view.Duration(int(seconds))
}
