package app

import (
	"io"
	"os"
	"strings"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/config"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
)

type Runtime struct {
	Config    *config.Config
	Streams   term.Streams
	APIClient api.ClientAPI // optional; used in tests
	Browser   term.Browser  // optional; nil uses term.SystemBrowser
}

// ErrOut returns the stream for spinners and progress messages, so they stay
// off stdout, or os.Stderr when the runtime has none.
func (rt *Runtime) ErrOut() io.Writer {
	if rt.Streams.ErrOut != nil {
		return rt.Streams.ErrOut
	}
	return os.Stderr
}

func (rt *Runtime) OpenBrowser(url string) error {
	if url == "" {
		return nil
	}
	b := rt.Browser
	if b == nil {
		b = term.SystemBrowser{}
	}
	return b.Open(url)
}

func (rt *Runtime) APIWithToken(apiURL, token string) api.ClientAPI {
	if rt.APIClient != nil {
		return rt.APIClient
	}
	if strings.TrimSpace(apiURL) == "" {
		apiURL = rt.Config.APIURL
	}
	return api.NewClient(apiURL, token)
}

func (rt *Runtime) API() api.ClientAPI {
	return rt.APIWithToken("", rt.Config.Token)
}
