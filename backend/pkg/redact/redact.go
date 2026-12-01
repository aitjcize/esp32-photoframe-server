// Package redact keeps secrets carried in request URLs out of error messages.
package redact

import (
	"errors"
	"net/url"
)

// URLError strips the query string and any user info from the URL a
// *url.Error names. net/http errors for a failed request (DNS, refused
// connection, a TLS error) quote the full URL, which for some APIs carries a
// password, key or session ID, and such errors end up in API responses,
// sync status and logs. Other errors are returned unchanged.
func URLError(err error) error {
	var ue *url.Error
	if !errors.As(err, &ue) {
		return err
	}
	clean := ue.URL
	if u, perr := url.Parse(ue.URL); perr == nil {
		u.RawQuery = ""
		u.ForceQuery = false
		u.User = nil
		u.Fragment = ""
		clean = u.String()
	} else {
		clean = "(URL withheld)"
	}
	return &url.Error{Op: ue.Op, URL: clean, Err: ue.Err}
}
