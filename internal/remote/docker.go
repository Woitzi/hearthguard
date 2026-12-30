package remote

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Woitzi/hearthguard/internal/i18n"
)

// The containers of a PC with Docker. They are often described in a file of Docker Compose;
// only then it is known how to make one again with a newer image.

// Container is a program in Docker.
type Container struct {
	ID, Name, Image string
	ImageID         string
	State           string // running, exited, created, paused, restarting, dead
	Health          string // healthy, unhealthy, starting or ""
	Started, Ended  time.Time
	ExitCode        int
	Project         string // of Docker Compose, "" = started by hand
	Service         string // its name there
	Dir, Files      string // where the project lies
	Network         string // "container:ID": it uses the network of that one
	NoStorage       bool   // no volume and no folder: what it saves is lost with the container
	Digests         []string
	Compose         bool // it can be made again from its Compose file
	Renewable       bool // the same, and it is running: only then it is updated
	Newer           bool // there is a newer image, see registry.go
}

func (c Container) Running() bool { return c.State == "running" || c.State == "restarting" }

// ErrNoDocker: it is installed but does not answer.
var ErrNoDocker = errors.New(i18n.T("Docker is not running on this PC. It can be started under \"Services\"."))

// ErrComposeChanged: applying the Compose file would change more than the image.
var ErrComposeChanged = errors.New(i18n.T("The Compose file no longer matches the running container: it was changed, or it uses settings that only apply to a certain account."))

// dockerFields: only what is needed. The rest of what Docker tells contains passwords.
var dockerFields = []string{".Id", ".Name", ".Config.Image", ".Image", ".State.Status", ".State.Health", ".State.StartedAt", ".State.FinishedAt", ".State.ExitCode",
	label("project"), label("service"), label("project.working_dir"), label("project.config_files"), ".HostConfig.NetworkMode", "(len .Mounts)"}

func label(name string) string { return `(index .Config.Labels "com.docker.compose.` + name + `")` }

func dockerFormat() string {
	var f []string
	for _, x := range dockerFields {
		if strings.Contains(x, "Health") {
			// not every version of Docker has this field; asked for like this, it may be missing
			f = append(f, `{{with index .State "Health"}}{{json .Status}}{{else}}""{{end}}`)
		} else {
			f = append(f, "{{json "+x+"}}")
		}
	}
	return "[" + strings.Join(f, ",") + "]"
}

// DockerPackages: the names of the engine, the last one from Docker itself.
var DockerPackages = []string{"moby-engine", "docker.io", "docker-ce"}

// InstallDocker installs Docker with Compose from the sources of the distribution and
// starts it, now and with every start of the PC.
func (p PC) InstallDocker(ctx context.Context, password string) error {
	_, err := p.rootScript(ctx, password, detect+`as_root() { "$@"; }
no() { echo "@dock-$1" >&2; exit 1; }
own="docker-ce docker-ce-cli containerd.io docker-compose-plugin" # from Docker itself
# a unit that was masked when Docker was removed does not count
if [ "$(systemctl show -p LoadState --value docker.service)" != loaded ]; then
  [ ! -e /snap/bin/docker ] && [ ! -S /run/docker.sock ] || no there
  case $pm in
  dnf)
    have=$(dnf -q --refresh repoquery --qf "%{name}\n" moby-engine docker-ce) || exit 1
    # without weak dependencies: one of them would keep Docker from being removed again
    case $have in
    *moby-engine*) set -- moby-engine docker-cli docker-compose docker-buildx ;;
    *docker-ce*) set -- $own ;;
    *) no source ;;
    esac
    ( `+job("dnf -y --setopt=install_weak_deps=False install $*")+` ) || exit 1 ;;
  apt)
    `+apt+`update >/dev/null 2>&1
    has() { apt-cache policy "$1" | grep -q 'Candidate: [0-9]'; }
    if has docker-ce; then set -- $own
    elif has docker.io; then
      set -- docker.io
      for x in docker-cli docker-compose-v2; do if has $x; then set -- "$@" $x; fi; done
      case $* in *compose*) ;; *) if has docker-compose; then set -- "$@" docker-compose; fi ;; esac
    else no source; fi
    ( `+job("env DEBIAN_FRONTEND=noninteractive "+apt+"--no-remove install $*")+` ) || exit 1 ;;
  *) no system ;;
  esac
fi
systemctl unmask docker.service docker.socket containerd.service >/dev/null 2>&1
systemctl enable --now docker.service || exit 1
timeout 20 docker version --format '{{.Server.Version}}' >/dev/null 2>&1 || no off`)
	return dockerError(err)
}

const dockerCommon = `PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin:/snap/bin; export PATH
no() { echo "@dock-$1" >&2; exit 1; }
timeout 20 docker version --format '{{.Server.Version}}' >/dev/null 2>&1 || no off
if docker compose version >/dev/null 2>&1; then tool='docker compose'
elif command -v docker-compose >/dev/null; then tool=docker-compose
else tool=; fi
# all files of a project have to be there, FILES are separated by commas
files() { # DIR FILES
  [ -n "$1" ] && [ -n "$2" ] && cd "$1" 2>/dev/null || return 1
  IFS=,; set -f; for f in $2; do [ -f "$f" ] || { unset IFS; return 1; }; done; unset IFS
}
`

// Containers lists the containers, sorted by project and name.
func (p PC) Containers(ctx context.Context, password string) ([]Container, error) {
	out, err := p.rootScript(ctx, password, dockerCommon+`echo @@containers
ids=$(docker ps -aq) || no off
[ -z "$ids" ] || docker inspect -f "$1" $ids 2>/dev/null
[ -z "$ids" ] || echo @@some
echo @@images
[ -z "$ids" ] || docker inspect -f '{{.Image}}' $ids 2>/dev/null | sort -u | xargs docker image inspect -f '[{{json .Id}},{{json .RepoDigests}}]' 2>/dev/null
echo @@projects
[ -z "$tool" ] || docker ps -a --format '{{.Label "com.docker.compose.project.working_dir"}}	{{.Label "com.docker.compose.project.config_files"}}' | sort -u | while IFS='	' read -r dir list; do
  (files "$dir" "$list") && printf '%s\t%s\n' "$dir" "$list"
done
echo @@end`, dockerFormat())
	if err != nil {
		return nil, dockerError(err)
	}
	s, err := complete(out)
	if err != nil {
		return nil, err
	}
	list := parseContainers(s)
	if _, some := s["some"]; some && len(list) == 0 {
		return nil, errors.New(i18n.T("the PC answered incompletely"))
	}
	return list, nil
}

func parseContainers(s map[string]string) (list []Container) {
	digests := map[string][]string{}
	for l := range strings.Lines(s["images"]) {
		var id string
		var names []string
		if json.Unmarshal([]byte(l), &[]any{&id, &names}) == nil {
			digests[id] = names
		}
	}
	projects := strings.Split(s["projects"], "\n")
	count := map[string]int{}
	for l := range strings.Lines(s["containers"]) {
		var c Container
		mounts := 0
		if json.Unmarshal([]byte(l), &[]any{&c.ID, &c.Name, &c.Image, &c.ImageID, &c.State, &c.Health, &c.Started, &c.Ended, &c.ExitCode,
			&c.Project, &c.Service, &c.Dir, &c.Files, &c.Network, &mounts}) != nil || !containerID.MatchString(c.ID) {
			continue
		}
		c.Name = strings.TrimPrefix(c.Name, "/")
		c.Digests = digests[c.ImageID]
		c.NoStorage = mounts == 0
		// one without a digest was built on the PC itself
		c.Compose = c.Service != "" && len(c.Digests) > 0 && slices.Contains(projects, c.Dir+"\t"+c.Files)
		count[c.Project+"\t"+c.Service]++
		list = append(list, c)
	}
	for i, c := range list { // several of the same kind: Compose might change their number
		list[i].Compose = c.Compose && count[c.Project+"\t"+c.Service] == 1
		list[i].Renewable = list[i].Compose && c.Running()
		if owner, ok := strings.CutPrefix(c.Network, "container:"); ok { // it can also be its name
			if k := slices.IndexFunc(list, func(o Container) bool { return o.Name == owner }); k >= 0 {
				list[i].Network = "container:" + list[k].ID
			}
		}
	}
	slices.SortFunc(list, func(a, b Container) int {
		if (a.Project == "") != (b.Project == "") { // those without a project last
			return strings.Compare(b.Project, a.Project)
		}
		if n := strings.Compare(a.Project, b.Project); n != 0 {
			return n
		}
		return strings.Compare(a.Name, b.Name)
	})
	return list
}

// What can be done with containers, besides UpdateContainers.
const (
	ContainerStart   = "start"
	ContainerStop    = "stop"
	ContainerRestart = "restart"
)

var containerID = regexp.MustCompile(`^[0-9a-f]{64}$`)

func dockerError(err error) error {
	if err == nil {
		return nil
	}
	switch text := err.Error(); {
	case strings.Contains(text, "@dock-off"):
		return ErrNoDocker
	case strings.Contains(text, "@dock-source"):
		return errors.New(i18n.T("The package sources of this PC do not have Docker. On Rocky, AlmaLinux and the like, please add the source of Docker itself first (docs.docker.com/engine/install), then try again."))
	case strings.Contains(text, "@dock-there"):
		return errors.New(i18n.T("Docker or something like it is already running on this PC, for example as a snap or Podman. Two of them would get in each other's way."))
	case strings.Contains(text, "@dock-system"):
		return errors.New(i18n.T("Docker can only be installed from here on Fedora, Debian and Ubuntu."))
	case strings.Contains(text, "@dock-changed"):
		return ErrComposeChanged
	case strings.Contains(text, "@dock-files"):
		return errors.New(i18n.T("The Compose file or Docker Compose itself is missing on this PC."))
	case strings.Contains(text, "@dock-old"):
		return errors.New(i18n.T("The Docker Compose on this PC is too old for its Docker. Please install the current one there (docker-compose-plugin)."))
	case strings.Contains(text, "@dock-crashed"):
		return errors.New(i18n.T("A container starts, but does not keep running. Its log shows the reason: ") + strings.TrimSpace(text[strings.Index(text, "@dock-crashed")+len("@dock-crashed"):]))
	}
	return err
}

// Sharing returns the other containers that use the network of one of these: they lose it when
// that one starts again, and have to follow.
func Sharing(all, chosen []Container) (others []Container) {
	in := func(list []Container, id string) bool {
		return slices.ContainsFunc(list, func(c Container) bool { return "container:"+c.ID == id || c.ID == id })
	}
	for grown := true; grown; { // also those that follow the followers
		grown = false
		for _, c := range all {
			if !in(chosen, c.ID) && !in(others, c.ID) && (in(chosen, c.Network) || in(others, c.Network)) {
				others, grown = append(others, c), true
			}
		}
	}
	return others
}

// InOrder puts containers behind the one whose network they use.
func InOrder(list []Container) []Container {
	out := make([]Container, 0, len(list))
	rest := slices.Clone(list)
	for len(rest) > 0 {
		i := slices.IndexFunc(rest, func(c Container) bool {
			return !slices.ContainsFunc(rest, func(o Container) bool { return c.Network == "container:"+o.ID })
		})
		i = max(i, 0) // a circle cannot really exist
		out, rest = append(out, rest[i]), slices.Delete(rest, i, i+1)
	}
	return out
}

// ChangeContainers starts, stops or restarts containers, in this order.
func (p PC) ChangeContainers(ctx context.Context, password, what string, list []Container) error {
	if !slices.Contains([]string{ContainerStart, ContainerStop, ContainerRestart}, what) {
		return errors.New(what)
	}
	args := []string{what}
	for _, c := range list {
		if !containerID.MatchString(c.ID) {
			return errors.New(c.ID)
		}
		args = append(args, c.ID)
	}
	if len(args) == 1 {
		return nil
	}
	_, err := p.rootScript(ctx, password, dockerCommon+`what=$1; shift; rc=0
for c; do docker "$what" "$c" >/dev/null || rc=1; done
[ $rc = 0 ] || exit 1
[ "$what" = stop ] && exit
`+dockerAlive, args...)
	return dockerError(err)
}

// dockerAlive: do the containers in the arguments still run after a moment?
const dockerAlive = `sleep 4 # many programs only give up after a moment
bad=
for c; do case $(docker inspect -f '{{.State.Status}}/{{.State.ExitCode}}' "$c") in running/*|exited/0) ;; *) bad="$bad $(docker inspect -f '{{.Name}}' "$c" | cut -c2-)" ;; esac; done
[ -z "$bad" ] || no "crashed$bad"
`

// UpdateContainers fetches the newest images for containers of one project and makes them
// again from its Compose file. Their data stays, and so do the old images. sharing are those
// that use the network of one of them. force: even if the file says something else than what
// is running.
func (p PC) UpdateContainers(ctx context.Context, password string, list, sharing []Container, force bool) error {
	if len(list) == 0 {
		return nil
	}
	first := list[0]
	var alone, idle []Container // the others follow once these have their new network
	sharing = slices.DeleteFunc(slices.Clone(sharing), func(c Container) bool {
		if !c.Running() {
			idle = append(idle, c)
		}
		return !c.Running()
	})
	for _, c := range list {
		if slices.ContainsFunc(list, func(o Container) bool { return c.Network == "container:"+o.ID }) {
			sharing = append(sharing, c)
		} else {
			alone = append(alone, c)
		}
	}
	names := func(list []Container) (string, error) {
		var out []string
		for _, c := range list {
			if c.Project != first.Project || c.Dir != first.Dir || c.Files != first.Files || !composeName.MatchString(c.Service) {
				return "", dockerError(errors.New("@dock-files"))
			}
			out = append(out, c.Service)
		}
		return strings.Join(out, " "), nil
	}
	pull, err := names(list)
	if err != nil {
		return err
	}
	services, err := names(alone)
	if err != nil {
		return err
	}
	others, err := names(sharing)
	if err != nil {
		return err
	}
	stopped, err := names(idle)
	if err != nil {
		return err
	}
	check := "check"
	if force {
		check = ""
	}
	_, err = p.rootScript(ctx, password, dockerCommon+dockerUpdate, first.Project, first.Dir, first.Files, pull, services, others, stopped, check)
	return dockerError(err)
}

var composeName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// The files may mean the home folder of whoever wrote them (~, $HOME), so Compose gets that
// one. If something still differs, e.g. because of a variable, the checksum shows it: the data
// could otherwise end up in new, empty folders. HOME is only meant for the text of the files:
// nothing from there may run as root, neither plugins of Docker nor modules of Python
// nor commands from the settings of git, which Compose starts for files from elsewhere.
const dockerUpdate = `project=$1 dir=$2 list=$3 pull=$4 services=$5 others=$6 stopped=$7 check=$8
[ -n "$tool" ] && files "$dir" "$list" || no files
if [ "$tool" = docker-compose ] && docker-compose version --short | grep -q '^v\{0,1\}1\.'; then
  v=$(docker version --format '{{.Server.Version}}'); [ "${v%%.*}" -lt 25 ] || no old
fi
owner=$(stat -c %U "${list%%,*}"); home=$(getent passwd "$owner" | cut -d: -f6)
compose() (
  IFS=,; set -f; n=$list; set --; for f in $n; do set -- "$@" -f "$f"; done; unset IFS
  HOME=${home:-/root} DOCKER_CONFIG=/root/.docker PYTHONNOUSERSITE=1 \
    COMPOSE_EXPERIMENTAL_GIT_REMOTE=false COMPOSE_EXPERIMENTAL_OCI_REMOTE=false GIT_CONFIG_GLOBAL=/dev/null GIT_ALLOW_PROTOCOL=https $tool -p "$project" "$@" $more </dev/null
)
of() { docker ps -aq --no-trunc --filter "label=com.docker.compose.project=$project" --filter "label=com.docker.compose.service=$1"; }
# Compose 2 only knows the services of active profiles there, version 1 only those it is asked for.
sum() { more="config --hash=*"; [ "$tool" = "docker compose" ] || more="config --hash=$1"; (export COMPOSE_PROFILES='*'; compose) 2>/dev/null | awk -v s="$1" '$1 == s { print $2 }'; }
if [ -n "$check" ]; then
  for s in $services $others $stopped; do
    is=$(docker inspect -f '{{index .Config.Labels "com.docker.compose.config-hash"}} {{.HostConfig.NetworkMode}}' $(of "$s")) || no changed
    want=$(sum "$s")
    if [ "$want" != "${is%% *}" ]; then # with a shared network, the ID of the other container is in the checksum
      case $is in *' container:'*) ;; *) no changed ;; esac
      extra=$(mktemp) && printf '{"services":{"%s":{"network_mode":"%s"}}}' "$s" "${is#* }" > "$extra" || exit 1
      want=$(list=$list,$extra; sum "$s"); rm -f "$extra"
    fi
    [ -n "$want" ] && [ "$want" = "${is%% *}" ] || no changed
  done
fi
# What fails is told at the end: the others may already have lost their network by then.
bad=
run() { more=$1; out=$(compose 2>&1) || { bad=$(printf '%s\n%s\n' "$bad" "$out" | tail -n 12); return 1; }; }
fresh= lost= own=
for s in $pull; do
  before=$bad
  if run "pull $s"; then fresh="$fresh $s"; continue; fi
  lost="$lost $s"; all=$bad
  # one that can be built was probably built here: nothing to fetch, and no reason to complain
  if run "pull --ignore-buildable $s"; then own=$all bad=$before; else bad=$all; fi
done
[ -n "$fresh" ] || { printf '%s\n' "${bad:-$own}" >&2; exit 1; }
for s in $lost; do services=$(printf '%s\n' $services | grep -vxF -- "$s"); done
[ -z "$services" ] || run "up -d --no-deps --no-build $services"
[ -z "$others" ] || run "up -d --no-deps --no-build --force-recreate $others"
[ -z "$stopped" ] || run "up --no-start --no-deps --no-build --force-recreate $stopped"
[ -z "$bad" ] || { printf '%s\n' "$bad" >&2; exit 1; }
set --; for s in $services $others; do set -- "$@" $(of "$s"); done
` + dockerAlive

// ContainerLog returns the last lines a container has written.
func (p PC) ContainerLog(ctx context.Context, password, id string) (string, error) {
	if !containerID.MatchString(id) {
		return "", errors.New(id)
	}
	out, err := p.rootScript(ctx, password, dockerCommon+`docker logs --tail 300 "$1" 2>&1`, id)
	return out, dockerError(err)
}
