package remote

import (
	"regexp"
	"strconv"
	"strings"
)

// Progress follows the output of a running update.
type Progress struct {
	Percent int    // of everything; -1 = unknown right now
	Item    string // what is being worked on

	flatpaks          int // expected number, 0 = unknown
	step, steps, done int
	name              string // of the step
	total             int    // of the current count
	second            bool   // the second count of the step
}

func NewProgress(flatpaks int) *Progress { return &Progress{Percent: -1, flatpaks: flatpaks} }

// Step: number of the current step and of all (0 = not known yet).
func (p *Progress) Step() (n, of int) { return p.step, p.steps }

var (
	aptStatus  = regexp.MustCompile(`^(dl|pm)status:[^:]*(?::[a-z0-9]+)?:([0-9.]+):(.*)$`) // "pmstatus:libc6:amd64:42.8:Installing libc6"
	counted    = regexp.MustCompile(`^\[ *(\d+)/(\d+)\] (.*?)(?: +\d+% \|.*)?$`)           // dnf, rpm-ostree
	resticDone = regexp.MustCompile(`"percent_done":([0-9.]+(?:[eE][-+]?[0-9]+)?)`)
	flatpakOp  = regexp.MustCompile(`^(Updating|Installing) (?:app/|runtime/)?([^/ ]+)`)
)

// Line evaluates one line of the output. show = false: it is only meant for the progress.
func (p *Progress) Line(l string) (show bool) {
	if f := strings.Fields(l); len(f) == 4 && f[0] == "@@step" {
		p.step, _ = strconv.Atoi(f[1])
		p.steps, _ = strconv.Atoi(f[2])
		p.done, p.Item, p.Percent = 0, "", -1
		p.total, p.second, p.name = 0, false, f[3]
		return false
	}
	if strings.HasPrefix(l, `{"message_type":`) { // restic, almost all of the time goes into this
		if m := resticDone.FindStringSubmatch(l); m != nil {
			v, _ := strconv.ParseFloat(m[1], 64)
			p.at(v)
		}
		return false
	}
	if strings.HasPrefix(l, "(Reading database ...") && strings.HasSuffix(l, "%") {
		return false
	}
	if m := aptStatus.FindStringSubmatch(l); m != nil {
		v, _ := strconv.ParseFloat(m[2], 64)
		if v /= 200; m[1] == "pm" { // first half: downloading
			v += 0.5
		}
		p.at(v)
		p.Item = m[3]
		return false
	}
	if m := counted.FindStringSubmatch(l); m != nil {
		a, _ := strconv.Atoi(m[1])
		b, _ := strconv.Atoi(m[2])
		if p.total != 0 && b != p.total {
			p.second = true
		}
		if p.total = b; b > 0 { // dnf counts the downloads first, then the installation
			v := float64(a) / float64(b) / 2
			if p.second {
				v += 0.5
			}
			p.at(v)
		}
		p.Item = m[3]
	} else if m := flatpakOp.FindStringSubmatch(l); m != nil && p.name == "flatpak" { // dpkg and dnf write such lines, too
		if p.flatpaks > 0 {
			p.at(float64(p.done) / float64(p.flatpaks))
		}
		p.done++
		p.Item = m[2]
	}
	return true
}

// at: this part of the current step is done.
func (p *Progress) at(part float64) {
	if p.steps > 0 {
		p.Percent = int(100 * (float64(p.step-1) + min(max(part, 0), 1)) / float64(p.steps))
	}
}
