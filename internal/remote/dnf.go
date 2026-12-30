package remote

import "strings"

// Packages of Fedora and its relatives (dnf 4 and 5). Looking needs no root.

// dnfChosen prints what somebody installed on purpose; works without the internet. Groups
// and packages of the installation image have other reasons.
const dnfChosen = `if list=$(timeout 30 dnf -q --disablerepo="*" repoquery --userinstalled --qf "%{reason}	%{name}	%{summary}\n" 2>/dev/null); then
  printf '%s\n' "$list" | sed -n 's/^[Uu]ser	//p'
else echo @@chosenfailed; fi`

// dnfAll puts the names and summaries of all packages into $all. The list is kept for some
// hours, as people search while typing; the lock makes the next search wait for it instead of
// fetching it as well.
const dnfAll = `d=${XDG_CACHE_HOME:-$HOME/.cache}/hearthguard; f=$d/packages
if mkdir -p "$d" && touch "$d/lock"; then exec 9>"$d/lock"; flock -w 60 9; fi 2>/dev/null
if [ -n "$(find "$f" -mmin -360 2>/dev/null)" ] && [ ! /etc/yum.repos.d -nt "$f" ]; then all=$(cat "$f")
elif all=$(dnf -q --setopt="*.skip_if_unavailable=0" repoquery --qf "%{name}	%{summary}\n" 2>/dev/null) && [ -n "$all" ]; then
  { printf '%s\n' "$all" > "$f.new" && mv -f "$f.new" "$f"; } 2>/dev/null
else # a source does not answer: the others will do, but that list is not kept
  all=$(dnf -q repoquery --qf "%{name}	%{summary}\n") || exit 1
fi
exec 9>&-
`

// dnfSearch prints the packages whose name or summary contains every word. "dnf search"
// would also find those that contain only one of them. $inst are the installed ones, which
// may be in no source.
func dnfSearch(words []string) string {
	s := dnfAll + `{ printf '%s\n' "$all"; printf '%s\n' "$inst"; }`
	for _, w := range words {
		s += " | grep -iF -e " + Quote(w)
	}
	return s
}

func parseDnfList(out string, installed map[string]bool) []Package {
	var list []Package
	seen := map[string]bool{} // several versions and architectures
	for l := range strings.Lines(out) {
		name, summary, _ := strings.Cut(strings.TrimSpace(l), "\t")
		if PackageName.MatchString(name) && !seen[name] {
			seen[name] = true
			list = append(list, Package{name, summary, installed[name]})
		}
	}
	return list
}

const dnfRecord = "@@record "

// dnfDetails prints them for every architecture; parseDnfDetails reads the first. rpm knows
// installed packages that are in no source.
func dnfDetails(name string) string {
	return "out=$(dnf -q repoquery --latest-limit=1 --qf '" + dnfRecord + "%{version}-%{release}\n%{description}\n' " + name + ` 2>/dev/null)
[ -n "$out" ] || out=$(rpm -q --qf '` + dnfRecord + `%{VERSION}-%{RELEASE}\n%{DESCRIPTION}\n' ` + name + `) || out=
printf '%s\n' "$out"`
}

func parseDnfDetails(out string) (version, description string) {
	_, out, _ = strings.Cut(out, dnfRecord)
	out, _, _ = strings.Cut(out, dnfRecord)
	version, out, _ = strings.Cut(out, "\n")
	// the same rules for paragraphs and lists as in the format of apt
	var s strings.Builder
	s.WriteString("Description:\n")
	for l := range strings.Lines(strings.TrimSpace(out)) {
		if l = strings.TrimSpace(l); l == "" {
			l = "."
		}
		s.WriteString(" " + l + "\n")
	}
	_, description = parsePackage(s.String())
	return strings.TrimSpace(version), description
}

// knownRPM checks $3 of the updater: dnf would take an unknown name for something that a
// package provides.
const knownRPM = `dnf -q --refresh repoquery --qf "%{name}\n" "$3" | grep -qxF -e "$3" || { echo "$3: unknown package" >&2; exit 1; }`

// dnfRemoveCheck stops if other packages need this one: they would vanish as well.
func dnfRemoveCheck(name string) string {
	return `out=$(LC_ALL=C rpm -e --test --allmatches ` + name + ` 2>&1) || {
  others=$(printf '%s\n' "$out" | sed -n 's/.* is needed by (installed) //p' | sed 's/-[^-]*-[^-]*$//' | sort -u | head -n 10 | tr '\n' ' ')
  if [ -n "$others" ]; then echo ` + Quote(neededByOthers()) + ` "$others" >&2; else printf '%s\n' "$out" >&2; fi
  exit 1
}
`
}

// dnfRemove leaves the packages alone that nothing needs any more, as apt does.
const dnfRemove = "dnf -y --setopt=clean_requirements_on_remove=False remove "
