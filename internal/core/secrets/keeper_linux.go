//go:build linux

package secrets

import (
	"errors"
	"fmt"
	"strings"

	"github.com/godbus/dbus/v5"
)

const (
	ssService           = "org.freedesktop.secrets"
	ssServicePath       = dbus.ObjectPath("/org/freedesktop/secrets")
	ssDefaultCollection = dbus.ObjectPath("/org/freedesktop/secrets/aliases/default")
	ssIfaceService      = "org.freedesktop.Secret.Service"
	ssIfaceCollection   = "org.freedesktop.Secret.Collection"
	ssIfaceItem         = "org.freedesktop.Secret.Item"
	ssIfaceSession      = "org.freedesktop.Secret.Session"
	ssGenericSchema     = "org.freedesktop.Secret.Generic"
)

type dbusSecret struct {
	Session     dbus.ObjectPath
	Parameters  []byte
	Value       []byte
	ContentType string
}

type linuxKeeper struct {
	service string
}

// SystemKeeper returns the Linux Secret Service keeper over D-Bus (pure Go),
// compatible with libsecret / keytar / mygo.Secrets.
func SystemKeeper(service string) Keeper {
	return linuxKeeper{service: service}
}

func (k linuxKeeper) connect() (*dbus.Conn, dbus.ObjectPath, error) {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return nil, "", noStore(err)
	}
	svc := conn.Object(ssService, ssServicePath)
	var out dbus.Variant
	var session dbus.ObjectPath
	call := svc.Call(ssIfaceService+".OpenSession", 0, "plain", dbus.MakeVariant(""))
	if err := call.Store(&out, &session); err != nil {
		conn.Close()
		return nil, "", wrapDBusErr(err)
	}
	return conn, session, nil
}

func closeSession(conn *dbus.Conn, session dbus.ObjectPath) {
	if session != "" && session != "/" {
		_ = conn.Object(ssService, session).Call(ssIfaceSession+".Close", 0).Err
	}
	_ = conn.Close()
}

func (k linuxKeeper) searchAttrs(key string) map[string]string {
	// Matching service + account finds items written by libsecret/mygo.Secrets
	// (which also carry xdg:schema=org.freedesktop.Secret.Generic) as well as
	// other Secret Service implementations.
	return map[string]string{
		"service": k.service,
		"account": key,
	}
}

func (k linuxKeeper) storeAttrs(key string) map[string]string {
	return map[string]string{
		"xdg:schema": ssGenericSchema,
		"service":    k.service,
		"account":    key,
	}
}

func (k linuxKeeper) Get(key string) ([]byte, error) {
	conn, session, err := k.connect()
	if err != nil {
		return nil, err
	}
	defer closeSession(conn, session)

	svc := conn.Object(ssService, ssServicePath)
	var unlocked, locked []dbus.ObjectPath
	if err := svc.Call(ssIfaceService+".SearchItems", 0, k.searchAttrs(key)).Store(&unlocked, &locked); err != nil {
		return nil, wrapDBusErr(err)
	}
	itemPath := dbus.ObjectPath("")
	if len(unlocked) > 0 {
		itemPath = unlocked[0]
	} else if len(locked) > 0 {
		var newlyUnlocked []dbus.ObjectPath
		var prompt dbus.ObjectPath
		if err := svc.Call(ssIfaceService+".Unlock", 0, []dbus.ObjectPath{locked[0]}).Store(&newlyUnlocked, &prompt); err == nil && len(newlyUnlocked) > 0 {
			itemPath = newlyUnlocked[0]
		} else {
			return nil, noStore(errors.New("secret service keyring is locked"))
		}
	}
	if itemPath == "" {
		return nil, ErrNotFound
	}
	var sec dbusSecret
	if err := conn.Object(ssService, itemPath).Call(ssIfaceItem+".GetSecret", 0, session).Store(&sec); err != nil {
		return nil, wrapDBusErr(err)
	}
	return append([]byte(nil), sec.Value...), nil
}

func (k linuxKeeper) Set(key string, value []byte) error {
	conn, session, err := k.connect()
	if err != nil {
		return err
	}
	defer closeSession(conn, session)

	svc := conn.Object(ssService, ssServicePath)
	var unlocked []dbus.ObjectPath
	var prompt dbus.ObjectPath
	_ = svc.Call(ssIfaceService+".Unlock", 0, []dbus.ObjectPath{ssDefaultCollection}).Store(&unlocked, &prompt)

	props := map[string]dbus.Variant{
		ssIfaceItem + ".Label":      dbus.MakeVariant(k.service + "/" + key),
		ssIfaceItem + ".Attributes": dbus.MakeVariant(k.storeAttrs(key)),
	}
	sec := dbusSecret{
		Session:     session,
		Parameters:  []byte{},
		Value:       value,
		ContentType: "application/octet-stream",
	}
	var item, itemPrompt dbus.ObjectPath
	col := conn.Object(ssService, ssDefaultCollection)
	if err := col.Call(ssIfaceCollection+".CreateItem", 0, props, sec, true).Store(&item, &itemPrompt); err != nil {
		return wrapDBusErr(err)
	}
	if item == "/" || item == "" {
		return noStore(errors.New("secret service requires interactive unlock"))
	}
	return nil
}

func (k linuxKeeper) Delete(key string) error {
	conn, session, err := k.connect()
	if err != nil {
		return err
	}
	defer closeSession(conn, session)

	svc := conn.Object(ssService, ssServicePath)
	var unlocked, locked []dbus.ObjectPath
	if err := svc.Call(ssIfaceService+".SearchItems", 0, k.searchAttrs(key)).Store(&unlocked, &locked); err != nil {
		return wrapDBusErr(err)
	}
	for _, p := range append(unlocked, locked...) {
		var prompt dbus.ObjectPath
		_ = conn.Object(ssService, p).Call(ssIfaceItem+".Delete", 0).Store(&prompt)
	}
	return nil
}

type noStoreError struct{ err error }

func (e noStoreError) Error() string   { return "no credential store: " + e.err.Error() }
func (e noStoreError) Unwrap() []error { return []error{errors.ErrUnsupported, e.err} }

func noStore(err error) error { return noStoreError{err} }

func wrapDBusErr(err error) error {
	if err == nil {
		return nil
	}
	var derr dbus.Error
	if errors.As(err, &derr) {
		switch {
		case derr.Name == "org.freedesktop.DBus.Error.ServiceUnknown",
			derr.Name == "org.freedesktop.DBus.Error.NameHasNoOwner",
			derr.Name == "org.freedesktop.DBus.Error.NoServer",
			derr.Name == "org.freedesktop.DBus.Error.Spawn.ExecFailed",
			derr.Name == "org.freedesktop.Secret.Error.IsLocked",
			strings.HasPrefix(derr.Name, "org.freedesktop.DBus.Error.NoReply"):
			return noStore(err)
		}
	}
	return fmt.Errorf("secret service: %w", err)
}
