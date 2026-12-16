package config

import (
	"fmt"
	"net/url"
)

// Share is where the runtime sends a card of each worktree's verdict and
// work report, such as a Jira app's web trigger: the share key of
// config.json. Sharing is a person's choice for their machine, never a
// repository's, so only config.json can turn it on.
type Share struct {
	// URL receives each card as a JSON POST.
	URL string
	// Key names the secret that signs each card; empty sends them
	// unsigned.
	Key string
}

type fileShare struct {
	URL string `json:"url"`
	Key string `json:"key"`
}

func parseShare(f *fileShare, secrets map[string]string) (*Share, error) {
	if f == nil {
		return nil, nil
	}
	u, err := url.Parse(f.URL)
	if err != nil || u.Host == "" || !shareScheme(u) {
		return nil, fmt.Errorf("share.url must be an https:// address, not %q", f.URL)
	}
	if f.Key != "" {
		if _, ok := secrets[f.Key]; !ok {
			return nil, fmt.Errorf("share.key names %s, which is not in secrets", f.Key)
		}
	}
	return &Share{URL: f.URL, Key: f.Key}, nil
}

// shareScheme allows plain http only to this machine, where a card never
// crosses a network.
func shareScheme(u *url.URL) bool {
	switch u.Scheme {
	case "https":
		return true
	case "http":
		h := u.Hostname()
		return h == "localhost" || h == "127.0.0.1" || h == "::1"
	}
	return false
}
