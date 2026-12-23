package docscan

import (
	"slices"
	"strconv"
	"strings"

	"github.com/Project-Checky/Checky/internal/gitrepo"
)

// Scanners write the place of a file as a URI, a relative one or one on another machine. net/url refuses what some of
// them write, such as a bare "%", so the few parts that count here are read by hand.

// uri is a reference to a file. The zero value is an empty reference.
type uri struct {
	scheme, host, path string
}

// controls are the characters nobody means at the start of a URI.
var controls = func() string {
	var out strings.Builder
	for r := rune(0); r <= ' '; r++ {
		out.WriteRune(r)
	}
	return out.String()
}()

func parseURI(text string) uri {
	text = strings.TrimLeft(text, controls)
	text = strings.NewReplacer("\t", "", "\r", "", "\n", "").Replace(text)
	var u uri
	if scheme, rest, found := strings.Cut(text, ":"); found && isScheme(scheme) {
		u.scheme, text = strings.ToLower(scheme), rest
	}
	if rest, found := strings.CutPrefix(text, "//"); found {
		end := strings.IndexAny(rest, "/?#")
		if end < 0 {
			end = len(rest)
		}
		u.host, text = rest[:end], rest[end:]
	}
	if end := strings.IndexAny(text, "?#"); end >= 0 {
		text = text[:end]
	}
	u.path = text
	return u
}

func isScheme(text string) bool {
	for i, r := range text {
		letter := r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z'
		if !letter && (i == 0 || !strings.ContainsRune("0123456789+-.", r)) {
			return false
		}
	}
	return text != ""
}

// hierarchical are the schemes with paths a reference can be resolved against. Below another one, such as "urn", a
// reference stands for itself.
var hierarchical = []string{"", "file", "http", "https", "ftp", "sftp", "svn", "svn+ssh", "ws", "wss"}

// resolve returns the target of a reference that stands below u.
func (u uri) resolve(ref uri) uri {
	switch {
	case u == uri{}:
		return ref
	case ref == uri{}:
		return u
	case ref.scheme != "" && ref.scheme != u.scheme, !slices.Contains(hierarchical, u.scheme):
		return ref
	}
	ref.scheme = u.scheme
	if ref.host != "" {
		return ref
	}
	ref.host = u.host
	if ref.path == "" {
		ref.path = u.path
		return ref
	}
	segments := strings.Split(ref.path, "/")
	if !strings.HasPrefix(ref.path, "/") {
		folder := "/"
		if u.path != "" {
			folder = u.path[:strings.LastIndexByte(u.path, '/')+1]
		}
		segments = strings.Split(folder+ref.path, "/")
	}
	var path []string
	for i, segment := range segments {
		inside := i > 0 && i < len(segments)-1
		switch {
		case segment == ".", inside && segment == "":
		case segment == "..":
			path = path[:max(len(path)-1, 0)]
		default:
			path = append(path, segment)
		}
	}
	if last := segments[len(segments)-1]; last == "." || last == ".." {
		path = append(path, "")
	}
	ref.path = strings.Join(path, "/")
	if ref.path == "" || (ref.host != "" && ref.path[0] != '/') {
		ref.path = "/" + ref.path
	}
	return ref
}

// file returns the path of a file on the machine of the scan, none for a page on the web.
func (u uri) file() filePath {
	if (u.scheme != "" && u.scheme != "file") || (u.host != "" && u.host != "localhost") {
		return filePath{}
	}
	return pathOf(unescape(u.path))
}

// unescape reads "%C3%B6" as "ö" and leaves a "%" without two hex digits as it is.
func unescape(text string) string {
	if !strings.Contains(text, "%") {
		return text
	}
	var out []byte
	for i := 0; i < len(text); i++ {
		if text[i] == '%' && i+2 < len(text) {
			if octet, err := strconv.ParseUint(text[i+1:i+3], 16, 8); err == nil {
				out = append(out, byte(octet))
				i += 2
				continue
			}
		}
		out = append(out, text[i])
	}
	return gitrepo.Text(out)
}

// filePath is a path without empty parts and without ".".
type filePath struct {
	absolute bool
	parts    []string
}

func pathOf(text string) filePath {
	p := filePath{absolute: strings.HasPrefix(text, "/")}
	for part := range strings.SplitSeq(text, "/") {
		if part != "" && part != "." {
			p.parts = append(p.parts, part)
		}
	}
	return p
}

// below returns the path in the repository of a file, whose checkout is at root. A relative path is one in the
// repository already. "" is a file outside of it.
func (p filePath) below(root filePath) string {
	parts := p.parts
	if p.absolute {
		if !root.absolute || len(parts) < len(root.parts) || !slices.Equal(parts[:len(root.parts)], root.parts) {
			return ""
		}
		parts = parts[len(root.parts):]
	}
	if slices.Contains(parts, "..") {
		return ""
	}
	return strings.Join(parts, "/")
}
