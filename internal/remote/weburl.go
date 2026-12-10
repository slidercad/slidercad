package remote

import (
	"errors"
	"net/url"
	"strings"
)

// ErrUnsafeURL reports a link SliderCAD will not hand to a browser.
var ErrUnsafeURL = errors.New("not a plain https://github.com link")

// StrictGitHubURL accepts only a plain HTTPS github.com page link, in a form a
// browser cannot reinterpret as somewhere else: no userinfo, port, query,
// fragment, percent-encoding, backslash, whitespace, or "." / ".." segment. It
// returns the link unchanged; callers then check its path against what they
// allow. Every GitHub link SliderCAD shows or opens goes through here.
func StrictGitHubURL(raw string) (string, error) {
	if raw == "" || strings.ContainsAny(raw, "\\%\r\n\t ") {
		return "", ErrUnsafeURL
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host != "github.com" || u.User != nil ||
		u.Opaque != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" ||
		!strings.HasPrefix(u.Path, "/") || u.String() != raw {
		return "", ErrUnsafeURL
	}
	for _, seg := range strings.Split(u.Path, "/")[1:] {
		if seg == "." || seg == ".." {
			return "", ErrUnsafeURL
		}
	}
	return raw, nil
}
