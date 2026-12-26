package agent

import (
	"os"
	"path/filepath"
	"strconv"
	"syscall"
	"testing"
)

// fakeProc legt einen Prozess im nachgebauten /proc an.
func fakeProc(t *testing.T, proc string, pid, parent int, exe, cmdline string) {
	t.Helper()
	dir := filepath.Join(proc, strconv.Itoa(pid))
	os.MkdirAll(dir, 0o755)
	os.Symlink(exe, filepath.Join(dir, "exe"))
	os.WriteFile(filepath.Join(dir, "cmdline"), []byte(cmdline), 0o644)
	os.WriteFile(filepath.Join(dir, "stat"), []byte(strconv.Itoa(pid)+" (x y) S "+strconv.Itoa(parent)+" 1 1\n"), 0o644)
}

func TestExecDecide(t *testing.T) {
	proc, home := t.TempDir(), t.TempDir()
	uid := uint32(os.Getuid())
	p := NewExecPolicy(proc)
	steam := filepath.Join(home, ".local/share/Steam")
	reaper := filepath.Join(steam, "ubuntu12_32/reaper")
	fakeProc(t, proc, 10, 1, "/usr/bin/bash", "bash\x00")
	fakeProc(t, proc, 20, 1, reaper, "reaper\x00SteamLaunch\x00AppId=570\x00--\x00spiel\x00")
	fakeProc(t, proc, 21, 20, filepath.Join(steam, "steamapps/common/x/spiel"), "spiel\x00")
	fakeProc(t, proc, 30, 1, reaper, "reaper\x00SteamLaunch\x00AppId=3000000000\x00--\x00x\x00")
	fakeProc(t, proc, 40, 1, filepath.Join(steam, "steamrt64/steam"), "steam\x00")

	own := filepath.Join(home, "Downloads/Spiel.AppImage")
	os.MkdirAll(filepath.Dir(own), 0o755)
	os.WriteFile(own, []byte("#!/bin/sh\necho hallo\n"), 0o755)
	inSteam := filepath.Join(steam, "steamapps/common/x/spiel")
	os.MkdirAll(filepath.Dir(inSteam), 0o755)
	os.WriteFile(inSteam, []byte("spiel"), 0o755)

	run := func(pid int, file, path string) (bool, string, string) {
		t.Helper()
		f, err := os.Open(file)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		ok, b := p.decide(pid, f, path)
		if b == nil {
			return ok, "", ""
		}
		return ok, b.Reason, b.SHA256
	}

	if ok, _, _ := run(10, own, own); !ok {
		t.Fatal("ohne Abriegeln gesperrt")
	}
	p.Set(true, uid, home, nil)
	ok, reason, sum := run(10, own, own)
	if ok || reason != reasonOwn || len(sum) != 64 {
		t.Fatalf("eigene Datei: %v %q %q", ok, reason, sum)
	}
	p.Set(true, uid, home, []string{sum})
	if ok, _, _ := run(10, own, own); !ok {
		t.Fatal("freigegebene Datei gesperrt")
	}
	os.WriteFile(own, []byte("#!/bin/sh\necho anders\n"), 0o755) // ausgetauscht
	if ok, _, _ := run(10, own, own); ok {
		t.Fatal("veränderte Datei trotz alter Freigabe erlaubt")
	}

	// vom Admin installiert (gehört root) – nur wenn als normaler Benutzer getestet
	if uid != 0 {
		if ok, _, _ := run(10, "/usr/bin/true", "/usr/bin/true"); !ok {
			t.Fatal("Systemprogramm gesperrt")
		}
		// Programmlader: allein gesperrt, direkt nach einem Programm erlaubt
		if ok, reason, _ := run(11, "/usr/bin/true", "/usr/lib64/ld-linux-x86-64.so.2"); ok || reason != reasonLoader {
			t.Fatalf("Lader allein: %v %q", ok, reason)
		}
		run(12, "/usr/bin/true", "/usr/bin/true")
		if ok, _, _ := run(12, "/usr/bin/true", "/usr/lib64/ld-linux-x86-64.so.2"); !ok {
			t.Fatal("Lader nach Programmstart gesperrt")
		}
		if ok, _, _ := run(12, "/usr/bin/true", "/usr/lib64/ld-linux-x86-64.so.2"); ok {
			t.Fatal("zweiter Lader ohne Programm erlaubt")
		}
		// Wine: nur über Steam & Co.
		if ok, reason, _ := run(10, "/usr/bin/true", "/usr/bin/wine"); ok || reason != reasonWine {
			t.Fatalf("Wine im Terminal: %v %q", ok, reason)
		}
		if ok, _, _ := run(21, "/usr/bin/true", "/usr/bin/wine"); !ok {
			t.Fatal("Wine aus Steam gesperrt")
		}
	}

	// Steam: echtes Spiel und Steam selbst ja, Nicht-Steam-Spiel und Terminal nein
	if ok, _, _ := run(21, inSteam, inSteam); !ok {
		t.Fatal("Steam-Spiel gesperrt")
	}
	if ok, _, _ := run(40, inSteam, inSteam); !ok {
		t.Fatal("Steam selbst gesperrt")
	}
	if ok, _, _ := run(30, inSteam, inSteam); ok {
		t.Fatal("Nicht-Steam-Spiel ohne Freigabe erlaubt")
	}
	if ok, _, _ := run(10, inSteam, inSteam); ok {
		t.Fatal("Programm im Steam-Ordner aus dem Terminal erlaubt")
	}
	if ok, _, _ := run(21, own, own); ok {
		t.Fatal("Steam-Spiel darf Dateien außerhalb von Steam starten")
	}
}

func TestPpidAndUnescape(t *testing.T) {
	proc := t.TempDir()
	fakeProc(t, proc, 5, 77, "/x", "")
	os.WriteFile(filepath.Join(proc, "5/stat"), []byte("5 (a) b (c)) S 77 1\n"), 0o644)
	if got := ppid(proc, 5); got != 77 {
		t.Fatalf("ppid %d", got)
	}
	if got := unescapeMount(`/run/media/mia/USB\040Stick`); got != "/run/media/mia/USB Stick" {
		t.Fatalf("%q", got)
	}
}

func TestIsChild(t *testing.T) {
	proc := t.TempDir()
	subuid := filepath.Join(t.TempDir(), "subuid")
	os.WriteFile(subuid, []byte("papa:100000:65536\nmia:165536:65536\n"), 0o644)
	if r := subIDs(subuid, "mia", 1001); len(r) != 1 || r[0] != [2]uint32{165536, 65536} {
		t.Fatalf("subuid: %v", r)
	}
	p := NewExecPolicy(proc)
	p.uid, p.subuids = 1001, subIDs(subuid, "mia", 1001)
	write := func(pid, uid, login string) {
		os.MkdirAll(filepath.Join(proc, pid), 0o755)
		os.WriteFile(filepath.Join(proc, pid, "status"), []byte("Uid:\t"+uid+"\t"+uid+"\t"+uid+"\t"+uid+"\n"), 0o644)
		os.WriteFile(filepath.Join(proc, pid, "loginuid"), []byte(login), 0o644)
	}
	write("1", "1001", "1001")         // Kind
	write("2", "170000", "4294967295") // Container-Konto des Kindes
	write("3", "0", "1001")            // root-Programm aus der Sitzung des Kindes
	write("4", "1000", "1000")         // Eltern-Konto
	write("5", "120000", "4294967295") // Container-Konto von papa
	for pid, want := range map[int]bool{1: true, 2: true, 3: true, 4: false, 5: false} {
		if got := p.isChild(pid); got != want {
			t.Errorf("Prozess %d: %v, erwartet %v", pid, got, want)
		}
	}
}

func TestLoaderIDAndRemovable(t *testing.T) {
	want, err := os.Stat("/lib64/ld-linux-x86-64.so.2")
	if err != nil {
		t.Skip("kein x86-64-Lader")
	}
	st := want.Sys().(*syscall.Stat_t)
	if got := loaderID("/proc", os.Getpid(), "/lib64/ld-linux-x86-64.so.2"); got != [2]uint64{uint64(st.Dev), st.Ino} {
		t.Fatalf("Lader %v, erwartet %d/%d", got, st.Dev, st.Ino)
	}
	if uid := uint32(os.Getuid()); uid != 0 {
		p := NewExecPolicy(t.TempDir())
		p.Set(true, uid, t.TempDir(), nil)
		f, _ := os.Open("/usr/bin/true") // gehört root – aber angeblich vom USB-Stick
		defer f.Close()
		if ok, b := p.decide(10, f, "/run/media/mia/STICK/spiel"); ok || b == nil {
			t.Fatal("root-Datei auf USB-Stick erlaubt")
		}
	}
}
