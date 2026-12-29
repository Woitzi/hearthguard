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
	Model, OS string
	Memory    uint64
	Chips     // filled in by the caller
	Cores     int
	Kernel    string
	Addresses []string
	Battery   int // percent, -1 = none
	Charging  bool
	Load      string // average of 1, 5 and 15 minutes
	Disks     []Disk
	Processes []Process // the largest ones by memory
	Accounts  []string
}

type Disk struct {
	Mount       string
	Used, Total uint64
	Free        uint64 // for users; the system keeps a part for itself
}

type Process struct {
	Name   string
	Memory uint64
}

const tempScript = `for h in /sys/class/hwmon/hwmon*; do
  case $(cat "$h/name" 2>/dev/null) in coretemp|k10temp|zenpower|cpu_thermal) cat "$h/temp1_input"; break ;; esac
done
`

const chipScript = `echo @@cpu; sed -n 's/^model name[^:]*: //p' /proc/cpuinfo | head -n 1
echo @@gpu; command -v lspci >/dev/null && lspci 2>/dev/null | grep -E 'VGA|3D|Display' | sed 's/^[^ ]* [^:]*: //; s/ (rev .*)$//'
`

// only drives that can fill up: a CD is always full
const dfScript = `timeout 5 df -lPB1 -x tmpfs -x devtmpfs -x efivarfs -x overlay -x composefs -x squashfs -x iso9660 -x udf 2>/dev/null | tail -n +2`

const detailsScript = `echo @@os; . /etc/os-release; echo "$PRETTY_NAME"
echo @@model; d=/sys/class/dmi/id; cat $d/sys_vendor $d/product_name $d/board_vendor $d/board_name 2>/dev/null
echo @@memory; sed -n 's/^MemTotal: *\([0-9]*\).*/\1/p' /proc/meminfo
echo @@cores; nproc
echo @@kernel; uname -r
echo @@addr; ip -o -4 addr show scope global 2>/dev/null | awk '{ sub("/.*", "", $4); print $4 " (" $2 ")" }'
echo @@battery
for b in /sys/class/power_supply/*; do
  [ "$(cat "$b/type" 2>/dev/null)" = Battery ] && [ "$(cat "$b/scope" 2>/dev/null)" != Device ] && [ -r "$b/capacity" ] &&
    { echo "$(cat "$b/capacity") $(cat "$b/status")"; break; }
done
echo @@load; cut -d' ' -f1-3 /proc/loadavg
echo @@ostree; [ -e /run/ostree-booted ] && echo yes
echo @@disks; ` + dfScript + `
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

// Chips: names of the processor and the graphics cards. A query of its own, because lspci
// wakes a sleeping graphics card; once is enough.
type Chips struct {
	CPU      string
	Graphics []string
}

func (p PC) Chips(ctx context.Context) (Chips, error) {
	s, err := p.read(ctx, chipScript+"echo @@end")
	if err != nil {
		return Chips{}, err
	}
	return Chips{ChipName(firstLine(s["cpu"])), chipNames(s["gpu"])}, nil
}

var (
	chipNoise = regexp.MustCompile(`\((R|TM|tm|C)\)|^\d+th Gen | (CPU|Processor)\b| \d+-Core\b| @ .*| with Radeon.*`)
	brackets  = regexp.MustCompile(`\[([^][]+)\]$`)
	maker     = regexp.MustCompile(`^(Intel|NVIDIA)|AMD`)
)

// ChipName shortens the name of a processor or graphics card to what people call it.
func ChipName(s string) string {
	if m := brackets.FindStringSubmatch(s); m != nil { // "NVIDIA Corporation GA107M [GeForce RTX 2050]"
		s = strings.TrimSpace(maker.FindString(s) + " " + m[1])
	}
	return strings.Join(strings.Fields(chipNoise.ReplaceAllString(s, "")), " ")
}

func chipNames(list string) (out []string) {
	for l := range strings.Lines(list) {
		if l = ChipName(strings.TrimSpace(l)); l != "" {
			out = append(out, l)
		}
	}
	return out
}

// model: maker and name of the PC, or of its mainboard if it was built by hand.
func model(dmi []string) string {
	for ; len(dmi) >= 2; dmi = dmi[2:] {
		vendor, name := dmi[0], dmi[1]
		if strings.Contains(name, "O.E.M") || slices.Contains([]string{"System Product Name", "Default string", "System Name", "Not Specified"}, name) {
			continue
		}
		if strings.HasPrefix(name, vendor) {
			return name
		}
		return vendor + " " + name
	}
	return ""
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
	first := func(k string) string { return firstLine(s[k]) }
	d := Details{Model: model(lines("model")), OS: first("os"), Memory: number(first("memory")) * 1024,
		Kernel: first("kernel"), Addresses: lines("addr"),
		Load: first("load"), Accounts: lines("accounts"), Battery: -1}
	d.Cores, _ = strconv.Atoi(first("cores"))
	if level, state, ok := strings.Cut(first("battery"), " "); ok {
		if n, err := strconv.Atoi(level); err == nil {
			d.Battery, d.Charging = n, state == "Charging" || state == "Full"
		}
	}
	d.Disks = parseDisks(s)
	for _, l := range lines("procs") {
		f := strings.Fields(l)
		if len(f) < 2 {
			continue
		}
		d.Processes = append(d.Processes, Process{strings.Join(f[1:], " "), number(f[0]) * 1024})
	}
	return d
}

func parseDisks(s map[string]string) (out []Disk) {
	seen := map[string]bool{} // one drive is often mounted in several places
	root := false
	for l := range strings.Lines(s["disks"]) {
		f := strings.Fields(l)
		if len(f) < 6 || seen[f[0]] || strings.HasPrefix(f[5], "/boot") {
			continue
		}
		mount := strings.Join(f[5:], " ")
		if strings.Contains(mount, "/.mount_") { // a running AppImage, always full
			continue
		}
		if firstLine(s["ostree"]) != "" && slices.Contains([]string{"/etc", "/var", "/var/home", "/sysroot"}, mount) && !root { // atomic systems
			mount, root = "/", true // another drive there keeps its name
		}
		seen[f[0]] = true
		out = append(out, Disk{mount, number(f[2]), number(f[1]), number(f[3])})
	}
	return out
}

// ── Program catalog ──

// CatalogFile: a catalog on the PC. Remote is the source of a Flatpak catalog or the file
// name of one of Debian or Ubuntu.
type CatalogFile struct {
	Remote, Sum string
	Apt         bool
}

var sumRe = regexp.MustCompile(`^[0-9a-f]{64}$`)

const (
	catalogDir = `/var/lib/flatpak/appstream/%/"$(uname -m)"/active`
	aptLists   = "/var/lib/apt/lists/"
	aptCatalog = "_dep11_Components-"
)

func inCatalog(remote string) string { return strings.Replace(catalogDir, "%", remote, 1) }

// Catalogs lists the catalogs with their checksums.
func (p PC) Catalogs(ctx context.Context) ([]CatalogFile, error) {
	out, err := p.run(ctx, `for f in `+inCatalog("*")+`/appstream.xml.gz; do
  [ -r "$f" ] || continue
  r=${f#/var/lib/flatpak/appstream/}
  echo "flatpak ${r%%/*} $(sha256sum < "$f" | cut -d' ' -f1)"
done
for f in `+aptLists+`*`+aptCatalog+`*.yml.gz; do
  [ -r "$f" ] && [ "$(stat -c %s "$f")" -gt 600 ] || continue # smaller ones are empty
  echo "apt ${f##*/} $(sha256sum < "$f" | cut -d' ' -f1)"
done`)
	if err != nil {
		return nil, err
	}
	var files []CatalogFile
	for l := range strings.Lines(out) {
		if f := strings.Fields(l); len(f) == 3 && SafeName.MatchString(f[1]) && sumRe.MatchString(f[2]) {
			files = append(files, CatalogFile{f[1], f[2], f[0] == "apt"})
		}
	}
	return files, nil
}

// Catalog returns the compressed catalog.
func (p PC) Catalog(ctx context.Context, f CatalogFile) (string, error) {
	if !SafeName.MatchString(f.Remote) {
		return "", errors.New(i18n.T("invalid program name"))
	}
	if f.Apt {
		return p.run(ctx, "cat "+aptLists+f.Remote)
	}
	return p.run(ctx, "cat "+inCatalog(f.Remote)+"/appstream.xml.gz")
}

// Icons returns all small icons of a catalog as a tar archive ("" = there are none).
func (p PC) Icons(ctx context.Context, f CatalogFile) (string, error) {
	if !SafeName.MatchString(f.Remote) {
		return "", errors.New(i18n.T("invalid program name"))
	}
	if f.Apt {
		list, _, _ := strings.Cut(f.Remote, aptCatalog)
		return p.run(ctx, "f="+aptLists+list+"_dep11_icons-64x64.tar.gz; [ ! -r $f ] || cat $f")
	}
	return p.run(ctx, "cd "+inCatalog(f.Remote)+"/icons/64x64 && tar -chf - .")
}
