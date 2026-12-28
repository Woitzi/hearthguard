package remote

import "testing"

func TestProgress(t *testing.T) {
	p := NewProgress(2)
	for _, x := range []struct {
		line    string
		show    bool
		percent int
		item    string
	}{
		{"@@step 1 2 system", false, -1, ""},
		{"Reading package lists...", true, -1, ""},
		{"dlstatus:3:50.0000:Retrieving file 3 of 6", false, 12, "Retrieving file 3 of 6"},
		{"pmstatus:libc6:amd64:50.0000:Unpacking libc6:amd64 (amd64)", false, 37, "Unpacking libc6:amd64 (amd64)"},
		{"pmstatus:nano:100.0000:Installed nano (amd64)", false, 50, "Installed nano (amd64)"},
		{"Installing new version of config file /etc/x ...", true, 50, "Installed nano (amd64)"},
		{"(Reading database ... 55%", false, 50, "Installed nano (amd64)"},
		{"@@step 2 2 flatpak", false, -1, ""},
		{"Updating app/org.x.One/x86_64/stable", true, 50, "org.x.One"},
		{"Updating runtime/org.x.Two/x86_64/stable", true, 75, "org.x.Two"},
		{"@@step 1 1 system", false, -1, ""},
		{"[3/12] Fetching ostree chunk abc (5 MB)...done", true, 12, "Fetching ostree chunk abc (5 MB)...done"},
		{"[12/12] libgcc-0:15.2.1       100% |   6.0   B/s |  11.0   B |  00m02s", true, 50, "libgcc-0:15.2.1"},
		{"[ 10/20] Removing x", true, 75, "Removing x"},
	} {
		if show := p.Line(x.line); show != x.show || p.Percent != x.percent || p.Item != x.item {
			t.Errorf("%q: %v %+v", x.line, show, p)
		}
	}
}
