module github.com/Woitzi/hearthguard/desktop

go 1.27.5

require (
	github.com/Woitzi/hearthguard v0.0.0
	github.com/godbus/dbus/v5 v5.2.4
	github.com/mappu/miqt v0.15.0
)

require (
	go.yaml.in/yaml/v3 v3.0.6 // indirect
	golang.org/x/sys v0.51.0 // indirect
)

replace github.com/Woitzi/hearthguard => ../
