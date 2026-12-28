package remote

import (
	"context"
	"errors"
	"regexp"
	"strings"

	"github.com/Woitzi/hearthguard/internal/i18n"
)

// Packages of Debian and Ubuntu beyond the program catalog, which only knows programs with
// a description for software centers: command-line tools, servers and the like.

// Package of Debian or Ubuntu.
type Package struct {
	Name, Summary string
	Installed     bool
}

// neededPackages: without them the PC might no longer start or be reachable, and nobody
// could undo that from here. Often no other package depends on them.
var neededPackages = regexp.MustCompile(`^(openssh-server|sudo(-rs)?` +
	`|network-manager|ifupdown(-ng|2)?|netplan\.io|connman|isc-dhcp-client|dhcpcd(5|-base)?|udhcpc|wpasupplicant|iwd|systemd-resolved` +
	`|linux-(image|modules|generic|virtual|lowlatency|raspi|oem|firmware)(-.*)?|firmware-.*|raspi-firmware` +
	`|grub-(pc|efi|common|legacy|cloud|ieee1275|xen|coreboot)(-.*)?|grub2-common|shim-.*|systemd-boot(-.*)?|refind|extlinux|syslinux` +
	`|initramfs-tools(-.*)?|dracut(-.*)?|cryptsetup(-.*)?|lvm2|mdadm|btrfs-progs|zfs-(initramfs|dracut|dkms)|zfsutils-linux)$`)

// aptCache asks for descriptions in the language of the app, where the PC has them.
func aptCache() string {
	languages := "en"
	if l := i18n.Lang(); l != "en" {
		languages = l + ",en"
	}
	return "apt-cache -o Acquire::Languages=" + languages + " "
}

const installedPackages = `dpkg-query -W -f '${db:Status-Status}\t${Package}\t${Priority}\t${binary:Summary}\n'`

// parsePackages reads the output of installedPackages. base = belongs to every system.
func parsePackages(out string, each func(p Package, base bool)) {
	for l := range strings.Lines(out) {
		if f := strings.SplitN(strings.TrimRight(l, "\n"), "\t", 4); len(f) == 4 && f[0] == "installed" {
			each(Package{f[1], f[3], true}, f[2] == "required" || f[2] == "important" || f[2] == "standard")
		}
	}
}

// SearchPackages finds packages whose name or description contains every word (none
// without apt).
func (p PC) SearchPackages(ctx context.Context, term string) ([]Package, error) {
	words := strings.Fields(term)
	if len(words) == 0 {
		return nil, nil
	}
	for i, w := range words {
		words[i] = Quote(regexp.QuoteMeta(w))
	}
	s, err := p.read(ctx, `if command -v apt-cache >/dev/null; then
  echo @@found
  `+aptCache()+`search -- `+strings.Join(words, " ")+` || exit 1
  echo @@installed
  `+installedPackages+` || exit 1
fi
echo @@end`)
	if err != nil {
		return nil, err
	}
	installed := map[string]bool{}
	parsePackages(s["installed"], func(p Package, _ bool) { installed[p.Name] = true })
	var found []Package
	for l := range strings.Lines(s["found"]) {
		name, summary, _ := strings.Cut(strings.TrimSpace(l), " - ")
		if PackageName.MatchString(name) {
			found = append(found, Package{name, summary, installed[name]})
		}
	}
	return found, nil
}

// PackageDetails returns the version and the long description of a package.
func (p PC) PackageDetails(ctx context.Context, name string) (version, description string, err error) {
	if !PackageName.MatchString(name) {
		return "", "", errors.New(i18n.T("invalid program name"))
	}
	out, err := p.run(ctx, aptCache()+"show --no-all-versions "+name)
	if err != nil {
		return "", "", err
	}
	version, description = parsePackage(out)
	return version, description, nil
}

func parsePackage(out string) (version, description string) {
	var text strings.Builder
	inside, joined := false, false // joined: the paragraph goes on
	for l := range strings.Lines(out) {
		l = strings.TrimRight(l, "\n")
		if l == "" {
			break // the next version
		}
		if !strings.HasPrefix(l, " ") {
			key, value, _ := strings.Cut(l, ":")
			if key == "Version" {
				version = strings.TrimSpace(value)
			}
			// "Description" or "Description-de"; its first line is the summary
			inside = strings.HasPrefix(key, "Description") && key != "Description-md5"
			continue
		}
		if !inside {
			continue
		}
		l = l[1:]
		trimmed := strings.TrimSpace(l)
		switch {
		case trimmed == ".":
			text.WriteString("\n\n")
			joined = false
		case strings.HasPrefix(l, " ") || strings.HasPrefix(l, "* ") || strings.HasPrefix(l, "- "): // lists keep their lines
			text.WriteString("\n" + l)
			joined = true
		default:
			if joined {
				text.WriteString(" ")
			}
			text.WriteString(trimmed)
			joined = true
		}
	}
	return version, strings.TrimSpace(text.String())
}
