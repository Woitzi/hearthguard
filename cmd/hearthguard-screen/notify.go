package main

import "github.com/godbus/dbus/v5"

// notify also says it with a notification of the desktop: GNOME hides other windows while its
// overview is open, but not those. close takes it away again. Without such a service nothing
// happens, the window is what counts.
func notify(text string) (close func()) {
	c, err := dbus.ConnectSessionBus()
	if err != nil {
		return func() {}
	}
	o := c.Object("org.freedesktop.Notifications", "/org/freedesktop/Notifications")
	var id uint32
	hints := map[string]dbus.Variant{"urgency": dbus.MakeVariant(byte(2))} // stays until it is taken away
	if err := o.Call("org.freedesktop.Notifications.Notify", 0, "Hearthguard", uint32(0), "", "Hearthguard", text, []string{}, hints, int32(0)).Store(&id); err != nil {
		c.Close()
		return func() {}
	}
	return func() {
		o.Call("org.freedesktop.Notifications.CloseNotification", 0, id)
		c.Close()
	}
}
