package agent

import (
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
)

var steamLaunch = []byte("\x00SteamLaunch\x00AppId=")

// RunningSteamGame sucht unter procRoot (normal "/proc") nach einem Steam-Spiel des Benutzers uid.
// Steam startet jedes Spiel über seinen Hilfsprozess „reaper“ mit den Argumenten
// „SteamLaunch AppId=<Nummer>“ – daran erkennen wir das Spiel, auch bei Proton.
// hint ist die Prozessnummer vom letzten Fund: Läuft sie noch, entfällt die
// Suche über alle Prozesse. Liefert AppID und Prozessnummer (oder "", 0).
func RunningSteamGame(procRoot string, uid uint32, hint int) (string, int) {
	if hint > 0 {
		if id := gameOf(procRoot, strconv.Itoa(hint), uid); id != "" {
			return id, hint
		}
	}
	entries, err := os.ReadDir(procRoot)
	if err != nil {
		return "", 0
	}
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue // keine Prozessnummer
		}
		if id := gameOf(procRoot, e.Name(), uid); id != "" {
			return id, pid
		}
	}
	return "", 0
}

// gameOf prüft einen Prozess: gehört er uid und ist er ein Steam-Spielstart?
func gameOf(procRoot, pid string, uid uint32) string {
	dir := filepath.Join(procRoot, pid)
	fi, err := os.Stat(dir)
	if err != nil {
		return "" // Prozess schon beendet
	}
	if st, ok := fi.Sys().(*syscall.Stat_t); !ok || st.Uid != uid {
		return ""
	}
	cmd, err := os.ReadFile(filepath.Join(dir, "cmdline"))
	if err != nil {
		return ""
	}
	return steamAppID(cmd)
}

// steamAppID liest die AppID aus einer /proc-cmdline (Argumente durch \0 getrennt).
// Nur vor dem Trenner „--“ – danach folgen die Argumente des Spiels selbst.
func steamAppID(cmdline []byte) string {
	if end := bytes.Index(cmdline, []byte("\x00--\x00")); end >= 0 {
		cmdline = cmdline[:end+1]
	}
	i := bytes.Index(cmdline, steamLaunch)
	if i < 0 {
		return ""
	}
	id, _, _ := bytes.Cut(cmdline[i+len(steamLaunch):], []byte{0})
	if n, err := strconv.ParseUint(string(id), 10, 32); err != nil || n == 0 {
		return ""
	}
	return string(id)
}
