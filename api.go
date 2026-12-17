package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const defaultSite = "https://www.kindletwonotion.com"

// Set at release time with -ldflags "-X main.version=X.Y.Z".
var version = "0.0.0"

type challenge struct {
	DeviceCode string `json:"deviceCode"`
	UserCode   string `json:"userCode"`
	VerifyURL  string `json:"verifyUrl"`
	Interval   int    `json:"interval"`
	ExpiresIn  int    `json:"expiresIn"`
}

type release struct {
	Version string `json:"-"`
	Bytes   int64  `json:"bytes"`
	URL     string `json:"url"`
	SHA256  string `json:"sha256"`
}

type service interface {
	start(context.Context) (challenge, error)
	poll(context.Context, string) (string, error)
	me(context.Context, string) (string, error)
	upload(context.Context, string, *source) error
	event(context.Context, string, string, string)
	latest(context.Context) (release, error)
	download(context.Context, string, io.Writer) error
}

var (
	errAuth         = errors.New("access revoked, run k2n-sync pair")
	errPlan         = errors.New("an active plan is required")
	errUpdate       = errors.New("update required, run k2n-sync update")
	alreadyImported = errors.New("highlights already imported")
	errMismatch     = errors.New("highlights changed, reading the file again")

	errOffline  = errors.New("server unavailable")
	errResponse = errors.New("unexpected server response")
	errPending  = errors.New("waiting for confirmation")
	errExpired  = errors.New("code denied or expired")
	errSite     = errors.New("use an HTTPS origin, or HTTP on loopback")
)

type client struct {
	base string
	http *http.Client
}

func newClient(site string) (*client, error) {
	u, err := url.Parse(strings.TrimSuffix(site, "/"))
	if err != nil || u.Hostname() == "" || u.User != nil || u.RequestURI() != "/" || u.Fragment != "" ||
		(u.Scheme != "https" && !(u.Scheme == "http" && (net.ParseIP(u.Hostname()).IsLoopback() || u.Hostname() == "localhost"))) {
		return nil, errSite
	}
	return &client{u.Scheme + "://" + u.Host, &http.Client{Timeout: 3 * time.Minute, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}

func (c *client) resolve(raw string) (string, error) {
	if strings.HasPrefix(raw, "/") {
		raw = c.base + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || u.Scheme+"://"+u.Host != c.base {
		return "", errResponse
	}
	return u.String(), nil
}

func (c *client) request(ctx context.Context, method, path, token string, body io.Reader) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.base+"/api/device/"+path, body)
	if err != nil {
		return nil, errResponse
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	platform := runtime.GOOS
	if platform == "darwin" {
		platform = "macos"
	}
	req.Header.Set("K2N-App-Version", version)
	req.Header.Set("K2N-Platform", platform)
	req.Header.Set("K2N-Arch", runtime.GOARCH)
	req.Header.Set("User-Agent", "k2n-sync/"+version+" ("+platform+"; "+runtime.GOARCH+")")
	return req, nil
}

func (c *client) do(req *http.Request, out any) error {
	res, err := c.http.Do(req)
	if err != nil {
		return errOffline
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		var failure struct {
			Error         string
			ReceivedParts *int
		}
		_ = json.NewDecoder(io.LimitReader(res.Body, 4096)).Decode(&failure)
		switch res.StatusCode {
		case 401:
			return errAuth
		case 402:
			return errPlan
		case 403, 404, 410:
			if strings.HasSuffix(req.URL.Path, "/pair/poll") {
				return errExpired
			}
		case 426:
			return errUpdate
		case 429:
			seconds, err := strconv.ParseUint(res.Header.Get("Retry-After"), 10, 32)
			if err != nil || seconds == 0 {
				seconds = 60
			}
			return rateLimit(time.Duration(seconds) * time.Second)
		case 409, 413, 422:
			switch failure.Error {
			case "sha256_mismatch":
				return errMismatch
			case "source_incomplete":
				if failure.ReceivedParts != nil {
					return incomplete(*failure.ReceivedParts)
				}
			case "invalid_source_encoding", "unsupported_clipping_format", "unsupported_clipping_language", "clipping_limit_100kb", "no_clippings_found", "file_too_large", "source_storage_quota", "invalid_source_part", "source_part_conflict":
				return rejected(failure.Error)
			}
			return rejected("invalid_source")
		}
		if res.StatusCode >= 500 {
			return errOffline
		}
		return errResponse
	}
	if out == nil {
		io.Copy(io.Discard, io.LimitReader(res.Body, 4096))
		return nil
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, 65537))
	if err != nil {
		return errOffline
	}
	if len(data) > 65536 || json.Unmarshal(data, out) != nil {
		return errResponse
	}
	return nil
}

func (c *client) json(ctx context.Context, path, token string, in, out any) error {
	timeout := 15 * time.Second
	if strings.HasSuffix(path, "/complete") {
		timeout = 90 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	method := http.MethodGet
	var body io.Reader
	if in != nil {
		data, err := json.Marshal(in)
		if err != nil {
			return errResponse
		}
		body = bytes.NewReader(data)
		method = http.MethodPost
	}
	req, err := c.request(ctx, method, path, token, body)
	if err != nil {
		return err
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return c.do(req, out)
}

func (c *client) start(ctx context.Context) (challenge, error) {
	var ch challenge
	err := c.json(ctx, "pair/start", "", map[string]string{"lang": "en"}, &ch)
	if err != nil {
		return ch, err
	}
	ch.VerifyURL, err = c.resolve(ch.VerifyURL)
	if err != nil || ch.DeviceCode == "" || ch.UserCode == "" || len(ch.UserCode) > 64 || strings.ContainsAny(ch.UserCode, "\r\n\x1b") {
		return ch, errResponse
	}
	return ch, nil
}

func (c *client) poll(ctx context.Context, code string) (string, error) {
	var answer struct{ Token, Status string }
	err := c.json(ctx, "pair/poll", "", map[string]string{"deviceCode": code}, &answer)
	if err != nil {
		return "", err
	}
	if answer.Status == "pending" {
		return "", errPending
	}
	if answer.Status == "expired" || answer.Status == "denied" {
		return "", errExpired
	}
	if answer.Status != "approved" || !validToken(answer.Token) {
		return "", errResponse
	}
	return answer.Token, nil
}

type rateLimit time.Duration

func (rateLimit) Error() string { return "rate limited" }

type rejected string

func (r rejected) Error() string { return "file rejected (" + string(r) + ")" }

type incomplete int

func (incomplete) Error() string { return "missing parts" }

func (c *client) me(ctx context.Context, token string) (string, error) {
	var answer struct {
		AccountURL string
		Plan       struct{ Active *bool }
		Update     struct{ Required bool }
	}
	if err := c.json(ctx, "me", token, nil, &answer); err != nil {
		return "", err
	}
	if answer.Update.Required {
		return "", errUpdate
	}
	if answer.Plan.Active == nil {
		return "", errResponse
	}
	address, _ := c.resolve(answer.AccountURL)
	if !*answer.Plan.Active {
		return address, errPlan
	}
	return address, nil
}

const partSize = 524288

var safeID = regexp.MustCompile("^[a-zA-Z0-9_-]{1,80}$")

func (c *client) upload(ctx context.Context, token string, s *source) error {
	if !s.stable() {
		return errWriting
	}
	size := s.info.Size()
	var ticket struct {
		Status, ImportID                     string
		PartBytes, TotalParts, ReceivedParts int
	}
	if err := c.json(ctx, "clippings", token, map[string]any{"sha256": s.digest, "bytes": size}, &ticket); err != nil {
		return err
	}
	if ticket.Status == "unchanged" {
		return alreadyImported
	}
	if !safeID.MatchString(ticket.ImportID) {
		return errResponse
	}
	total := int((size + partSize - 1) / partSize)
	next := ticket.ReceivedParts
	switch ticket.Status {
	case "processing":
		next = total
	case "upload":
		if ticket.PartBytes != partSize || ticket.TotalParts != total {
			return errResponse
		}
	default:
		return errResponse
	}
	path := "clippings/" + ticket.ImportID
	repairs := 0
	for {
		if next < 0 || next > total {
			return errResponse
		}
		for ; next < total; next++ {
			if !s.stable() {
				return errWriting
			}
			offset := int64(next) * partSize
			n := min(size-offset, partSize)
			req, err := c.request(ctx, http.MethodPut, fmt.Sprintf("%s/parts/%d", path, next), token, io.NewSectionReader(s, offset, n))
			if err != nil {
				return err
			}
			req.ContentLength = n
			req.Header.Set("Content-Type", "application/octet-stream")
			if err = c.do(req, nil); err != nil {
				return err
			}
		}
		var result struct{ Status string }
		err := c.json(ctx, path+"/complete", token, map[string]string{"sha256": s.digest}, &result)
		if missing, ok := err.(incomplete); ok && int(missing) < total {
			repairs++
			if repairs > 2 {
				return rejected("source_incomplete")
			}
			next = int(missing)
		} else if err != nil {
			return err
		} else if result.Status == "imported" {
			return nil
		} else if result.Status != "processing" {
			return errResponse
		}
		if err = sleep(ctx, time.Second); err != nil {
			return err
		}
	}
}

func (c *client) event(ctx context.Context, token, kind, code string) {
	if token == "" {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	event := map[string]string{"type": kind}
	if code != "" {
		event["errorCode"] = code
	}
	_ = c.json(ctx, "events", token, map[string]any{"events": []any{event}}, nil)
}

func (c *client) latest(ctx context.Context) (release, error) {
	var manifest struct {
		LatestVersion string
		Platforms     map[string]release
	}
	err := c.json(ctx, "version", "", nil, &manifest)
	r := manifest.Platforms[runtime.GOOS+"-"+runtime.GOARCH]
	r.Version = manifest.LatestVersion
	return r, err
}

func (c *client) download(ctx context.Context, raw string, w io.Writer) error {
	address, err := c.resolve(raw)
	if err != nil {
		u, e := url.Parse(raw)
		if e != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
			return errResponse
		}
		address = u.String()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return errResponse
	}
	// Release hosts redirect to their file storage. The size and SHA-256 from
	// the HTTPS manifest are what make the download trusted, so HTTPS
	// redirects are fine here; API calls still never follow redirects.
	downloads := &http.Client{Timeout: c.http.Timeout, CheckRedirect: func(next *http.Request, via []*http.Request) error {
		if len(via) >= 5 || next.URL.Scheme != "https" || next.URL.User != nil {
			return errResponse
		}
		return nil
	}}
	res, err := downloads.Do(req)
	if err != nil {
		return errOffline
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return errResponse
	}
	const limit = 64 << 20
	if n, err := io.Copy(w, io.LimitReader(res.Body, limit+1)); err != nil || n == 0 || n > limit {
		return errResponse
	}
	return nil
}
