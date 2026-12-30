package catalog

import (
	"github.com/Woitzi/hearthguard/internal/i18n"
	"github.com/Woitzi/hearthguard/internal/remote"
)

// A small selection for PCs without a program catalog, usually servers: useful things that
// do no harm once they are installed. Firewalls are missing on purpose, as some lock out SSH
// on an unusual port right away; so is Fail2ban, which brings firewalld along on Fedora.

const serverCategory = "X-Hearthguard-Server"

// DockerID is the program that needs more than one package, see remote.InstallDocker.
const DockerID = "docker-engine"

// serverApp: packages are its names in the distributions, the first that exists counts.
type serverApp struct {
	name, summary string
	packages      []string
}

func serverApps() []serverApp {
	service := " " + i18n.T("Start it under \"Services\" afterwards.")
	return []serverApp{
		{"Caddy", i18n.T("Web server that gets its HTTPS certificates by itself.") + service, []string{"caddy"}},
		{"nginx", i18n.T("Widespread web server, also passes requests on to other programs.") + service, []string{"nginx"}},
		{"Apache", i18n.T("The classic among web servers.") + service, []string{"httpd", "apache2"}},
		{"MariaDB", i18n.T("Database that many web applications need, compatible with MySQL.") + service, []string{"mariadb-server"}},
		{"PostgreSQL", i18n.T("Powerful database. On Fedora it has to be prepared once in the console: postgresql-setup --initdb"), []string{"postgresql-server", "postgresql"}},
		{"Podman", i18n.T("Runs containers like Docker, but without a service in the background."), []string{"podman"}},
		{"Cockpit", i18n.T("Shows and manages the server in the browser, on port 9090.") + service, []string{"cockpit"}},
		{"restic", i18n.T("Encrypted backups to other servers or the cloud."), []string{"restic"}},
		{"BorgBackup", i18n.T("Encrypted backups that take little space."), []string{"borgbackup"}},
		{"htop", i18n.T("Shows in the console which processes need how much."), []string{"htop"}},
		{"btop", i18n.T("Load, network and processes as graphs in the console."), []string{"btop"}},
		{"ncdu", i18n.T("Finds out in the console what takes up storage."), []string{"ncdu"}},
		{"Midnight Commander", i18n.T("File manager for the console."), []string{"mc"}},
		{"tmux", i18n.T("Keeps the console running when the connection ends."), []string{"tmux"}},
		{"Git", i18n.T("Fetches and manages source code."), []string{"git"}},
	}
}

// ServerPackages are all names of the selection, for remote.Available.
func ServerPackages() (names []string) {
	for _, a := range serverApps() {
		names = append(names, a.packages...)
	}
	return names
}

// ServerApps is the selection as far as the PC can install it.
func ServerApps(available map[string]bool) (apps []App) {
	for _, a := range serverApps() {
		for _, p := range a.packages {
			if available[p] {
				apps = append(apps, App{ID: p, Package: p, Name: a.name, Summary: a.summary, Keywords: p, Categories: []string{serverCategory}, Age: -1})
				break
			}
		}
	}
	return apps
}

// Docker as a program, among the selection for servers or, if the PC has a catalog, in there.
// Once it is there, it is an ordinary package that can be removed.
func Docker(packages map[string]bool, browse bool) App {
	category := serverCategory
	if browse {
		category = "Development"
	}
	a := App{ID: DockerID, Name: "Docker", Categories: []string{category}, Keywords: "container compose moby", Age: -1,
		Summary:     i18n.T("Runs finished server programs as containers, with Docker Compose."),
		Description: i18n.T("Docker is started right away and with every start of the PC. After that the PC has a page \"Docker\".\n\nPlease note: ports that a container opens can often be reached from the internet even if a firewall on the PC blocks them. Whoever controls Docker has full rights on the PC.")}
	for _, p := range remote.DockerPackages {
		if packages[p] {
			a.Package = p
		}
	}
	return a
}
