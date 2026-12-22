package stremio

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Stremio's own services: link.stremio.com hands out the short code a person types on a phone
// to sign this display in, and api.strem.io keeps the account's addon list.
const (
	LinkAPI    = "https://link.stremio.com"
	AccountAPI = "https://api.strem.io"
	linkSite   = "link.stremio.com"
	linkLife   = 5 * time.Minute
)

// linkEvery is how often a waiting sign-in code is asked about.
var linkEvery = 3 * time.Second

var (
	// ErrExpired is a sign-in code that ran out before it was used.
	ErrExpired = errors.New("stremio: the sign-in code ran out")
	// ErrSignedOut is an account key that Stremio no longer takes.
	ErrSignedOut = errors.New("stremio: the account sign-in ended")
)

// Code is a sign-in code: the person opens Site on a phone and types Code, or scans Link.
type Code struct {
	Code    string
	Site    string
	Link    string
	Expires time.Time
}

// Account is a signed-in Stremio account. Key works like a password; it never goes in a log.
type Account struct {
	Key   string
	Email string
}

type apiError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *apiError) Error() string {
	return fmt.Sprintf("stremio account: %d %s", e.Code, e.Message)
}

// linkBase and accountBase let tests point the client elsewhere.
func (c Client) linkBase() string {
	if c.LinkURL != "" {
		return strings.TrimRight(c.LinkURL, "/")
	}
	return LinkAPI
}

func (c Client) accountBase() string {
	if c.AccountURL != "" {
		return strings.TrimRight(c.AccountURL, "/")
	}
	return AccountAPI
}

// AskCode asks Stremio for a sign-in code.
func (c Client) AskCode(ctx context.Context) (Code, error) {
	var r struct {
		Result *struct {
			Code string `json:"code"`
			Link string `json:"link"`
		} `json:"result"`
		Code  string    `json:"code"`
		Link  string    `json:"link"`
		Error *apiError `json:"error"`
	}
	if err := c.fetch(ctx, c.linkBase()+"/api/v2/create?type=Create", &r); err != nil {
		return Code{}, err
	}
	if r.Error != nil {
		return Code{}, r.Error
	}
	code, link := r.Code, r.Link
	if r.Result != nil {
		code, link = r.Result.Code, r.Result.Link
	}
	code = strings.TrimSpace(code)
	if code == "" {
		return Code{}, errors.New("stremio: asking for a sign-in code: empty reply")
	}
	// Show only a link on Stremio's own site, whatever the reply says.
	if u, err := url.Parse(link); err != nil || u.Scheme != "https" || u.Host != linkSite {
		link = "https://" + linkSite + "/" + url.PathEscape(code)
	}
	return Code{Code: code, Site: linkSite, Link: link, Expires: time.Now().Add(linkLife)}, nil
}

// readCode asks once whether the code was used: it gives the key once it was, and "" while
// the code still waits.
func (c Client) readCode(ctx context.Context, code string) (string, error) {
	var r struct {
		Result *struct {
			AuthKey string `json:"authKey"`
		} `json:"result"`
		Error *apiError `json:"error"`
	}
	address := c.linkBase() + "/api/v2/read?type=Read&code=" + url.QueryEscape(code)
	if err := c.fetch(ctx, address, &r); err != nil {
		return "", err
	}
	if r.Result != nil && r.Result.AuthKey != "" {
		return r.Result.AuthKey, nil
	}
	// Stremio answers 101, "Invalid or expired token", both for a code still waiting and for one
	// that ran out, so the wait is timed here.
	return "", nil
}

// AwaitCode asks every few seconds until the code is used, and then signs in with it.
func (c Client) AwaitCode(ctx context.Context, code Code) (Account, error) {
	tick := time.NewTicker(linkEvery)
	defer tick.Stop()
	for {
		if !code.Expires.IsZero() && time.Now().After(code.Expires) {
			return Account{}, ErrExpired
		}
		select {
		case <-ctx.Done():
			return Account{}, ctx.Err()
		case <-tick.C:
		}
		asking, cancel := context.WithTimeout(ctx, linkEvery*3)
		key, err := c.readCode(asking, code.Code)
		cancel()
		if err != nil {
			if ctx.Err() != nil {
				return Account{}, ctx.Err()
			}
			continue
		}
		if key != "" {
			return c.SignIn(ctx, key)
		}
	}
}

// SignIn turns the key a used code gave into the account's own sign-in. When Stremio won't
// swap it, the code's key is kept, since it reads the account too.
func (c Client) SignIn(ctx context.Context, token string) (Account, error) {
	var r struct {
		Result *struct {
			AuthKey string `json:"authKey"`
			User    struct {
				Email string `json:"email"`
			} `json:"user"`
		} `json:"result"`
		Error *apiError `json:"error"`
	}
	body := map[string]string{"type": "LoginWithToken", "token": token}
	err := c.call(ctx, http.MethodPost, c.accountBase()+"/api/loginWithToken", body, &r)
	if err == nil && r.Result != nil && r.Result.AuthKey != "" {
		return Account{Key: r.Result.AuthKey, Email: r.Result.User.Email}, nil
	}
	if ctx.Err() != nil {
		return Account{}, ctx.Err()
	}
	return Account{Key: token}, nil
}

// AccountAddons reads the addon list of a signed-in account, by manifest address, in the
// account's order.
func (c Client) AccountAddons(ctx context.Context, key string) ([]string, error) {
	var r struct {
		Result *struct {
			Addons []struct {
				TransportURL string `json:"transportUrl"`
			} `json:"addons"`
		} `json:"result"`
		Error *apiError `json:"error"`
	}
	body := map[string]any{"type": "AddonCollectionGet", "authKey": key, "update": true}
	err := c.call(ctx, http.MethodPost, c.accountBase()+"/api/addonCollectionGet", body, &r)
	if err != nil {
		return nil, err
	}
	if r.Error != nil {
		if r.Error.Code == 1 || strings.Contains(strings.ToLower(r.Error.Message), "session") {
			return nil, ErrSignedOut
		}
		return nil, r.Error
	}
	if r.Result == nil {
		return nil, errors.New("stremio account: no addon list in the reply")
	}
	var out []string
	for _, a := range r.Result.Addons {
		if reachable(a.TransportURL) {
			out = append(out, strings.TrimSpace(a.TransportURL))
		}
	}
	return out, nil
}

// reachable is usable; tests serve addons on this computer and widen it.
var reachable = usable

// usable keeps the addons this display can reach: Stremio's own app lists addons that run
// inside it, on this computer, which the display hasn't got.
func usable(address string) bool {
	base, err := Base(address)
	if err != nil {
		return false
	}
	u, err := url.Parse(base)
	if err != nil {
		return false
	}
	switch h := u.Hostname(); {
	case h == "localhost", h == "127.0.0.1", h == "::1", strings.HasPrefix(h, "127."):
		return false
	}
	return true
}
