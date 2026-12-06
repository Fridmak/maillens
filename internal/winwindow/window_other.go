//go:build !windows

package winwindow

// Enumerate returns no windows outside Windows: the MailLens app-mode window
// and the Win32 API that identifies it exist only there.
func Enumerate() ([]Info, error) { return nil, nil }

// Activate reports Gone outside Windows because no window can be raised.
func Activate(Info) Result { return Gone }

// Flash does nothing outside Windows.
func Flash(Info) {}
