package tui

import "strings"

// LumaShare builds goshs only for its file-protocol services. The upstream
// interactive TUI includes a reverse-shell payload database that is unrelated
// to file sharing and is intentionally left empty in this local build.
type encoding int

const (
	encNone encoding = iota
	encURL
	encBase64
	psB64Prefix = "PS_B64:"
)

type shellEntry struct {
	name string
	tmpl string
}

var shellDB = []shellEntry{}

func (e encoding) next() encoding {
	switch e {
	case encNone:
		return encURL
	case encURL:
		return encBase64
	default:
		return encNone
	}
}

func (e encoding) String() string {
	switch e {
	case encURL:
		return "url"
	case encBase64:
		return "base64"
	default:
		return "none"
	}
}

func generateCommand(tmpl, ip, port string, enc encoding) string {
	out := strings.NewReplacer("{IP}", ip, "{ip}", ip, "{PORT}", port, "{port}", port).Replace(tmpl)
	switch enc {
	case encURL:
		return strings.ReplaceAll(out, " ", "%20")
	case encBase64:
		return out
	default:
		return out
	}
}

