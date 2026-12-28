package remote

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/Woitzi/hearthguard/internal/i18n"
)

// Details: exact values of a PC for its own page.
type Details struct {
	CPU         string
	Cores       int
	Temperature float64 // °C of the processor, 0 = unknown
	Kernel      string
	Graphics    []string
	Addresses   []string
	Battery     int // percent, -1 = none
	Charging    bool
	Load        string // average of 1, 5 and 15 minutes
	Disks       []Disk
	Processes   []Process // the largest ones by memory
	Accounts    []string
}

type Disk struct {
	Mount       string
	Used, Total uint64
}

type Process struct {
	Name   string
	Memory uint64
}

const detailsScript = `echo @@cpu; sed -n 's/^model name[^:]*: //p' /proc/cpuinfo | head -n 1
echo @@cores; nproc
echo @@kernel; uname -r
echo @@temp
for h in /sys/class/hwmon/hwmon*; do
  case $(cat "$h/name" 2>/dev/null) in coretemp|k10temp|zenpower|cpu_thermal) cat "$h/temp1_input"; break ;; esac
done
echo @@gpu; command -v lspci >/dev/null && lspci 2>/dev/null | grep -E 'VGA|3D|Display' | sed 's/^[^ ]* [^:]*: //; s/ (rev .*)$//'
echo @@addr; ip -o -4 addr show scope global 2>/dev/null | awk '{ sub("/.*", "", $4); print $4 " (" $2 ")" }'
echo @@battery
for b in /sys/class/power_supply/*; do
  [ "$(cat "$b/type" 2>/dev/null)" = Battery ] && [ "$(cat "$b/scope" 2>/dev/null)" != Device ] && [ -r "$b/capacity" ] &&
    { echo "$(cat "$b/capacity") $(cat "$b/status")"; break; }
done
echo @@load; cut -d' ' -f1-3 /proc/loadavg
echo @@ostree; [ -e /run/ostree-booted ] && echo yes
echo @@disks; timeout 5 df -lPB1 -x tmpfs -x devtmpfs -x efivarfs -x overlay -x composefs -x squashfs 2>/dev/null | tail -n +2
echo @@procs; ps -eo rss,comm --sort=-rss --no-headers | head -n 8
echo @@accounts; getent passwd | awk -F: '$3 >= 1000 && $3 < 60000 && $7 !~ /(nologin|false)$/ { print $1 }'
echo @@end`

// Details reads the exact values; it needs no root.
func (p PC) Details(ctx context.Context) (Details, error) {
	s, err := p.read(ctx, detailsScript)
	if err != nil {
		return Details{}, err
	}
	return parseDetails(s), nil
}

func parseDetails(s map[string]string) Details {
	lines := func(k string) (out []string) {
		for l := range strings.Lines(s[k]) {
			if l = strings.TrimSpace(l); l != "" {
				out = append(out, l)
			}
		}
		return out
	}
	first := func(k string) string {
		if l := lines(k); len(l) > 0 {
			return l[0]
		}
		return ""
	}
	d := Details{CPU: first("cpu"), Kernel: first("kernel"), Graphics: lines("gpu"), Addresses: lines("addr"),
		Load: first("load"), Accounts: lines("accounts"), Battery: -1}
	d.Cores, _ = strconv.Atoi(first("cores"))
	if t, err := strconv.ParseFloat(first("temp"), 64); err == nil {
		d.Temperature = t / 1000
	}
	if level, state, ok := strings.Cut(first("battery"), " "); ok {
		if n, err := strconv.Atoi(level); err == nil {
			d.Battery, d.Charging = n, state == "Charging" || state == "Full"
		}
	}
	seen := map[string]bool{} // one drive is often mounted in several places
	for _, l := range lines("disks") {
		f := strings.Fields(l)
		if len(f) < 6 || seen[f[0]] || strings.HasPrefix(f[5], "/boot") {
			continue
		}
		seen[f[0]] = true
		total, _ := strconv.ParseUint(f[1], 10, 64)
		used, _ := strconv.ParseUint(f[2], 10, 64)
		mount := strings.Join(f[5:], " ")
		if first("ostree") != "" && slices.Contains([]string{"/etc", "/var", "/var/home", "/sysroot"}, mount) { // atomic systems
			mount = "/"
		}
		d.Disks = append(d.Disks, Disk{mount, used, total})
	}
	for _, l := range lines("procs") {
		f := strings.Fields(l)
		if len(f) < 2 {
			continue
		}
		rss, _ := strconv.ParseUint(f[0], 10, 64)
		d.Processes = append(d.Processes, Process{strings.Join(f[1:], " "), rss * 1024})
	}
	return d
}

// ── Program catalog ──

// CatalogFile: catalog of a source on the PC.
type CatalogFile struct{ Remote, Sum string }

var sumRe = regexp.MustCompile(`^[0-9a-f]{64}$`)

const catalogDir = `/var/lib/flatpak/appstream/%/"$(uname -m)"/active`

func inCatalog(remote string) string { return strings.Replace(catalogDir, "%", remote, 1) }

// Catalogs lists the catalogs with their checksums.
func (p PC) Catalogs(ctx context.Context) ([]CatalogFile, error) {
	out, err := p.run(ctx, `for f in `+inCatalog("*")+`/appstream.xml.gz; do
  [ -r "$f" ] || continue
  r=${f#/var/lib/flatpak/appstream/}
  echo "${r%%/*} $(sha256sum < "$f" | cut -d' ' -f1)"
done`)
	if err != nil {
		return nil, err
	}
	var files []CatalogFile
	for l := range strings.Lines(out) {
		if f := strings.Fields(l); len(f) == 2 && SafeName.MatchString(f[0]) && sumRe.MatchString(f[1]) {
			files = append(files, CatalogFile{f[0], f[1]})
		}
	}
	return files, nil
}

// Catalog returns the compressed catalog of a source.
func (p PC) Catalog(ctx context.Context, remote string) (string, error) {
	if !SafeName.MatchString(remote) {
		return "", errors.New(i18n.T("invalid program name"))
	}
	return p.run(ctx, "cat "+inCatalog(remote)+"/appstream.xml.gz")
}

// Icons returns all small icons of a source as a tar archive.
func (p PC) Icons(ctx context.Context, remote string) (string, error) {
	if !SafeName.MatchString(remote) {
		return "", errors.New(i18n.T("invalid program name"))
	}
	return p.run(ctx, "cd "+inCatalog(remote)+"/icons/64x64 && tar -chf - .")
}
