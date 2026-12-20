package schema

type IPTV struct {
	Server    string `json:"server,omitempty"`
	Username  string `json:"username,omitempty"`
	Password  string `json:"password,omitempty"`
	UserAgent string `json:"user_agent,omitempty"`
}

const DefaultIPTVUserAgent = "VLC/3.0.20 LibVLC/3.0.20"

func DefaultIPTV() IPTV { return IPTV{UserAgent: DefaultIPTVUserAgent} }

func (i IPTV) Complete() bool { return i.Server != "" && i.Username != "" && i.Password != "" }
